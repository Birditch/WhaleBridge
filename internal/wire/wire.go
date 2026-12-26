// Package wire is what travels on a connection before any traffic does: the
// preface that says what the connection is for, the one-byte answers to it,
// and the hello that newer peers exchange.
//
// WB1 is the only wire format. Every connection starts, inside TLS 1.3, with
// 'W' 'B' 0x01, a role byte and a length-prefixed route ID. No host, port,
// application credential or payload is ever accepted by the control plane.
package wire

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"slices"
	"time"

	"whalebridge/internal/version"
)

// ALPN is the protocol peers negotiate to additionally exchange one hello on
// presence connections. Everything else is byte-for-byte what 0.2.0 speaks,
// so either side may be upgraded first.
const ALPN = "wb2"

const (
	RoleMonitor  = 'M' // device presence: relay pings, device answers with target state
	RoleWorker   = 'D' // device base slot
	RoleBurst    = 'B' // device temporary slot
	RoleStandby  = 'W' // access warm connection, not yet a visitor
	RoleVisitor  = 'A' // access request
	RoleProbe    = 'T' // end-to-end dial check, carries no business data
	RolePresence = 'N' // access presence (wb2 only): relay pings, access answers
	RoleMeet     = 'X' // access asks the device of a route to meet it without the relay in between (wb2 only)
)

const (
	CtlReady    = '+' // registered / go ahead / target connected
	CtlFailed   = '-' // target dial failed
	CtlPing     = 'P'
	CtlOpen     = 'O' // relay claims a device slot
	CtlRetire   = 'R' // relay releases an idle temporary slot
	CtlActivate = 'A' // access turns a warm connection into a visitor
	CtlMeet     = 'X' // relay hands a device slot to a request to meet, with who is asking
)

// Refusal reasons are sent to an authenticated, authorised peer instead of the
// ready byte, immediately before closing. Older peers treat any byte other
// than '+' as a generic failure. Unauthorised peers never receive a reason.
const (
	WhyPaused  = 'p' // route or identity paused in the management console
	WhyCap     = 'c' // route concurrency cap reached
	WhyFull    = 'f' // relay limit, queue or pool is full
	WhyWait    = 'w' // no device slot became available in time
	WhyOffline = 'o' // the device is not connected
	WhyClosing = 'x' // relay is shutting down or reloading
	WhyQuota   = 'q' // the account has used up what it may move this month
	WhyNoMeet  = 'u' // the relay or the device arranges no direct connections
)

func Reason(b byte) string {
	switch b {
	case CtlFailed:
		return "被连接的电脑连不上它要转发到的本机服务"
	case WhyPaused:
		return "隧道或身份已在管理页暂停"
	case WhyCap:
		return "隧道并发上限已满"
	case WhyFull:
		return "中继连接数或等待队列已满"
	case WhyWait:
		return "等待设备空闲通道超时"
	case WhyOffline:
		return "被连接的电脑没有连上中继"
	case WhyClosing:
		return "中继正在重启或更新配置"
	case WhyQuota:
		return "这个账号本月的流量额度已经用完，下个月恢复"
	case WhyNoMeet:
		return "中继或对方的电脑不安排直连"
	}
	return "中继未接受请求，请检查授权、隧道名称和各端的版本"
}

func Preface(role byte, name string) []byte {
	return append([]byte{'W', 'B', 1, role, byte(len(name))}, name...) //nolint:gosec // G115: a route name is at most 40 bytes, checked when the configuration is read
}

// Hello is exchanged once per presence connection when both ends speak wb2.
// Unknown fields are ignored so later releases can extend it.
type Hello struct {
	Version   string `json:"v"`
	Platform  string `json:"os,omitempty"`
	Heartbeat int64  `json:"hb,omitempty"` // relay heartbeat in milliseconds, authoritative for its peers
	// Added in 0.5: what this end can do beyond carrying streams, see the Cap
	// constants. A peer of 0.4 says nothing and is asked for nothing.
	Caps []string `json:"caps,omitempty"`
}

