package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"

	"whalebridge/internal/wire"
)

var errRefused = errors.New("relay declined the registration")

// errSilent marks a connection that was cut before one byte of the handshake
// came back: a forwarder with nothing behind it, a relay that sheds load
// before it reads, a reset from somewhere on the path. Nobody has done any
// work for such an attempt.
var errSilent = errors.New("connection ended before the relay answered")

// gate paces every dial one process makes to the relay for one route.
//
// While the relay answers, each slot dials on its own. Once a dial fails with
// no supervised connection left, the gate shuts: a single prober retries with
// backoff and every other slot waits for it, so an outage costs one attempt
// per interval instead of one per slot, and the whole pool returns the moment
// the first connection is accepted rather than as each private timer expires.
// On a device only the presence connection probes, which also makes it the
// first to register and to learn the relay's heartbeat.
//
// On a device the gate also shuts the moment the presence connection is lost,
// whatever else still looks alive. That connection is the one whose silence
// is noticed within seconds; idle slots learn of a dead path a heartbeat
// later. Its return is then a probe from the first attempt on, paced and
// repeated like one, instead of a dial among others that backs off on its
// own, and the slots that find out meanwhile wait for it instead of each
// starting a dial that the kernel repeats only seconds apart. The access side
// keeps its gate open when its presence connection goes: measured, requests
// that each dial for themselves were back no later than behind one prober.
//
// A relay older than wb2 admits the presence connection and the pool
// independently of each other, and keeps turning a new presence connection
// down until its own heartbeat has noticed that the previous one is gone. A
// refusal there says nothing about the pool. Against such a relay the roles
// swap: the pool tests the gate and the presence connection follows.
//
// How long the prober rests depends on how far the last attempt got. One that
// was answered and turned down, or that failed after the relay had taken part
// in the handshake, cost the relay something: those back off to retry_max.
// One that never became a TCP connection, or that was cut before the relay
// said a word, cost a packet or nothing at all, and says that the path is down
// rather than that the relay is busy. Such attempts follow each other several
// times a second for the first half minute, which is when a restarting relay
// returns, and about every retry_min for the first minutes, so that the tunnel
// is back within a moment of the path instead of at the end of a long rest.
// One that never got as far as the relay's address, for want of a route, an
// interface or an answer to the name, cost nobody anything and keeps the
// short rest through those minutes.
//
// The prober's registration takes three round trips, and what it proves is
// known after the first: something answered. At that moment one waiter is let
// through beside it, a pool slot on a device and a waiting local request on
// the access side, so that service returns together with the prober rather
// than a full connection setup after it. Not so where the last attempt had a
// connection and lost it before a word of the handshake: something in front
// of the relay accepts for it there, and a connection proves nothing.
type gate struct {
	g      *Engine
	t      *Tunnel
	leader bool

	mu      sync.Mutex
	shut    bool
	probing bool
	fails   int
	old     bool      // the relay last heard from predates wb2: the pool probes, not the presence connection
	unheard bool      // the last probe never reached the relay
	cuts    bool      // it had a TCP connection all the same: a forwarder answers for the relay
	offline bool      // it never got as far as the relay's address: no route, no interface, no name
	since   time.Time // when the gate shut
	begun   time.Time // when the prober's latest attempt set out
	live    int       // registered connections whose liveness is being supervised
	first   bool      // the gate has opened and no waiting slot has gone through yet
	wake    chan struct{}
	poke    chan struct{}
	beside  chan struct{} // holds a pass while the prober's attempt has a TCP connection and no verdict yet
}

// eager is how long a path that gives no answer is tried at the short rest.
// An outage that lasts longer falls back to the usual backoff. For the first
// keen of it the rest is a quarter of that: most outages of a relay are a
// restart. One that lets its streams end first takes the drain time of its
// configuration before the new process listens, 20 s unless it was changed.
const (
	eager = 5 * time.Minute
	keen  = 30 * time.Second
)

func newGate(g *Engine, t *Tunnel, leader bool) *gate {
	return &gate{g: g, t: t, leader: leader, shut: leader, since: time.Now(), wake: make(chan struct{}), poke: make(chan struct{}, 1), beside: make(chan struct{}, 1)}
}

