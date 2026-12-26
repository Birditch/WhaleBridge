package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/wire"
)

// The relay keeps every idle device connection as an explicit slot and reads
// it continuously, so a close or reset by the device is seen as it arrives
// instead of at the next heartbeat. A request is given only to a slot whose
// liveness was proven after the latest sign of trouble, and no business byte
// is forwarded until the device has confirmed its target connection on that
// very slot. Until then a failed slot is replaced silently; afterwards a
// failure ends the stream and nothing is ever replayed.

const (
	slotIdle      = iota // registered, readable, may be pinged or claimed
	slotClaimed          // asked to open, awaiting the device's dial result
	slotStreaming        // confirmed, owned by a session
	slotDead
)

// claimAttempts bounds how many slots one request may try before any business
// data has been sent.
const claimAttempts = 4

type worker struct {
	g     *Engine
	t     *Tunnel
	c     *tls.Conn
	raw   net.Conn
	peer  string // the device identity that registered this slot
	extra bool

	verified atomic.Int64 // engine clock of the latest proof of life
	pinged   atomic.Int64 // engine clock of the unanswered ping, 0 if none
	gone     atomic.Bool  // set once the slot can never be assigned again

	mu    sync.Mutex // guards state, claim, timers and every control write
	state int
	claim *claim
	owed  int // answers due to pings sent on top of an unanswered one
	ping  *time.Timer
	pong  *time.Timer
}

type claim struct {
	result  chan byte     // ctlReady, ctlFailed, or 0 when the slot died first
	abandon chan struct{} // closed when the device registered anew meanwhile
	probe   bool
	visitor net.Conn
	sess    *session
	// A request to meet rather than for a stream, see direct.go: what the
	// device is told in place of ctlOpen, and what joins the two ends once it
	// has agreed.
	meet  []byte
	lease *lease
}

type waiter struct{ slot chan *worker }

type presence struct{ raw net.Conn }

func (g *Engine) startRelay() {
	if g.SelfTest <= 0 {
		return
	}
	for _, t := range g.ByRoute {
		g.wg.Go(func() { g.selfTestLoop(t) })
	}
}

func refuse(c net.Conn, why byte) {
	if why == 0 {
		return
	}
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_ = send(c, why) // the connection is closed next; a peer that is gone misses the reason
}

