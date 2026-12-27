package tunnel

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/datagram"
	"whalebridge/internal/logs"
	"whalebridge/internal/wire"
)

// Status is the externally visible state of one route. The four facts an
// operator must not confuse are kept apart: Online (the device presence
// connection), Target (the device's own dial of the fixed service), Spare
// (slots the relay has recently proven alive) and Probe (an end-to-end dial
// through a real slot).
type Status struct {
	Resumed                      int64
	Extra                        int
	Name                         string
	Device                       string
	Access                       []string
	Online                       bool
	Target                       string
	Checked                      time.Time
	Ready                        bool
	Spare, Active, Waiting, Warm int
	Bytes, Retries               int64
	Reconnects                   int64
	ReconnectReason              string
	RTTms                        float64
	LastOK                       time.Time
	LastError                    string
	ErrorAt                      time.Time
	Expires                      map[string]time.Time

	// Added in 0.3. Older readers ignore unknown fields.
	Unverified    int       // idle slots awaiting a fresh proof of life, never assigned
	Up, Down      int64     // business bytes towards the device and towards the access side
	Streams       int64     // confirmed business streams
	Handshakes    int64     // authenticated connections, including resumed ones
	Failovers     int64     // claims moved to another slot before any business byte was sent
	Evictions     int64     // stale slots replaced by a newer registration
	QueueTimeouts int64     // requests that found no slot within wait
	Since         time.Time // last change of Online
	Beat          time.Time // last presence heartbeat answered by the device
	RTTminMs      float64
	ReconnectAt   time.Time
	ErrorCode     string
	Version       string // device release, empty for 0.2 peers
	Platform      string
	Probe         Probe

	// Added in 0.5: what goes between the two ends without the relay.
	// Direct counts, on a relay, the meetings it holds for the route; on a
	// device, the access sides connected to it directly; on an access side
	// it is 1 while its direct connection is up. The rest is the access
	// side's view of that connection, and both ends' count of what it carried.
	Direct               int
	DirectState          string // trying, up, waiting, none, off, or empty before the first attempt
	DirectNote           string // why it is not up, in the operator's words
	DirectNear           bool   // the other end is on a network of one's own
	DirectRTTms          float64
	DirectUp, DirectDown int64 // of Up and Down, the bytes that did not pass the relay
}

// Probe is the outcome of the latest end-to-end dial through a device slot.
type Probe struct {
	State string // ok, fail, or empty when never tried
	At    time.Time
	Ms    float64
	Error string
}

type Tunnel struct {
	Route
	g       *Engine
	dynamic bool         // registered with the hub at run time: who may use it is asked there
	Beacon  bool         // the route a hub device says it is there on: it carries no stream
	rate    atomic.Int64 // bytes per second one stream may move, 0 for the engine's own rate
	dropped atomic.Bool  // the hub removed the route; nothing can reach this state any more
	Mu      sync.Mutex
	Status  Status

	// Hot-path counters, updated without the route lock.
	Up, Down  atomic.Int64
	forwarded atomic.Int64 // unix nanoseconds of the latest forwarded business byte
	Streams   atomic.Int64
	setups    atomic.Int64 // relay: requests a device confirmed its target for
	setupTime atomic.Int64 // relay: nanoseconds those took from the request to the confirmation

	// Relay: the explicit idle pool. See relay.go.
	idle      []*worker
	joining   [2]int
	waiters   []*waiter
	pending   map[*claim]struct{}
	monitor   *presence
	live      map[*session]struct{} // every role: streams under way, see strand.go
	reviews   atomic.Int64          // relay and access: counts the reviews of those streams, the latest one goes on
	suspect   int64                 // engine clock; slots verified earlier are not assignable
	everSeen  bool
	evictFrom int64
	evictions int

	// Device: demand hint for temporary slots. See burst.go.
	grow                           chan struct{}
	claims                         int
	lastClaim, window, expandUntil time.Time

	// Device and access: the path to the relay. See gate.go, device.go and
	// access.go.
	gate         *gate
	warm         []*standby
	doubt        int64              // engine clock; warm connections verified earlier are not used
	srtt, rttvar time.Duration      // smoothed round trip to the relay, as TCP estimates it
	late, hedge  atomic.Int64       // derived from the estimate, see sample
	holding      map[net.Conn]int64 // device: idle slots and when each last heard the relay, its welcome or a ping, see Engine.now
	hailed       int64              // device: when it last asked to register presence, by the same clock, used by keepMonitor only
	link         net.Conn           // device and access: the current presence connection
	reached      atomic.Int64       // device: engine clock of the latest successful target dial

	// Device and access: datagrams. See udp.go.
	session     [datagram.SessionSize]byte                     // access: what names this side's flows to the device
	senders     *datagram.Senders                              // access: the flows of the local senders, nil on a route that carries a stream
	uplink      *uplink                                        // access: the stream through the relay that carries packets, nil when there is none
	uplinkAfter int64                                          // access: engine clock before which no further such stream is asked for
	tables      map[[datagram.SessionSize]byte]*datagram.Table // device: the flows of each access side, by its session
	room        *datagram.Room                                 // device: how many flows all of them may have together

	// Every role: meetings. See direct.go.
	meets                atomic.Bool                // relay: the device said it answers a request to meet
	leases               int                        // relay: meetings held
	direct               atomic.Pointer[directLink] // access: the connection to the device that does not pass the relay
	hopeUntil            atomic.Int64               // access: until when, in unix nanoseconds, a meeting under way is worth waiting for; 0 when none is
	news                 chan struct{}              // access: closed when a meeting comes about or fails
	redial               chan struct{}              // access: wakes the loop that keeps the direct connection
	shunned              shunned                    // access: where direct connections fell silent while young, used by that loop only
	directs              map[*directLink]struct{}   // device: the access sides connected directly
	directUp, directDown atomic.Int64               // device and access: bytes carried without the relay
}