// unheard reports whether an attempt failed without the relay having done
// anything for it. Either no TCP connection came about: nothing answered, the
// port was closed, there was no way out. Or one did and was cut before the
// handshake got an answer.
func unheard(e error) bool {
	var op *net.OpError
	return errors.Is(e, errSilent) || errors.As(e, &op) && op.Op == "dial"
}

// offline reports whether an attempt failed before it got as far as the
// relay's address: the network is down, there is no route, or the name did
// not resolve, which is what a machine without a network sees when the relay
// is given by name. Retrying such an attempt costs a system call or a lookup.
func offline(e error) bool {
	var name *net.DNSError
	return noRoute(e) || errors.As(e, &name)
}

// cut reports whether a handshake ended because the connection did, as opposed
// to an alert, a certificate that does not verify, or a deadline. TLS 1.3 has
// the relay speak first, so a client handshake that ends this way has not seen
// its first flight complete.
func cut(e error) bool {
	return errors.Is(e, io.EOF) || errors.Is(e, io.ErrUnexpectedEOF) || reset(e)
}

// unmade reads the error of a connection that could not be made. One that the
// other side accepted and cut at once is reported by the system either as
// made and then reset, or as never made, whichever it notices first. It is
// the same event both times, and is read as the cut it is.
func unmade(e error) error {
	if reset(e) {
		return errors.Join(errSilent, e)
	}
	return e
}

// enter blocks until the caller may dial. probe is true for the one caller
// that tests a shut gate.
func (gt *gate) enter(lead bool) (probe, ok bool) {
	g := gt.g
	for {
		gt.mu.Lock()
		if !gt.shut {
			gt.mu.Unlock()
			return false, g.ctx.Err() == nil
		}
		if !gt.probing && (!gt.leader || lead != gt.old) {
			gt.probing = true
			now := time.Now()
			wait := gt.pace(now.Sub(gt.since), now.Sub(gt.begun))
			gt.mu.Unlock()
			if gt.rest(wait) {
				gt.mu.Lock()
				gt.begun = time.Now()
				gt.mu.Unlock()
				return true, true
			}
			gt.mu.Lock()
			gt.probing = false
			gt.mu.Unlock()
			return false, false
		}
		wake, beside := gt.wake, gt.beside
		if lead || !gt.leader || gt.old {
			beside = nil // the pass is for a pool slot next to the presence connection
		}
		gt.mu.Unlock()
		select {
		case <-g.ctx.Done():
			return false, false
		case <-beside:
			return false, true
		case <-wake:
		}
		gt.mu.Lock()
		if gt.shut {
			gt.mu.Unlock()
			continue // who may test the gate has changed, nothing else
		}
		// The path is back. Spread the returning pool over a short window,
		// except for one slot: on a device what opened the gate carries no
		// stream, and service should not wait for the spread.
		first := gt.first
		gt.first = false
		gt.mu.Unlock()
		if !first && !g.pause(time.Duration(rand.Int64N(int64(min(g.RetryMin, 200*time.Millisecond))+1))) {
			return false, false
		}
	}
}

// pace is how long the prober rests before its next attempt, the gate having
// been shut for the given time and the previous attempt having set out spent
// ago. The caller holds the lock.
func (gt *gate) pace(shut, spent time.Duration) time.Duration {
	g := gt.g
	between := func(lo time.Duration) time.Duration { return lo + time.Duration(rand.Int64N(int64(lo)+1)) }
	var d time.Duration
	switch {
	case gt.fails == 0:
		return 0
	case gt.unheard && (shut < keen || gt.offline && shut < eager):
		d = between(min(max(g.RetryMin/4, 100*time.Millisecond), g.RetryMin))
	case gt.fails == 1:
		return between(g.RetryMin / 2)
	case gt.unheard && shut < eager:
		d = min(g.RetryMax, between(g.RetryMin))
	default:
		return g.backoff(gt.fails - 2)
	}
	// An attempt nobody answered is paced from where it set out. One that was
	// turned away at once rests as long as before. One that listened to a
	// silent path for the whole dial timeout has done its resting, and a
	// pause on top of it would be a hole in which the path may come back
	// unnoticed.
	return max(0, d-spent)
}