func (g *Engine) incoming(raw net.Conn, from string) {
	holding := true
	defer func() {
		if holding {
			g.settled(from)
		}
	}()
	c := tls.Server(raw, g.TLS)
	Timeout(c, g.Handshake)
	if c.HandshakeContext(g.ctx) != nil {
		return
	}
	defer c.Close()
	var header [5]byte
	if _, e := io.ReadFull(c, header[:]); e != nil || string(header[:3]) != "WB\x01" || header[4] > 40 {
		return
	}
	id := make([]byte, header[4])
	if _, e := io.ReadFull(c, id); e != nil {
		return
	}
	// A route is either configured here or registered with the hub. The two
	// never mix: a configured route is governed by the pins and grants of the
	// configuration file alone, a hub route by the hub's register alone.
	route := string(id)
	t := g.ByRoute[route]
	if t == nil && g.dir == nil {
		return
	}
	state := c.ConnectionState()
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return
	}
	cert := state.PeerCertificates[0]
	if time.Now().After(cert.NotAfter) || time.Now().After(g.Leaf.NotAfter) {
		return
	}
	name := cert.Subject.CommonName
	kind := header[3]
	var device bool
	switch kind {
	case wire.RoleVisitor, wire.RoleStandby, wire.RoleProbe, wire.RolePresence, wire.RoleMeet:
	case wire.RoleWorker, wire.RoleBurst, wire.RoleMonitor:
		device = true
	default:
		return
	}
	fingerprint, limit := Pin(cert), 0
	if t != nil {
		if !slices.Contains(g.Pins[name], fingerprint) || device && name != t.Device || !device && !slices.Contains(t.Access, name) {
			return
		}
	} else {
		if !g.dir.Admits(route, name, fingerprint, KeyPin(cert), device) {
			return
		}
		// The route a device says it is there on takes that and nothing else.
		beacon := g.dir.Presence(route)
		if beacon && kind != wire.RoleMonitor {
			return
		}
		// State for a hub route exists only once an admitted peer shows up.
		if t = g.Adopt(route, beacon); t == nil {
			return
		}
		limit = g.dir.Streams(route)
		t.rate.Store(g.dir.Rate(route))
	}
	v2 := state.NegotiatedProtocol == wire.ALPN
	if (kind == wire.RolePresence || kind == wire.RoleMeet) && !v2 {
		return
	}
	// The peer is authenticated and authorised for this route. From here on a
	// refusal carries a reason; everything above stays silent.
	if t.dynamic {
		if why := g.dir.Refusal(route); why != 0 {
			refuse(c, why)
			return
		}
	}
	if why := g.Management.enter(raw, peer{route: t.Name, identity: name, visitor: kind == wire.RoleVisitor || kind == wire.RoleProbe, ready: kind == wire.RoleStandby, cap: limit}); why != 0 {
		refuse(c, why)
		return
	}
	defer g.Management.leave(raw)
	// Revoking an identity closes its registered connections. Asking the hub
	// again after registering leaves no gap between the two: a connection is
	// either registered before the revocation and closed by it, or sees it here.
	if t.dynamic && (!g.dir.Admits(route, name, fingerprint, KeyPin(cert), device) || t.dropped.Load()) {
		return
	}
	// So does closing a service: a pause, or a month that is used up.
	if t.dynamic {
		if why := g.dir.Refusal(route); why != 0 {
			refuse(c, why)
			return
		}
	}
	g.peer(name, func(p *PeerState) { p.Conns++; p.LastSeen, p.Expires = time.Now().UTC(), cert.NotAfter })
	defer g.peer(name, func(p *PeerState) { p.Conns--; p.LastSeen = time.Now().UTC() })
	t.update(func(s *Status) {
		s.Expires[name] = cert.NotAfter
		s.Handshakes++
		if state.DidResume {
			s.Resumed++
		}
	})
	expiry := time.AfterFunc(min(time.Until(cert.NotAfter), time.Until(g.Leaf.NotAfter)), func() { raw.Close() })
	defer expiry.Stop()
	g.settled(from)
	holding = false
	var remote wire.Hello
	if v2 && (kind == wire.RoleMonitor || kind == wire.RolePresence) {
		var e error
		var odd byte
		// Send only the heartbeat interval and what this relay can do to peers;
		// never expose server OS/arch or version.
		if remote, odd, e = wire.ReadHello(c); e != nil || odd != 0 || wire.WriteHello(c, wire.Hello{Heartbeat: g.Heartbeat.Milliseconds(), Caps: g.caps()}) != nil {
			return
		}
	}
	if kind == wire.RoleStandby {
		if !g.standby(t, c) {
			return
		}
		kind = wire.RoleVisitor
	}
	switch kind {
	case wire.RoleMonitor:
		g.serveMonitor(t, c, raw, name, remote)
	case wire.RolePresence:
		g.servePresence(t, c, name, remote)
	case wire.RoleWorker, wire.RoleBurst:
		if !acquire(g.limit) {
			refuse(c, wire.WhyFull)
			t.fail("device_limit", "设备连接达到上限")
			return
		}
		defer release(g.limit)
		g.serveWorker(t, c, raw, name, kind == wire.RoleBurst)
	case wire.RoleVisitor, wire.RoleProbe:
		g.serveVisitor(t, c, kind == wire.RoleProbe)
	case wire.RoleMeet:
		g.serveMeet(t, c, name, KeyPin(cert))
	}
}

// --- idle pool ---------------------------------------------------------------

func (g *Engine) capacity(extra bool) int {
	if extra {
		return g.extraSlots()
	}
	return g.Pool
}

// usable reports whether a slot may be handed to a request: it proved alive
// after the latest sign of trouble and is not sitting on an overdue ping.
func (t *Tunnel) usable(w *worker, now int64) bool {
	if w.gone.Load() || w.verified.Load() <= t.suspect {
		return false
	}
	sent := w.pinged.Load()
	return sent == 0 || now-sent < t.late.Load()
}

// reserve books room for a registering slot before it is told it is welcome.
// A full pool means the relay holds a slot the device no longer counts: the
// device only dials when it is short. The least recently verified slot is
// then replaced, at a bounded rate so two processes sharing one identity
// cannot evict each other forever.
func (t *Tunnel) reserve(extra bool) (victim *worker, ok bool) {
	g, now := t.g, t.g.now()
	limit, kind := g.capacity(extra), 0
	if extra {
		kind = 1
	}
	t.Mu.Lock()
	defer t.Mu.Unlock()
	n := t.joining[kind]
	for _, w := range t.idle {
		if w.extra != extra || w.gone.Load() {
			continue
		}
		n++
		if victim == nil || w.verified.Load() < victim.verified.Load() {
			victim = w
		}
	}
	if n < limit {
		t.joining[kind]++
		return nil, true
	}
	if victim == nil {
		return nil, false
	}
	if now-t.evictFrom > int64(10*time.Second) {
		t.evictFrom, t.evictions = now, 0
	}
	if t.evictions >= 4*limit+8 {
		return nil, false
	}
	t.evictions++
	t.Status.Evictions++
	t.dropLocked(victim)
	t.joining[kind]++
	return victim, true
}

