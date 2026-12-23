package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"time"
)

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
}
type tunnel struct {
	Route
	mu                             sync.Mutex
	status                         Status
	requests                       chan request
	warm                           chan *tls.Conn
	grow                           chan struct{}
	claims                         int
	lastClaim, window, expandUntil time.Time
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
	s.Ready = s.Online && s.Target == "可达" && s.Spare > 0
	return s
}
func (t *tunnel) fail(msg string) {
	t.update(func(s *Status) { s.LastError = msg; s.ErrorAt = time.Now().UTC(); s.Retries++ })
}

type request struct {
	probe   bool
	visitor net.Conn
	done    chan struct{}
}

type engine struct {
	*settings
	routes                                          map[string]*tunnel
	limit, waiting, handshakes, visitors, warmLimit chan struct{}
	ctx                                             context.Context
	cancel                                          context.CancelFunc
	life                                            context.Context
	kill                                            context.CancelFunc
	wg                                              sync.WaitGroup
	// The supplied policy can only narrow the YAML grants.
	management *management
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
	}
	for _, r := range s.Routes {
		g.routes[r.Name] = &tunnel{Route: r, requests: make(chan request), warm: make(chan *tls.Conn), grow: make(chan struct{}, 1), status: Status{Name: r.Name, Device: r.Device, Access: r.Access, Target: "未知", Expires: map[string]time.Time{}}}
	}
	return g
}
func (g *engine) start() {
	if g.Role == "access" {
		for _, t := range g.routes {
			for range min(g.Pool, g.Limit/len(g.routes)) {
				g.wg.Go(func() { g.keepAccess(t) })
			}
		}
	}
	if g.Role != "device" {
		return
	}
	for _, t := range g.routes {
		g.wg.Go(func() { g.monitor(t) })
		g.wg.Go(func() { g.pool(t, 'D', g.Pool) })
		if n := g.extraSlots(); n > 0 {
			g.wg.Go(func() { g.pool(t, 'B', n) })
		}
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
func (g *engine) accept(c net.Conn, route string) {
	if !acquire(g.handshakes) {
		c.Close()
		return
	}
	g.wg.Go(func() {
		defer c.Close()
		cancel := context.AfterFunc(g.life, func() { c.Close() })
		defer cancel()
		if g.Role == "relay" {
			g.incoming(c)
			return
		}
		defer release(g.handshakes)
		if !acquire(g.limit) {
			return
		}
		defer release(g.limit)
		t := g.routes[route]
		remote := g.openAccess(t)
		if remote == nil {
			t.fail("中继连接或认证失败")
			return
		}
		defer remote.Close()
		end := context.AfterFunc(g.life, func() { remote.NetConn().Close() })
		defer end()
		timeout(remote, g.Wait+g.Dial+g.Handshake)
		if ok, e := one(remote); e != nil || ok != '+' {
			t.fail("未获授权、通道繁忙或目标不可达")
			return
		}
		g.pipe(t, remote, c)
	})
}
func (g *engine) pipe(t *tunnel, a, b net.Conn) {
	clearDeadline(a)
	clearDeadline(b)
	t.update(func(s *Status) { s.Active++ })
	defer t.update(func(s *Status) { s.Active-- })
	count := func(n int64) {}
	if stream, ok := a.(*openingStream); ok {
		count = stream.count
	}
	err := bridge(g.life, a, b, g.Config, count)
	if err != nil {
		t.fail("数据连接关闭或空闲超时")
	}
}

// WB1 preface contains a role byte and a length-prefixed route ID. No host,
// port, application credential or payload is accepted by the control plane.
func (g *engine) connect(t *tunnel, role byte) (*tls.Conn, error) {
	raw, e := (&net.Dialer{Timeout: g.Dial}).DialContext(g.ctx, "tcp", g.Server)
	if e != nil {
		return nil, e
	}
	c := tls.Client(raw, g.tls)
	stop := context.AfterFunc(g.life, func() { raw.Close() })
	defer stop()
	timeout(c, g.Handshake)
	if e = c.HandshakeContext(g.ctx); e == nil {
		_, e = c.Write(append([]byte{'W', 'B', 1, role, byte(len(t.Name))}, t.Name...))
	}
	if e != nil {
		raw.Close()
		return nil, e
	}
	return c, nil
}
func (g *engine) incoming(raw net.Conn) {
	holding := true
	defer func() {
		if holding {
			release(g.handshakes)
		}
	}()
	c := tls.Server(raw, g.tls)
	timeout(c, g.Handshake)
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
	t := g.routes[string(id)]
	if t == nil {
		return
	}
	state := c.ConnectionState()
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return
	}
	cert := state.PeerCertificates[0]
	if time.Now().After(cert.NotAfter) || time.Now().After(g.leaf.NotAfter) {
		return
	}
	name := cert.Subject.CommonName
	kind := header[3]
	if !slices.Contains(g.Pins[name], pin(cert)) {
		return
	}
	if kind == 'A' || kind == 'W' || kind == 'T' {
		if !slices.Contains(t.Access, name) {
			return
		}
	} else if (kind != 'D' && kind != 'B' && kind != 'M') || name != t.Device {
		return
	}
	if !g.management.enter(raw, peer{t.Name, name, kind == 'A' || kind == 'T'}) {
		return
	}
	defer g.management.leave(raw)
	t.update(func(s *Status) {
		s.Expires[name] = cert.NotAfter
		if state.DidResume {
			s.Resumed++
		}
	})
	expiry := time.AfterFunc(min(time.Until(cert.NotAfter), time.Until(g.leaf.NotAfter)), func() { raw.Close() })
	defer expiry.Stop()
	release(g.handshakes)
	holding = false
	if kind == 'W' {
		if !g.standby(t, c) {
			return
		}
		kind = 'A'
	}
	switch kind {
	case 'M':
		g.receiveStatus(t, c)
	case 'D', 'B':
		if !acquire(g.limit) {
			t.fail("设备连接达到上限")
			return
		}
		defer release(g.limit)
		g.serveWorker(t, c, kind == 'B')
	case 'A', 'T':
		if !acquire(g.visitors) {
			t.fail("接入达到上限")
			return
		}
		defer release(g.visitors)
		if !acquire(g.waiting) {
			t.fail("等待队列已满")
			return
		}
		t.update(func(s *Status) { s.Waiting++ })
		req := request{visitor: c, done: make(chan struct{}), probe: kind == 'T'}
		assigned := false
		select {
		case t.requests <- req:
			assigned = true
		case <-time.After(g.Wait):
			t.fail("等待空闲通道超时")
		case <-g.ctx.Done():
		}
		release(g.waiting)
		t.update(func(s *Status) { s.Waiting-- })
		if assigned {
			<-req.done
		}
	}
}
func (g *engine) serveWorker(t *tunnel, c *tls.Conn, extra bool) {
	reserved := false
	t.update(func(s *Status) {
		if (!extra && s.Spare-s.Extra < g.Pool) || (extra && s.Extra < g.extraSlots()) {
			if extra {
				s.Extra++
			}
			s.Spare++
			reserved = true
		}
	})
	if !reserved {
		return
	}
	spare := func() {
		t.update(func(s *Status) {
			s.Spare--
			if extra {
				s.Extra--
			}
		})
	}
	if send(c, '+') != nil {
		spare()
		return
	}
	tick := time.NewTicker(g.Heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-g.ctx.Done():
			spare()
			return
		case <-tick.C:
			timeout(c, g.Pong)
			if extra && t.quiet(g.BurstHold) {
				spare()
				send(c, 'R')
				return
			}
			if send(c, 'P') == nil {
				if v, e := one(c); e == nil && v == 'P' {
					continue
				}
			}
			spare()
			t.update(func(s *Status) { s.ReconnectReason = "空闲通道心跳失败" })
			t.fail("空闲通道心跳超时")
			return
		case q := <-t.requests:
			t.update(func(s *Status) { t.lastClaim = time.Now() })
			spare()
			defer close(q.done)
			timeout(c, g.Dial+g.Pong)
			timeout(q.visitor, g.Pong)
			if send(c, 'O') != nil {
				t.fail("通道已断开")
				return
			}
			if q.probe {
				ack, err := one(c)
				timeout(q.visitor, g.Pong)
				if err == nil && ack == '+' {
					send(q.visitor, '+')
				} else {
					send(q.visitor, '-')
					t.fail("端到端拨号探测失败")
				}
				return
			}
			if send(q.visitor, '+') == nil {
				g.pipe(t, &openingStream{Conn: c, tunnel: t, pending: true, deadline: g.Dial + g.Pong}, q.visitor)
			}
			return
		}
	}
}
func (g *engine) receiveStatus(t *tunnel, c net.Conn) {
	claimed := false
	t.update(func(s *Status) {
		if !s.Online {
			if !s.Checked.IsZero() {
				s.Reconnects++
			}
			s.Online = true
			claimed = true
		}
	})
	if !claimed {
		return
	}
	defer t.update(func(s *Status) { s.Online = false; s.Target = "未知" })
	stop := context.AfterFunc(g.ctx, func() { c.Close() })
	defer stop()
	for {
		timeout(c, g.Pong+g.Dial)
		begin := time.Now()
		if send(c, 'P') != nil {
			break
		}
		v, e := one(c)
		if e != nil || v != 'P' {
			break
		}
		rtt := time.Since(begin)
		target, e := one(c)
		if e != nil || target != '+' && target != '-' {
			break
		}
		t.update(func(s *Status) {
			s.RTTms = float64(rtt.Microseconds()) / 1000
			s.Checked = time.Now().UTC()
			if target == '+' {
				s.Target = "可达"
			} else {
				s.Target = "不可达"
				s.LastError = "目标探测失败"
				s.ErrorAt = s.Checked
			}
		})
		select {
		case <-g.ctx.Done():
			return
		case <-time.After(g.Heartbeat):
		}
	}
	t.update(func(s *Status) { s.ReconnectReason = "监测心跳超时或连接中断" })
	t.fail("设备监测连接中断")
}
func (g *engine) backoff(attempt int) time.Duration {
	d := min(g.RetryMin*2, g.RetryMax)
	for i := 0; i < attempt && d < g.RetryMax; i++ {
		d = min(g.RetryMax, d*2)
	}
	lo := max(d/2, g.RetryMin)
	return lo + time.Duration(rand.Int64N(int64(d-lo)+1))
}
func (g *engine) monitor(t *tunnel) {
	for attempt := 0; g.ctx.Err() == nil; attempt++ {
		c, e := g.connect(t, 'M')
		if e != nil && g.ctx.Err() == nil && (attempt == 0 || attempt%10 == 0) {
			var ce *tls.CertificateVerificationError
			if errors.As(e, &ce) {
				log.Print("中继证书校验失败，核对 CA、名称、时间")
			} else {
				log.Print("监测连接失败，正在退避重试")
			}
		}
		if e == nil {
			registered := false
			stop := context.AfterFunc(g.ctx, func() { c.Close() })
			for {
				timeout(c, g.Heartbeat+g.Pong+g.Dial)
				v, e := one(c)
				if e != nil || v != 'P' || send(c, 'P') != nil {
					break
				}
				if !registered && attempt > 0 {
					log.Print("监测通道已重新连通")
				}
				registered = true
				attempt = 0
				target, e := (&net.Dialer{Timeout: g.Dial}).DialContext(g.ctx, "tcp", t.Target)
				result := byte('-')
				if e == nil {
					target.Close()
					result = '+'
				}
				if send(c, result) != nil {
					break
				}
			}
			stop()
			c.Close()
			if !registered && g.ctx.Err() == nil && (attempt == 0 || attempt%10 == 0) {
				log.Print("中继未接受监测注册，检查授权和隧道状态")
			}
		}
		select {
		case <-g.ctx.Done():
			return
		case <-time.After(g.backoff(attempt)):
		}
	}
}

