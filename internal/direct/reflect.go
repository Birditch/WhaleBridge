package direct

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

// A socket behind a router cannot see the address its datagrams leave from.
// Something outside has to tell it. The relay does: it answers a request with
// the address the request came from, in the format of a STUN binding (RFC
// 8489), which is what such a question looks like everywhere and what the
// routers and firewalls on the way have seen before. Nothing else of STUN is
// spoken: no credentials, no other method, no attribute beyond the address.

const (
	stunHead    = 20
	stunCookie  = 0x2112A442
	stunRequest = 0x0001
	stunSuccess = 0x0101
	attrMapped  = 0x0020 // XOR-MAPPED-ADDRESS
	attrPadding = 0x0026

	// reflectSize is how long a request is, and the least the relay answers
	// to. The longest answer, to an IPv6 address, is 44 bytes: a sender that
	// forges where it sends from gets no more sent there than it sent itself.
	reflectSize = 52

	// reflectRate is how many requests a second the relay answers, whoever
	// they come from. Two ends ask a few times when they are about to meet.
	reflectRate = 400
)

// request makes a binding request with a transaction number of its own.
func request() (p []byte, id [12]byte) {
	if _, e := rand.Read(id[:]); e != nil {
		panic(e)
	}
	p = make([]byte, reflectSize)
	binary.BigEndian.PutUint16(p[0:], stunRequest)
	binary.BigEndian.PutUint16(p[2:], reflectSize-stunHead)
	binary.BigEndian.PutUint32(p[4:], stunCookie)
	copy(p[8:], id[:])
	binary.BigEndian.PutUint16(p[20:], attrPadding)
	binary.BigEndian.PutUint16(p[22:], reflectSize-stunHead-4)
	return p, id
}

// asked reads a binding request and returns its transaction number.
func asked(p []byte) (id [12]byte, ok bool) {
	if len(p) < reflectSize || len(p) > 1200 || binary.BigEndian.Uint16(p[0:]) != stunRequest ||
		binary.BigEndian.Uint32(p[4:]) != stunCookie || int(binary.BigEndian.Uint16(p[2:])) != len(p)-stunHead {
		return id, false
	}
	copy(id[:], p[8:])
	return id, true
}

// reply makes the answer to a request: the address it came from.
func reply(id [12]byte, from netip.AddrPort) []byte {
	addr := from.Addr().Unmap()
	raw := addr.AsSlice()
	p := make([]byte, stunHead+8+len(raw))
	binary.BigEndian.PutUint16(p[0:], stunSuccess)
	binary.BigEndian.PutUint16(p[2:], uint16(4+4+len(raw))) //nolint:gosec // G115: an address is 4 or 16 bytes
	binary.BigEndian.PutUint32(p[4:], stunCookie)
	copy(p[8:], id[:])
	binary.BigEndian.PutUint16(p[20:], attrMapped)
	binary.BigEndian.PutUint16(p[22:], uint16(4+len(raw))) //nolint:gosec // G115: as above
	p[25] = 1
	if addr.Is6() {
		p[25] = 2
	}
	binary.BigEndian.PutUint16(p[26:], from.Port()^(stunCookie>>16))
	// The address is masked with the cookie and the transaction number, so a
	// router that rewrites addresses it finds in passing leaves it alone.
	for i, b := range raw {
		p[28+i] = b ^ p[4+i]
	}
	return p
}

// answered reads the answer to a request and returns the address in it.
func answered(p []byte) (id [12]byte, at netip.AddrPort, ok bool) {
	if len(p) < stunHead || binary.BigEndian.Uint16(p[0:]) != stunSuccess || binary.BigEndian.Uint32(p[4:]) != stunCookie ||
		int(binary.BigEndian.Uint16(p[2:])) != len(p)-stunHead {
		return id, at, false
	}
	copy(id[:], p[8:])
	for rest := p[stunHead:]; len(rest) >= 4; {
		kind, size := binary.BigEndian.Uint16(rest[0:]), int(binary.BigEndian.Uint16(rest[2:]))
		if size > len(rest)-4 {
			return id, at, false
		}
		value := rest[4 : 4+size]
		if kind == attrMapped && (size == 8 && value[1] == 1 || size == 20 && value[1] == 2) {
			// An address is 4 or 16 bytes, and what it is masked with, the
			// cookie and the rest of the header, is 16.
			raw := make([]byte, size-4)
			subtle.XORBytes(raw, value[4:], p[4:4+len(raw)])
			addr, _ := netip.AddrFromSlice(raw)
			return id, netip.AddrPortFrom(addr.Unmap(), binary.BigEndian.Uint16(value[2:])^(stunCookie>>16)), true
		}
		// Attributes are padded to four bytes, the last one not always.
		step := 4 + (size+3)&^3
		if step > len(rest) {
			break
		}
		rest = rest[step:]
	}
	return id, at, false
}

// isReflection reports whether a datagram is in the format of the question
// and its answer, as opposed to a probe.
func isReflection(p []byte) bool {
	return len(p) >= stunHead && p[0] < 2 && binary.BigEndian.Uint32(p[4:]) == stunCookie
}

// Reflect answers the questions that arrive on a socket until it is closed.
// It is what a relay runs beside its listener, on the UDP port of the same
// number. It answers a limited number a second and never with more bytes
// than it was sent.
func Reflect(pc *net.UDPConn) {
	buf := make([]byte, 1500)
	credit, last := float64(reflectRate), time.Now()
	for {
		n, from, e := pc.ReadFromUDPAddrPort(buf)
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return
			}
			continue
		}
		id, ok := asked(buf[:n])
		if !ok || from.Port() == 0 {
			continue
		}
		now := time.Now()
		credit = min(reflectRate, credit+now.Sub(last).Seconds()*reflectRate)
		last = now
		if credit < 1 {
			continue
		}
		credit--
		_, _ = pc.WriteToUDPAddrPort(reply(id, from), from) // an asker that has gone asks again or does without
	}
}