func (t *Tunnel) unreserve(extra bool) {
	t.Mu.Lock()
	if extra {
		t.joining[1]--
	} else {
		t.joining[0]--
	}
	t.Mu.Unlock()
}

func (t *Tunnel) activate(w *worker) {
	t.Mu.Lock()
	if w.extra {
		t.joining[1]--
	} else {
		t.joining[0]--
	}
	t.idle = append(t.idle, w)
	missed := w.verified.Load() <= t.suspect
	t.dispatchLocked()
	t.Mu.Unlock()
	if missed {
		w.probe(false) // the pool was re-verified just before this slot joined it
	}
}

func (t *Tunnel) dropLocked(w *worker) bool {
	if i := slices.Index(t.idle, w); i >= 0 {
		t.idle = slices.Delete(t.idle, i, i+1)
		return true
	}
	return false
}

func (t *Tunnel) remove(w *worker) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	return t.dropLocked(w)
}

// pickLocked takes the most recently verified usable slot out of the pool.
func (t *Tunnel) pickLocked() *worker {
	now := t.g.now()
	var best *worker
	t.idle = slices.DeleteFunc(t.idle, func(w *worker) bool { return w.gone.Load() })
	for _, w := range t.idle {
		if t.usable(w, now) && (best == nil || w.verified.Load() > best.verified.Load()) {
			best = w
		}
	}
	if best != nil {
		t.dropLocked(best)
	}
	return best
}

func (t *Tunnel) dispatchLocked() {
	for len(t.waiters) > 0 {
		w := t.pickLocked()
		if w == nil {
			return
		}
		t.waiters[0].slot <- w
		t.waiters = t.waiters[1:]
		t.Status.Waiting--
	}
}

// restore returns an unclaimed slot. A slot that died meanwhile is pruned by
// the next pick.
func (t *Tunnel) restore(w *worker) {
	t.Mu.Lock()
	t.idle = append(t.idle, w)
	t.dispatchLocked()
	t.Mu.Unlock()
}

// AwayGrace is how long a device that dropped off is still waited for. A
// restart, a change of network or an update is over within seconds. A device
// gone for longer is switched off or cut off: whoever asks for it is told at
// once, and takes no place in the queue from those whose device is on its way
// back.
const AwayGrace = 30 * time.Second

// awayLocked reports whether the device has been gone too long to wait for.
// One that was never seen is counted from the relay's own start, when every
// device needs a moment to return. The caller holds mu.
func (t *Tunnel) awayLocked(now time.Time) bool {
	if t.Status.Online {
		return false
	}
	since := t.Status.Since
	if since.IsZero() {
		since = t.g.Epoch
	}
	return now.Sub(since) > AwayGrace
}

// acquire hands out a usable slot, queueing in arrival order until deadline.
// Nobody queues for a device that is away.
func (t *Tunnel) acquire(ctx context.Context, deadline time.Time) (*worker, byte) {
	g := t.g
	t.Mu.Lock()
	if w := t.pickLocked(); w != nil {
		t.Mu.Unlock()
		return w, 0
	}
	wait := time.Until(deadline)
	if wait <= 0 || g.ctx.Err() != nil || ctx.Err() != nil {
		online := t.Status.Online
		t.Mu.Unlock()
		if g.ctx.Err() != nil || ctx.Err() != nil {
			return nil, wire.WhyClosing
		}
		if online {
			return nil, wire.WhyWait
		}
		return nil, wire.WhyOffline
	}
	if t.awayLocked(time.Now()) {
		t.Mu.Unlock()
		return nil, wire.WhyOffline
	}
	if !acquire(g.waiting) {
		t.Mu.Unlock()
		return nil, wire.WhyFull
	}
	defer release(g.waiting)
	q := &waiter{slot: make(chan *worker, 1)}
	t.waiters = append(t.waiters, q)
	t.Status.Waiting++
	t.Mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	why := byte(wire.WhyWait)
	select {
	case w := <-q.slot:
		return w, 0
	case <-timer.C:
	case <-ctx.Done():
		why = wire.WhyClosing
	case <-g.ctx.Done():
		why = wire.WhyClosing
	}
	t.Mu.Lock()
	if i := slices.Index(t.waiters, q); i >= 0 {
		t.waiters = slices.Delete(t.waiters, i, i+1)
		t.Status.Waiting--
		if why == wire.WhyWait && !t.Status.Online {
			why = wire.WhyOffline
		}
		t.Mu.Unlock()
		return nil, why
	}
	t.Mu.Unlock()
	w := <-q.slot // a slot was assigned while the timer or context fired
	if ctx.Err() != nil {
		t.restore(w)
		return nil, wire.WhyClosing
	}
	return w, 0
}

