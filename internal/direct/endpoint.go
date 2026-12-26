package direct

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// ErrNoPath says that no probe got through both ways within the time given.
var ErrNoPath = errors.New("no direct path")

const (
	// candidatesMost is how many addresses an end offers and is offered.
	candidatesMost = 8
	// targetsMost is how many addresses an end probes: those it was offered
	// and those it heard a probe from.
	targetsMost = 16
	// handshakeLimit is how long the connection may take to come about on a
	// pair of addresses that probes have just crossed.
	handshakeLimit = 5 * time.Second
	// settle is how long, after the first address answered, others are waited
	// for so the nearest can be taken.
	settle = 30 * time.Millisecond
	// straggler is the least a second family of addresses is waited for once
	// the first has answered the relay's question.
	straggler = 60 * time.Millisecond
)

// Endpoint is one UDP socket and everything that is spoken on it: the
// question to the relay, the probes, and the connection itself. All three
// have to leave from the same port, because the port a router gives a socket
// is the only thing the other end can aim at.
type Endpoint struct {
	pc    *net.UDPConn
	tr    *quic.Transport
	local netip.AddrPort
	fixed bool // bound to one address of the machine rather than to all of them
	stop  context.CancelFunc

	mu     sync.Mutex
	asking map[[12]byte]chan netip.AddrPort
	meet   *meeting
	aimed  []netip.AddrPort // told of before the meeting began

	once sync.Once
}

// Open binds a socket to a port the system picks. bind is empty outside of
// tests: the socket then takes datagrams on every address of the machine.
func Open(bind string) (*Endpoint, error) {
	addr := &net.UDPAddr{}
	if bind != "" {
		if addr.IP = net.ParseIP(bind); addr.IP == nil {
			return nil, errors.New("bind: not an address")
		}
	}
	pc, e := net.ListenUDP("udp", addr)
	if e != nil {
		return nil, e
	}
	// What the connection sends and receives on is the socket itself, unless
	// a test has put something in between that loses packets, see Lossy.
	var conn net.PacketConn = pc
	if lost := lossy.Load(); lost != nil {
		conn = muted{pc, lost}
	}
	local := pc.LocalAddr().(*net.UDPAddr).AddrPort()
	ctx, stop := context.WithCancel(context.Background())
	ep := &Endpoint{
		pc: pc, tr: &quic.Transport{Conn: conn}, stop: stop, fixed: bind != "",
		local:  netip.AddrPortFrom(local.Addr().Unmap(), local.Port()),
		asking: map[[12]byte]chan netip.AddrPort{},
	}
	go ep.listen(ctx)
	return ep, nil
}

// Close gives the socket back. A session on it ends without a word to the
// other end: close the session instead where there is one.
func (ep *Endpoint) Close() {
	ep.once.Do(func() {
		ep.stop()
		_ = ep.tr.Close()
		_ = ep.pc.Close()
	})
}

// Port is the port the socket is bound to on this machine.
func (ep *Endpoint) Port() uint16 { return ep.local.Port() }

func (ep *Endpoint) send(p []byte, to netip.AddrPort) bool {
	// A probe or a question that is not sent is one that was lost. Whoever
	// asks a whole family of addresses this machine has no way to wants to
	// know all the same.
	_, e := ep.tr.WriteTo(p, net.UDPAddrFromAddrPort(to))
	return e == nil
}

