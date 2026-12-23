package main

import (
	"context"
	"net"
	"time"
)

// probes spreads one dead-peer budget over the kernel keep-alive timers: the
// first probe after half the budget, then three more across the other half.
func probes(budget time.Duration) net.KeepAliveConfig {
	if budget <= 0 {
		return net.KeepAliveConfig{} // keep the runtime default
	}
	return net.KeepAliveConfig{Enable: true, Idle: max(budget/2, time.Second), Interval: max(budget/6, time.Second), Count: 3}
}

// tune bounds how long an idle TCP connection may be silently dead. Where the
// platform can do so without harming a slow but live peer, the same budget
// also bounds how long written data may stay unacknowledged.
func tune(c net.Conn, budget time.Duration) {
	tc, ok := c.(*net.TCPConn)
	if !ok || budget <= 0 {
		return
	}
	// Tuning is an improvement where it works. Where it does not, the
	// heartbeat of the protocol still finds a dead connection.
	_ = tc.SetKeepAliveConfig(probes(budget))
	if raw, e := tc.SyscallConn(); e == nil {
		_ = raw.Control(func(fd uintptr) { unackedLimit(fd, budget) })
	}
}

// dialTCP opens one tuned TCP connection.
func (g *engine) dialTCP(ctx context.Context, address string) (net.Conn, error) {
	c, e := (&net.Dialer{Timeout: g.Dial, KeepAliveConfig: probes(g.KeepAlive)}).DialContext(ctx, "tcp", address)
	if e == nil {
		tune(c, g.KeepAlive)
	}
	return c, e
}