// suspectAll withholds every idle slot until it answers a fresh ping. It is
// called on any sign that slots may have died without the relay being told.
// When the device has just registered anew, requests still waiting on an
// older slot are moved on as well. Bursts of calls are coalesced.
func (t *Tunnel) suspectAll(reregistered bool) bool {
	now := t.g.now()
	t.Mu.Lock()
	if !reregistered && now-t.suspect < int64(50*time.Millisecond) {
		t.Mu.Unlock()
		return false
	}
	t.suspect = now
	slots := slices.Clone(t.idle)
	if reregistered {
		for c := range t.pending {
			close(c.abandon)
			delete(t.pending, c)
		}
	}
	t.Mu.Unlock()
	for _, w := range slots {
		w.probe(reregistered)
	}
	return true
}

// --- device slots ------------------------------------------------------------

func (g *Engine) serveWorker(t *Tunnel, c *tls.Conn, raw net.Conn, name string, extra bool) {
	victim, ok := t.reserve(extra)
	if !ok {
		refuse(c, wire.WhyFull)
		t.note("warn", name, "pool_full", "设备空闲通道数超出配置且顶替过于频繁，疑似同一身份有多个设备进程")
		return
	}
	if victim != nil {
		victim.discard()
		t.note("info", name, "slot_replaced", "空闲池已满，新注册的通道顶替了最久未确认的一条")
	}
	c.SetDeadline(time.Now().Add(g.Pong))
	if send(c, wire.CtlReady) != nil {
		t.unreserve(extra)
		return
	}
	c.SetDeadline(time.Time{})
	w := &worker{g: g, t: t, c: c, raw: raw, peer: name, extra: extra}
	w.verified.Store(g.now())
	w.mu.Lock()
	w.ping = time.AfterFunc(g.phase(), w.tick)
	w.mu.Unlock()
	stop := context.AfterFunc(g.ctx, w.discard)
	defer stop()
	defer w.discard()
	t.activate(w)
	for {
		b, e := One(c)
		if e != nil {
			w.lost(e)
			return
		}
		switch b {
		case wire.CtlPing:
			if !w.ponged() {
				w.lost(nil)
				return
			}
		case wire.CtlReady, wire.CtlFailed:
			cl := w.confirmed(b)
			if cl == nil {
				w.lost(nil)
				return
			}
			switch {
			case b != wire.CtlReady || cl.probe:
			case cl.lease != nil:
				cl.lease.pump(cl.visitor, c)
			default:
				cl.sess.pump(cl.visitor, c, &t.Down)
				_ = cl.sess.wait() // how the stream ended is reported by the side that carried the visitor
			}
			return
		default:
			w.lost(nil)
			return
		}
	}
}

func (w *worker) kill() { w.raw.Close() }

// discard retires a slot that is not carrying a stream. Claimed and streaming
// slots are owned by their request and are left alone.
func (w *worker) discard() {
	w.mu.Lock()
	idle := w.state == slotIdle
	if idle {
		w.state = slotDead
	}
	if w.state == slotDead {
		w.gone.Store(true)
		w.ping.Stop()
		if w.pong != nil {
			w.pong.Stop()
		}
	}
	w.mu.Unlock()
	if idle {
		w.t.remove(w)
		w.kill()
	}
}

// lost handles the end of the control channel: a read error, or with a nil
// error a byte the protocol does not allow in the current state.
func (w *worker) lost(e error) {
	w.mu.Lock()
	prev, cl := w.state, w.claim
	w.state = slotDead
	w.gone.Store(true)
	w.mu.Unlock()
	w.kill()
	switch prev {
	case slotIdle:
		// An idle slot closed without the relay asking. Its siblings may have
		// gone the same way without a FIN reaching us yet.
		if w.t.remove(w) && w.g.ctx.Err() == nil && w.t.suspectAll(false) {
			w.t.note("info", w.peer, "slot_lost", "设备空闲通道断开（"+lapse(e)+"），已立即复核其余通道")
		}
	case slotClaimed:
		cl.result <- 0
	}
}

// tick is the slot's own heartbeat. Each slot keeps the phase it drew when it
// registered, so the pool's pings stay spread over the interval and a silent
// failure of the whole path shows on some slot after a fraction of it.
func (w *worker) tick() {
	w.probe(false)
	w.mu.Lock()
	if w.state == slotIdle {
		w.ping.Reset(w.g.Heartbeat)
	}
	w.mu.Unlock()
}