// A route replenishes a slot as soon as the relay claims it. Failed attempts
// keep their slot while backing off, preventing an unbounded redial loop.
func (g *engine) pool(t *tunnel, kind byte, n int) {
	slots := make(chan struct{}, n)
	initial := n
	for {
		select {
		case <-g.ctx.Done():
			return
		case slots <- struct{}{}:
		}
		for kind == 'B' && !t.expanded() {
			select {
			case <-g.ctx.Done():
				return
			case <-t.grow:
			}
		}
		select {
		case <-g.ctx.Done():
			return
		case g.limit <- struct{}{}:
		}
		stagger := initial > 0
		if stagger {
			initial--
		}
		g.wg.Go(func() {
			defer release(g.limit)
			occupied := true
			defer func() {
				if occupied {
					release(slots)
				}
			}()
			if stagger {
				select {
				case <-g.ctx.Done():
					return
				case <-time.After(time.Duration(rand.Int64N(int64(min(g.RetryMin, 100*time.Millisecond))))):
				}
			}
			for attempt := 0; g.ctx.Err() == nil; attempt++ {

				if kind == 'B' && !t.expanded() {
					return
				}
				c, e := g.connect(t, kind)
				if e == nil {
					stop := context.AfterFunc(g.ctx, func() { c.Close() })
					e = g.worker(c, func() { attempt = 0 })
					if e == nil && stop() {
						occupied = false
						t.claim(time.Now(), max(2, g.Pool), g.BurstHold)
						release(slots)
						g.openTarget(t, c)
						c.Close()
						return
					}
					stop()
					c.Close()
				}

				if errors.Is(e, errRetire) {
					return
				}
				t.fail("设备通道断开，退避重试")
				select {
				case <-g.ctx.Done():
					return
				case <-time.After(g.backoff(attempt)):
				}
			}
		})
	}
}
func (g *engine) worker(c net.Conn, healthy func()) error {
	if v, e := one(c); e != nil || v != '+' {
		return errors.New("registration failed")
	}
	for {
		timeout(c, g.Heartbeat+g.Pong)
		v, e := one(c)
		if e != nil {
			return e
		}
		switch v {
		case 'R':
			return errRetire
		case 'O':
			return nil
		case 'P':
			healthy()
			if e = send(c, 'P'); e != nil {
				return e
			}
		default:
			return errors.New("unknown control")
		}
	}
}
func (g *engine) openTarget(t *tunnel, c net.Conn) {
	timeout(c, g.Dial+g.Pong)
	target, e := (&net.Dialer{Timeout: g.Dial}).DialContext(g.ctx, "tcp", t.Target)
	if e != nil {
		send(c, '-')
		return
	}
	defer target.Close()
	if send(c, '+') == nil {
		g.pipe(t, c, target)
	}
}
