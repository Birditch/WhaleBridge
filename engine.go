package main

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
}

// Probe is the outcome of the latest end-to-end dial through a device slot.
type Probe struct {
	State string // ok, fail, or empty when never tried
	At    time.Time
	Ms    float64
	Error string
}

type tunnel struct {
	Route
	g       *engine
	dynamic bool         // registered with the hub at run time: who may use it is asked there
	beacon  bool         // the route a hub device says it is there on: it carries no stream
	rate    atomic.Int64 // bytes per second one stream may move, 0 for the engine's own rate
	dropped atomic.Bool  // the hub removed the route; nothing can reach this state any more
	mu      sync.Mutex
	status  Status

	// Hot-path counters, updated without the route lock.
	up, down  atomic.Int64
	forwarded atomic.Int64 // unix nanoseconds of the latest forwarded business byte
	streams   atomic.Int64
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
	doubt        int64                  // engine clock; warm connections verified earlier are not used
	srtt, rttvar time.Duration          // smoothed round trip to the relay, as TCP estimates it
	late, hedge  atomic.Int64           // derived from the estimate, see sample
	holding      map[net.Conn]time.Time // device: idle slots and when each last heard the relay, its welcome or a ping
	hailed       time.Time              // device: when it last asked to register presence, used by keepMonitor only
	link         net.Conn               // device and access: the current presence connection
	reached      atomic.Int64           // device: engine clock of the latest successful target dial
}

func (t *tunnel) update(f func(*Status)) { t.mu.Lock(); defer t.mu.Unlock(); f(&t.status) }

func (t *tunnel) snapshot() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.status
	s.Expires = map[string]time.Time{}
	for k, v := range t.status.Expires {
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
	s.Up, s.Down, s.Streams = t.up.Load(), t.down.Load(), t.streams.Load()
	s.Bytes = s.Up + s.Down
	if at := t.forwarded.Load(); at != 0 {
		s.LastOK = time.Unix(0, at).UTC()
	}
	// Only the relay sees all three facts. The other two roles report their
	// own half: a path to the relay and, on the device, the target.
	s.Ready = s.Online && s.Spare > 0 && (s.Target == "可达" || t.g.Role == "access")
	return s
}

// fail records an anomaly on the route and mirrors it to the event log.
func (t *tunnel) fail(code, msg string) {
	t.update(func(s *Status) { s.LastError, s.ErrorCode, s.ErrorAt = msg, code, time.Now().UTC(); s.Retries++ })
	t.g.log.add("warn", t.Name, "", code, msg)
}

func (t *tunnel) note(level, peer, code, msg string) { t.g.log.add(level, t.Name, peer, code, msg) }

type engine struct {
	*settings
	routes                                          map[string]*tunnel
	limit, waiting, handshakes, visitors, warmLimit chan struct{}
	knocks                                          knocks
	// ctx ends everything that is idle or still connecting. life additionally
	// ends confirmed business streams. A graceful stop cancels ctx first.
	ctx    context.Context
	cancel context.CancelFunc
	life   context.Context
	kill   context.CancelFunc
	wg     sync.WaitGroup
	epoch  time.Time
	log    *journal
	// The supplied policy can only narrow the YAML grants.
	management *management

	// Device and access: what the relay told us about itself.
	relayBeat atomic.Int64 // relay heartbeat in nanoseconds, 0 while unknown
	relayV2   atomic.Bool
	relaySeen atomic.Bool // a handshake with the relay has completed, so relayV2 says something
	relayInfo atomic.Pointer[hello]

	pmu   sync.Mutex
	peers map[string]*PeerState
	v2    chan struct{} // closed once the relay is known to speak wb2

	// Device and access: every connection dialled to the relay, so those whose
	// local address has left the machine can be closed at once.
	cmu    sync.Mutex
	dialed map[*tracked]struct{}

	// Relay with a hub: routes registered at run time, beside the configured
	// ones. Adding or removing one never touches another.
	dir   directory
	rmu   sync.RWMutex
	extra map[string]*tunnel
}

// directory is the run-time register of routes and identities kept by the
// hub. The relay only ever asks it who may use which route; it cannot name a
// destination, which stays fixed in the device's own configuration.
type directory interface {
	// admits reports whether a certificate belongs to an identity registered
	// for the route, as its device or as one of its access identities. It is
	// given the pin of the certificate and the pin of its key.
	admits(route, identity, fingerprint, key string, device bool) bool
	// presence reports whether the route is the one a device says it is there
	// on. Such a route takes a presence connection and nothing else.
	presence(route string) bool
	// refusal says why the route carries nothing for the time being: whyPaused
	// or whyQuota, 0 when it does.
	refusal(route string) byte
	// streams caps the simultaneous requests of one route, 0 for no cap.
	streams(route string) int
	// rate caps the bytes per second of one stream, 0 for the relay's own rate.
	rate(route string) int64
}

