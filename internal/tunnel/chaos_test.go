package tunnel

import (
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// chaos is a TCP proxy that fails the way real paths do. It works above the
// kernel: both ends still see their bytes acknowledged, so it exercises the
// application's own liveness logic. Kernel-level loss and delay are covered by
// the netem lab under bench/.
type chaos struct {
	l      net.Listener
	target string

	mu      sync.Mutex
	links   map[*link]struct{}
	hole    bool          // silently drop everything, on old and new connections
	stalled chan struct{} // non-nil while forwarding is paused without loss
	lag     time.Duration
	dials   atomic.Int64
	closed  bool
	queue   chan struct{} // non-nil while new connections are accepted but not served
}

type link struct {
	a, b net.Conn
	dead atomic.Bool                   // bytes are dropped and closes are not forwarded
	held atomic.Pointer[chan struct{}] // bytes towards the relay wait here, none is lost
}

func newChaos(t *testing.T, target string) *chaos {
	t.Helper()
	c := &chaos{l: listener(t), target: target, links: map[*link]struct{}{}}
	t.Cleanup(c.close)
	go c.accept()
	return c
}

func (c *chaos) addr() string { return c.l.Addr().String() }

func (c *chaos) accept() {
	for {
		a, e := c.l.Accept()
		if e != nil {
			return
		}
		c.dials.Add(1)
		go c.serve(a)
	}
}

func (c *chaos) serve(a net.Conn) {
	c.mu.Lock()
	queue := c.queue
	c.mu.Unlock()
	if queue != nil {
		<-queue
	}
	b, e := net.DialTimeout("tcp", c.target, 2*time.Second)
	if e != nil {
		a.Close()
		return
	}
	lk := &link{a: a, b: b}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		a.Close()
		b.Close()
		return
	}
	lk.dead.Store(c.hole)
	c.links[lk] = struct{}{}
	c.mu.Unlock()
	go c.pump(lk, a, b)
	c.pump(lk, b, a)
}

func (c *chaos) pause() (time.Duration, bool) {
	c.mu.Lock()
	wait, lag, hole := c.stalled, c.lag, c.hole
	c.mu.Unlock()
	if wait != nil {
		<-wait
	}
	return lag, hole
}

func (c *chaos) pump(lk *link, dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, e := src.Read(buf)
		if n > 0 {
			lag, hole := c.pause()
			if ch := lk.held.Load(); ch != nil && dst == lk.b {
				<-*ch
			}
			if hole {
				lk.dead.Store(true)
			}
			if !lk.dead.Load() {
				if lag > 0 {
					time.Sleep(lag)
				}
				if _, we := dst.Write(buf[:n]); we != nil {
					e = we
				}
			}
		}
		if e != nil {
			if lk.dead.Load() {
				return // a dead path delivers no FIN either
			}
			c.pause()
			if e == io.EOF {
				dst.(*net.TCPConn).CloseWrite()
			} else {
				dst.Close()
			}
			return
		}
	}
}

// blackhole silently drops every byte from now on. Connections caught in it
// stay dead after heal, as flows do behind a rebound NAT or a per-flow drop.
func (c *chaos) blackhole() {
	c.mu.Lock()
	c.hole = true
	for lk := range c.links {
		lk.dead.Store(true)
	}
	c.mu.Unlock()
}

// freeze kills the existing connections silently and lets new ones through.
func (c *chaos) freeze() {
	c.mu.Lock()
	for lk := range c.links {
		lk.dead.Store(true)
	}
	c.mu.Unlock()
}

// backlog holds back, without loss, what the existing connections send towards
// the relay, while new connections pass. That is a path which has just come
// back: old flows still sit out their retransmission backoff when a new one
// already gets through. The returned function lets the held bytes go.
func (c *chaos) backlog() (release func()) {
	ch := make(chan struct{})
	c.mu.Lock()
	for lk := range c.links {
		lk.held.Store(&ch)
	}
	c.mu.Unlock()
	return sync.OnceFunc(func() { close(ch) })
}

// queueDials leaves new connections waiting until the returned function runs.
func (c *chaos) queueDials() (release func()) {
	ch := make(chan struct{})
	c.mu.Lock()
	c.queue = ch
	c.mu.Unlock()
	return sync.OnceFunc(func() {
		c.mu.Lock()
		c.queue = nil
		c.mu.Unlock()
		close(ch)
	})
}

func (c *chaos) heal() {
	c.mu.Lock()
	c.hole = false
	c.mu.Unlock()
}

// stall pauses forwarding without losing a byte, as a short outage does that
// TCP retransmission later repairs. resume lets everything through again.
func (c *chaos) stall() {
	c.mu.Lock()
	if c.stalled == nil {
		c.stalled = make(chan struct{})
	}
	c.mu.Unlock()
}

func (c *chaos) resume() {
	c.mu.Lock()
	if c.stalled != nil {
		close(c.stalled)
		c.stalled = nil
	}
	c.mu.Unlock()
}

func (c *chaos) delay(d time.Duration) {
	c.mu.Lock()
	c.lag = d
	c.mu.Unlock()
}

