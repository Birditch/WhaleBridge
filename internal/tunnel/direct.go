package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/datagram"
	"whalebridge/internal/direct"
	"whalebridge/internal/wire"
)

// Two ends that can reach each other need not send everything through the
// relay. An access side asks the relay for a meeting on a route. The relay
// admits it exactly as it admits a request for a stream, claims one of the
// device's idle connections for it, tells each end who the other is, and
// joins the two connections. Through them the ends agree where to try, and
// internal/direct makes the connection.
//
// The relay stays in charge of it. The two joined connections are kept for
// as long as the direct one is, and carry a beat and nothing else. Whatever
// takes away the right to the route closes them, as it closes every other
// connection of the route: a pause, a revoked computer, a month that is used
// up, a service that was removed. Each end ends the direct connection the
// moment its connection through the relay closes. So nothing that an
// operator can do to a stream through the relay is out of reach for a
// stream beside it, and the relay needs no way of its own to enforce that.
// The price is that a relay which restarts takes the direct connections
// with it, as it takes the streams it carries. The access side asks again a
// moment later.
//
// What goes directly is not counted against a quota and not held to a rate:
// neither the relay's line nor its processor carries it.
//
// A connection the access side opens while the direct one is up goes through
// it. The device says at once that it heard, then connects to its target and
// says so, as on a slot. Until that second answer no business byte has been
// sent, and anything that goes wrong before it moves the connection to the
// relay without the client noticing more than the time it took. After it,
// nothing is retried, and a stream never changes its way while it runs.
// Datagrams have no such order to keep: each goes the best way there is at
// that moment, see udp.go.

const (
	// leasesMost is how many meetings a relay holds for one route.
	leasesMost = 16
	// leaseBurst and leaseRate bound what the two ends of a meeting may say to
	// each other through the relay: an offer, an answer and a beat now and
	// then. It is no way around the counters.
	leaseBurst = 16 << 10
	leaseRate  = 512 // bytes a second

	// punchLimit is how long two ends probe each other. Routers that let a
	// probe through at all do so within the first second.
	punchLimit = 8 * time.Second
	// punchSlack is how much longer than that the device waits: see meet.
	punchSlack = 4 * time.Second
	// directSilence is how long a direct connection that carries datagrams
	// may go on sending without hearing anything before it is given up, on a
	// path with a short round trip. A stream is held up by a path that has
	// stopped carrying and goes on when it is back; a datagram sent into it
	// is lost, and so is every one after it, until the flow goes through the
	// relay instead. See direct.Params.Restless.
	directSilence = 1500 * time.Millisecond
	// directGrace is how long a local connection waits for a meeting under
	// way, when Settings.DirectGrace does not say.
	directGrace = 1200 * time.Millisecond
	// directYoung is how soon after it came about a direct connection that
	// falls silent counts as one that never worked, and shunFor how long the
	// address it was made to is left out once that has happened twice. See
	// shunned.
	directYoung = time.Minute
	shunFor     = 30 * time.Minute
	// directStrikes is how many streams, one after the other, the device may
	// leave unheard before the access side gives up a direct connection on
	// which nothing else arrived either. It takes twice as many where the
	// path still acknowledges what it is sent. See strikes.
	directStrikes = 2
)

// reflectWait is how long an end asks the relay where its datagrams come from
// before it goes on with the addresses of its own machine. A test makes it
// long, to tell an end that waits for the answer from a machine that is slow.
var reflectWait = 1200 * time.Millisecond

// meeting reports whether this end takes part in meetings: it was not told
// otherwise, and it knows who signs the certificates of its peers.
func (g *Engine) meeting() bool {
	return g.Meets() && (g.Role == "relay" || g.Peers != nil && g.TLS != nil && len(g.TLS.Certificates) > 0)
}

// caps is what this end announces in its hello.
func (g *Engine) caps() []string {
	if !g.meeting() || g.Role == "access" {
		return nil
	}
	out := []string{wire.CapMeet}
	if g.Role == "relay" && g.reflects {
		out = append(out, wire.CapReflect)
	}
	return out
}

// reflector is where this end asks where its datagrams come from: the relay,
// when it said that it answers.
func (g *Engine) reflector() string {
	if h := g.relayInfo.Load(); h != nil && h.Can(wire.CapReflect) {
		return g.Server
	}
	return ""
}

// leasePatience is how long an end waits for the other's beat.
func (g *Engine) leasePatience() time.Duration {
	if d := time.Duration(g.relayBeat.Load()); d > 0 {
		return d + g.Pong
	}
	return g.Heartbeat + g.Pong
}

func (g *Engine) grace() time.Duration {
	switch {
	case g.DirectGrace < 0:
		return 0
	case g.DirectGrace == 0:
		return directGrace
	}
	return g.DirectGrace
}

// endsOf says where a connection to the relay leaves this machine, and
// whether the relay is on this very machine.
func endsOf(c net.Conn) (local netip.Addr, loopback bool) {
	tc := tcpOf(c)
	if tc == nil {
		return local, false
	}
	if a, ok := tc.LocalAddr().(*net.TCPAddr); ok {
		local = a.AddrPort().Addr().Unmap()
	}
	if a, ok := tc.RemoteAddr().(*net.TCPAddr); ok {
		loopback = a.IP.IsLoopback()
	}
	return local, loopback
}

// --- relay -------------------------------------------------------------------

// lease is the pair of connections a relay joins the two ends of a meeting
// with. Either one closing ends both.
type lease struct {
	g              *Engine
	access, device net.Conn
	once           sync.Once
	done           chan struct{}
}

