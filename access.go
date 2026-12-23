package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"
)

// Standby connections are authenticated, but do not consume a device slot,
// initiate target traffic or count toward a route's active visitor cap.
func (g *engine) keepAccess(t *tunnel) {
	for attempt := 0; g.ctx.Err() == nil; attempt++ {
		c, err := g.connect(t, 'W')
		if err == nil {
			stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
			if ok, e := one(c); e == nil && ok == '+' {
				if g.offer(t, c) {
					stop()
					attempt = -1
					continue // sole ownership transferred to the local accept handler
				}
			}
			stop()
			c.Close()
		}
		select {
		case <-g.ctx.Done():
			return
		case <-time.After(g.backoff(attempt)):
		}
	}
}

func (g *engine) offer(t *tunnel, c *tls.Conn) bool {
	tick := time.NewTicker(g.Heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-g.ctx.Done():
			return false
		case t.warm <- c:
			return true
		case <-tick.C:
			timeout(c, g.Pong)
			if send(c, 'P') != nil {
				return false
			}
			if ack, e := one(c); e != nil || ack != 'P' {
				return false
			}
		}
	}
}

// A failed standby socket may be replaced only before passing any client data.
// There is no retry once the stream has been handed to pipe.
func (g *engine) openAccess(t *tunnel) *tls.Conn {
	select {
	case c := <-t.warm:
		timeout(c, g.Pong)
		if send(c, 'A') == nil {
			if ack, e := one(c); e == nil && ack == 'A' {
				return c
			}
		}
		c.Close()
	default:
	}
	c, e := g.connect(t, 'A')
	if e != nil {
		return nil
	}
	return c
}

func (g *engine) standby(t *tunnel, c *tls.Conn) bool {
	if !acquire(g.warmLimit) {
		return false
	}
	defer release(g.warmLimit)
	stop := context.AfterFunc(g.ctx, func() { c.NetConn().Close() })
	defer stop()
	if send(c, '+') != nil {
		return false
	}
	t.update(func(s *Status) { s.Warm++ })
	defer t.update(func(s *Status) { s.Warm-- })
	for {
		timeout(c, g.Heartbeat+g.Pong)
		cmd, e := one(c)
		if e != nil {
			return false
		}
		switch cmd {
		case 'P':
			if send(c, 'P') != nil {
				return false
			}
		case 'A':
			if !g.management.activate(c.NetConn()) {
				return false
			}
			return send(c, 'A') == nil
		default:
			return false
		}
	}
}

// Keep the device's one-byte dial result out of the business stream. The
// independent upstream pump can already send the first request while the
// target connects. A failure aborts both pumps and is never replayed.
type openingStream struct {
	*tls.Conn
	tunnel   *tunnel
	pending  bool
	deadline time.Duration
	// Both fields below are protected by the route mutex.
	confirmed bool
	sent      int64
}

func (s *openingStream) count(n int64) {
	s.tunnel.update(func(st *Status) {
		if !s.confirmed {
			s.sent += n
			return
		}
		st.Bytes += n
		st.LastOK = time.Now().UTC()
	})
}

func (s *openingStream) Read(b []byte) (int, error) {
	if s.pending {
		s.pending = false
		s.SetReadDeadline(time.Now().Add(s.deadline))
		v, e := one(s.Conn)
		if e != nil {
			return 0, e
		}
		if v != '+' {
			if v == '-' {
				s.tunnel.update(func(st *Status) { st.Target = "不可达"; st.Checked = time.Now().UTC() })
			}
			return 0, net.ErrClosed
		}
		s.SetReadDeadline(time.Time{})
		s.tunnel.update(func(st *Status) {
			s.confirmed = true
			if s.sent > 0 {
				st.Bytes += s.sent
				st.LastOK = time.Now().UTC()
			}
		})
	}
	return s.Conn.Read(b)
}

// doctor uses an authorized visitor slot and confirms the target dial.
// Neither the CLI nor the relay sends any application data to the target.
func doctor(s *settings) error {
	if s.Role != "access" {
		return errors.New("doctor 请指定 access 配置")
	}
	g := newEngine(s)
	defer g.stop(false)
	for i, r := range s.Routes {
		start := time.Now()
		c, e := g.connect(g.routes[r.Name], 'T')
		if e != nil {
			return fmt.Errorf("routes[%d] 中继拨号或证书验证失败，检查 server、CA 和时间", i)
		}
		timeout(c, s.Wait+s.Dial+s.Handshake)
		status, e := one(c)
		c.Close()
		if e != nil || status != '+' {
			return fmt.Errorf("routes[%d] 端到端拨号失败，请检查授权、限额、设备、目标及三端版本", i)
		}
		fmt.Printf("routes[%d] 中继认证、隧道分配和目标 TCP 拨号成功，耗时 %s\n", i, time.Since(start).Round(time.Millisecond))
	}
	return nil
}
