package tunnel

import (
	"context"
	"crypto/tls"
	"net"
	"sync/atomic"
	"time"

	"whalebridge/internal/wire"
)

// The device dials out only: one presence connection and a pool of idle slots
// per route. It never takes a destination from the wire. A claimed slot is
// connected to the one target the route's own configuration names.

func (g *Engine) startDevice() {
	for _, t := range g.ByRoute {
		g.wg.Go(func() { g.keepMonitor(t) })
		if t.Target == "" {
			continue // the route this device says it is there on: nothing is carried
		}
		if t.Datagrams() {
			g.wg.Go(func() { g.tendTables(t) })
		}
		g.wg.Go(func() { g.pool(t, wire.RoleWorker, g.Pool) })
		if n := g.extraSlots(); n > 0 {
			g.wg.Go(func() { g.pool(t, wire.RoleBurst, n) })
		}
	}
}

// attend answers the relay's pings on a presence connection until it fails
// and says why. The first ping was read during registration. state yields the
// byte that follows each answer. The pings come a heartbeat apart. A relay
// that falls silent in between is noticed by the keep-alive of the connection.
func (g *Engine) attend(t *Tunnel, c *tls.Conn, state func() byte) string {
	stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	defer stop()
	raw := c.NetConn()
	vigil(raw, g.KeepAlive)
	t.Mu.Lock()
	t.link = raw
	t.Mu.Unlock()
	defer func() {
		t.Mu.Lock()
		if t.link == raw {
			t.link = nil
		}
		t.Mu.Unlock()
	}()
	for {
		c.SetWriteDeadline(time.Now().Add(g.Pong))
		if e := send(c, wire.CtlPing); e != nil {
			return lapse(e)
		}
		b := state()
		c.SetWriteDeadline(time.Now().Add(g.Pong))
		if e := send(c, b); e != nil {
			return lapse(e)
		}
		c.SetReadDeadline(time.Now().Add(t.patience()))
		if v, e := One(c); e != nil {
			return lapse(e)
		} else if v != wire.CtlPing {
			return lapse(nil)
		}
	}
}

func (g *Engine) keepMonitor(t *Tunnel) {
	for first := true; ; first = false {
		c := g.register(t, wire.RoleMonitor)
		if c == nil {
			return
		}
		t.update(func(s *Status) { s.Online, s.Since = true, time.Now().UTC() })
		if !first {
			t.update(func(s *Status) { s.Reconnects++ })
			t.note("info", "", "monitor_back", "监测连接已重新建立")
			t.distrust()
		}
		why := g.attend(t, c, func() byte { return g.probeTarget(t) })
		c.Close()
		t.gate.lost()
		t.update(func(s *Status) {
			s.Online, s.Since = false, time.Now().UTC()
			s.ReconnectReason, s.ReconnectAt = why, s.Since
		})
		if g.ctx.Err() != nil {
			return
		}
		t.fail("monitor_lost", "与中继的监测连接中断："+why)
	}
}

// probeTarget reports whether the fixed target accepts a TCP connection. A
// stream opened within the last heartbeat already answers that.
func (g *Engine) probeTarget(t *Tunnel) byte {
	if t.Target == "" {
		return wire.CtlReady // a presence route leads nowhere
	}
	if t.Datagrams() {
		// Nothing short of sending the service a datagram would tell, and
		// what it makes of one from a stranger is not for this program to
		// try out. The target counts as there.
		t.update(func(s *Status) { s.Target, s.Checked = "可达", time.Now().UTC() })
		return wire.CtlReady
	}
	if at := t.reached.Load(); at != 0 && g.now()-at < int64(g.Heartbeat) {
		return wire.CtlReady
	}
	c, e := t.Reach(g.ctx, g.Dial)
	now := time.Now().UTC()
	if e != nil {
		if g.ctx.Err() == nil {
			t.update(func(s *Status) {
				if s.Target != "不可达" {
					s.LastError, s.ErrorCode, s.ErrorAt = "本机固定目标服务拒绝连接或无响应", "target_down", now
				}
				s.Target, s.Checked = "不可达", now
			})
		}
		return wire.CtlFailed
	}
	c.Close()
	t.reached.Store(g.now())
	t.update(func(s *Status) { s.Target, s.Checked = "可达", now })
	return wire.CtlReady
}

