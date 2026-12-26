package tunnel

import (
	"crypto/rand"
	"crypto/tls"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/datagram"
	"whalebridge/internal/wire"
)

// A route may carry datagrams instead of a stream: what a UDP service sends
// and is sent. The relay is not told and does nothing differently. The two
// ends put the datagrams into one stream through it, each behind its length,
// and that stream is claimed, confirmed, counted, limited and cut like any
// other.
//
// One stream carries every flow of one access side, however many programs
// send through it. A stream is in order and loses nothing, so when a packet
// is held up underneath, the datagrams behind it wait: that is the price of
// going through a relay that speaks TCP, and the reason a direct connection
// carries them where there is one, see direct.go. The flows do not belong to
// the stream. The device keeps them by the session the access side names, so
// a stream that breaks, or a direct connection that comes about, changes how
// the next datagram travels and nothing the service can see.

const (
	// The order in which a device chooses among the ways back to an access
	// side: a direct connection before a stream through the relay.
	rankRelay  = 0
	rankDirect = 1

	// sessionsMost is how many access sides one route of a device keeps flows
	// for at a time.
	sessionsMost = 64
	// flowsEach is how many flows every one of them has to itself, whatever
	// the others do. The rest, datagram.FlowLimit, they have between them.
	flowsEach = 16
	// sessionLinger is how long the flows of an access side are kept once
	// nothing carries to it any more. It is back within that after a relay
	// restart or a change of network, and finds its flows as it left them.
	sessionLinger = 30 * time.Second
)

// --- access ------------------------------------------------------------------

// uplink is the stream through the relay that carries an access side's
// packets.
type uplink struct {
	port *datagram.Stream
	used atomic.Int64 // engine clock of the latest packet either way
}

// listenPackets gives a route that carries datagrams the socket its local
// senders talk to. The engine does not own it: a reload hands the same socket
// to the next engine.
func (g *Engine) listenPackets(route string, pc *net.UDPConn) {
	t := g.ByRoute[route]
	if t == nil {
		return
	}
	t.senders = datagram.NewSenders(func(payload []byte, to netip.AddrPort) {
		_, _ = pc.WriteToUDPAddrPort(payload, to) // a sender that has gone is nobody's loss
	}, g.Ages)
	if _, e := rand.Read(t.session[:]); e != nil {
		panic(e)
	}
	g.wg.Go(func() { g.tendUplink(t) })
}

// Packet takes one datagram a local sender sent to a route's local address.
// What cannot be carried right now is dropped, as a network would drop it.
// It waits for one thing only: room among the few dozen datagrams a direct
// connection has ready to leave. A sender that is faster than the path is
// held up there, and what it sends meanwhile is dropped by the socket it
// sends to. A path that has died ends that wait within moments, see
// directSilence.
func (g *Engine) Packet(route string, from netip.AddrPort, payload []byte) {
	t := g.ByRoute[route]
	if t == nil || t.senders == nil || g.ctx.Err() != nil {
		return
	}
	p := t.senders.Outbound(from, payload)
	if p == nil {
		return
	}
	if t.viaDirect(p) || g.Direct == "only" {
		return
	}
	t.viaRelay(p)
}

// viaDirect sends a packet over the direct connection to the device and
// reports whether there is one that took it.
func (t *Tunnel) viaDirect(p []byte) bool {
	l := t.direct.Load()
	return l != nil && l.Send(p)
}

// inbound takes a packet the device sent, by whichever way it came.
func (t *Tunnel) inbound(p []byte) {
	if t.senders != nil {
		t.senders.Inbound(p)
	}
}