// What an end may announce in its hello.
const (
	// CapMeet, from a device: it answers a request to meet. From a relay: it
	// passes such requests on.
	CapMeet = "meet"
	// CapReflect, from a relay: it answers, on the UDP port of the same number
	// as the one this connection came in on, with the address a datagram
	// arrived from.
	CapReflect = "reflect"
)

// Can reports whether the hello announced a capability.
func (h Hello) Can(what string) bool { return slices.Contains(h.Caps, what) }

const helloLimit = 1024

func LocalHello(heartbeat time.Duration, caps ...string) Hello {
	return Hello{Version: version.Current, Platform: runtime.GOOS + "/" + runtime.GOARCH, Heartbeat: heartbeat.Milliseconds(), Caps: caps}
}

func HelloBytes(h Hello) []byte {
	b, _ := json.Marshal(h)
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...) //nolint:gosec // G115: three short fields, far below helloLimit
}

func WriteHello(c io.Writer, h Hello) error {
	_, e := c.Write(HelloBytes(h))
	return e
}

// ReadHello reads the peer's hello. A relay that declines an authenticated
// peer sends one reason byte where the hello would start. Every reason is
// larger than the high byte of the largest length, so the two cannot be
// confused.
func ReadHello(c io.Reader) (h Hello, refused byte, err error) {
	var size [2]byte
	if _, err = io.ReadFull(c, size[:1]); err != nil {
		return h, 0, err
	}
	if size[0] > helloLimit>>8 {
		return h, size[0], nil
	}
	if _, err = io.ReadFull(c, size[1:]); err != nil {
		return h, 0, err
	}
	n := binary.BigEndian.Uint16(size[:])
	if n == 0 || n > helloLimit {
		return h, 0, errors.New("invalid hello")
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(c, b); err != nil {
		return h, 0, err
	}
	if json.Unmarshal(b, &h) != nil || len(h.Version) > 32 || len(h.Platform) > 32 || len(h.Caps) > 16 {
		return h, 0, errors.New("invalid hello")
	}
	h.Version, h.Platform = Printable(h.Version), Printable(h.Platform)
	for i, c := range h.Caps {
		if len(c) > 16 {
			return h, 0, errors.New("invalid hello")
		}
		h.Caps[i] = Printable(c)
	}
	return h, 0, nil
}

// Printable keeps peer-supplied labels safe for logs and the console.
func Printable(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c < 0x21 || c > 0x7e {
			b[i] = '_'
		}
	}
	return string(b)
}

func SpeaksV2(c *tls.Conn) bool { return c.ConnectionState().NegotiatedProtocol == ALPN }

// Vouch is what the relay tells each end of a meeting about the other: the
// name in the certificate it showed, and the pin of the key that certificate
// is for. Each end then accepts that one peer and nobody else.
func Vouch(name, key string) []byte {
	b := append([]byte{byte(len(name))}, name...)    //nolint:gosec // G115: an identity is at most 40 bytes, a pin is 64
	return append(append(b, byte(len(key))), key...) //nolint:gosec // G115: as above
}

// ReadVouch reads what Vouch wrote.
func ReadVouch(c io.Reader) (name, key string, err error) {
	part := func(most int) (string, error) {
		var size [1]byte
		if _, e := io.ReadFull(c, size[:]); e != nil {
			return "", e
		}
		if size[0] == 0 || int(size[0]) > most {
			return "", errors.New("invalid vouch")
		}
		b := make([]byte, size[0])
		if _, e := io.ReadFull(c, b); e != nil {
			return "", e
		}
		return string(b), nil
	}
	if name, err = part(40); err != nil {
		return "", "", err
	}
	if key, err = part(64); err != nil {
		return "", "", err
	}
	if len(key) != 64 || Printable(name) != name || Printable(key) != key {
		return "", "", errors.New("invalid vouch")
	}
	return name, key, nil
}