func (t *Tunnel) update(f func(*Status)) { t.Mu.Lock(); defer t.Mu.Unlock(); f(&t.Status) }

func (t *Tunnel) Snapshot() Status {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	s := t.Status
	s.Expires = map[string]time.Time{}
	for k, v := range t.Status.Expires {
		s.Expires[k] = v
	}
	now := t.g.now()
	switch t.g.Role {
	case "relay":
		s.Spare, s.Extra, s.Unverified = 0, 0, 0
		for _, w := range t.idle {
			switch {
			case w.gone.Load():
			case !t.usable(w, now):
				s.Unverified++
			default:
				s.Spare++
				if w.extra {
					s.Extra++
				}
			}
		}
	case "device":
		s.Spare = len(t.holding)
	case "access":
		s.Warm, s.Unverified = 0, 0
		for _, sb := range t.warm {
			switch {
			case sb.gone.Load():
			case !t.fresh(sb, now):
				s.Unverified++
			default:
				s.Warm++
			}
		}
		s.Spare = s.Warm
		s.RTTms = float64(t.srtt.Microseconds()) / 1000
	}
	s.DirectUp, s.DirectDown = t.directUp.Load(), t.directDown.Load()
	s.Up, s.Down, s.Streams = t.Up.Load()+s.DirectUp, t.Down.Load()+s.DirectDown, t.Streams.Load()
	s.Bytes = s.Up + s.Down
	if t.g.Role == "relay" {
		s.Direct = t.leases
	} else if l := t.direct.Load(); l != nil {
		s.DirectRTTms = float64(l.s.RTT().Microseconds()) / 1000
	}
	if at := t.forwarded.Load(); at != 0 {
		s.LastOK = time.Unix(0, at).UTC()
	}
	// Only the relay sees all three facts. The other two roles report their
	// own half: a path to the relay and, on the device, the target.
	s.Ready = s.Online && s.Spare > 0 && (s.Target == "可达" || t.g.Role == "access")
	return s
}

// fail records an anomaly on the route and mirrors it to the event log.
func (t *Tunnel) fail(code, msg string) {
	t.update(func(s *Status) { s.LastError, s.ErrorCode, s.ErrorAt = msg, code, time.Now().UTC(); s.Retries++ })
	t.g.Log.Add("warn", t.Name, "", code, msg)
}

func (t *Tunnel) note(level, peer, code, msg string) { t.g.Log.Add(level, t.Name, peer, code, msg) }