// probe pings an idle slot, or retires it when it is a quiet temporary one. A
// slot that still owes an answer is pinged again only on demand: a device that
// registers anew expects a ping on every slot and gives up those that get none
// (see tunnel.distrust), and it cannot know that its last answer is delayed.
func (w *worker) probe(demand bool) {
	g := w.g
	w.mu.Lock()
	waiting := w.pinged.Load() != 0
	if w.state != slotIdle || waiting && !demand {
		w.mu.Unlock()
		return
	}
	w.c.SetWriteDeadline(time.Now().Add(g.Pong))
	retire := w.extra && w.t.quiet(g.BurstHold)
	b := byte(wire.CtlPing)
	if retire {
		b = wire.CtlRetire
	}
	if send(w.c, b) != nil || retire {
		w.state = slotDead
		w.gone.Store(true)
		w.mu.Unlock()
		w.t.remove(w)
		w.kill()
		return
	}
	if waiting {
		w.owed++ // the limits of the first ping stay in force
		w.mu.Unlock()
		return
	}
	sent := g.now()
	w.pinged.Store(sent)
	early := time.Duration(w.t.late.Load())
	w.pong = time.AfterFunc(early, func() { w.overdue(sent, early) })
	w.mu.Unlock()
}

// overdue fires twice for a ping that stays unanswered. First when the answer
// is merely late: the slot is no longer assigned and its siblings are asked to
// prove themselves now instead of at their own next beat. Then at the pong
// limit, when the slot is removed.
func (w *worker) overdue(sent int64, waited time.Duration) {
	w.mu.Lock()
	if w.pinged.Load() != sent || w.state != slotIdle {
		w.mu.Unlock()
		return
	}
	if rest := w.g.Pong - waited; rest > 0 {
		w.pong = time.AfterFunc(rest, func() { w.overdue(sent, w.g.Pong) })
		w.mu.Unlock()
		w.t.suspectAll(false)
		return
	}
	w.state = slotDead
	w.gone.Store(true)
	w.mu.Unlock()
	w.t.remove(w)
	w.kill()
	w.t.fail("slot_silent", "空闲通道心跳超时，已移除")
	w.t.suspectAll(false)
}

func (w *worker) ponged() bool {
	now := w.g.now()
	w.mu.Lock()
	sent := w.pinged.Load()
	if sent == 0 && w.owed == 0 {
		w.mu.Unlock()
		return false
	}
	if sent == 0 {
		w.owed--
	} else {
		w.pinged.Store(0)
		w.pong.Stop()
	}
	idle := w.state == slotIdle
	w.mu.Unlock()
	w.verified.Store(now)
	if sent != 0 {
		w.t.sample(time.Duration(now - sent))
	}
	if idle {
		w.t.Mu.Lock()
		w.t.dispatchLocked()
		w.t.Mu.Unlock()
	}
	return true
}

// open asks the device to dial its target on this slot. The control write is
// serialised with pings: after this byte everything the relay writes on the
// connection is business data.
func (w *worker) open(cl *claim) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != slotIdle {
		return false
	}
	w.ping.Stop()
	w.c.SetWriteDeadline(time.Now().Add(w.g.Pong))
	ask := cl.meet
	if ask == nil {
		ask = []byte{wire.CtlOpen}
	}
	if _, e := w.c.Write(ask); e != nil {
		w.state = slotDead
		w.gone.Store(true)
		w.kill()
		return false
	}
	w.c.SetWriteDeadline(time.Time{})
	w.state, w.claim = slotClaimed, cl
	return true
}

func (w *worker) confirmed(b byte) *claim {
	w.mu.Lock()
	if w.state != slotClaimed {
		w.mu.Unlock()
		return nil
	}
	cl := w.claim
	if b == wire.CtlReady && !cl.probe {
		w.state = slotStreaming
	} else {
		w.state = slotDead
	}
	w.mu.Unlock()
	cl.result <- b
	return cl
}

// cancel withdraws an unconfirmed claim. It fails when the device's answer
// won the race, in which case the caller must honour that answer.
func (w *worker) cancel() bool {
	w.mu.Lock()
	ok := w.state == slotClaimed
	if ok {
		w.state = slotDead
		w.gone.Store(true)
	}
	w.mu.Unlock()
	if ok {
		w.kill()
	}
	return ok
}

// --- requests ----------------------------------------------------------------