func (l *lease) end() {
	l.once.Do(func() {
		close(l.done)
		hardClose(l.access)
		hardClose(l.device)
	})
}

// pump passes on what one end says to the other until either is gone. It
// runs in the goroutine that owns the reading side, like a stream's.
func (l *lease) pump(dst, src net.Conn) {
	defer l.end()
	g := l.g
	buf := make([]byte, 2048)
	// A generous limit, as for a connection kept warm: an end that vanished
	// is reaped by it and by the keep-alive of the connection.
	quiet := max(3*g.Heartbeat, time.Minute) + g.Pong
	credit, last := float64(leaseBurst), time.Now()
	for {
		src.SetReadDeadline(time.Now().Add(quiet))
		n, e := src.Read(buf)
		if n > 0 {
			now := time.Now()
			credit = min(leaseBurst, credit+now.Sub(last).Seconds()*leaseRate)
			last = now
			if credit -= float64(n); credit < 0 {
				return // somebody is using it for what it is not for
			}
			dst.SetWriteDeadline(now.Add(g.Pong))
			if _, e := dst.Write(buf[:n]); e != nil {
				return
			}
		}
		if e != nil {
			return
		}
	}
}

// serveMeet arranges a meeting between an admitted access side and the
// device of the route. It takes no place among the requests: it is not
// queued, not counted as a stream and keeps no temporary slot alive.
func (g *Engine) serveMeet(t *Tunnel, c *tls.Conn, name, key string) {
	if !g.meeting() || t.Beacon {
		refuse(c, wire.WhyNoMeet)
		return
	}
	t.Mu.Lock()
	online, room := t.Status.Online, t.leases < leasesMost
	if online && room {
		t.leases++
	}
	t.Mu.Unlock()
	switch {
	case !online:
		// Whether it answers a request to meet is what it says when it is
		// there. Until then the answer is that it is not, and the access
		// side asks again soon rather than taking it for a no.
		refuse(c, wire.WhyOffline)
		return
	case !room:
		refuse(c, wire.WhyFull)
		return
	}
	defer func() {
		t.Mu.Lock()
		t.leases--
		t.Mu.Unlock()
	}()
	if !t.meets.Load() {
		refuse(c, wire.WhyNoMeet)
		return
	}
	w, cl, why := g.claimSlot(g.ctx, t, false, c, nil, append([]byte{wire.CtlMeet}, wire.Vouch(name, key)...))
	if w == nil {
		refuse(c, why)
		return
	}
	defer cl.lease.end()
	stop := context.AfterFunc(g.ctx, cl.lease.end)
	defer stop()
	state := w.c.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return
	}
	c.SetWriteDeadline(time.Now().Add(g.Pong))
	if _, e := c.Write(append([]byte{wire.CtlReady}, wire.Vouch(w.peer, KeyPin(state.PeerCertificates[0]))...)); e != nil {
		return
	}
	t.note("info", name, "meet", "已为这个接入身份和设备安排直连，之后两端之间的数据不经过中继")
	cl.lease.pump(w.c, c)
	t.note("info", name, "meet_over", "这次直连的安排已结束")
}

// --- both ends ---------------------------------------------------------------

// directLink is a direct connection as a route uses it.
type directLink struct {
	t      *Tunnel
	s      *direct.Session
	peer   string        // device: the access side at the other end
	out    *atomic.Int64 // what this end sends counts here
	active atomic.Int32  // streams under way
	// Access: the streams the device has not said it heard.
	strikes strikes
}

// strikes counts the streams of a direct connection that the device did not
// say it heard, and finds the path that is to be given up for them.
//
// One stream may be a packet lost twice. Streams that were begun together
// and are given up together are one finding and not several: a browser opens
// a handful at once, and a network that stalls for half a second would
// otherwise cost every stream that is running on a path which is about to
// carry on. What counts is a stream begun after another was given up, with
// nothing at all heard from the other end between the two: not even the
// acknowledgements a path that works sends back for what this end writes.
// A device that acknowledges and stays silent is not on a dead path, and
// is given up all the same when it has done so several times more.
type strikes struct {
	sync.Mutex
	n     int    // one after the other, since the last stream that was heard
	at    int64  // when the latest of them was given up
	heard uint64 // packets the connection had received by then
}

// unheard notes a stream that was begun at began and given up at now, heard
// being the packets that have arrived on the connection so far. It reports
// whether the path is to be given up.
//
// The two times are readings of the engine's clock, see Engine.now, of which
// no two are the same. The system's clock may stand still for longer than it
// takes to give one stream up and begin the next, and the second would then
// pass for one begun together with the first.
func (s *strikes) unheard(began, now int64, heard uint64) (gone bool) {
	s.Lock()
	defer s.Unlock()
	if s.n > 0 && began <= s.at {
		return false
	}
	silent := s.n > 0 && heard == s.heard
	s.n, s.at, s.heard = s.n+1, now, heard
	return silent && s.n >= directStrikes || s.n >= 2*directStrikes
}

// answered notes a stream the device said it heard.
func (s *strikes) answered() {
	s.Lock()
	s.n = 0
	s.Unlock()
}

// Send sends one packet of a flow. It is what makes a direct connection one
// of the ways a device answers an access side by, see datagram.Carrier.
func (l *directLink) Send(p []byte) bool {
	if !l.s.Send(p) {
		return false
	}
	l.out.Add(int64(len(p)))
	l.t.forwarded.Store(time.Now().UnixNano())
	return true
}