// listen takes what arrives on the socket and is no part of a connection.
func (ep *Endpoint) listen(ctx context.Context) {
	buf := make([]byte, 1500)
	for {
		n, from, e := ep.tr.ReadNonQUICPacket(ctx, buf)
		if e != nil {
			return
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		src := netip.AddrPortFrom(ua.AddrPort().Addr().Unmap().WithZone(""), ua.AddrPort().Port())
		p := buf[:n]
		if isReflection(p) {
			if id, at, ok := answered(p); ok {
				ep.mu.Lock()
				ch := ep.asking[id]
				ep.mu.Unlock()
				if ch != nil {
					select {
					case ch <- at:
					default:
					}
				}
			}
			continue
		}
		ep.mu.Lock()
		m := ep.meet
		ep.mu.Unlock()
		if m != nil {
			m.heard(src, p)
		}
	}
}

// ask puts the question to one address of the relay until it is answered. It
// gives up at once where the question cannot even be sent: an address of a
// family this machine has no route for.
func (ep *Endpoint) ask(ctx context.Context, relay netip.AddrPort) (at netip.AddrPort, ok bool) {
	p, id := request()
	ch := make(chan netip.AddrPort, 1)
	ep.mu.Lock()
	ep.asking[id] = ch
	ep.mu.Unlock()
	defer func() {
		ep.mu.Lock()
		delete(ep.asking, id)
		ep.mu.Unlock()
	}()
	for pause, first := 150*time.Millisecond, true; ; pause, first = pause*2, false {
		if !ep.send(p, relay) && first {
			return at, false
		}
		timer := time.NewTimer(pause)
		select {
		case at = <-ch:
			timer.Stop()
			return at, at.IsValid() && at.Port() != 0
		case <-ctx.Done():
			timer.Stop()
			return at, false
		case <-timer.C:
		}
	}
}

// Reflexive asks the relay where this socket's datagrams come from, over
// IPv4 and over IPv6 where the relay has both. It takes at most wait, and
// returns nothing when the relay does not answer: one that listens on no UDP
// port, or a network that lets no UDP out.
//
// Once one family has answered, the other is given only a little longer
// than that answer took. A relay that has an address of each kind is common,
// and so is a network that carries one of the two only: there the answer
// that never comes must not hold up the one that came.
func (ep *Endpoint) Reflexive(ctx context.Context, relay string, wait time.Duration) []netip.AddrPort {
	host, service, e := net.SplitHostPort(relay)
	if e != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	port, e := net.DefaultResolver.LookupPort(ctx, "udp", service)
	if e != nil || port < 1 || port > 65535 {
		return nil
	}
	addrs, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil
	}
	var v4, v6 netip.Addr
	for _, a := range addrs {
		a = a.Unmap().WithZone("")
		switch {
		case a.Is4() && !v4.IsValid():
			v4 = a
		case a.Is6() && !v6.IsValid():
			v6 = a
		}
	}
	var asked []netip.Addr
	for _, a := range []netip.Addr{v4, v6} {
		// A socket bound to one address speaks that address's family only.
		if a.IsValid() && (!ep.fixed || a.Is4() == ep.local.Addr().Is4()) {
			asked = append(asked, a)
		}
	}
	found := make(chan netip.AddrPort, len(asked))
	for _, a := range asked {
		go func() {
			at, _ := ep.ask(ctx, netip.AddrPortFrom(a, uint16(port))) //nolint:gosec // G115: checked above
			found <- at
		}()
	}
	var out []netip.AddrPort
	begun := time.Now()
	var enough <-chan time.Time
	for range asked {
		select {
		case at := <-found:
			if at.IsValid() && !slices.Contains(out, at) {
				out = append(out, at)
				if enough == nil {
					rest := time.NewTimer(max(2*time.Since(begun), straggler))
					defer rest.Stop()
					enough = rest.C
				}
			}
		case <-enough:
			return out
		}
	}
	return out
}

// Local lists the addresses of this machine the socket can be reached at.
// first, where given, is the address this machine reaches the relay from: it
// is the one most likely to lead anywhere and is listed before the rest. It
// may be a loopback address, which no other is: the relay is then on this
// very machine, and so may the other end be. An end that is elsewhere does
// not take it, see Usable.
func (ep *Endpoint) Local(first netip.Addr) []netip.AddrPort {
	port := ep.local.Port()
	if ep.fixed {
		return []netip.AddrPort{ep.local}
	}
	v4only := ep.local.Addr().Is4()
	var out []netip.AddrPort
	add := func(a netip.Addr, loopback bool) {
		a = a.Unmap().WithZone("")
		if !a.IsValid() || a.IsLoopback() && !loopback || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() || v4only && !a.Is4() {
			return
		}
		if at := netip.AddrPortFrom(a, port); !slices.Contains(out, at) && len(out) < candidatesMost-2 {
			out = append(out, at)
		}
	}
	add(first, true)
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				add(ip, false)
			}
		}
	}
	return out
}

// Aim adds addresses to those a meeting probes: what the other end has
// learnt about itself since it first said where it is. Told before the
// meeting has begun, they are kept for it.
func (ep *Endpoint) Aim(at []netip.AddrPort) {
	ep.mu.Lock()
	m := ep.meet
	if m == nil {
		for _, a := range at {
			if len(ep.aimed) < candidatesMost && !slices.Contains(ep.aimed, a) {
				ep.aimed = append(ep.aimed, a)
			}
		}
	}
	ep.mu.Unlock()
	if m != nil {
		m.aim(at)
	}
}