// claimSlot obtains one slot on which the device has confirmed its target
// connection. told runs once, after a slot was assigned and before the device
// is asked to open, and lets the caller release its own peer early; returning
// false gives the slot back untouched. Until the confirmation arrives nothing
// but control bytes has been written, so a slot that fails first is replaced.
//
// With meet given, the slot is asked for a meeting instead, see direct.go: the
// device confirms that it will take part, no target is connected, and nothing
// about the outcome says anything of the target or counts as a request.
func (g *Engine) claimSlot(ctx context.Context, t *Tunnel, probe bool, visitor net.Conn, told func() bool, meet []byte) (*worker, *claim, byte) {
	began := time.Now()
	deadline := began.Add(g.Wait)
	if meet != nil {
		// A meeting spares the relay work. It is not worth a place in the
		// queue of those who wait for a slot: without one free it is declined.
		deadline = began
	}
	why := byte(wire.WhyWait)
	for attempt := 0; attempt < claimAttempts; attempt++ {
		w, refused := t.acquire(ctx, deadline)
		if w == nil {
			if attempt == 0 {
				why = refused
			}
			break
		}
		if told != nil {
			if !told() {
				t.restore(w)
				return nil, nil, 0
			}
			told = nil
		}
		cl := &claim{result: make(chan byte, 1), abandon: make(chan struct{}), probe: probe, visitor: visitor, meet: meet}
		if meet != nil {
			cl.lease = &lease{g: g, access: visitor, device: w.c, done: make(chan struct{})}
		} else if !probe {
			cl.sess = g.newSession(t, w.c, visitor)
			// Real demand keeps temporary slots alive. A dial check does not.
			t.Mu.Lock()
			t.lastClaim = time.Now()
			t.Mu.Unlock()
		}
		if !w.open(cl) {
			t.failover("空闲通道在占用前已失效")
			continue
		}
		t.Mu.Lock()
		t.pending[cl] = struct{}{}
		t.Mu.Unlock()
		timer := time.NewTimer(g.Dial + g.Pong)
		var r byte
		late, closing := false, false
		select {
		case r = <-cl.result:
		case <-cl.abandon:
			if !w.cancel() {
				r = <-cl.result
			}
		case <-timer.C:
			if late = w.cancel(); !late {
				r = <-cl.result
			}
		case <-ctx.Done():
			if closing = w.cancel(); !closing {
				r = <-cl.result
				if r == wire.CtlReady {
					w.kill()
					closing = true
					r = 0
				}
			}
		case <-g.ctx.Done():
			if closing = w.cancel(); !closing {
				r = <-cl.result
			}
		}
		timer.Stop()
		t.Mu.Lock()
		delete(t.pending, cl)
		t.Mu.Unlock()
		switch {
		case meet != nil && (r == wire.CtlReady || r == wire.CtlFailed):
			// It agreed to meet, or declined. Neither says anything of the target.
			if r == wire.CtlFailed {
				return nil, nil, wire.WhyNoMeet
			}
			return w, cl, wire.CtlReady
		case r == wire.CtlReady:
			// The device has just connected to its target: that is the freshest
			// proof there is, for the probe result and for the target state.
			now := time.Now().UTC()
			t.update(func(s *Status) {
				s.Probe = Probe{State: "ok", At: now}
				s.Target, s.Checked = "可达", now
			})
			if !probe {
				t.setups.Add(1)
				t.setupTime.Add(int64(time.Since(began)))
			}
			return w, cl, wire.CtlReady
		case r == wire.CtlFailed:
			t.update(func(s *Status) { s.Target, s.Checked = "不可达", time.Now().UTC() })
			return nil, nil, wire.CtlFailed
		case closing:
			return nil, nil, wire.WhyClosing
		case late:
			t.fail("confirm_timeout", "设备未在限期内确认通道，未发送任何业务数据")
			t.suspectAll(false)
			return nil, nil, wire.WhyWait
		}
		t.failover("空闲通道在设备确认前失效")
	}
	if meet != nil {
		return nil, nil, why // nobody waits for a meeting: the stream it would have spared goes through the relay
	}
	t.update(func(s *Status) { s.QueueTimeouts++ })
	switch why {
	case wire.WhyOffline:
		t.fail("device_offline", "设备离线，没有可用通道")
	case wire.WhyFull:
		t.fail("queue_full", "等待队列已满")
	case wire.WhyClosing:
	default:
		t.fail("wait_timeout", "等待空闲通道超时")
	}
	return nil, nil, why
}

func (t *Tunnel) failover(what string) {
	t.update(func(s *Status) { s.Failovers++ })
	t.note("info", "", "failover", what+"，改用其他通道，未发送任何业务数据")
	t.suspectAll(false)
}

func (g *Engine) serveVisitor(t *Tunnel, c *tls.Conn, probe bool) {
	if !acquire(g.visitors) {
		refuse(c, wire.WhyFull)
		t.fail("visitor_limit", "接入达到上限")
		return
	}
	defer release(g.visitors)
	told := false
	var early func() bool
	if !probe {
		// The go-ahead is written before the device is asked to open, so it
		// always precedes the first downstream business byte.
		early = func() bool {
			c.SetWriteDeadline(time.Now().Add(g.Pong))
			told = send(c, wire.CtlReady) == nil
			return told
		}
	}
	w, cl, r := g.claimSlot(g.ctx, t, probe, c, early, nil)
	if w == nil {
		if !told {
			refuse(c, r)
		}
		return
	}
	if probe {
		c.SetWriteDeadline(time.Now().Add(g.Pong))
		_ = send(c, wire.CtlReady) // a probe that is gone has its own time limit
		return
	}
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	cl.sess.pump(w.c, c, &t.Up)
	err := cl.sess.wait()
	t.update(func(s *Status) { s.Active-- })
	if code, text, broken := ending(err); broken {
		t.fail(code, text)
	} else if text != "" {
		t.note("info", "", code, text)
	}
}

