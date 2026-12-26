package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/wire"
)

// The access side keeps a few authenticated connections to the relay warm so
// a local client does not pay for a handshake. A warm connection is read
// continuously, pinged on a schedule and distrusted at the first sign of
// trouble, so one that has died is not handed to a client. Whatever happens
// before the relay's go-ahead is retried on another connection, because no
// business byte has been written yet. After the go-ahead nothing is retried.

const (
	warmIdle       = iota // registered, pinged on a schedule, may be taken
	warmActivating        // asked to become a visitor, awaiting the relay's answer
	warmTaken             // answered: owned by a local request
	warmDead
)

type standby struct {
	g *Engine
	t *Tunnel
	c *tls.Conn

	verified atomic.Int64 // engine clock of the latest proof of life
	pinged   atomic.Int64 // engine clock of the unanswered ping, 0 if none
	gone     atomic.Bool  // set once the connection can never be taken again

	mu     sync.Mutex // guards state, timers and every control write
	state  int
	ping   *time.Timer
	pong   *time.Timer
	asked  time.Time // when the activation was written
	result chan byte // ctlActivate, a refusal reason, or 0 when the connection died first
}

func (g *Engine) startAccess() {
	for _, t := range g.ByRoute {
		for range min(g.Pool, g.Limit/len(g.ByRoute)) {
			g.wg.Go(func() { g.keepWarm(t) })
		}
		g.wg.Go(func() { g.keepLink(t) })
		if g.meeting() {
			g.wg.Go(func() { g.keepDirect(t) })
		}
	}
}

// keepWarm keeps one warm connection registered and replaces it the moment a
// local request takes it.
func (g *Engine) keepWarm(t *Tunnel) {
	for young := 0; ; {
		c := g.register(t, wire.RoleStandby)
		if c == nil {
			return
		}
		began := time.Now()
		sb := &standby{g: g, t: t, c: c, result: make(chan byte, 1)}
		taken := sb.serve()
		t.gate.left()
		if taken {
			young = 0
			continue
		}
		c.Close()
		if g.ctx.Err() != nil {
			return
		}
		// A connection the relay accepts and drops at once must not turn into
		// a dial loop.
		if time.Since(began) >= g.RetryMin {
			young = 0
		} else if young++; !g.pause(g.backoff(young - 1)) {
			return
		}
	}
}

// keepLink keeps the access presence connection, which a wb2 relay offers. It
// carries no authority. It tells the operator that this access side is
// connected, and it tells this side early that the path may have gone.
func (g *Engine) keepLink(t *Tunnel) {
	for first := true; ; first = false {
		c := g.register(t, wire.RolePresence)
		if c == nil {
			return
		}
		t.update(func(s *Status) { s.Online, s.Since = true, time.Now().UTC() })
		if !first {
			// The relay has just been reached on a fresh connection, so the
			// path works. A stream from before that still hears nothing a
			// few seconds from now is on a path that is gone.
			g.review(t)
		}
		why := g.attend(t, c, func() byte { return wire.CtlReady })
		c.Close()
		t.gate.left()
		t.update(func(s *Status) {
			s.Online, s.Since = false, time.Now().UTC()
			s.ReconnectReason, s.ReconnectAt = why, s.Since
			s.Reconnects++
		})
		if g.ctx.Err() != nil {
			return
		}
		t.note("warn", "", "link_lost", "与中继的在线连接中断（"+why+"），立即复核预热连接")
		t.doubtWarm()
	}
}

// --- warm connections ----------------------------------------------------------

// fresh reports whether a warm connection may be given to a request: it
// proved alive after the latest sign of trouble and has no overdue ping.
func (t *Tunnel) fresh(sb *standby, now int64) bool {
	if sb.gone.Load() || sb.verified.Load() <= t.doubt {
		return false
	}
	sent := sb.pinged.Load()
	return sent == 0 || now-sent < t.late.Load()
}