// Usable picks, from what the other end offered, the addresses worth a probe.
// A loopback address is one only where everything runs on one machine:
// loopback says that the relay itself was reached on it. Anywhere else such
// an address would aim the probes at this machine's own services.
func (ep *Endpoint) Usable(offered []string, loopback bool) []netip.AddrPort {
	var out []netip.AddrPort
	for _, s := range offered {
		at, e := netip.ParseAddrPort(s)
		if e != nil || len(out) >= candidatesMost {
			continue
		}
		a := at.Addr().Unmap()
		if at.Port() == 0 || a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() ||
			a.IsLoopback() && !loopback && !ep.local.Addr().IsLoopback() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			continue
		}
		// A socket that speaks IPv4 only reaches no IPv6 address.
		if ep.local.Addr().Is4() && !a.Is4() {
			continue
		}
		if at = netip.AddrPortFrom(a, at.Port()); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	return out
}

// --- probing -----------------------------------------------------------------

// meeting is one round of probing on an endpoint.
type meeting struct {
	ep       *Endpoint
	secret   []byte
	me, peer byte
	nonce    [nonceSize]byte

	mu      sync.Mutex
	targets []netip.AddrPort
	proven  chan netip.AddrPort // addresses a probe went to and its answer came back from
	fresh   chan struct{}       // a target was added that the other end told of late
}

func (ep *Endpoint) begin(with Params, me, peer byte) *meeting {
	m := &meeting{ep: ep, secret: with.Secret, me: me, peer: peer, proven: make(chan netip.AddrPort, targetsMost), fresh: make(chan struct{}, 1)}
	if _, e := rand.Read(m.nonce[:]); e != nil {
		panic(e)
	}
	ep.mu.Lock()
	for _, at := range append(slices.Clone(with.Remote), ep.aimed...) {
		if len(m.targets) < candidatesMost && !slices.Contains(m.targets, at) {
			m.targets = append(m.targets, at)
		}
	}
	ep.meet, ep.aimed = m, nil
	ep.mu.Unlock()
	return m
}

// aim adds targets while the probing is under way.
func (m *meeting) aim(at []netip.AddrPort) {
	added := false
	m.mu.Lock()
	for _, a := range at {
		if len(m.targets) < targetsMost && !slices.Contains(m.targets, a) {
			m.targets, added = append(m.targets, a), true
		}
	}
	m.mu.Unlock()
	if added {
		select {
		case m.fresh <- struct{}{}:
		default:
		}
	}
}

func (ep *Endpoint) end() {
	ep.mu.Lock()
	ep.meet = nil
	ep.mu.Unlock()
}

// heard takes a datagram that may be a probe of this meeting.
func (m *meeting) heard(src netip.AddrPort, p []byte) {
	kind, nonce, ok := unseal(m.secret, p, m.peer)
	if !ok {
		return
	}
	switch kind {
	case kindPing:
		m.ep.send(seal(m.secret, m.me, kindPong, nonce), src)
		// It may have come from an address the other end did not know it
		// had: a router that gives each destination a port of its own. Probing
		// it back is what opens this side's router for it.
		m.mu.Lock()
		if !slices.Contains(m.targets, src) && len(m.targets) < targetsMost {
			m.targets = append(m.targets, src)
		}
		m.mu.Unlock()
	case kindPong:
		if nonce != m.nonce {
			return
		}
		select {
		case m.proven <- src:
		default:
		}
	}
}

// run probes every target until told to stop: ten times in the first second,
// when the routers on both sides have to see something leave before they let
// the other's probes in, and four times a second after that. A target that
// is added later is given that first second again.
func (m *meeting) run(ctx context.Context) {
	ping := seal(m.secret, m.me, kindPing, m.nonce)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for round := 0; ; round++ {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-m.fresh:
			round = 0
		}
		m.mu.Lock()
		targets := slices.Clone(m.targets)
		m.mu.Unlock()
		for _, at := range targets {
			m.ep.send(ping, at)
		}
		if round < 10 {
			timer.Reset(100 * time.Millisecond)
		} else {
			timer.Reset(250 * time.Millisecond)
		}
	}
}