// receive hands on the packets that arrive until the connection is over.
func (l *directLink) receive(in *atomic.Int64, deliver func([]byte)) {
	for {
		p, e := l.s.Receive(context.Background())
		if e != nil {
			return
		}
		in.Add(int64(len(p)))
		l.t.forwarded.Store(time.Now().UnixNano())
		deliver(p)
	}
}

// leaseGone reads the connection through the relay, which from now on
// carries the other end's beat and little else, and reports when it is gone.
// What the other end adds to the addresses it gave is handed to more. lost,
// where there is one, is set when the other end says that it gave the
// session up for a path that carried nothing: by the time gone is closed,
// that has been read if it was said.
func (g *Engine) leaseGone(c *tls.Conn, more func([]string), lost *atomic.Bool) <-chan struct{} {
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for told := 0; ; {
			c.SetReadDeadline(time.Now().Add(g.leasePatience()))
			var late direct.More
			message, e := direct.Next(c, &late)
			if e != nil {
				return
			}
			if message && late.Lost && lost != nil {
				lost.Store(true)
			}
			// Once is all either end has reason to. More than a few times is
			// somebody having the other probe addresses of their choosing.
			if message && len(late.At) > 0 && told < 4 {
				told++
				more(late.At)
			}
		}
	}()
	return gone
}

// beating sends this end's beat on the connection through the relay, from
// the moment the two ends have said where they are until the meeting is
// over, and returns what stops it. A beat that cannot be sent closes the
// connection, and whoever reads it finds out.
//
// The beats are one unbroken series. The other end waits for each no longer
// than leasePatience from the last thing it read. Were they to begin only
// once the two have met, a meeting that takes its time would be over for the
// other end before the first beat is due: one that finds no path would pass
// for one that broke, to be asked for again at once, and one that finds its
// path late would be taken back a little after it came about.
func (g *Engine) beating(c *tls.Conn) (stop func()) {
	done := make(chan struct{})
	go func() {
		beat := time.NewTicker(g.cadence())
		defer beat.Stop()
		for {
			select {
			case <-done:
				return
			case <-beat.C:
				c.SetWriteDeadline(time.Now().Add(g.Pong))
				if direct.Beat(c) != nil {
					_ = c.NetConn().Close()
					return
				}
			}
		}
	}()
	return sync.OnceFunc(func() { close(done) })
}

// looking bounds the time two ends probe each other, and ends it early when
// the connection through the relay goes.
func looking(ctx context.Context, gone <-chan struct{}, limit time.Duration) (context.Context, context.CancelFunc) {
	punch, done := context.WithTimeout(ctx, limit)
	go func() {
		select {
		case <-gone:
			done()
		case <-punch.Done():
		}
	}()
	return punch, done
}

// reachable is the addresses an end goes on to probe, of those it was told
// and may use. Tests put networks in the way here that let nothing through.
var reachable = func(at []netip.AddrPort) []netip.AddrPort { return at }

// whereabouts says where an end's socket can be reached, for the message it
// is about to send, and returns what to call once that is sent. The addresses
// of its own machine are known at once. Where the relay saw its datagrams
// come from is known when the relay has answered, which was asked the moment
// the meeting was: in time for the message as a rule, and sent after it
// otherwise. Nothing waits for it. Two computers on one network need no
// relay to tell them where they are, and one that never answers costs them
// nothing.
func (g *Engine) whereabouts(c net.Conn, ep *direct.Endpoint, local netip.Addr, seen <-chan []netip.AddrPort) (at []string, after func()) {
	known := ep.Local(local)
	add := func(list []netip.AddrPort) (added []netip.AddrPort) {
		for _, a := range list {
			if !slices.Contains(known, a) {
				known, added = append(known, a), append(added, a)
			}
		}
		return added
	}
	select {
	case list := <-seen:
		add(list)
		return direct.Addresses(known), func() {}
	default:
	}
	return direct.Addresses(known), func() {
		go func() {
			if late := add(<-seen); len(late) > 0 {
				c.SetWriteDeadline(time.Now().Add(g.Pong))
				_ = direct.Write(c, direct.More{At: direct.Addresses(late)}) // an end that is gone by now needs none
			}
		}()
	}
}

// linkEnd is why a direct connection ended.
type linkEnd int

const (
	endLease    linkEnd = iota // the connection through the relay is gone: the relay no longer stands by this one
	endPath                    // the session is over, by the other end's doing or because nothing came through
	endStop                    // this end is stopping
	endPeerStop                // the other end is stopping, and everything it sent has been passed on
)

func (e linkEnd) String() string {
	switch e {
	case endLease:
		return "经中继的那条连接断了"
	case endStop:
		return "正在停止"
	case endPeerStop:
		return "对方正在停止"
	}
	return "两端之间的路径断了"
}