// viaRelay sends a packet in the stream through the relay, opening that
// stream when there is none. A stream the relay turned down is not asked for
// again at once: the datagrams of that moment are lost instead. Without a
// packet it only opens the stream, which tells the device where the flows
// of this side are to be answered from now on.
func (t *Tunnel) viaRelay(p []byte) {
	g := t.g
	now := g.now()
	t.Mu.Lock()
	u := t.uplink
	if u != nil {
		select {
		case <-u.port.Done():
			u = nil
		default:
		}
	}
	if u == nil {
		if now < t.uplinkAfter {
			t.Mu.Unlock()
			return
		}
		t.uplinkAfter = now + int64(g.RetryMin)
		u = &uplink{}
		u.port = datagram.NewStream(func(p []byte) {
			u.used.Store(g.now())
			t.inbound(p)
		})
		u.port.Send(datagram.Hello(t.session))
		t.uplink = u
		t.Mu.Unlock()
		g.Accept(u.port, t.Name)
	} else {
		t.Mu.Unlock()
	}
	u.used.Store(now)
	if p != nil {
		u.port.Send(p)
	}
}

// tendUplink ends the stream through the relay once it has carried nothing
// for as long as a young flow is kept. It costs the device one of the
// connections it keeps ready, and with a direct connection carrying the
// flows there is nothing for it to do. The next packet that needs it opens
// another.
func (g *Engine) tendUplink(t *Tunnel) {
	rest := g.ages().Young
	tick := time.NewTicker(max(rest/6, 20*time.Millisecond))
	defer tick.Stop()
	defer t.senders.Close()
	for {
		select {
		case <-g.ctx.Done():
			t.Mu.Lock()
			u := t.uplink
			t.Mu.Unlock()
			if u != nil {
				u.port.End()
			}
			return
		case <-tick.C:
		}
		t.Mu.Lock()
		u := t.uplink
		if u != nil && g.now()-u.used.Load() > int64(rest) {
			t.uplink = nil
		} else {
			u = nil
		}
		t.Mu.Unlock()
		if u != nil {
			u.port.End()
		}
	}
}

// ages is how long this engine keeps a quiet flow.
func (g *Engine) ages() datagram.Ages {
	a := g.Ages
	if a.Young <= 0 {
		a.Young = 30 * time.Second
	}
	if a.Settled <= 0 {
		a.Settled = 2 * time.Minute
	}
	return a
}

// Flows is how many flows of datagrams a route has under way on this side.
func (t *Tunnel) Flows() (n int) {
	if t.senders != nil {
		return t.senders.Flows()
	}
	t.Mu.Lock()
	defer t.Mu.Unlock()
	for _, tb := range t.tables {
		n += tb.Flows()
	}
	return n
}

// --- device ------------------------------------------------------------------

// seat makes c one of the ways to and from the flows of the access side that
// names itself with the session, making those flows when the session is new.
// It returns them and what takes c away again, or nil when the route keeps as
// many sessions as it may and none of them can go.
//
// Finding the flows and taking the seat are one step under the lock. Between
// two steps the session could be found without a carrier, as it is for a
// moment whenever one way ends and the next begins, and be closed for that.
func (t *Tunnel) seat(session [datagram.SessionSize]byte, c datagram.Carrier, rank int) (*datagram.Table, func()) {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	tb := t.tables[session]
	if tb == nil {
		if t.g.life.Err() != nil {
			return nil, nil
		}
		if len(t.tables) >= sessionsMost && !t.oustLocked() {
			return nil, nil
		}
		if t.tables == nil {
			t.tables = map[[datagram.SessionSize]byte]*datagram.Table{}
		}
		if t.room == nil {
			t.room = datagram.NewRoom(datagram.FlowLimit, flowsEach)
		}
		tb = datagram.NewTable(func() (net.Conn, error) { return t.Reach(t.g.life, t.g.Dial) }, t.g.Ages, t.room)
		t.tables[session] = tb
	}
	return tb, tb.Join(c, rank)
}

// seatable reports whether seat would find room for the session now.
func (t *Tunnel) seatable(session [datagram.SessionSize]byte) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	if t.tables[session] != nil || len(t.tables) < sessionsMost {
		return true
	}
	for _, tb := range t.tables {
		if _, vacant := tb.Vacant(); vacant {
			return true
		}
	}
	return false
}