// distrust is called when the presence connection had to be re-established.
// A wb2 relay pings every idle slot at that moment, even one whose previous
// answer has not reached it yet, so a slot that stays silent is dead and is
// replaced after one "late" interval instead of a full heartbeat.
//
// That round may overtake the registration and be answered before this runs.
// The relay cannot have sent it before it was asked to register, so a slot
// that has heard the relay since then is left alone. So is one that was
// welcomed since then: the welcome came the way a ping would have, and a slot
// that joined the pool after the round went out has no ping to wait for.
// Giving it up would cost a handshake for nothing and make the relay verify
// its whole pool once more. Anything heard earlier proves nothing, however
// recent: the path may have failed right after it.
//
// The "late" interval leaves one slot's ping the time to be retransmitted.
// It is not needed to tell that most of them are gone. The pings left the
// relay together with its answer to the registration, and that answer is
// here. If a moment later most of the slots in doubt have not heard theirs,
// lost packets do not explain it: the paths they were on carry nothing, as
// after an address mapping that expired, a relay that lost its state or a
// night of sleep. The silent ones are given up then, together, and the pool
// is back a connection setup later instead of a second later. A slot that
// did hear does not speak for them: as a rule it is one that noticed first
// and was dialled anew. While the silent ones are the fewer, or as many,
// each keeps its interval.
func (t *Tunnel) distrust() {
	g := t.g
	if !g.relayV2.Load() {
		return
	}
	now := time.Now()
	late, hailed := time.Duration(t.late.Load()), t.hailed
	limit := now.Add(late)
	var doubted []net.Conn
	t.Mu.Lock()
	for c, heard := range t.holding {
		if heard < hailed {
			c.SetReadDeadline(limit)
			doubted = append(doubted, c)
		}
	}
	t.Mu.Unlock()
	if len(doubted) == 0 {
		return
	}
	// Half the round trip the registration took allows for a path whose
	// packets arrive unevenly, an eighth of the interval for one that is
	// merely quick.
	time.AfterFunc(min(late, max(late/8, time.Duration(g.now()-hailed)/2)), func() {
		t.Mu.Lock()
		defer t.Mu.Unlock()
		var silent []net.Conn
		spoke := 0
		for _, c := range doubted {
			// One that was claimed or lost meanwhile counts for neither side.
			if heard, held := t.holding[c]; !held {
				continue
			} else if heard < hailed {
				silent = append(silent, c)
			} else {
				spoke++
			}
		}
		if len(silent) <= spoke {
			return // a lost packet or two look like this
		}
		for _, c := range silent {
			c.SetReadDeadline(now) // already past: the slot's read ends at once
		}
	})
}