// keep holds a direct connection for as long as the relay stands by it and
// both ends are there, and says why it ended. A graceful stop lets the
// streams under way finish and begins nothing new.
//
// Finished is not the same on both ends. The end that stops has written all
// it had when its streams are done, and what it wrote may still be on its
// way, or lie unread at the other end. So it does not close the connection.
// It says that it is leaving, and the other end closes, once its own streams
// are done: by then it has passed everything on. The end that stops waits for
// that for as long as it is given to stop at all.
//
// Unless nobody is there. An end that hears its goodbye acknowledges it
// within a round trip, whatever it still has to do. One from which nothing
// at all comes back for many times as long has gone without a word, or the
// path has, and there is nobody to wait for. Many times as long is seconds
// and not one: what the last stream wrote may still be unacknowledged, and
// a path that is out for the moment it takes to change networks is given the
// time to come back and carry it.
func (l *directLink) keep(g *Engine, gone <-chan struct{}) linkEnd {
	stopping, leaving := g.ctx.Done(), l.s.Leaving()
	var look *time.Ticker
	var idle <-chan time.Time
	var theirs, said bool
	var unheard uint64  // said and not heard of since: what had arrived by then
	var until time.Time // and how long that is waited for
	watch := func() {
		if look == nil {
			look = time.NewTicker(50 * time.Millisecond)
			idle = look.C
		}
	}
	defer func() {
		if look != nil {
			look.Stop()
		}
	}()
	for {
		select {
		case <-gone:
			// When this end gives the session up for a path that carries
			// nothing, the other end sees the session end and lets go of the
			// connection through the relay. Both have happened by the time
			// this end looks, and which of the two it finds first is chance.
			// The reason is the path: the pause before the next meeting and
			// the count kept of the address depend on it.
			if !said && l.s.Lost() {
				return endPath
			}
			return endLease
		case <-l.s.Done():
			if said {
				return endStop
			}
			return endPath
		case <-g.life.Done():
			return endStop
		case <-stopping:
			stopping = nil
			watch()
		case <-leaving:
			// Nothing new is begun on a connection that is about to go.
			leaving, theirs = nil, true
			l.t.direct.CompareAndSwap(l, nil)
			watch()
		case <-idle:
			switch {
			case l.active.Load() != 0:
			case theirs:
				return endPeerStop
			case !said:
				said = true
				unheard, until = l.s.Heard(), time.Now().Add(min(g.Pong, max(8*l.s.RTT(), 3*time.Second)))
				l.s.Leave()
			case until.IsZero():
			case l.s.Heard() != unheard:
				until = time.Time{}
			case time.Now().After(until):
				return endStop
			}
		}
	}
}

func (g *Engine) params(t *Tunnel, secret []byte, remote []netip.AddrPort, name, key string, streams int) direct.Params {
	with := direct.Params{
		Secret: secret, Remote: remote, Certificate: g.TLS.Certificates[0], Roots: g.Peers,
		Name: name, Key: key, Quiet: g.KeepAlive, Streams: streams,
	}
	if t.Datagrams() {
		with.Restless = directSilence
	}
	with.Avoid = t.shunned.now()
	return with
}

// shunned is the addresses of the device at which a direct connection came
// about and fell silent while it was young. Probes got through to them and
// were answered, and what was then sent that way arrived nowhere. A path
// through something that passes little is one such. Another is the service
// itself: where a route carries a VPN, the device's address inside that VPN
// answers probes too, through the route, and a connection made to it would
// carry the route inside itself.
//
// Once may be chance. An address at which it happens twice is left out of
// the meetings that follow, for shunFor, and the two ends meet at another
// address or go on through the relay. A change of network gives it one more
// chance, see parole. Only the loop that keeps the direct connection uses it.
type shunned map[netip.Addr]*struct {
	deaths int
	until  time.Time
}

// died notes a connection to an address that fell silent while young, and
// reports whether the address is left out from now on.
func (s *shunned) died(at netip.Addr) (out bool) {
	if *s == nil {
		*s = shunned{}
	}
	if len(*s) >= 64 {
		clear(*s)
	}
	e := (*s)[at]
	if e == nil {
		e = new(struct {
			deaths int
			until  time.Time
		})
		(*s)[at] = e
	}
	if e.deaths++; e.deaths >= 2 {
		e.until = time.Now().Add(shunFor)
	}
	return !e.until.IsZero()
}

// lived notes a connection to an address that lasted.
func (s shunned) lived(at netip.Addr) { delete(s, at) }

// parole lets the addresses that are left out be met at again, once: the
// network has changed, and what stood in the way may have gone with the old
// one. It is not a clean slate. The change may be the doing of the very thing
// a connection dies of, a VPN that comes and goes with the route it runs on,
// and an address at which it dies again is left out again at once.
func (s shunned) parole() {
	for _, e := range s {
		e.deaths, e.until = min(e.deaths, 1), time.Time{}
	}
}

// now is the addresses to leave out at present.
func (s shunned) now() (out []netip.Addr) {
	for at, e := range s {
		switch {
		case e.until.IsZero():
		case time.Now().After(e.until):
			delete(s, at)
		default:
			out = append(out, at)
		}
	}
	return out
}

func where(near bool) string {
	if near {
		return "同一个网络内"
	}
	return "跨公网"
}

// --- device ------------------------------------------------------------------