// near reports whether an address is on a network of one's own rather than
// across the internet.
func near(a netip.Addr) bool { return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() }

// next waits for an address that answered, has not been tried and is not to
// be avoided. Once there is one it waits a moment longer for others and
// returns the nearest.
func (m *meeting) next(ctx context.Context, tried map[netip.AddrPort]bool, avoid []netip.Addr) (best netip.AddrPort, ok bool) {
	var timeout <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return best, best.IsValid()
		case <-timeout:
			return best, true
		case at := <-m.proven:
			if tried[at] || slices.Contains(avoid, at.Addr()) {
				continue
			}
			if !best.IsValid() {
				best = at
				timer := time.NewTimer(settle)
				defer timer.Stop()
				timeout = timer.C
			} else if near(at.Addr()) && !near(best.Addr()) {
				best = at
			}
		}
	}
}

// Dial probes the addresses the other end offered and connects to the first
// that answers. It is the access side's half of a meeting.
func (ep *Endpoint) Dial(ctx context.Context, with Params) (*Session, error) {
	m := ep.begin(with, fromAccess, fromDevice)
	defer ep.end()
	probing, stop := context.WithCancel(ctx)
	defer stop()
	go m.run(probing)
	tried := map[netip.AddrPort]bool{}
	for {
		at, ok := m.next(ctx, tried, with.Avoid)
		if !ok {
			return nil, ErrNoPath
		}
		tried[at] = true
		limited, cancel := context.WithTimeout(ctx, handshakeLimit)
		conn, e := ep.tr.Dial(limited, net.UDPAddrFromAddrPort(at), with.tls(false), with.quic())
		if e == nil {
			if e = greet(limited, conn, true); e != nil {
				_ = conn.CloseWithError(0, "")
			}
		}
		cancel()
		if e == nil {
			return newSession(ep, conn, at, with.Restless), nil
		}
		// An answer that came from somewhere the other end is not: whoever
		// sent it cannot show the certificate. Another address may still work.
	}
}

// greet is the first thing on a connection: one byte from the end that
// dialled and one byte back. The end that dials has done with the handshake
// before the other has looked at its certificate, so until it hears from it,
// it does not know whether it was let in. With the byte back both ends know,
// and know that the path carries a stream each way.
func greet(ctx context.Context, conn *quic.Conn, dialled bool) error {
	var st *quic.Stream
	var e error
	if dialled {
		st, e = conn.OpenStreamSync(ctx)
	} else {
		st, e = conn.AcceptStream(ctx)
	}
	if e != nil {
		return e
	}
	// Both directions are let go of, so the stream stops counting against
	// how many the other end may have open.
	defer st.CancelRead(0)
	defer st.Close()
	if limit, ok := ctx.Deadline(); ok {
		_ = st.SetDeadline(limit)
	}
	b := []byte{probeMark}
	if dialled {
		if _, e = st.Write(b); e != nil {
			return e
		}
	}
	if _, e = io.ReadFull(st, b); e != nil || b[0] != probeMark {
		return errors.Join(errPeer, e)
	}
	if !dialled {
		_, e = st.Write(b)
	}
	return e
}

// Accept probes the addresses the other end offered and waits for it to
// connect. It is the device's half of a meeting.
func (ep *Endpoint) Accept(ctx context.Context, with Params) (*Session, error) {
	ln, e := ep.tr.Listen(with.tls(true), with.quic())
	if e != nil {
		return nil, e
	}
	// Once the other end is in, nobody else has any business knocking.
	defer ln.Close()
	m := ep.begin(with, fromDevice, fromAccess)
	defer ep.end()
	probing, stop := context.WithCancel(ctx)
	defer stop()
	go m.run(probing)
	var conn *quic.Conn
	for {
		// Whoever gets this far has shown the certificate the relay named.
		if conn, e = ln.Accept(ctx); e != nil {
			return nil, ErrNoPath
		}
		limited, cancel := context.WithTimeout(ctx, handshakeLimit)
		e = greet(limited, conn, false)
		cancel()
		if e == nil {
			break
		}
		_ = conn.CloseWithError(0, "")
	}
	at := netip.AddrPort{}
	if ua, ok := conn.RemoteAddr().(*net.UDPAddr); ok {
		at = netip.AddrPortFrom(ua.AddrPort().Addr().Unmap(), ua.AddrPort().Port())
	}
	return newSession(ep, conn, at, with.Restless), nil
}