func (gt *gate) rest(d time.Duration) bool {
	if d <= 0 {
		return gt.g.ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-gt.g.ctx.Done():
		return false
	case <-timer.C:
	case <-gt.poke:
	}
	return true
}

// settle records the outcome of one attempt, e being what it failed with. A
// success counts one supervised connection, which the caller gives back with
// left.
func (gt *gate) settle(probe, ok bool, e error, why string) {
	opened, closed := false, false
	gt.mu.Lock()
	if probe {
		gt.probing = false
		select {
		case <-gt.beside: // nobody took the pass, and it ends with the attempt
		default:
		}
	}
	switch {
	case ok:
		gt.live++
		if gt.shut {
			opened = gt.fails > 0
			gt.shut, gt.fails, gt.first, gt.cuts, gt.offline = false, 0, true, false, false
			close(gt.wake)
			gt.wake = make(chan struct{})
		}
	case gt.shut:
		if probe {
			gt.fails++
			gt.unheard, gt.cuts, gt.offline = unheard(e), errors.Is(e, errSilent), offline(e)
		}
	case gt.live == 0:
		gt.shut, gt.fails, closed = true, 1, true
		gt.unheard, gt.cuts, gt.offline, gt.since = unheard(e), errors.Is(e, errSilent), offline(e), time.Now()
		gt.begun = gt.since
	}
	if old := gt.g.relayOld(); old != gt.old {
		gt.old = old
		if gt.shut {
			// Who may test the gate has changed. Let the waiting slots look again.
			close(gt.wake)
			gt.wake = make(chan struct{})
		}
	}
	gt.mu.Unlock()
	if opened {
		gt.t.note("info", "", "relay_reached", "已重新连上中继，正在恢复全部连接")
	}
	if closed {
		gt.t.fail("relay_unreachable", "连不上中继（"+why+"），改为单连接退避探测")
	}
}

func (gt *gate) left() {
	gt.mu.Lock()
	gt.live--
	gt.mu.Unlock()
}

// lost gives back the place of a device's presence connection and shuts the
// gate, so that its next registration is the probe. The first attempt goes
// out at once. Against a relay older than wb2 the gate stays as it is: there
// the pool tests it, and a healthy pool has no reason to dial.
func (gt *gate) lost() {
	gt.mu.Lock()
	gt.live--
	if !gt.shut && !gt.old {
		gt.shut, gt.fails, gt.unheard, gt.cuts, gt.offline = true, 0, false, false, false
		gt.since = time.Now()
		gt.begun = gt.since
	}
	gt.mu.Unlock()
}

// state reports whether the gate is shut and how many supervised connections
// are registered.
func (gt *gate) state() (shut bool, live int) {
	gt.mu.Lock()
	defer gt.mu.Unlock()
	return gt.shut, gt.live
}

// searching reports whether the gate shut recently enough for its prober to
// try the path densely. After that an attempt is a single connection again.
func (gt *gate) searching() bool {
	gt.mu.Lock()
	defer gt.mu.Unlock()
	return gt.shut && time.Since(gt.since) < eager
}

// await blocks until the gate is open, or until the caller is the one let
// through beside the prober, which it reports as early.
func (gt *gate) await(ctx context.Context) (early, ok bool) {
	for {
		gt.mu.Lock()
		if !gt.shut {
			gt.mu.Unlock()
			return false, ctx.Err() == nil
		}
		wake := gt.wake
		gt.mu.Unlock()
		select {
		case <-ctx.Done():
			return false, false
		case <-gt.beside:
			return true, true
		case <-wake:
		}
	}
}

// heard is called by the prober when its attempt has a TCP connection: the
// path carries packets again, whatever the relay goes on to say. One waiter
// may dial now. The pass is void once the attempt has its verdict.
func (gt *gate) heard() {
	gt.mu.Lock()
	cuts := gt.cuts
	gt.mu.Unlock()
	if cuts {
		return
	}
	select {
	case gt.beside <- struct{}{}:
	default:
	}
}