// meet is what a slot turns into when the relay claims it for a meeting
// instead of a stream. The relay has said who is asking. The device opens a
// socket, tells where it can be reached, and waits for that one peer.
func (g *Engine) meet(t *Tunnel, c *tls.Conn) {
	c.SetDeadline(time.Now().Add(g.Pong))
	name, key, e := wire.ReadVouch(c)
	if e != nil {
		return
	}
	var ep *direct.Endpoint
	if g.meeting() && t.Target != "" && g.ctx.Err() == nil {
		ep, _ = direct.Open("")
	}
	if ep == nil {
		_ = send(c, wire.CtlFailed) // the relay passes that on as a meeting that is not to be
		return
	}
	defer ep.Close()
	if send(c, wire.CtlReady) != nil {
		return
	}
	// Until there is a connection to keep, a stop of any kind ends the matter.
	ctx, cancel := context.WithCancel(g.ctx)
	defer cancel()
	arranging := context.AfterFunc(ctx, func() { c.NetConn().Close() })
	// Where the relay sees the socket is asked while the offer is on its way.
	local, loopback := endsOf(c)
	seen := make(chan []netip.AddrPort, 1)
	go func() { seen <- ep.Reflexive(ctx, g.reflector(), reflectWait) }()
	c.SetDeadline(time.Now().Add(g.Wait + reflectWait + g.Pong))
	var offer direct.Offer
	if direct.Read(c, &offer) != nil || len(offer.Secret) != direct.SecretSize {
		return
	}
	// A connection nothing could be carried on is not made. The two ends
	// have to mean the same by the route, streams or datagrams, and a route
	// of datagrams has to have room for the flows of one access side more.
	// Said in so many words, the access side leaves it at that for a while;
	// a meeting that merely broke off it would ask for again at once.
	var session [datagram.SessionSize]byte
	flows := len(offer.Session) == datagram.SessionSize
	if copy(session[:], offer.Session); flows != t.Datagrams() || flows && !t.seatable(session) {
		_ = direct.Write(c, direct.Answer{No: true})
		return
	}
	at, after := g.whereabouts(c, ep, local, seen)
	if direct.Write(c, direct.Answer{At: at}) != nil {
		return
	}
	after()
	defer g.beating(c)()
	aims := func(told []string) []netip.AddrPort { return reachable(ep.Usable(told, loopback)) }
	gone := g.leaseGone(c, func(late []string) { ep.Aim(aims(late)) }, nil)
	// The access side is the one to say that no way was found, and it began
	// later than this side did. Were this side to give up first, the other
	// would see a meeting taken back and ask for the next at once.
	punch, done := looking(ctx, gone, punchLimit+punchSlack)
	s, e := ep.Accept(punch, g.params(t, offer.Secret, aims(offer.At), name, key, g.Limit))
	done()
	if e != nil {
		return // the access side goes on through the relay, and says so in its own log
	}
	defer s.Close()
	if !arranging() {
		return // stopped at the very moment it came about
	}
	l := &directLink{t: t, s: s, peer: name, out: &t.directDown}
	t.Mu.Lock()
	if t.directs == nil {
		t.directs = map[*directLink]struct{}{}
	}
	t.directs[l] = struct{}{}
	t.Status.Direct = len(t.directs)
	t.Mu.Unlock()
	defer func() {
		t.Mu.Lock()
		delete(t.directs, l)
		t.Status.Direct = len(t.directs)
		t.Mu.Unlock()
	}()
	t.note("info", name, "direct_up", fmt.Sprintf("已与这个接入身份直连（%s），它的连接不再经过中继", where(s.Near())))
	if flows {
		// The flows are the ones it has through the relay: the same session,
		// one more way to and from them, and the better one.
		tb, leave := t.seat(session, l, rankDirect)
		if tb == nil {
			// The room there was a moment ago is taken. A connection that
			// stayed would swallow every datagram sent into it.
			return
		}
		defer leave()
		go l.receive(&t.directUp, tb.Receive)
	} else {
		go g.answerDirect(l)
	}
	why := l.keep(g, gone)
	if why == endPath && s.Lost() {
		// This end found the path dead, and what it says about that on the
		// path arrives nowhere. The access side learns of the end through the
		// relay either way. It has to learn the reason too: it is the one
		// that keeps count of the addresses a connection dies at, and leaves
		// them out when it asks to meet again.
		c.SetWriteDeadline(time.Now().Add(g.Pong))
		_ = direct.Write(c, direct.More{Lost: true})
	}
	t.note("info", name, "direct_down", "与这个接入身份的直连结束："+why.String())
}

// answerDirect serves the streams an access side opens on a direct
// connection: each is a connection to the route's fixed target.
func (g *Engine) answerDirect(l *directLink) {
	t := l.t
	for {
		c, e := l.s.Accept(context.Background())
		if e != nil {
			return
		}
		l.active.Add(1)
		g.wg.Go(func() {
			defer l.active.Add(-1)
			defer c.Close()
			c.SetDeadline(time.Now().Add(g.Pong))
			if b, e := One(c); e != nil || b != wire.CtlOpen {
				return
			}
			// Heard. Said before the target is dialled, so the other end can
			// tell a path that has gone from a target that is slow.
			if directDeaf.Load() {
				_, _ = One(c) // until the other end gives the stream up
				return
			}
			if send(c, wire.CtlPing) != nil {
				return
			}
			if slow := time.Duration(directSlow.Load()); slow > 0 {
				select {
				case <-time.After(slow):
				case <-l.s.Done():
					return
				case <-g.life.Done():
					return
				}
			}
			// A stream that is given up takes with it what it has not
			// delivered yet. The one byte that says no is followed by an
			// orderly end, so that it arrives.
			no := func(b byte) {
				if send(c, b) == nil {
					_ = c.(interface{ CloseWrite() error }).CloseWrite()
				}
			}
			switch {
			case g.ctx.Err() != nil:
				no(wire.WhyClosing) // it takes the stream through the relay, or learns the same there
			case !acquire(g.limit):
				no(wire.WhyFull)
				t.fail("device_limit", "本机并发连接达到 limit，一个直连上的连接改走中继")
			default:
				defer release(g.limit)
				if !g.openTarget(t, c, &t.directUp, &t.directDown) {
					_ = c.(interface{ CloseWrite() error }).CloseWrite()
				}
			}
		})
	}
}

// directDeaf makes a device say nothing to the streams that reach it on a
// direct connection, the way a path that has died says nothing. Tests set it.
var directDeaf atomic.Bool