// takeWarm removes the most recently verified usable connection from the pool.
func (t *Tunnel) takeWarm() *standby {
	now := t.g.now()
	t.Mu.Lock()
	defer t.Mu.Unlock()
	var best *standby
	t.warm = slices.DeleteFunc(t.warm, func(sb *standby) bool { return sb.gone.Load() })
	for _, sb := range t.warm {
		if t.fresh(sb, now) && (best == nil || sb.verified.Load() > best.verified.Load()) {
			best = sb
		}
	}
	if best != nil {
		t.warm = slices.DeleteFunc(t.warm, func(sb *standby) bool { return sb == best })
	}
	return best
}

func (t *Tunnel) dropWarm(sb *standby) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	if i := slices.Index(t.warm, sb); i >= 0 {
		t.warm = slices.Delete(t.warm, i, i+1)
		return true
	}
	return false
}

// doubtWarm withholds every warm connection until it answers a fresh ping. It
// is called on any sign that connections may have died without this side
// being told. Bursts of calls are coalesced.
func (t *Tunnel) doubtWarm() bool {
	now := t.g.now()
	t.Mu.Lock()
	if now-t.doubt < int64(50*time.Millisecond) {
		t.Mu.Unlock()
		return false
	}
	t.doubt = now
	list := slices.Clone(t.warm)
	t.Mu.Unlock()
	for _, sb := range list {
		sb.probe()
	}
	return true
}

// hedgeDelay is how long an activation may stay unanswered before a second
// path is opened beside it.
func (t *Tunnel) hedgeDelay() time.Duration { return time.Duration(t.hedge.Load()) }

// serve reads one warm connection until a request takes it or it dies.
func (sb *standby) serve() (taken bool) {
	g, t := sb.g, sb.t
	sb.c.SetDeadline(time.Time{})
	sb.verified.Store(g.now())
	sb.mu.Lock()
	sb.ping = time.AfterFunc(g.phase(), sb.tick)
	sb.mu.Unlock()
	stop := context.AfterFunc(g.ctx, sb.discard)
	defer stop()
	t.Mu.Lock()
	t.warm = append(t.warm, sb)
	missed := sb.verified.Load() <= t.doubt
	t.Mu.Unlock()
	if missed {
		sb.probe() // the pool was re-verified just before this one joined it
	}
	for {
		b, e := One(sb.c)
		if e != nil {
			sb.lost(e, 0)
			return false
		}
		switch b {
		case wire.CtlPing:
			if !sb.ponged() {
				sb.lost(nil, 0)
				return false
			}
		case wire.CtlActivate:
			if sb.activated() {
				return true
			}
			sb.lost(nil, 0)
			return false
		default:
			sb.lost(nil, b) // a wb2 relay says why it will not activate
			return false
		}
	}
}

func (sb *standby) retireLocked() {
	sb.state = warmDead
	sb.gone.Store(true)
	sb.ping.Stop()
	if sb.pong != nil {
		sb.pong.Stop()
	}
}

// discard retires a connection no request has taken.
func (sb *standby) discard() {
	sb.mu.Lock()
	idle := sb.state == warmIdle
	if idle {
		sb.retireLocked()
	}
	sb.mu.Unlock()
	if idle {
		sb.t.dropWarm(sb)
		hardClose(sb.c)
	}
}

// lost handles the end of the control channel: a read error, an unexpected
// byte, or the relay's reason for declining an activation.
func (sb *standby) lost(e error, why byte) {
	sb.mu.Lock()
	prev := sb.state
	sb.retireLocked()
	sb.mu.Unlock()
	hardClose(sb.c)
	switch prev {
	case warmIdle:
		// A warm connection closed without this side asking. Its siblings may
		// have gone the same way without a FIN reaching us yet.
		if sb.t.dropWarm(sb) && sb.g.ctx.Err() == nil && sb.t.doubtWarm() {
			sb.t.note("info", "", "warm_lost", "预热连接断开（"+lapse(e)+"），已立即复核其余连接")
		}
	case warmActivating:
		sb.result <- why
	}
}

// tick is the connection's own heartbeat, at the phase it drew when it
// registered. See worker.tick.
func (sb *standby) tick() {
	sb.probe()
	sb.mu.Lock()
	if sb.state == warmIdle {
		sb.ping.Reset(sb.g.cadence())
	}
	sb.mu.Unlock()
}