// pool keeps n idle slots registered. A claimed slot is replaced at once; a
// lost one keeps its place while the gate decides when to dial again.
func (g *Engine) pool(t *Tunnel, kind byte, n int) {
	slots := make(chan struct{}, n)
	for {
		select {
		case <-g.ctx.Done():
			return
		case slots <- struct{}{}:
		}
		for kind == wire.RoleBurst && !t.expanded() {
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
		g.wg.Go(func() {
			defer release(g.limit)
			g.slot(t, kind, func() { release(slots) })
		})
	}
}

// slot keeps one place in the pool filled until the relay claims or retires
// it. vacate runs exactly once, as soon as the place may be refilled.
func (g *Engine) slot(t *Tunnel, kind byte, vacate func()) {
	for young := 0; ; {
		if kind == wire.RoleBurst && !t.expanded() {
			break
		}
		c := g.register(t, kind)
		if c == nil {
			break
		}
		began := time.Now()
		verdict, e := g.hold(t, c)
		t.gate.left()
		if verdict == wire.CtlMeet {
			// Not a request: nothing is asked of the target, and no demand
			// is read from it.
			vacate()
			g.meet(t, c)
			c.Close()
			return
		}
		if verdict == wire.CtlOpen {
			t.claim(time.Now(), max(2, g.Pool), g.BurstHold)
			vacate()
			if t.Datagrams() {
				g.openFlows(t, c)
			} else {
				g.openTarget(t, c, &t.Up, &t.Down)
			}
			c.Close()
			return
		}
		c.Close()
		if verdict == wire.CtlRetire || g.ctx.Err() != nil {
			break
		}
		t.fail("slot_lost", "空闲通道断开（"+lapse(e)+"），正在重连")
		// A slot the relay accepts and drops at once must not turn into a dial
		// loop.
		if time.Since(began) >= g.RetryMin {
			young = 0
		} else if young++; !g.pause(g.backoff(young - 1)) {
			break
		}
	}
	vacate()
}

// hold serves one registered idle slot: it answers pings until the relay
// claims the slot, for a stream (ctlOpen) or for a meeting (ctlMeet), or
// retires it (ctlRetire). Any other outcome is a failure with verdict 0.
func (g *Engine) hold(t *Tunnel, c *tls.Conn) (verdict byte, err error) {
	stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	t.Mu.Lock()
	t.holding[c] = g.now() // the relay's welcome was read a moment ago
	t.Mu.Unlock()
	defer func() {
		t.Mu.Lock()
		delete(t.holding, c)
		t.Mu.Unlock()
		// A stopping engine has closed the connection under us. A claim that
		// arrived first is not honoured: nothing was sent on it yet.
		if !stop() && (verdict == wire.CtlOpen || verdict == wire.CtlMeet) {
			verdict, err = 0, errStopping
		}
	}()
	c.SetReadDeadline(time.Now().Add(t.patience()))
	for {
		v, e := One(c)
		if e != nil {
			return 0, e
		}
		switch v {
		case wire.CtlOpen, wire.CtlRetire, wire.CtlMeet:
			return v, nil
		case wire.CtlPing:
			heard, now := g.now(), time.Now()
			t.Mu.Lock()
			t.holding[c] = heard
			c.SetReadDeadline(now.Add(t.patience()))
			t.Mu.Unlock()
			c.SetWriteDeadline(now.Add(g.Pong))
			if e = send(c, wire.CtlPing); e != nil {
				return 0, e
			}
		default:
			return 0, errProtocol
		}
	}
}

// openTarget connects a claimed slot to the route's fixed target and reports
// the outcome before a single business byte flows. The claim outlives a
// graceful stop: the relay has already promised this slot to a client. A
// stream on a direct connection is served the same way, see direct.go: up and
// down are where its bytes are counted.
//
// It reports whether the target was reached. When it was not, the last thing
// written to c is the byte that says so.
func (g *Engine) openTarget(t *Tunnel, c net.Conn, up, down *atomic.Int64) (reached bool) {
	c.SetDeadline(time.Now().Add(g.Dial + g.Pong))
	target, e := t.Reach(g.life, g.Dial)
	now := time.Now().UTC()
	if e != nil {
		_ = send(c, wire.CtlFailed) // a relay that does not hear it gives up on this slot by itself
		t.update(func(s *Status) { s.Target, s.Checked = "不可达", now })
		t.fail("target_unreachable", "无法连接本机固定目标服务，已告知中继")
		return false
	}
	defer target.Close()
	tune(target, g.KeepAlive)
	t.reached.Store(g.now())
	t.update(func(s *Status) { s.Target, s.Checked = "可达", now })
	sess := g.newSession(t, c, target)
	if send(c, wire.CtlReady) != nil {
		return true
	}
	t.Streams.Add(1)
	t.update(func(s *Status) { s.Active++ })
	g.wg.Go(func() { sess.pump(c, target, down) })
	sess.pump(target, c, up)
	err := sess.wait()
	t.update(func(s *Status) { s.Active-- })
	t.closed(sess, err)
	return true
}

// closed records how a stream ended. A stream that never carried a byte is a
// dial check by the relay or by doctor and is not worth a line.
func (t *Tunnel) closed(s *session, err error) {
	if !s.carried() {
		return
	}
	if code, text, broken := ending(err); broken {
		t.fail(code, text)
	} else if text != "" {
		t.note("info", "", code, text)
	}
}