// tracked is a relay-bound TCP connection that removes itself from the
// engine's set when it is closed.
type tracked struct {
	net.Conn
	g *engine
}

func (c *tracked) Close() error {
	c.g.cmu.Lock()
	delete(c.g.dialed, c)
	c.g.cmu.Unlock()
	return c.Conn.Close()
}

func (g *engine) track(c net.Conn) net.Conn {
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
func (g *engine) present(name string, remote *hello) {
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

func newEngine(s *settings) *engine {
	ctx, cancel := context.WithCancel(context.Background())
	life, kill := context.WithCancel(context.Background())
	g := &engine{
		settings: s, routes: map[string]*tunnel{},
		warmLimit: make(chan struct{}, s.Limit), limit: make(chan struct{}, s.Limit),
		waiting: make(chan struct{}, s.Queue), visitors: make(chan struct{}, s.Limit+s.Queue),
		handshakes: make(chan struct{}, min(s.Limit+2*s.Queue+len(s.Routes), 8192)),
		ctx:        ctx, cancel: cancel, life: life, kill: kill,
		epoch: time.Now(), peers: map[string]*PeerState{}, dialed: map[*tracked]struct{}{}, extra: map[string]*tunnel{},
	}
	for _, r := range s.Routes {
		g.routes[r.Name] = g.newTunnel(r)
	}
	return g
}

func (g *engine) newTunnel(r Route) *tunnel {
	t := &tunnel{Route: r, g: g, grow: make(chan struct{}, 1), pending: map[*claim]struct{}{}, holding: map[net.Conn]time.Time{},
		status: Status{Name: r.Name, Device: r.Device, Access: r.Access, Target: "未知", Expires: map[string]time.Time{}}}
	t.gate = newGate(g, t, g.Role == "device")
	t.late.Store(int64(min(g.Pong, time.Second)))
	t.hedge.Store(int64(min(g.Pong, time.Second)))
	return t
}

// adopt returns the state of a hub route, creating it for the first peer the
// hub has admitted. It is nil once the engine is stopping. A beacon is the
// route of a device's presence: nothing is carried on it, so nothing is tested.
func (g *engine) adopt(name string, beacon bool) *tunnel {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	t := g.extra[name]
	if t == nil && g.ctx.Err() == nil {
		t = g.newTunnel(Route{Name: name})
		t.dynamic, t.beacon = true, beacon
		g.extra[name] = t
		if g.SelfTest > 0 && !beacon {
			g.wg.Go(func() { g.selfTestLoop(t) })
		}
	}
	return t
}

// peek returns a route's state without creating it.
func (g *engine) peek(name string) *tunnel {
	if t := g.routes[name]; t != nil {
		return t
	}
	g.rmu.RLock()
	defer g.rmu.RUnlock()
	return g.extra[name]
}

// forget drops the state of a route the hub has removed and returns it, so
// its final counters can still be read.
func (g *engine) forget(name string) *tunnel {
	g.rmu.Lock()
	t := g.extra[name]
	delete(g.extra, name)
	g.rmu.Unlock()
	if t != nil {
		t.dropped.Store(true)
	}
	return t
}

// tunnels lists every route this engine currently holds state for.
func (g *engine) tunnels() []*tunnel {
	g.rmu.RLock()
	defer g.rmu.RUnlock()
	out := make([]*tunnel, 0, len(g.routes)+len(g.extra))
	for _, t := range g.routes {
		out = append(out, t)
	}
	for _, t := range g.extra {
		out = append(out, t)
	}
	return out
}

// halted reports whether a route is switched off: by a rule of the local
// console for a configured route, by the hub for one of its own.
func (g *engine) halted(t *tunnel) bool {
	if t.dynamic {
		return g.dir.refusal(t.Name) != 0
	}
	return g.management != nil && g.management.paused(t.Name, t.Device)
}

// now is the engine's monotonic clock in nanoseconds. Liveness bookkeeping
// uses it instead of wall time so a clock step can never strand the pool.
func (g *engine) now() int64 { return int64(time.Since(g.epoch)) }

// beat spreads heartbeats over the last tenth of the interval so connections
// registered together do not keep firing together.
func (g *engine) beat() time.Duration {
	return g.Heartbeat - time.Duration(rand.Int64N(int64(g.Heartbeat)/10+1))
}

// patience is how long a passive side waits for the relay's next ping. A wb2
// relay announces its own heartbeat and beats on a fixed period, so a ping
// that is overdue by twice the "late" interval means the path is gone, and
// the three configurations need not agree. An older relay gets the full pong
// limit on top of this side's own heartbeat setting.
func (t *tunnel) patience() time.Duration {
	g := t.g
	if d := time.Duration(g.relayBeat.Load()); d > 0 {
		return d + min(g.Pong, 2*time.Duration(t.late.Load()))
	}
	return g.Heartbeat + g.Pong
}

// relink drops the presence connection so that it is registered anew. A wb2
// relay answers a new registration by pinging every idle slot, which is how
// a device that cannot ping learns which of its connections survived.
func (t *tunnel) relink() {
	t.mu.Lock()
	c := t.link
	t.mu.Unlock()
	if c != nil {
		c.Close()
	}
}

// cadence is how often the access side pings its own idle connections: its
// configured heartbeat, or the relay's when that is shorter.
func (g *engine) cadence() time.Duration {
	d := g.Heartbeat
	if r := time.Duration(g.relayBeat.Load()); r > 0 && r < d {
		d = r
	}
	return d
}

// phase draws where in the heartbeat interval a new idle connection beats.
func (g *engine) phase() time.Duration {
	return time.Duration(rand.Int64N(int64(g.cadence())) + 1)
}

// sample feeds one measured round trip into the route's estimate, the way
// TCP derives its retransmission timer, and refreshes the two limits built
// on it. late is when an unanswered ping stops being normal. hedge is when an
// unanswered activation gets a second path beside it. Both leave room for
// one lost packet to be retransmitted, so ordinary loss triggers neither.
func (t *tunnel) sample(rtt time.Duration) {
	g := t.g
	t.mu.Lock()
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
	if t.status.RTTminMs == 0 || ms < t.status.RTTminMs {
		t.status.RTTminMs = ms
	}
	t.status.Beat = time.Now().UTC()
	t.mu.Unlock()
}

func (g *engine) start() {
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

func (g *engine) stop(grace bool) {
	g.cancel()
	if !grace {
		g.kill()
	}
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(g.Drain):
	}
	g.kill()
	<-done
}

// active reports the number of confirmed streams still running.
func (g *engine) active() (n int) {
	for _, t := range g.tunnels() {
		t.mu.Lock()
		n += t.status.Active
		t.mu.Unlock()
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
func (g *engine) settled(from string) {
	release(g.handshakes)
	g.knocks.leave(from)
}

func (g *engine) accept(c net.Conn, route string) {
	from := ""
	if g.Role == "relay" {
		from = source(c.RemoteAddr())
	}
	if !acquire(g.handshakes) {
		c.Close()
		g.log.add("warn", "", "", "handshake_limit", "同时握手的连接达到上限，新的连接被拒绝")
		return
	}
	if !g.knocks.enter(from) {
		release(g.handshakes)
		c.Close()
		g.log.add("warn", "", "", "source_limit", "同一来源尚未完成握手的连接过多，新的连接被拒绝")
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
		g.serveLocal(g.routes[route], c)
	})
}

func (g *engine) backoff(attempt int) time.Duration {
	d := min(g.RetryMin*2, g.RetryMax)
	for i := 0; i < attempt && d < g.RetryMax; i++ {
		d = min(g.RetryMax, d*2)
	}
	lo := max(d/2, g.RetryMin)
	return lo + time.Duration(rand.Int64N(int64(d-lo)+1))
}

// pause waits for d or until the engine stops, and reports whether it may go on.
func (g *engine) pause(d time.Duration) bool {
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
func (g *engine) watch() {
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
			g.log.add("info", "", "", "resumed", "检测到系统休眠后恢复，立即复核全部空闲连接")
			g.reverify()
		}
	}
}

// networkChanged closes every relay-bound connection whose local address has
// left the machine and re-verifies the rest.
func (g *engine) networkChanged(present map[string]bool) {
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
	g.log.add("info", "", "", "network_changed", fmt.Sprintf("本机网络地址发生变化，已关闭 %d 条源地址失效的连接并复核其余连接", len(gone)))
	g.reverify()
}

// reverify distrusts every idle connection until it proves itself again.
func (g *engine) reverify() {
	for _, t := range g.tunnels() {
		switch g.Role {
		case "relay":
			t.suspectAll(false)
		case "access":
			t.doubtWarm()
			t.relink()
			t.gate.kick()
		default:
			t.relink()
			t.gate.kick()
		}
	}
}

func (g *engine) peer(name string, f func(*PeerState)) {
	g.pmu.Lock()
	defer g.pmu.Unlock()
	p := g.peers[name]
	if p == nil {
		p = &PeerState{}
		g.peers[name] = p
	}
	f(p)
}

func (g *engine) peerStates() map[string]PeerState {
	g.pmu.Lock()
	defer g.pmu.Unlock()
	out := make(map[string]PeerState, len(g.peers))
	for k, v := range g.peers {
		out[k] = *v
	}
	return out
}