// LinkPeer is the name streams from a service's address are registered
// under. It is no identity: it is not a valid one and can hold no certificate.
const LinkPeer = "@link"

// Carry serves one stream that reached a hub route through its public address
// rather than from an access peer. The hub has already decided that the
// caller may use the route, and still says whether that holds once the stream
// is registered: whatever takes the permission away closes the registered
// streams, so one that was let in a moment too early is caught by one or the
// other. Until a device slot is confirmed nothing is written to c, so the
// caller can still decline in its own protocol: the reason is returned, zero
// once the stream has run. ready, when given, is called at the moment a slot
// is confirmed and the stream begins.
func (g *Engine) Carry(t *Tunnel, c net.Conn, limit int, still func() bool, ready func()) byte {
	return g.CarryContext(g.ctx, t, c, limit, still, ready)
}

// CarryContext is Carry bounded by ctx while waiting for a device slot so a
// disconnected HTTP caller releases queue and stream capacity immediately.
func (g *Engine) CarryContext(ctx context.Context, t *Tunnel, c net.Conn, limit int, still func() bool, ready func()) byte {
	if !acquire(g.visitors) {
		t.fail("visitor_limit", "接入达到上限")
		return wire.WhyFull
	}
	defer release(g.visitors)
	if why := g.Management.enter(c, peer{route: t.Name, identity: LinkPeer, visitor: true, cap: limit}); why != 0 {
		return why
	}
	defer g.Management.leave(c)
	// Asked again after registering, as for a peer: a stream is either
	// registered before its service is paused or removed and closed by that,
	// or sees it here.
	if t.dropped.Load() || t.Beacon || still != nil && !still() {
		return wire.WhyPaused
	}
	if g.dir != nil {
		if why := g.dir.Refusal(t.Name); why != 0 {
			return why
		}
		t.rate.Store(g.dir.Rate(t.Name))
	}
	w, cl, why := g.claimSlot(ctx, t, false, c, nil, nil)
	if w == nil {
		return why
	}
	if ready != nil {
		ready()
	}
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	cl.sess.pump(w.c, c, &t.Up)
	err := cl.sess.wait()
	t.update(func(s *Status) { s.Active-- })
	if code, text, broken := ending(err); broken {
		t.fail(code, text)
	} else if text != "" {
		t.note("info", "", code, text)
	}
	return 0
}

// RunSelfTest runs one end-to-end dial through a real slot: the device connects
// to its fixed target and the slot is then closed without business data.
func (g *Engine) RunSelfTest(t *Tunnel) Probe {
	begin := time.Now()
	p := Probe{State: "ok"}
	if _, _, r := g.claimSlot(g.ctx, t, true, nil, nil, nil); r != wire.CtlReady {
		p.State, p.Error = "fail", wire.Reason(r)
	}
	p.At, p.Ms = time.Now().UTC(), float64(time.Since(begin).Microseconds())/1000
	t.update(func(s *Status) { s.Probe = p })
	return p
}

func (g *Engine) selfTestLoop(t *Tunnel) {
	for g.pause(g.SelfTest/2+time.Duration(g.now()%int64(g.SelfTest/2+1))) && !t.dropped.Load() {
		t.Mu.Lock()
		online, last := t.Status.Online, t.Status.Probe
		t.Mu.Unlock()
		// A real stream confirmed recently already proves the path.
		if !online || g.halted(t) || last.State == "ok" && time.Since(last.At) < g.SelfTest {
			continue
		}
		g.RunSelfTest(t)
	}
}

// --- presence ----------------------------------------------------------------

// keepPresence pings one presence connection until it fails and says why. The
// rest between beats is spent reading, so a close by the peer ends the loop
// at once rather than at the next heartbeat.
func (g *Engine) keepPresence(c *tls.Conn, report func(rtt time.Duration, state byte)) Cause {
	stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	defer stop()
	for {
		c.SetDeadline(time.Now().Add(g.Pong))
		begin := time.Now()
		if e := send(c, wire.CtlPing); e != nil {
			return causeOf(e)
		}
		if v, e := One(c); e != nil || v != wire.CtlPing {
			return causeOf(e)
		}
		rtt := time.Since(begin)
		c.SetReadDeadline(time.Now().Add(g.Dial + g.Pong))
		state, e := One(c)
		if e != nil || state != wire.CtlReady && state != wire.CtlFailed {
			return causeOf(e)
		}
		report(rtt, state)
		c.SetReadDeadline(time.Now().Add(g.beat()))
		if _, e = One(c); !errors.Is(e, os.ErrDeadlineExceeded) {
			return causeOf(e)
		}
	}
}