// sever closes every existing connection, orderly or with a reset.
func (c *chaos) sever(reset bool) {
	c.mu.Lock()
	links := c.links
	c.links = map[*link]struct{}{}
	c.mu.Unlock()
	for lk := range links {
		for _, conn := range []net.Conn{lk.a, lk.b} {
			if reset {
				conn.(*net.TCPConn).SetLinger(0)
			}
			conn.Close()
		}
	}
}

func (c *chaos) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.l.Close()
	c.resume()
	c.sever(true)
}

// ledger is a target that records every payload it was handed, so a test can
// prove that nothing was delivered twice.
type ledger struct {
	mu      sync.Mutex
	seen    map[string]int
	conns   atomic.Int64
	silence atomic.Bool // accept and read, never answer or close
}

func (g *ledger) serve(l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		g.conns.Add(1)
		go func() {
			defer c.Close()
			b, _ := io.ReadAll(c)
			if len(b) > 0 {
				g.mu.Lock()
				g.seen[string(b)]++
				g.mu.Unlock()
			}
			if g.silence.Load() {
				time.Sleep(time.Minute)
				return
			}
			c.Write(b)
		}()
	}
}

func (g *ledger) deliveries(id string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.seen[id]
}

func (g *ledger) duplicates() (ids []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, n := range g.seen {
		if n > 1 {
			ids = append(ids, fmt.Sprintf("%s×%d", id, n))
		}
	}
	return ids
}

// world is a three-role lab whose device and access paths to the relay run
// through chaos proxies and whose target is a ledger.
type world struct {
	*lab
	dev, acc *chaos
	book     *ledger
	target   net.Listener
}

// stage builds a world. tune adjusts each role's configuration after the fast
// test defaults have been applied.
func stage(t *testing.T, tune func(role string, c *Config)) *world {
	t.Helper()
	relay, admin, local, target := listener(t), listener(t), listener(t), listener(t)
	w := &world{book: &ledger{seen: map[string]int{}}, target: target}
	w.lab = &lab{Options: Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: relay.Addr().String(), Listen: relay.Addr().String(), Target: target.Addr().String(), Local: local.Addr().String(), Admin: admin.Addr().String(), Route: "orca"}, echo: target}
	go w.book.serve(target)
	must(t, Initialize(w.Options))
	w.dev, w.acc = newChaos(t, w.Server), newChaos(t, w.Server)
	for _, role := range []string{"device", "access", "relay"} {
		p := w.path(role)
		c := loadTest(t, p).Config
		c.Pool, c.BurstPool, c.Limit, c.Queue = 4, 0, 64, 24
		c.Heartbeat, c.Pong = 3*time.Second, 2*time.Second
		c.Handshake, c.Dial, c.Wait, c.Drain = 2*time.Second, time.Second, 4*time.Second, 250*time.Millisecond
		c.RetryMin, c.RetryMax = 100*time.Millisecond, 400*time.Millisecond
		c.SelfTest = 0
		// The faults are put on the way through the relay, and that is the
		// way these tests are about.
		c.Direct = "off"
		switch role {
		case "device":
			c.Server = w.dev.addr()
		case "access":
			c.Server = w.acc.addr()
		}
		if tune != nil {
			tune(role, &c)
		}
		writeTest(t, p, c)
	}
	relay.Close()
	admin.Close()
	local.Close()
	t.Cleanup(func() {
		for _, s := range []*Service{w.access, w.device, w.relay} {
			if s != nil {
				s.Close()
			}
		}
		target.Close()
	})
	w.relay = launch(t, w.path("relay"))
	w.device = launch(t, w.path("device"))
	w.access = launch(t, w.path("access"))
	eventually(t, func() bool { s := w.status(); return s.Ready && s.Spare == 4 && s.Warm == 4 })
	return w
}

var requestID atomic.Int64

// ask sends one uniquely identified request through the access port and
// returns the identifier and whether the exact echo came back.
func (w *world) ask() (string, error) {
	id := fmt.Sprintf("request-%08d", requestID.Add(1))
	return id, call(w.Local, []byte(id))
}

// hammer issues requests back to back for the given time and returns every
// outcome in order.
type outcome struct {
	id   string
	at   time.Duration
	took time.Duration
	err  error
}

func (w *world) hammer(d, gap time.Duration) (out []outcome) {
	start := time.Now()
	for time.Since(start) < d {
		begin := time.Now()
		id, e := w.ask()
		out = append(out, outcome{id, begin.Sub(start), time.Since(begin), e})
		time.Sleep(gap)
	}
	return out
}

// audit checks the invariant every scenario must keep: a payload reaches the
// target at most once, and a request that succeeded reached it exactly once.
func (w *world) audit(t *testing.T, out []outcome) {
	t.Helper()
	if dup := w.book.duplicates(); len(dup) > 0 {
		t.Fatalf("业务数据被重复投递：%v", dup)
	}
	for _, o := range out {
		if n := w.book.deliveries(o.id); o.err == nil && n != 1 {
			t.Fatalf("%s 成功返回但目标收到 %d 次", o.id, n)
		}
	}
}

func failures(out []outcome) (n int, first error) {
	for _, o := range out {
		if o.err != nil {
			if n++; first == nil {
				first = fmt.Errorf("%s 在 %v 失败（耗时 %v）：%w", o.id, o.at.Round(time.Millisecond), o.took.Round(time.Millisecond), o.err)
			}
		}
	}
	return n, first
}