// directSlow is how long a device takes, after it has said that it heard,
// before it goes on to reach its target: a target that is slow to answer.
// Tests set it.
var directSlow atomic.Int64

// --- access ------------------------------------------------------------------

type meetEnd int

const (
	meetOver    meetEnd = iota // a direct connection was up and has ended
	meetDied                   // one came about and fell silent while it was young
	meetNoPath                 // no probe got through
	meetRefused                // the relay or the device declined
	meetFailed                 // the relay could not be reached, or the exchange broke
)

// hope marks the meeting that is about to begin as one worth waiting for:
// the first since this side started, or one that follows a connection which
// was up a moment ago. It is worth that for as long as a meeting takes when
// all goes well. One that takes longer has run into something, and the local
// connections that arrive meanwhile are not held up for it.
func (t *Tunnel) hope() { t.hopeUntil.Store(time.Now().Add(t.g.grace()).UnixNano()) }

// announce wakes whoever waits for a meeting to come about or fail.
func (t *Tunnel) announce() {
	t.Mu.Lock()
	close(t.news)
	t.news = make(chan struct{})
	t.Mu.Unlock()
}

// remeet has the access side try for a direct connection now rather than
// when its pause is over: the network has changed, and what could not be
// reached a minute ago may be reachable.
func (t *Tunnel) remeet() {
	if t.g.Role != "access" || !t.g.meeting() {
		return
	}
	select {
	case t.redial <- struct{}{}:
	default:
	}
}

// hearing returns what is closed the next time the relay says what it is:
// when a presence connection is made anew.
func (g *Engine) hearing() <-chan struct{} {
	g.pmu.Lock()
	defer g.pmu.Unlock()
	if g.heard == nil {
		g.heard = make(chan struct{})
	}
	return g.heard
}

// awaitRelay waits until the relay has said that it arranges meetings.
func (g *Engine) awaitRelay(t *Tunnel) bool {
	for {
		heard := g.hearing()
		h := g.relayInfo.Load()
		if h != nil && h.Can(wire.CapMeet) {
			return g.ctx.Err() == nil
		}
		if g.relaySeen.Load() && (h != nil || g.relayOld()) {
			// It has said what it is, and this is not part of it.
			t.update(func(s *Status) { s.DirectState, s.DirectNote = "off", "中继不安排直连" })
			if t.hopeUntil.Swap(0) != 0 {
				t.announce()
			}
		}
		select {
		case <-g.ctx.Done():
			return false
		case <-heard:
		}
	}
}

// keepDirect keeps the route's direct connection to the device: it asks for
// a meeting, holds what comes of it, and asks again when that is over. How
// soon depends on how the last one went. A path that was up a moment ago is
// tried again at once. One that could not be made is left alone for longer
// each time, because the routers in between are the same as before; a change
// of network starts over.
func (g *Engine) keepDirect(t *Tunnel) {
	say := func(state, note string) { t.update(func(s *Status) { s.DirectState, s.DirectNote = state, note }) }
	for misses, flaps := 0, 0; ; {
		if !g.awaitRelay(t) {
			return
		}
		say("trying", "")
		end, why := g.meetOnce(t)
		t.hopeUntil.Store(0)
		again := false
		var rest time.Duration
		switch end {
		case meetOver:
			misses, flaps, again = 0, 0, true
			rest = g.RetryMin
			say("trying", "")
		case meetDied:
			// It answered and then carried nothing. Tried again soon the
			// first time and less often after, and nobody waits for it: the
			// connections of the moment go through the relay.
			flaps++
			rest = min(g.RetryMin<<min(flaps, 12), 15*time.Minute)
			say("trying", "")
		case meetNoPath:
			rest = min(30*time.Second<<min(misses, 5), 15*time.Minute)
			misses++
			say("none", "两端之间打不通直连，数据照常经中继转发")
		case meetRefused:
			switch why {
			case wire.WhyNoMeet:
				rest = 5 * time.Minute
				say("off", wire.Reason(why))
			case wire.WhyOffline, wire.WhyWait, wire.WhyClosing:
				// The device is not there, or busy: it may be back any moment,
				// as after a restart of the relay, when it is there again
				// within a second. Asked soon the first times and seldom
				// after that, a device that stays away costs the relay a
				// question a minute.
				rest = min(g.RetryMin<<min(misses, 8), max(time.Minute, g.RetryMax))
				say("waiting", wire.Reason(why))
			default:
				rest = time.Minute
				say("waiting", wire.Reason(why))
			}
			misses++
		default:
			rest = min(g.RetryMin<<min(misses, 8), time.Minute)
			misses++
			say("waiting", "还没能通过中继约到对方的电脑")
		}
		t.announce()
		back := g.hearing()
		timer := time.NewTimer(rest)
		select {
		case <-g.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-t.redial:
			// Another network: what could not be reached on the last one may
			// be reachable on this.
			timer.Stop()
			misses, flaps, again = 0, 0, true
			t.shunned.parole()
		case <-back:
			// The relay has just been reached anew: whatever stood in the
			// way of the last attempt may have gone with the old connection.
			timer.Stop()
			misses = 0
		}
		if again {
			t.hope()
		}
	}
}