func (g *Engine) serveMonitor(t *Tunnel, c *tls.Conn, raw net.Conn, name string, remote wire.Hello) {
	m := &presence{raw: raw}
	t.Mu.Lock()
	old := t.monitor
	t.monitor = m
	if t.everSeen {
		t.Status.Reconnects++
	}
	t.everSeen = true
	t.Status.Online, t.Status.Since = true, time.Now().UTC()
	t.Status.Version, t.Status.Platform = remote.Version, remote.Platform
	t.Mu.Unlock()
	t.meets.Store(remote.Can(wire.CapMeet))
	if old != nil {
		// The newest presence connection wins: the device only dials one when
		// it believes the previous one is gone.
		old.raw.Close()
	}
	g.present(name, &remote)
	t.note("info", name, "device_online", "设备上线，监测连接已建立")
	if t.Beacon && g.dir != nil {
		g.dir.Came(t.Name, raw.RemoteAddr().String(), old != nil)
	}
	t.suspectAll(true)
	// It has just come in on a fresh connection. What it was carrying before
	// has a few seconds to show that it is still there.
	g.review(t)
	why := g.keepPresence(c, func(rtt time.Duration, state byte) {
		ms := float64(rtt.Microseconds()) / 1000
		g.peer(name, func(p *PeerState) { p.RTTms, p.LastSeen = ms, time.Now().UTC() })
		t.sample(rtt)
		t.update(func(s *Status) {
			s.RTTms, s.Checked = ms, time.Now().UTC()
			if state == wire.CtlReady {
				s.Target = "可达"
			} else {
				s.Target = "不可达"
				s.LastError, s.ErrorCode, s.ErrorAt = "目标探测失败", "target_down", s.Checked
			}
		})
	})
	g.present(name, nil)
	t.Mu.Lock()
	current := t.monitor == m
	if current {
		t.monitor = nil
		t.meets.Store(false) // whatever registers next says for itself what it can do
		t.Status.Online, t.Status.Since, t.Status.Target, t.Status.RTTms = false, time.Now().UTC(), "未知", 0
		t.Status.ReconnectReason, t.Status.ReconnectAt = why.Text, time.Now().UTC()
	}
	t.Mu.Unlock()
	if !current {
		t.note("info", name, "monitor_replaced", "设备建立了新的监测连接，旧连接已关闭")
		return
	}
	if g.ctx.Err() == nil {
		t.fail("monitor_lost", "设备监测连接中断："+why.Text)
		t.suspectAll(false)
	} else {
		why = Cause{"relay", "中继停止或重新加载"}
	}
	if t.Beacon && g.dir != nil {
		g.dir.Went(t.Name, why)
	}
}

// servePresence tracks one access identity. It carries no authority: it only
// tells the operator whether the access side is connected and how far away.
func (g *Engine) servePresence(t *Tunnel, c *tls.Conn, name string, remote wire.Hello) {
	g.present(name, &remote)
	defer g.present(name, nil)
	g.keepPresence(c, func(rtt time.Duration, _ byte) {
		g.peer(name, func(p *PeerState) { p.RTTms, p.LastSeen = float64(rtt.Microseconds())/1000, time.Now().UTC() })
	})
}

// --- access standby ----------------------------------------------------------

// Standby connections are authenticated, but do not consume a device slot,
// initiate target traffic or count toward a route's active visitor cap. The
// relay only answers them. A vanished peer is reaped by TCP keep-alive and by
// this generous read limit, which does not depend on the two heartbeat
// settings agreeing.
func (g *Engine) standby(t *Tunnel, c *tls.Conn) bool {
	if !acquire(g.warmLimit) {
		refuse(c, wire.WhyFull)
		return false
	}
	defer release(g.warmLimit)
	stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	defer stop()
	c.SetWriteDeadline(time.Now().Add(g.Pong))
	if send(c, wire.CtlReady) != nil {
		return false
	}
	t.update(func(s *Status) { s.Warm++ })
	defer t.update(func(s *Status) { s.Warm-- })
	for {
		c.SetReadDeadline(time.Now().Add(max(3*g.Heartbeat, time.Minute) + g.Pong))
		cmd, e := One(c)
		if e != nil {
			return false
		}
		c.SetWriteDeadline(time.Now().Add(g.Pong))
		switch cmd {
		case wire.CtlPing:
			if send(c, wire.CtlPing) != nil {
				return false
			}
		case wire.CtlActivate:
			if why := g.Management.activate(c.NetConn()); why != 0 {
				refuse(c, why)
				return false
			}
			return send(c, wire.CtlActivate) == nil
		default:
			return false
		}
	}
}