// probe pings an idle warm connection.
func (sb *standby) probe() {
	g := sb.g
	sb.mu.Lock()
	if sb.state != warmIdle || sb.pinged.Load() != 0 {
		sb.mu.Unlock()
		return
	}
	sb.c.SetWriteDeadline(time.Now().Add(g.Pong))
	if send(sb.c, wire.CtlPing) != nil {
		sb.retireLocked()
		sb.mu.Unlock()
		sb.t.dropWarm(sb)
		hardClose(sb.c)
		sb.t.doubtWarm()
		return
	}
	sent := g.now()
	sb.pinged.Store(sent)
	early := time.Duration(sb.t.late.Load())
	sb.pong = time.AfterFunc(early, func() { sb.overdue(sent, early) })
	sb.mu.Unlock()
}

// overdue fires twice for a ping that stays unanswered: once when the answer
// is late, which re-verifies the other warm connections at once, and again at
// the pong limit, which removes this one. See worker.overdue.
func (sb *standby) overdue(sent int64, waited time.Duration) {
	sb.mu.Lock()
	if sb.pinged.Load() != sent || sb.state != warmIdle {
		sb.mu.Unlock()
		return
	}
	if rest := sb.g.Pong - waited; rest > 0 {
		sb.pong = time.AfterFunc(rest, func() { sb.overdue(sent, sb.g.Pong) })
		sb.mu.Unlock()
		sb.t.doubtWarm()
		return
	}
	sb.retireLocked()
	sb.mu.Unlock()
	sb.t.dropWarm(sb)
	hardClose(sb.c)
	sb.t.fail("warm_silent", "预热连接心跳超时，已移除")
	sb.t.doubtWarm()
}

func (sb *standby) ponged() bool {
	now := sb.g.now()
	sb.mu.Lock()
	sent := sb.pinged.Load()
	if sent == 0 {
		sb.mu.Unlock()
		return false
	}
	sb.pinged.Store(0)
	sb.pong.Stop()
	sb.mu.Unlock()
	sb.verified.Store(now)
	sb.t.sample(time.Duration(now - sent))
	return true
}

// activate asks the relay to turn this warm connection into a visitor. The
// write is serialised with pings: once the relay has answered, everything on
// the connection belongs to the request.
func (sb *standby) activate() bool {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.state != warmIdle {
		return false
	}
	sb.ping.Stop()
	if sb.pong != nil {
		sb.pong.Stop() // the activation answer now proves life, within the caller's own limit
	}
	sb.c.SetWriteDeadline(time.Now().Add(sb.g.Pong))
	if send(sb.c, wire.CtlActivate) != nil {
		sb.retireLocked()
		hardClose(sb.c)
		return false
	}
	sb.c.SetWriteDeadline(time.Time{})
	sb.asked = time.Now()
	sb.state = warmActivating
	return true
}

func (sb *standby) activated() bool {
	sb.mu.Lock()
	ok := sb.state == warmActivating
	if ok {
		sb.state = warmTaken
	}
	rtt := time.Since(sb.asked)
	sb.mu.Unlock()
	if ok {
		sb.t.sample(rtt)
		sb.result <- wire.CtlActivate
	}
	return ok
}

// drop closes a connection a request no longer wants, whatever its state.
func (sb *standby) drop() {
	sb.mu.Lock()
	sb.retireLocked()
	sb.mu.Unlock()
	hardClose(sb.c)
}

// --- local requests ------------------------------------------------------------