// kick makes a waiting prober try now: after a resume from sleep, or because
// a local client is waiting for the answer.
func (gt *gate) kick() {
	gt.mu.Lock()
	gt.fails = min(gt.fails, 1)
	gt.mu.Unlock()
	select {
	case gt.poke <- struct{}{}:
	default:
	}
}

// dial opens one authenticated connection and sends the preface, together
// with the hello where both ends speak wb2 on a presence role. The handshake
// deadline stays armed for the caller's first read. A probe is the attempt
// that tests a shut gate: it tries the path densely while the outage is
// young, see sound, and tells the gate as soon as something answers.
func (g *Engine) dial(ctx context.Context, t *Tunnel, role byte, probe bool) (*tls.Conn, error) {
	open := g.DialTCP
	if probe && t.gate.searching() {
		open = g.sound
	}
	raw, e := open(ctx, g.Server)
	if e != nil {
		return nil, unmade(e)
	}
	if probe {
		t.gate.heard()
	}
	raw = g.track(raw)
	c := tls.Client(raw, g.TLS)
	stop := context.AfterFunc(g.life, func() { raw.Close() })
	defer stop()
	Timeout(c, g.Handshake)
	if e = c.HandshakeContext(ctx); e != nil && cut(e) {
		e = errors.Join(errSilent, e)
	}
	if e == nil {
		first := wire.Preface(role, t.Name)
		v2 := wire.SpeaksV2(c)
		g.relaySpeaks(v2)
		if v2 && (role == wire.RoleMonitor || role == wire.RolePresence) {
			first = append(first, wire.HelloBytes(wire.LocalHello(0, g.caps()...))...)
		}
		if role == wire.RoleMonitor {
			t.hailed = g.now() // nothing the relay does in response can precede this
		}
		_, e = c.Write(first)
	}
	if e != nil {
		raw.Close()
		return nil, e
	}
	return c, nil
}

func (g *Engine) connect(t *Tunnel, role byte) (*tls.Conn, error) {
	return g.dial(g.ctx, t, role, false)
}

// enroll makes one registration attempt. A refusal byte means the relay
// answered and declined; errRefused alone means it closed without a word,
// which is how it treats an identity it does not authorise.
func (g *Engine) enroll(t *Tunnel, role byte, probe bool) (c *tls.Conn, refused byte, err error) {
	if c, err = g.dial(g.ctx, t, role, probe); err != nil {
		return nil, 0, err
	}
	want := byte(wire.CtlReady)
	if role == wire.RoleMonitor || role == wire.RolePresence {
		want = wire.CtlPing // the first ping doubles as the welcome
		switch {
		case wire.SpeaksV2(c):
			var h wire.Hello
			began := time.Now() // the local hello left with the preface a moment ago
			if h, refused, err = wire.ReadHello(c); err == nil && refused == 0 {
				g.learn(h)
				t.sample(time.Since(began))
			}
		case role == wire.RolePresence:
			err = errRefused // an older relay has no such role
		default:
			g.learn(wire.Hello{})
		}
	}
	if err == nil && refused == 0 {
		var b byte
		if b, err = One(c); err == nil && b != want {
			refused = b
		}
	}
	if err != nil || refused != 0 {
		c.Close()
		var ce *tls.CertificateVerificationError
		if err == nil || !errors.As(err, &ce) {
			err = errors.Join(errRefused, err)
		}
		return nil, refused, err
	}
	return c, 0, nil
}