type Engine struct {
	*Settings
	ByRoute                                         map[string]*Tunnel
	limit, waiting, handshakes, visitors, warmLimit chan struct{}
	knocks                                          knocks
	// ctx ends everything that is idle or still connecting. life additionally
	// ends confirmed business streams. A graceful stop cancels ctx first.
	ctx    context.Context
	Cancel context.CancelFunc
	life   context.Context
	Kill   context.CancelFunc
	wg     sync.WaitGroup
	Epoch  time.Time
	clock  atomic.Int64 // the latest reading of now
	Log    *logs.Journal
	// The supplied policy can only narrow the YAML grants.
	Management *management

	// Device and access: what the relay told us about itself.
	relayBeat atomic.Int64 // relay heartbeat in nanoseconds, 0 while unknown
	relayV2   atomic.Bool
	relaySeen atomic.Bool // a handshake with the relay has completed, so relayV2 says something
	relayInfo atomic.Pointer[wire.Hello]

	pmu   sync.Mutex
	peers map[string]*PeerState
	v2    chan struct{} // closed once the relay is known to speak wb2
	heard chan struct{} // closed when the relay has said what it is, each time anew

	// Relay: the question where a datagram came from is answered on the UDP
	// port beside the listener. See Service.
	reflects bool

	// Device and access: every connection dialled to the relay, so those whose
	// local address has left the machine can be closed at once.
	cmu    sync.Mutex
	dialed map[*tracked]struct{}

	// Relay with a hub: routes registered at run time, beside the configured
	// ones. Adding or removing one never touches another.
	dir   directory
	rmu   sync.RWMutex
	extra map[string]*Tunnel
}

// directory is the run-time register of routes and identities kept by the
// hub. The relay only ever asks it who may use which route; it cannot name a
// destination, which stays fixed in the device's own configuration.
type directory interface {
	// Admits reports whether a certificate belongs to an identity registered
	// for the route, as its device or as one of its access identities. It is
	// given the pin of the certificate and the pin of its key.
	Admits(route, identity, fingerprint, key string, device bool) bool
	// Presence reports whether the route is the one a device says it is there
	// on. Such a route takes a presence connection and nothing else.
	Presence(route string) bool
	// Refusal says why the route carries nothing for the time being: whyPaused
	// or whyQuota, 0 when it does.
	Refusal(route string) byte
	// Streams caps the simultaneous requests of one route, 0 for no cap.
	Streams(route string) int
	// Rate caps the bytes per second of one stream, 0 for the relay's own rate.
	Rate(route string) int64
	// Came tells that a device has connected on the route it says it is there
	// on, from which address, and whether it did so while the relay still held
	// a connection of it. Went tells that it is gone, and why as far as the
	// relay can say. Both are called by the goroutine that serves the
	// connection, and must not keep it waiting.
	Came(route, remote string, again bool)
	Went(route string, why Cause)
}

// tracked is a relay-bound TCP connection that removes itself from the
// engine's set when it is closed.
type tracked struct {
	net.Conn
	g *Engine
}

func (c *tracked) Close() error {
	c.g.cmu.Lock()
	delete(c.g.dialed, c)
	c.g.cmu.Unlock()
	return c.Conn.Close()
}

func (g *Engine) track(c net.Conn) net.Conn {
	t := &tracked{Conn: c, g: g}
	g.cmu.Lock()
	g.dialed[t] = struct{}{}
	g.cmu.Unlock()
	return t
}

// PeerState is what a relay knows about one identity.
type PeerState struct {
	Online   bool // a presence connection is registered
	Conns    int  // authenticated connections of any role
	RTTms    float64
	Version  string
	Platform string
	LastSeen time.Time
	Expires  time.Time
	Since    time.Time // last change of Online
	presence int
}

// present counts one presence connection of an identity in, or with a nil
// greeting out.
func (g *Engine) present(name string, remote *wire.Hello) {
	g.peer(name, func(p *PeerState) {
		if remote != nil {
			if p.presence++; p.presence == 1 {
				p.Online, p.Since = true, time.Now().UTC()
			}
			p.Version, p.Platform = remote.Version, remote.Platform
		} else if p.presence--; p.presence == 0 {
			p.Online, p.RTTms, p.Since = false, 0, time.Now().UTC()
		}
	})
}