// oustLocked makes room for one session more: it closes the one nothing has
// carried to for the longest, and reports whether there was one. The others
// that are without a carrier at this moment stay. An access side whose way
// has just changed is one of them, and is back within moments. The caller
// holds the lock.
func (t *Tunnel) oustLocked() bool {
	var out *datagram.Table
	var id [datagram.SessionSize]byte
	var longest time.Time
	for session, tb := range t.tables {
		if since, vacant := tb.Vacant(); vacant && (out == nil || since.Before(longest)) {
			out, id, longest = tb, session, since
		}
	}
	if out == nil {
		return false
	}
	out.Close()
	delete(t.tables, id)
	return true
}

// reapLocked closes the sessions nothing has carried to for longer than
// linger. The caller holds the lock.
func (t *Tunnel) reapLocked(linger time.Duration) {
	now := time.Now()
	for id, tb := range t.tables {
		if since, vacant := tb.Vacant(); vacant && now.Sub(since) >= linger {
			tb.Close()
			delete(t.tables, id)
		}
	}
}

// tendTables closes the flows of access sides that have gone, and all of them
// when the engine ends.
func (g *Engine) tendTables(t *Tunnel) {
	tick := time.NewTicker(sessionLinger / 6)
	defer tick.Stop()
	for {
		select {
		case <-g.life.Done():
			t.Mu.Lock()
			for id, tb := range t.tables {
				tb.Close()
				delete(t.tables, id)
			}
			t.Mu.Unlock()
			return
		case <-tick.C:
			t.Mu.Lock()
			t.reapLocked(sessionLinger)
			t.Mu.Unlock()
		}
	}
}

// inlet is the device's end of a stream that carries packets. The first
// packet names the session, and from then on the stream is one of the ways
// to and from that session's flows.
type inlet struct {
	t    *Tunnel
	port *datagram.Stream

	mu    sync.Mutex
	table *datagram.Table
	leave func()
	bad   bool
}

func (in *inlet) deliver(p []byte) {
	in.mu.Lock()
	tb, bad := in.table, in.bad
	in.mu.Unlock()
	switch {
	case bad:
	case tb != nil:
		tb.Receive(p)
	default:
		var leave func()
		if session, ok := datagram.AsHello(p); ok {
			tb, leave = in.t.seat(session, in.port, rankRelay)
		}
		in.mu.Lock()
		switch {
		case tb == nil:
			// Not a stream of packets, or one session more than there is room
			// for. Ending it tells the other side at once.
			in.bad = true
			in.port.End()
		case in.bad:
			// Closed while the seat was being taken.
			defer leave()
		default:
			in.table, in.leave = tb, leave
		}
		in.mu.Unlock()
	}
}

func (in *inlet) close() {
	in.mu.Lock()
	leave := in.leave
	in.leave, in.bad = nil, true
	in.mu.Unlock()
	if leave != nil {
		leave()
	}
	_ = in.port.Close()
}

// openFlows is what a claimed slot of a route that carries datagrams turns
// into: one of the ways to the flows of the access side at the other end. No
// socket to the target is opened here. Each flow opens its own when its first
// datagram arrives, and whether the target answers is not something a
// datagram can find out.
func (g *Engine) openFlows(t *Tunnel, c *tls.Conn) {
	c.SetDeadline(time.Now().Add(g.Dial + g.Pong))
	in := &inlet{t: t}
	in.port = datagram.NewStream(in.deliver)
	defer in.close()
	sess := g.newSession(t, c, in.port)
	if send(c, wire.CtlReady) != nil {
		return
	}
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	g.wg.Go(func() { sess.pump(c, in.port, &t.Down) })
	sess.pump(in.port, c, &t.Up)
	err := sess.wait()
	t.update(func(s *Status) { s.Active-- })
	t.closed(sess, err)
}