// meetOnce asks for one meeting and, when a direct connection comes of it,
// holds that until it is over.
func (g *Engine) meetOnce(t *Tunnel) (meetEnd, byte) {
	ep, e := direct.Open("")
	if e != nil {
		return meetFailed, 0
	}
	defer ep.Close()
	ctx, cancel := context.WithTimeout(g.ctx, g.Handshake+g.Wait+g.Dial+g.Pong)
	defer cancel()
	if shut, _ := t.gate.state(); shut {
		return meetFailed, 0 // the relay cannot be reached right now, and whoever finds out first says so
	}
	c, e := g.dial(ctx, t, wire.RoleMeet, false)
	if e != nil {
		return meetFailed, 0
	}
	defer c.Close()
	// Until there is a connection to keep, a stop of any kind ends the matter.
	arranging := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	defer arranging()
	// Where the relay sees the socket is asked while the relay finds the device.
	local, loopback := endsOf(c)
	seen := make(chan []netip.AddrPort, 1)
	go func() { seen <- ep.Reflexive(ctx, g.reflector(), reflectWait) }()
	c.SetDeadline(time.Now().Add(g.Wait + g.Dial + g.Pong))
	b, e := One(c)
	switch {
	case e != nil:
		return meetFailed, 0
	case b != wire.CtlReady:
		return meetRefused, b
	}
	name, key, e := wire.ReadVouch(c)
	if e != nil {
		return meetFailed, 0
	}
	at, after := g.whereabouts(c, ep, local, seen)
	offer := direct.Offer{Secret: direct.NewSecret(), At: at}
	if t.Datagrams() {
		offer.Session = t.session[:]
	}
	c.SetDeadline(time.Now().Add(reflectWait + g.Dial + g.Pong))
	var answer direct.Answer
	if direct.Write(c, offer) != nil {
		return meetFailed, 0
	}
	after()
	if direct.Read(c, &answer) != nil {
		return meetFailed, 0
	}
	if answer.No {
		return meetRefused, wire.WhyNoMeet
	}
	defer g.beating(c)()
	aims := func(told []string) []netip.AddrPort { return reachable(ep.Usable(told, loopback)) }
	var theirs atomic.Bool // the device says it gave the session up for a dead path
	gone := g.leaseGone(c, func(late []string) { ep.Aim(aims(late)) }, &theirs)
	punch, done := looking(g.ctx, gone, punchLimit)
	s, e := ep.Dial(punch, g.params(t, offer.Secret, aims(answer.At), name, key, 0))
	done()
	if e != nil {
		if g.ctx.Err() != nil {
			return meetFailed, 0
		}
		select {
		case <-gone:
			return meetFailed, 0 // the relay took the meeting back while the two were still looking
		default:
		}
		t.note("info", "", "direct_none", "没能与对方的电脑直连，数据照常经中继转发")
		return meetNoPath, 0
	}
	defer s.Close()
	if !arranging() {
		return meetFailed, 0 // stopped at the very moment it came about
	}
	l := &directLink{t: t, s: s, out: &t.directUp}
	t.direct.Store(l)
	near := s.Near()
	t.update(func(st *Status) { st.Direct, st.DirectState, st.DirectNote, st.DirectNear = 1, "up", "", near })
	t.announce()
	t.note("info", "", "direct_up", fmt.Sprintf("已与对方的电脑直连（%s），之后的连接不再经过中继", where(near)))
	if t.senders != nil {
		go l.receive(&t.directDown, t.inbound)
	}
	why := l.keep(g, gone)
	// How long the path carried, which is what an address is judged by, and
	// not how long it took to find out that it no longer did.
	lasted := s.Worked()
	t.direct.CompareAndSwap(l, nil)
	t.update(func(st *Status) { st.Direct, st.DirectNear, st.DirectState = 0, false, "trying" })
	t.note("info", "", "direct_down", "直连结束："+why.String()+"。之后的连接经中继，能直连时再换回来")
	// Flows that are under way go on through the relay. The device has to be
	// told where to answer before it has anything to say itself.
	if t.senders != nil && t.senders.Flows() > 0 && g.ctx.Err() == nil && g.Direct != "only" {
		t.viaRelay(nil)
	}
	// A path that stopped carrying is found out by whichever end sends into
	// it, and that may be the device alone: a service that talks and a client
	// that listens. The device then ends the session and says why through the
	// relay, on the connection that ends with it. Its word is waited for where
	// it would matter, and not for long.
	lost := why == endPath && s.Lost()
	if !lost && (why == endPath || why == endLease) && lasted < directYoung && g.ctx.Err() == nil {
		select {
		case <-gone:
		case <-g.ctx.Done():
		case <-time.After(min(g.Pong, time.Second)):
		}
		lost = theirs.Load()
	}
	switch to := s.Remote().Addr(); {
	case lasted >= directYoung:
		t.shunned.lived(to)
	case lost && g.ctx.Err() == nil:
		// A change of network that was noticed while this connection was up
		// has been waiting to be acted on. What it is good for is done now,
		// and before this death is counted: the addresses that were left out
		// get their chance, and this one has just had it. Left for the loop
		// to find, it would also do away with the pause before the next
		// meeting, and a connection that dies as soon as it is made would be
		// made again as fast as that goes.
		select {
		case <-t.redial:
			t.shunned.parole()
		default:
		}
		if t.shunned.died(to) {
			t.note("warn", "", "direct_shunned", fmt.Sprintf("直连到 %s 又一次刚建立就不通了，%d 分钟内不再往这个地址直连", to, int(shunFor/time.Minute)))
		}
		return meetDied, 0
	}
	return meetOver, 0
}