func NewEngine(s *Settings) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	life, kill := context.WithCancel(context.Background())
	g := &Engine{
		Settings: s, ByRoute: map[string]*Tunnel{},
		warmLimit: make(chan struct{}, s.Limit), limit: make(chan struct{}, s.Limit),
		waiting: make(chan struct{}, s.Queue), visitors: make(chan struct{}, s.Limit+s.Queue),
		handshakes: make(chan struct{}, min(s.Limit+2*s.Queue+len(s.Routes), 8192)),
		ctx:        ctx, Cancel: cancel, life: life, Kill: kill,
		Epoch: time.Now(), peers: map[string]*PeerState{}, dialed: map[*tracked]struct{}{}, extra: map[string]*Tunnel{},
	}
	for _, r := range s.Routes {
		g.ByRoute[r.Name] = g.newTunnel(r)
	}
	return g
}

func (g *Engine) newTunnel(r Route) *Tunnel {
	t := &Tunnel{Route: r, g: g, grow: make(chan struct{}, 1), pending: map[*claim]struct{}{}, holding: map[net.Conn]int64{},
		news: make(chan struct{}), redial: make(chan struct{}, 1),
		Status: Status{Name: r.Name, Device: r.Device, Access: r.Access, Target: "未知", Expires: map[string]time.Time{}}}
	if g.Role == "access" && g.meeting() {
		// The first local connection may arrive before the first meeting has
		// begun: it waits for that one as it would for one under way.
		t.hope()
	}
	t.gate = newGate(g, t, g.Role == "device")
	t.late.Store(int64(min(g.Pong, time.Second)))
	t.hedge.Store(int64(min(g.Pong, time.Second)))
	return t
}

// Adopt returns the state of a hub route, creating it for the first peer the
// hub has admitted. It is nil once the engine is stopping. A beacon is the
// route of a device's presence: nothing is carried on it, so nothing is tested.
func (g *Engine) Adopt(name string, beacon bool) *Tunnel {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	t := g.extra[name]
	if t == nil && g.ctx.Err() == nil {
		t = g.newTunnel(Route{Name: name})
		t.dynamic, t.Beacon = true, beacon
		g.extra[name] = t
		if g.SelfTest > 0 && !beacon {
			g.wg.Go(func() { g.selfTestLoop(t) })
		}
	}
	return t
}

// Peek returns a route's state without creating it.
func (g *Engine) Peek(name string) *Tunnel {
	if t := g.ByRoute[name]; t != nil {
		return t
	}
	g.rmu.RLock()
	defer g.rmu.RUnlock()
	return g.extra[name]
}

// Forget drops the state of a route the hub has removed and returns it, so
// its final counters can still be read.
func (g *Engine) Forget(name string) *Tunnel {
	g.rmu.Lock()
	t := g.extra[name]
	delete(g.extra, name)
	g.rmu.Unlock()
	if t != nil {
		t.dropped.Store(true)
	}
	return t
}

// Tunnels lists every route this engine currently holds state for.
func (g *Engine) Tunnels() []*Tunnel {
	g.rmu.RLock()
	defer g.rmu.RUnlock()
	out := make([]*Tunnel, 0, len(g.ByRoute)+len(g.extra))
	for _, t := range g.ByRoute {
		out = append(out, t)
	}
	for _, t := range g.extra {
		out = append(out, t)
	}
	return out
}

// halted reports whether a route is switched off: by a rule of the local
// console for a configured route, by the hub for one of its own.
func (g *Engine) halted(t *Tunnel) bool {
	if t.dynamic {
		return g.dir.Refusal(t.Name) != 0
	}
	return g.Management != nil && g.Management.paused(t.Name, t.Device)
}

// now is the engine's monotonic clock in nanoseconds. Liveness bookkeeping
// uses it instead of wall time so a clock step can never strand the pool.
//
// No two readings are the same, and the later one is the larger. The
// bookkeeping orders what happened by them: a slot may be used once it has
// answered after the latest sign of trouble, and a ping is outstanding while
// the time it was sent is not zero. The clock of the system promises neither.
// On Windows it moves with the timer interrupt, every 15.6 ms unless some
// program asked for more often, so a question and its answer over a short
// path read the same value, and whatever happens within that long of the
// start reads zero. A reading the system's clock has not moved past is
// therefore counted one nanosecond on.
func (g *Engine) now() int64 {
	since := time.Since
	if f := clockSource.Load(); f != nil {
		since = *f
	}
	n := int64(since(g.Epoch))
	for {
		last := g.clock.Load()
		if n <= last {
			n = last + 1
		}
		if g.clock.CompareAndSwap(last, n) {
			return n
		}
	}
}