// visit opens a fresh visitor connection. While the relay is known to be
// unreachable it waits for the single prober instead of adding dials, so a
// short outage delays the client rather than failing it. One request goes
// ahead as soon as the prober's connection is answered: see gate.
func (g *Engine) visit(ctx context.Context, t *Tunnel) *tls.Conn {
	early := false
	for attempt := 0; ; attempt++ {
		if shut, _ := t.gate.state(); shut {
			if !early {
				// A request that went beside the prober and failed with it
				// leaves the prober to its own pace.
				t.gate.kick()
			}
			var ok bool
			if early, ok = t.gate.await(ctx); !ok {
				return nil
			}
		} else {
			early = false
		}
		c, e := g.dial(ctx, t, wire.RoleVisitor, false)
		if e == nil {
			// Proof that the relay answers. A visitor is not a supervised
			// connection, so the count goes straight back.
			t.gate.settle(false, true, nil, "")
			t.gate.left()
			return c
		}
		if ctx.Err() != nil {
			return nil
		}
		t.gate.settle(false, false, e, g.diagnose(0, e))
		t.doubtWarm()
		if shut, _ := t.gate.state(); !shut {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(g.backoff(attempt)):
			}
		}
	}
}

// reach returns a relay connection on which only the go-ahead is outstanding,
// or the relay's reason for declining. It prefers a warm connection and opens
// a fresh one beside it when the answer is late. No business byte has been
// written on anything it tried, so moving on is always safe.
func (g *Engine) reach(ctx context.Context, t *Tunnel) (*tls.Conn, byte) {
	sb := t.takeWarm()
	if sb != nil && !sb.activate() {
		t.doubtWarm()
		sb = nil
	}
	if sb == nil {
		return g.visit(ctx, t), 0
	}
	hedge := time.NewTimer(t.hedgeDelay())
	defer hedge.Stop()
	limit := time.NewTimer(g.Pong)
	defer limit.Stop()
	var second chan *tls.Conn
	stop := func() {}
	// spare disposes of the second path once the first one has won.
	spare := func() {
		stop()
		if ch := second; ch != nil {
			g.wg.Go(func() {
				if c := <-ch; c != nil {
					c.Close()
				}
			})
		}
	}
	open := func() {
		if second != nil {
			return
		}
		t.update(func(s *Status) { s.Failovers++ })
		var sub context.Context
		sub, stop = context.WithCancel(ctx) //nolint:gosec // G118: every way out of reach calls stop, directly or through spare
		ch := make(chan *tls.Conn, 1)
		second = ch
		g.wg.Go(func() { ch <- g.visit(sub, t) })
	}
	for {
		select {
		case r := <-sb.result:
			switch {
			case r == wire.CtlActivate:
				spare()
				return sb.c, 0
			case r != 0:
				spare()
				return nil, r
			}
			t.note("info", "", "warm_failover", "预热连接在激活前失效，改用新连接，未发送任何业务数据")
			t.doubtWarm()
			open()
			c := <-second
			stop()
			return c, 0
		case <-hedge.C:
			open()
		case c := <-second:
			// visit gives up only when the budget is spent, so without a
			// connection there is nothing left to wait for either.
			stop()
			sb.drop()
			if c != nil {
				t.doubtWarm()
			}
			return c, 0
		case <-limit.C:
			sb.drop()
			t.fail("activate_timeout", "预热连接未在限期内应答，已弃用，未发送任何业务数据")
			t.doubtWarm()
			open()
			c := <-second
			stop()
			return c, 0
		case <-ctx.Done():
			sb.drop()
			spare()
			return nil, 0
		}
	}
}

