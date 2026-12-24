package tunnel

import (
	"context"
	"math/rand/v2"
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

// watching is the keep-alive of a presence connection as the dialling side
// sets it. A device or an access side holds one such connection per tunnel,
// and that is how it learns that its path to the relay is gone: until then a
// device keeps slots that lead nowhere and dials no new ones. A path that
// dies without a word, because a router forgot the mapping or the relay
// lost power, is otherwise only found when the relay's next ping stays away,
// a whole heartbeat later at worst. So the kernel asks much more often here:
// after two thirtieths of the budget without a sound, then every thirtieth,
// and it gives up when five questions in a row went unanswered. That is seven
// seconds at the default budget. A path that merely loses packets does not
// lose five in a row, and an interruption of a few seconds is ridden out.
// The relay's end is left as it is: it learns the same from its own pings
// and from the requests it cannot place, and need not ask twice as often.
func watching(budget time.Duration) net.KeepAliveConfig {
	if budget <= 0 {
		return net.KeepAliveConfig{}
	}
	step := max(budget/30, time.Second)
	return net.KeepAliveConfig{Enable: true, Idle: 2 * step, Interval: step, Count: 5}
}

// vigil puts a presence connection under that keep-alive. Tests replace it.
var vigil = func(c net.Conn, budget time.Duration) {
	if tc := tcpOf(c); tc != nil && budget > 0 {
		_ = tc.SetKeepAliveConfig(watching(budget))
	}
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

// DialTCP opens one tuned TCP connection.
func (g *Engine) DialTCP(ctx context.Context, address string) (net.Conn, error) {
	c, e := (&net.Dialer{Timeout: g.Dial, KeepAliveConfig: probes(g.KeepAlive)}).DialContext(ctx, "tcp", address)
	if e == nil {
		tune(c, g.KeepAlive)
	}
	return c, e
}

// sound opens the TCP connection for an attempt that tests a shut gate.
//
// A path that drops packets in silence gives the kernel nothing to go by. It
// repeats the SYN after one second, then after two more, then four, and when
// the path comes back the next one may be seconds away. So while an attempt
// hangs, a further one sets out at a steady rhythm, each with a SYN of its
// own and its own repeats. What this spends is a packet per attempt: only the
// connection that comes about goes on to a handshake.
//
// The rhythm is four fifths of retry_min, 0.4 s by default, and on purpose no
// divisor of a second: the repeat one second after each SYN then falls
// halfway between two fresh ones, and the path is tried about every 0.2 s
// with a new connection only every 0.4 s.
func (g *Engine) sound(ctx context.Context, address string) (net.Conn, error) {
	return staggered(ctx, g.Dial, g.rhythm(), func(ctx context.Context) (net.Conn, error) { return g.DialTCP(ctx, address) })
}

// rhythm is how far apart the attempts of sound set out.
func (g *Engine) rhythm() time.Duration { return max(g.RetryMin*4/5, 200*time.Millisecond) }

// staggered runs dial and, for as long as no attempt has returned, starts
// another one about every beat. Whichever returns first decides, with a
// connection or with an error: an error that comes back before the time is up
// is an answer as well. The others are cancelled, and a connection one of them
// still brings is closed. Every attempt ends when limit has passed.
func staggered(ctx context.Context, limit, beat time.Duration, dial func(context.Context) (net.Conn, error)) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	type result struct {
		c net.Conn
		e error
	}
	results, decided := make(chan result), make(chan struct{})
	defer func() {
		cancel()
		close(decided)
	}()
	launch := func() {
		go func() {
			c, e := dial(ctx)
			select {
			case results <- result{c, e}:
			case <-decided:
				if c != nil {
					c.Close()
				}
			}
		}()
	}
	launch()
	for {
		next := time.NewTimer(beat*19/20 + time.Duration(rand.Int64N(int64(beat)/10+1)))
		select {
		case r := <-results:
			next.Stop()
			return r.c, r.e
		case <-next.C:
			launch()
		}
	}
}