// clockSource replaces time.Since in tests.
var clockSource atomic.Pointer[func(time.Time) time.Duration]

// beat spreads heartbeats over the last tenth of the interval so connections
// registered together do not keep firing together.
func (g *Engine) beat() time.Duration {
	return g.Heartbeat - time.Duration(rand.Int64N(int64(g.Heartbeat)/10+1))
}

// patience is how long a passive side waits for the relay's next ping. A wb2
// relay announces its own heartbeat and beats on a fixed period, so a ping
// that is overdue by twice the "late" interval means the path is gone, and
// the three configurations need not agree. An older relay gets the full pong
// limit on top of this side's own heartbeat setting.
func (t *Tunnel) patience() time.Duration {
	g := t.g
	if d := time.Duration(g.relayBeat.Load()); d > 0 {
		return d + min(g.Pong, 2*time.Duration(t.late.Load()))
	}
	return g.Heartbeat + g.Pong
}

// relink drops the presence connection so that it is registered anew. A wb2
// relay answers a new registration by pinging every idle slot, which is how
// a device that cannot ping learns which of its connections survived.
func (t *Tunnel) relink() {
	t.Mu.Lock()
	c := t.link
	t.Mu.Unlock()
	if c != nil {
		c.Close()
	}
}

// cadence is how often the access side pings its own idle connections: its
// configured heartbeat, or the relay's when that is shorter.
func (g *Engine) cadence() time.Duration {
	d := g.Heartbeat
	if r := time.Duration(g.relayBeat.Load()); r > 0 && r < d {
		d = r
	}
	return d
}

// phase draws where in the heartbeat interval a new idle connection beats.
func (g *Engine) phase() time.Duration {
	return time.Duration(rand.Int64N(int64(g.cadence())) + 1)
}

// sample feeds one measured round trip into the route's estimate, the way
// TCP derives its retransmission timer, and refreshes the two limits built
// on it. late is when an unanswered ping stops being normal. hedge is when an
// unanswered activation gets a second path beside it. Both leave room for
// one lost packet to be retransmitted, so ordinary loss triggers neither.
func (t *Tunnel) sample(rtt time.Duration) {
	g := t.g
	t.Mu.Lock()
	if t.srtt == 0 {
		t.srtt, t.rttvar = rtt, rtt/2
	} else {
		t.rttvar += ((rtt - t.srtt).Abs() - t.rttvar) / 4
		t.srtt += (rtt - t.srtt) / 8
	}
	rto := t.srtt + 4*t.rttvar + 250*time.Millisecond
	t.late.Store(int64(min(g.Pong, max(time.Second, rto))))
	t.hedge.Store(int64(min(g.Pong, max(300*time.Millisecond, rto))))
	ms := float64(rtt.Microseconds()) / 1000
	if t.Status.RTTminMs == 0 || ms < t.Status.RTTminMs {
		t.Status.RTTminMs = ms
	}
	t.Status.Beat = time.Now().UTC()
	t.Mu.Unlock()
}

func (g *Engine) Start() {
	g.wg.Go(g.watch)
	switch g.Role {
	case "relay":
		g.startRelay()
	case "device":
		g.startDevice()
	case "access":
		g.startAccess()
	}
}

func (g *Engine) Stop(grace bool) {
	g.Cancel()
	if !grace {
		g.Kill()
	}
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(g.Drain):
	}
	g.Kill()
	<-done
}

// Active reports the number of confirmed streams still running.
func (g *Engine) Active() (n int) {
	for _, t := range g.Tunnels() {
		t.Mu.Lock()
		n += t.Status.Active
		t.Mu.Unlock()
	}
	return n
}

// knocks counts, for each source, the connections that have not shown a
// certificate yet. The relay has a fixed number of places for those; without
// a share per source one host could take them all and keep everybody out.
type knocks struct {
	mu sync.Mutex
	n  map[string]int
}

// knocksPerSource is how many strangers one source may have at the door at
// once. A handshake takes a fraction of a second, so even an office full of
// computers behind one address stays far below it.
const knocksPerSource = 256