// awaitDirect returns the route's direct connection. While a meeting is
// under way that is likely to succeed it waits for the outcome, up to wait:
// a connection that begins on the relay stays there for as long as it lives,
// and that may be all day.
func (t *Tunnel) awaitDirect(ctx context.Context, wait time.Duration, whatever bool) *directLink {
	var timeout <-chan time.Time
	for {
		t.Mu.Lock()
		news := t.news
		t.Mu.Unlock()
		if l := t.direct.Load(); l != nil {
			return l
		}
		if !whatever {
			until := t.hopeUntil.Load()
			if until == 0 {
				return nil
			}
			wait = min(wait, time.Until(time.Unix(0, until)))
		}
		if wait <= 0 {
			return nil
		}
		if timeout == nil {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			timeout = timer.C
		}
		select {
		case <-news:
		case <-timeout:
			return t.direct.Load()
		case <-ctx.Done():
			return nil
		}
	}
}

// openDirect opens a stream to the service on the direct connection. It
// returns the stream once the device has connected to its target, or the
// device's word that the target is not there. With neither, the caller takes
// the connection through the relay: no business byte has been sent.
func (g *Engine) openDirect(ctx context.Context, t *Tunnel, l *directLink) (c net.Conn, refused byte) {
	// The device says at once that it heard. Six round trips leave a lost
	// packet the time to be sent again.
	limit := min(g.Pong, max(6*l.s.RTT(), 500*time.Millisecond))
	began := g.now()
	unheard := func() {
		t.note("info", "", "direct_unheard", "直连没有应答，这个连接改走中继，未发送任何业务数据")
		// A path that is gone is given up, so that the next connection need
		// not wait to find out.
		if l.strikes.unheard(began, g.now(), l.s.Heard()) {
			go l.s.GiveUp()
		}
	}
	opening, cancel := context.WithTimeout(ctx, limit)
	c, e := l.s.Open(opening)
	cancel()
	if e == nil {
		c.SetDeadline(time.Now().Add(limit))
		if e = send(c, wire.CtlOpen); e == nil {
			var b byte
			if b, e = One(c); e == nil && b != wire.CtlPing {
				e = errProtocol
			}
		}
	}
	if e != nil {
		if c != nil {
			c.Close()
		}
		select {
		case <-l.s.Done():
			// The connection has ended, which is not the device saying
			// nothing: whoever keeps it says why, and nothing is held against
			// a path that carried the word of its own end.
			return nil, 0
		default:
		}
		if ctx.Err() == nil {
			unheard()
		}
		return nil, 0
	}
	l.strikes.answered()
	// The device has heard and is reaching its target. How long that may take
	// is the device's to say: it has a limit of its own, which this end does
	// not know, and says how it went when that is up at the latest. What this
	// end has to find out is whether that word can still arrive. So it does
	// not time the device. It has the other end acknowledge something every
	// so often and waits for as long as that comes back. A path that dies now
	// is found out when it has not come back twice, with most of what a local
	// connection is given left to go through the relay instead.
	stop := context.AfterFunc(ctx, func() { c.Close() })
	var b byte
	dead := false
	for heard, silent := l.s.Heard(), 0; ; {
		l.s.Nudge()
		c.SetReadDeadline(time.Now().Add(limit))
		b, e = One(c)
		var late net.Error
		if e == nil || !errors.As(e, &late) || !late.Timeout() || ctx.Err() != nil {
			break
		}
		if now := l.s.Heard(); now != heard {
			heard, silent = now, 0
		} else if silent++; silent >= 2 {
			dead = true
			break
		}
	}
	if stop() && e == nil && b == wire.CtlReady {
		clearDeadline(c)
		return c, 0
	}
	c.Close()
	if e == nil && b == wire.CtlFailed {
		return nil, wire.CtlFailed
	}
	if dead && ctx.Err() == nil {
		unheard()
	}
	return nil, 0
}

// localDirect carries a local connection over the direct connection and
// reports whether it did, or whether the matter is settled for another
// reason. When it reports false nothing has been sent and the connection
// goes through the relay.
func (g *Engine) localDirect(ctx context.Context, t *Tunnel, c net.Conn) bool {
	if t.Datagrams() {
		// What arrives here is the stream that carries packets through the
		// relay. The packets choose their way one by one, see Engine.Packet,
		// and the stream is the way that is always there: it waits for no
		// meeting and is never put on a direct connection.
		return false
	}
	only := g.Direct == "only"
	if !g.meeting() {
		if only {
			t.fail("direct_only", "这台电脑不能直连，而配置要求只走直连，本机连接已关闭")
		}
		return only
	}
	// The wait for a meeting comes out of the one budget a local connection
	// has up to the go-ahead, see serveLocal. It never takes more than half:
	// the way through the relay has to fit into what is left.
	wait := min(g.grace(), g.Wait/2)
	if only {
		wait = g.Wait
	}
	l := t.awaitDirect(ctx, wait, only)
	var remote net.Conn
	if l != nil {
		var refused byte
		if remote, refused = g.openDirect(ctx, t, l); refused != 0 {
			t.fail("refused", "对方的电脑没有接通："+wire.Reason(refused))
			return true
		}
	}
	if remote == nil {
		if only && g.ctx.Err() == nil {
			t.fail("direct_only", "没有直连，而配置要求只走直连，本机连接已关闭")
		}
		return only
	}
	defer remote.Close()
	l.active.Add(1)
	defer l.active.Add(-1)
	sess := g.newSession(t, remote, c)
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	g.wg.Go(func() { sess.pump(c, remote, &t.directDown) })
	sess.pump(remote, c, &t.directUp)
	err := sess.wait()
	t.update(func(s *Status) { s.Active-- })
	t.closed(sess, err)
	return true
}