func (g *Engine) serveLocal(t *Tunnel, c net.Conn) {
	if !acquire(g.limit) {
		t.fail("local_limit", "本机并发连接达到 limit，已拒绝新的连接")
		return
	}
	defer release(g.limit)
	// One budget covers everything up to the go-ahead. It ends the attempt
	// with a definite close instead of leaving the client to give up first.
	ctx, cancel := context.WithTimeout(g.ctx, g.Wait)
	defer cancel()
	// A direct connection to the device comes first where there is one.
	if g.localDirect(ctx, t, c) {
		return
	}
	var remote *tls.Conn
	for attempt := 0; remote == nil; attempt++ {
		conn, refused := g.reach(ctx, t)
		if conn == nil {
			switch {
			case refused != 0:
				t.fail("refused", "中继拒绝了连接："+wire.Reason(refused))
			case g.ctx.Err() == nil:
				t.fail("relay_timeout", "在 wait 时限内未能连上中继，本机连接已关闭")
			}
			return
		}
		stop := context.AfterFunc(ctx, func() { conn.NetConn().Close() })
		conn.SetDeadline(time.Time{})
		b, e := One(conn)
		if stop() && e == nil && b == wire.CtlReady {
			remote = conn
			break
		}
		conn.Close()
		switch {
		case e == nil && b != wire.CtlReady && b != wire.WhyClosing:
			t.fail("refused", "中继未放行："+wire.Reason(b))
			return
		case ctx.Err() != nil:
			if g.ctx.Err() == nil {
				t.fail("go_ahead_timeout", "在 wait 时限内未等到中继放行，本机连接已关闭，未发送任何业务数据")
			}
			return
		case attempt >= 2:
			t.fail("relay_closed", "中继在放行前关闭了连接，未发送任何业务数据")
			return
		}
		// The relay went away or is switching configuration before any
		// business byte was sent: try once more on another connection.
		t.note("info", "", "retry_before_data", "中继在放行前断开，改用其他连接重试，未发送任何业务数据")
		t.doubtWarm()
		if !g.pause(100 * time.Millisecond) {
			return
		}
	}
	defer remote.Close()
	sess := g.newSession(t, remote, c)
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	g.wg.Go(func() { sess.pump(c, remote, &t.Down) })
	sess.pump(remote, c, &t.Up)
	err := sess.wait()
	t.update(func(s *Status) { s.Active-- })
	t.closed(sess, err)
}

// Doctor walks the path one stage at a time, so a failure names the stage. It
// uses an authorised probe request: the device connects to its fixed target
// and no application data is sent in either direction.
func Doctor(s *Settings) error {
	if s.Role != "access" {
		return errors.New("doctor 请指定 access 配置")
	}
	g := NewEngine(s)
	defer g.Stop(false)
	for i, r := range s.Routes {
		t := g.ByRoute[r.Name]
		start := time.Now()
		raw, e := g.DialTCP(g.ctx, g.Server)
		if e != nil {
			var dns *net.DNSError
			if errors.As(e, &dns) {
				return fmt.Errorf("routes[%d] 第 1 步失败：无法解析中继域名，检查 server 和本机 DNS", i)
			}
			return fmt.Errorf("routes[%d] 第 1 步失败：连不上中继端口，检查 server 地址、本机网络、中继是否运行以及防火墙", i)
		}
		reached := time.Since(start)
		c := tls.Client(raw, g.TLS)
		Timeout(c, g.Handshake)
		if e = c.HandshakeContext(g.ctx); e != nil {
			raw.Close()
			var ce *tls.CertificateVerificationError
			if errors.As(e, &ce) {
				return fmt.Errorf("routes[%d] 第 2 步失败：中继证书校验不通过，核对 server 名称、ca.crt 和系统时间", i)
			}
			return fmt.Errorf("routes[%d] 第 2 步失败：TLS 握手未完成，检查端口是否为鲸桥中继、本机证书是否由同一 CA 签发且未过期", i)
		}
		secured := time.Since(start)
		Timeout(c, s.Wait+s.Dial+s.Handshake)
		_, e = c.Write(wire.Preface(wire.RoleProbe, t.Name))
		var b byte
		if e == nil {
			b, e = One(c)
		}
		c.Close()
		switch {
		case e != nil:
			return fmt.Errorf("routes[%d] 第 3 步失败：中继没有受理请求。检查本机身份指纹是否已在中继 pins 登记、隧道名称是否一致、是否在该隧道的 access 名单内，以及各端的版本", i)
		case b != wire.CtlReady:
			return fmt.Errorf("routes[%d] 第 4 步失败：%s", i, wire.Reason(b))
		}
		fmt.Printf("routes[%d] 中继认证、隧道分配和目标 TCP 拨号成功，耗时 %s（连上中继 %s，完成握手 %s）\n", i,
			time.Since(start).Round(time.Millisecond), reached.Round(time.Millisecond), secured.Round(time.Millisecond))
	}
	return nil
}