// source names where a connection comes from: its address, or the /64 of an
// IPv6 one. It is empty for addresses that cannot be reached across the
// internet: behind a proxy or a port forward every peer arrives from the same
// one, and counting it would shut them all out together.
func source(a net.Addr) string {
	tcp, ok := a.(*net.TCPAddr)
	if !ok || tcp.IP == nil || tcp.IP.IsLoopback() || tcp.IP.IsPrivate() || tcp.IP.IsLinkLocalUnicast() {
		return ""
	}
	if v4 := tcp.IP.To4(); v4 != nil {
		return v4.String()
	}
	return tcp.IP.Mask(net.CIDRMask(64, 128)).String()
}

func (k *knocks) enter(from string) bool {
	if from == "" {
		return true
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.n == nil {
		k.n = map[string]int{}
	}
	if k.n[from] >= knocksPerSource {
		return false
	}
	k.n[from]++
	return true
}

func (k *knocks) leave(from string) {
	if from == "" {
		return
	}
	k.mu.Lock()
	if k.n[from]--; k.n[from] <= 0 {
		delete(k.n, from)
	}
	k.mu.Unlock()
}

// settled gives back the place a connection held while it was a stranger.
func (g *Engine) settled(from string) {
	release(g.handshakes)
	g.knocks.leave(from)
}

func (g *Engine) Accept(c net.Conn, route string) {
	from := ""
	if g.Role == "relay" {
		from = source(c.RemoteAddr())
	}
	if !acquire(g.handshakes) {
		c.Close()
		g.Log.Add("warn", "", "", "handshake_limit", "同时握手的连接达到上限，新的连接被拒绝")
		return
	}
	if !g.knocks.enter(from) {
		release(g.handshakes)
		c.Close()
		g.Log.Add("warn", "", "", "source_limit", "同一来源尚未完成握手的连接过多，新的连接被拒绝")
		return
	}
	tune(c, g.KeepAlive)
	g.wg.Go(func() {
		defer c.Close()
		if g.Role == "relay" {
			cancel := context.AfterFunc(g.life, func() { c.Close() })
			defer cancel()
			g.incoming(c, from)
			return
		}
		defer g.settled(from)
		g.serveLocal(g.ByRoute[route], c)
	})
}

func (g *Engine) backoff(attempt int) time.Duration {
	d := min(g.RetryMin*2, g.RetryMax)
	for i := 0; i < attempt && d < g.RetryMax; i++ {
		d = min(g.RetryMax, d*2)
	}
	lo := max(d/2, g.RetryMin)
	return lo + time.Duration(rand.Int64N(int64(d-lo)+1))
}

// pause waits for d or until the engine stops, and reports whether it may go on.
func (g *Engine) pause(d time.Duration) bool {
	if d <= 0 {
		return g.ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-g.ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// addressSource replaces net.InterfaceAddrs in tests.
var addressSource atomic.Pointer[func() ([]net.Addr, error)]

// localIPs lists the addresses currently assigned to this machine.
func localIPs() (set map[string]bool, key string) {
	source := net.InterfaceAddrs
	if f := addressSource.Load(); f != nil {
		source = *f
	}
	addrs, e := source()
	if e != nil {
		return nil, ""
	}
	set = map[string]bool{}
	list := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			ip := n.IP.String()
			if !set[ip] {
				set[ip] = true
				list = append(list, ip)
			}
		}
	}
	slices.Sort(list)
	return set, strings.Join(list, ",")
}

// watch notices two events that no heartbeat reports in time.
//
// The machine was suspended: wall time moved on while the monotonic clock,
// and with it every timer and deadline, stood still. Connections that looked
// healthy before the pause are re-verified at once.
//
// The machine's addresses changed, as when a laptop moves between networks.
// A connection whose local address is gone cannot carry another byte, so it
// is closed now. That ends its stream immediately and lets the application
// reconnect, instead of leaving it to find out by its own timeout.
func (g *Engine) watch() {
	const step = time.Second
	tick := time.NewTicker(step)
	defer tick.Stop()
	mono := time.Now()
	wall := mono.Round(0)
	_, known := localIPs()
	// Streams whose peer has gone silent are looked for a few times within
	// the budget they are given.
	every, swept := max(g.KeepAlive/6, step), mono
	for {
		select {
		case <-g.ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if seesStranded && g.KeepAlive > 0 && now.Sub(swept) >= every {
			swept = now
			g.sweep()
		}
		gap := now.Round(0).Sub(wall) - now.Sub(mono)
		mono, wall = now, now.Round(0)
		set, key := localIPs()
		switch {
		case set != nil && key != known:
			known = key
			g.networkChanged(set)
		case gap > 5*time.Second:
			g.Log.Add("info", "", "", "resumed", "检测到系统休眠后恢复，立即复核全部空闲连接")
			g.reverify()
		}
	}
}

// routeSource replaces the route lookup in tests.
var routeSource atomic.Pointer[func(*net.TCPAddr) net.IP]

// leavesFrom is the address a packet to there would leave this machine from
// right now, nil when there is no way. It is a route lookup and sends nothing.
func leavesFrom(there *net.TCPAddr) net.IP {
	if f := routeSource.Load(); f != nil {
		return (*f)(there)
	}
	c, e := net.DialUDP("udp", nil, &net.UDPAddr{IP: there.IP, Port: there.Port, Zone: there.Zone})
	if e != nil {
		return nil
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP
	}
	return nil
}

// rerouted reports whether a connection to the relay that is made now would
// leave from another address than one that is held: the way there has
// changed, and what is held may lead nowhere although its own address is
// still on this machine. A VPN that takes over all traffic does that, and a
// cable that is plugged in beside the wireless.
func (g *Engine) rerouted() bool {
	type way struct{ from, to *net.TCPAddr }
	var held []way
	g.cmu.Lock()
	for c := range g.dialed {
		from, ok := c.LocalAddr().(*net.TCPAddr)
		to, also := c.RemoteAddr().(*net.TCPAddr)
		if ok && also {
			held = append(held, way{from, to})
		}
	}
	g.cmu.Unlock()
	now := map[string]net.IP{}
	for _, w := range held {
		from, asked := now[w.to.IP.String()]
		if !asked {
			from = leavesFrom(w.to)
			now[w.to.IP.String()] = from
		}
		if !from.Equal(w.from.IP) {
			return true
		}
	}
	return false
}

// networkChanged closes every relay-bound connection whose local address has
// left the machine and re-verifies the rest.
//
// Most changes have nothing to do with the way to the relay: a container that
// starts or stops and brings an interface with it, a VPN beside the way, an
// address that is renewed elsewhere. On a machine that runs containers they
// come every few seconds. Then nothing that is held is given up: registering
// anew each time would show the device as gone and back again to whoever
// looks, for no reason at all. What waits for the network to come back is
// still told to try now.
func (g *Engine) networkChanged(present map[string]bool) {
	var gone []*tracked
	g.cmu.Lock()
	for c := range g.dialed {
		if a, ok := c.LocalAddr().(*net.TCPAddr); ok && !present[a.IP.String()] {
			gone = append(gone, c)
		}
	}
	g.cmu.Unlock()
	for _, c := range gone {
		_ = c.Close()
	}
	if g.Role != "relay" && len(gone) == 0 && !g.rerouted() {
		g.Log.Add("debug", "", "", "network_beside", "本机的网络地址有变化，到中继的路没有变，连接保持原样")
		g.recheck(false)
		return
	}
	g.Log.Add("info", "", "", "network_changed", fmt.Sprintf("本机网络地址发生变化，已关闭 %d 条源地址失效的连接并复核其余连接", len(gone)))
	g.reverify()
}

// reverify distrusts every idle connection until it proves itself again.
func (g *Engine) reverify() { g.recheck(true) }

// recheck does what a change of the network calls for. With anew, the
// presence connections are given up to be registered again, which is how a
// device learns which of its connections are still alive; without, they are
// left alone, and only what costs nothing is done.
func (g *Engine) recheck(anew bool) {
	for _, t := range g.Tunnels() {
		switch g.Role {
		case "relay":
			t.suspectAll(false)
		case "access":
			t.doubtWarm()
			if anew {
				t.relink()
			}
			t.gate.kick()
			t.remeet()
		default:
			if anew {
				t.relink()
			}
			t.gate.kick()
		}
	}
}

func (g *Engine) peer(name string, f func(*PeerState)) {
	g.pmu.Lock()
	defer g.pmu.Unlock()
	p := g.peers[name]
	if p == nil {
		p = &PeerState{}
		g.peers[name] = p
	}
	f(p)
	if p.Conns <= 0 && p.presence <= 0 {
		delete(g.peers, name)
	}
}
