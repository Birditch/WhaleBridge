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

	// reflectRate is how many requests a second the relay answers in all,
	// and reflectEach how many of one asker: one address, which is one
	// computer or one router with everybody behind it, or one /64 of IPv6.
	// Two ends ask a few times when they are about to meet. With the first
	// number alone, whoever sent that many a second would have the relay
	// answer nobody else. An asker may have reflectBurst saved up: after a
	// restart of the relay every route of a computer, and every computer of
	// an office behind one address, asks at the same moment. reflectKnown is
	// how many askers are told apart at a time: one more and all are
	// forgotten, which costs nothing but what they had used up.
	//
	// What this does not do. Whoever can send datagrams under somebody
	// else's address can use up that address's allowance, and its owner then
	// learns nothing here and goes through the relay. Whoever has many /64s
	// to send from is held by the first number only. Neither is worth more
	// than that to anybody: an answer is no longer than its question.
	reflectRate  = 2000
	reflectEach  = 20
	reflectBurst = 100
	reflectKnown = 4096
)

// allowance is so many a second, and no more saved up than most.
type allowance struct {
	credit float64
	last   time.Time
}

func (a *allowance) take(now time.Time, rate, most float64) bool {
	if a.last.IsZero() {
		a.credit = most
	} else {
		a.credit = min(most, a.credit+now.Sub(a.last).Seconds()*rate)
	}
	a.last = now
	if a.credit < 1 {
		return false
	}
	a.credit--
	return true
}

// askers bounds what the relay answers. It is used by one goroutine.
type askers struct {
	all  allowance
	each map[netip.Addr]*allowance
}

// allow reports whether a request from that address is answered.
func (a *askers) allow(from netip.Addr, now time.Time) bool {
	from = from.Unmap()
	if from.Is6() {
		if pre, e := from.Prefix(64); e == nil {
			from = pre.Addr()
		}
	}
	if a.each == nil {
		a.each = map[netip.Addr]*allowance{}
	}
	one := a.each[from]
	if one == nil {
		if len(a.each) >= reflectKnown {
			clear(a.each)
		}
		one = &allowance{}
		a.each[from] = one
	}
	// Its own allowance first: what is over that is not taken from everybody's.
	return one.take(now, reflectEach, reflectBurst) && a.all.take(now, reflectRate, reflectRate)
}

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
// number. It answers a limited number a second, in all and to each asker,
// and never with more bytes than it was sent.
func Reflect(pc *net.UDPConn) {
	buf := make([]byte, 1500)
	var bound askers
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
		if !bound.allow(from.Addr(), time.Now()) {
			continue
		}
		_, _ = pc.WriteToUDPAddrPort(reply(id, from), from) // an asker that has gone asks again or does without
	}
}
