package tunnel

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"time"
)

// Where a route of a device may lead.
//
// A configuration written by hand names its own target and is taken at its
// word. A device that is managed through a hub is held to more: what it
// offers leads to this computer unless its owner said, for that one service,
// that it may lead into the private network the computer is on. It never
// leads anywhere else. The rule is applied to the address a connection is
// actually opened to, after any name was resolved, so that a name which
// starts to mean something else changes nothing about where traffic goes.
const (
	scopeAny  = iota // whatever the configuration says
	ScopeLoop        // this computer only
	ScopeLAN         // this computer and private networks
)

var errOutOfScope = errors.New("目标地址超出了这个服务被允许的范围")

// carrierGrade is the shared address space of RFC 6598, which providers and
// overlay networks hand out behind their own translation.
var carrierGrade = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// cloudMetadata lists well-known cloud instance metadata endpoints that reside
// inside private/RFC-6598 ranges and must never be reached even with --allow-lan.
var cloudMetadata = []net.IP{
	net.IPv4(100, 100, 100, 200), // Alibaba Cloud IMDS
	net.IPv4(192, 0, 0, 192),     // Oracle / shared metadata
	net.ParseIP("fd00:ec2::254"), // AWS IPv6 IMDS
}

func isMetadataIP(ip net.IP) bool {
	for _, m := range cloudMetadata {
		if m != nil && ip.Equal(m) {
			return true
		}
	}
	return false
}

// inScope reports whether an address a connection is about to be opened to is
// one the scope lets a route lead to. Link-local addresses are in no scope:
// nothing a person offers lives there, and the metadata services of cloud
// machines do.
func inScope(ip net.IP, scope int) bool {
	switch {
	case scope == scopeAny:
		return true
	case ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.Equal(net.IPv4bcast) || isMetadataIP(ip):
		return false
	case ip.IsLoopback():
		return true
	}
	return scope == ScopeLAN && (ip.IsPrivate() || carrierGrade.Contains(ip))
}

// Permitted reports whether a target, as it is written, may be kept for a
// service of the given scope, and says what is wrong with it otherwise. A
// name is let through here when it can only mean this computer; any other is
// refused, because what it resolves to is not known until it is used.
func Permitted(target string, scope int) error {
	host, _, e := net.SplitHostPort(target)
	if e != nil || !Addr(target, false) {
		return errors.New("目标请写成 主机:端口，例如 127.0.0.1:8080")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	switch {
	case ip == nil:
		return errors.New("目标请写 IP 地址，或 localhost。域名解析出来的地址会变，鲸桥不把服务接到一个会变的地方")
	case inScope(ip, scope):
		return nil
	case scope == ScopeLoop && inScope(ip, ScopeLAN):
		return errors.New("这个目标不在本机上。默认只把本机（127.0.0.1）的服务接出去；确实要接局域网里另一台设备上的服务，请加 --allow-lan")
	}
	return errors.New("这个目标既不在本机，也不在私有网段里。鲸桥不会把服务接到公网地址、链路本地地址或广播地址上")
}

// Reach opens a connection to the target of a route, to an address its scope
// allows and to no other. For a route that carries datagrams it is a socket
// that sends to the target and hears nobody else.
func (r Route) Reach(ctx context.Context, limit time.Duration) (net.Conn, error) {
	d := &net.Dialer{Timeout: limit}
	if r.Scope != scopeAny {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, e := net.SplitHostPort(address)
			if e != nil || !inScope(net.ParseIP(host), r.Scope) {
				return errOutOfScope
			}
			return nil
		}
	}
	network := "tcp"
	if r.Datagrams() {
		network = "udp"
	}
	return d.DialContext(ctx, network, r.Target)
}