// register dials until the relay accepts one connection of the given role.
// It returns nil when the engine stops. For presence roles the first ping has
// already been read.
func (g *Engine) register(t *Tunnel, role byte) *tls.Conn {
	lead := role == wire.RoleMonitor
	for attempt := 0; ; attempt++ {
		if role == wire.RolePresence && !g.awaitV2() {
			return nil
		}
		probe, ok := t.gate.enter(lead)
		if !ok {
			return nil
		}
		c, refused, e := g.enroll(t, role, probe)
		why := g.diagnose(refused, e)
		t.gate.settle(probe, c != nil, e, why)
		if c != nil {
			return c
		}
		if g.ctx.Err() != nil {
			return nil
		}
		shut, _ := t.gate.state()
		// What a slot beside the prober ran into, the prober reports.
		if (attempt == 0 || attempt%20 == 0) && (probe || !shut) {
			t.note("warn", "", "register_failed", "未能在中继注册（"+why+"）")
		}
		if probe || shut {
			continue // the gate paces what follows
		}
		// Others still get through, or the relay declined this role only.
		if !g.pause(g.backoff(attempt)) {
			return nil
		}
	}
}

// diagnose turns a failed attempt into one actionable sentence. It never
// includes an address or any credential material.
func (g *Engine) diagnose(refused byte, e error) string {
	var ce *tls.CertificateVerificationError
	switch {
	case e == nil:
		return ""
	case g.Leaf != nil && time.Now().After(g.Leaf.NotAfter):
		return "本机证书已过期，请重新签发并在中继登记新指纹"
	case refused != 0:
		return wire.Reason(refused)
	case errors.As(e, &ce):
		return "中继证书校验失败，核对 server 名称、ca.crt 和系统时间"
	case errors.Is(e, context.Canceled):
		return "正在停止"
	case errors.Is(e, errRefused):
		return "中继未接受本机身份，检查指纹登记、隧道名称和证书有效期"
	case errors.Is(e, errSilent):
		return "连接建立后未等到握手应答就被断开，中继可能正在重启或正忙，也可能是途中的转发设备所为"
	}
	return "网络不可达或握手超时"
}

// learn records what a wb2 relay announced. Its heartbeat is authoritative
// for every connection that waits on relay pings, including those already
// idle, so the three configurations need not agree.
func (g *Engine) learn(h wire.Hello) {
	beat := time.Duration(h.Heartbeat) * time.Millisecond
	if beat < 50*time.Millisecond || beat > 7*24*time.Hour {
		beat = 0
	}
	// What a relay says of itself is kept, however little that is. A relay
	// may keep its version and its system to itself and still say what it
	// can do. One that arranges no meetings has nothing to say on that, and
	// that it has spoken at all is what tells the access end not to wait for
	// a meeting. Before the first word from a relay there is nothing here.
	g.relayInfo.Store(&h)
	g.pmu.Lock()
	if g.heard != nil {
		close(g.heard)
		g.heard = nil
	}
	g.pmu.Unlock()
	if time.Duration(g.relayBeat.Swap(int64(beat))) == beat {
		return
	}
	for _, t := range g.ByRoute {
		limit := time.Now().Add(t.patience())
		t.Mu.Lock()
		for c := range t.holding {
			c.SetReadDeadline(limit)
		}
		t.Mu.Unlock()
	}
}

// relaySpeaks tracks whether the relay negotiated wb2 on the latest dial and
// wakes whoever waits for that.
func (g *Engine) relaySpeaks(v2 bool) {
	was := g.relayV2.Swap(v2)
	g.relaySeen.Store(true) // after the swap: in between the relay counts as unknown, not as old
	if was == v2 {
		return
	}
	g.pmu.Lock()
	if v2 && g.v2 != nil {
		close(g.v2)
		g.v2 = nil
	}
	g.pmu.Unlock()
}

// relayOld reports whether the relay last heard from predates wb2.
func (g *Engine) relayOld() bool { return g.relaySeen.Load() && !g.relayV2.Load() }

// awaitV2 blocks until the relay is known to speak wb2.
func (g *Engine) awaitV2() bool {
	for {
		g.pmu.Lock()
		if g.relayV2.Load() {
			g.pmu.Unlock()
			return g.ctx.Err() == nil
		}
		if g.v2 == nil {
			g.v2 = make(chan struct{})
		}
		ch := g.v2
		g.pmu.Unlock()
		select {
		case <-g.ctx.Done():
			return false
		case <-ch:
		}
	}
}
