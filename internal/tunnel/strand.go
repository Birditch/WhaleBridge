package tunnel

import (
	"errors"
	"net"
	"time"
)

// A stream that has been given the go-ahead is only bytes passed along: no
// heartbeat of the protocol runs on it. When the other end vanishes without a
// word, because the device's router forgot the mapping or the laptop moved to
// another network, nothing arrives to say so. What is written stays
// unacknowledged, and whoever sits at the near end waits in front of a
// terminal that no longer answers, until the applications give up by
// themselves.
//
// The kernel knows, and is asked in two ways:
//
//   - every few seconds about every stream: one whose data has been resent
//     again and again while nothing at all was heard from the peer for the
//     whole keep-alive budget is ended (sweep);
//   - at once when a device registers anew. It has just reached the relay on a
//     fresh connection, so the path works. A stream from before that has still
//     heard nothing a few seconds later is on a path that is gone, and is
//     ended then, which lets its visitor reconnect right away (review). An
//     access side does the same with its own streams when its presence
//     connection had to be made anew.
//
// A consumer that has merely stopped reading is not mistaken for a dead one:
// what it was sent is acknowledged, the rest waits unsent, and it goes on
// answering the probes of its closed window.

var (
	reviewAfter = 5 * time.Second // how long a stream from before gets to show it is alive once its device is back
	reviewStep  = time.Second     // how often it is looked at meanwhile
)

const (
	reviewTries = 2 // resends in a row that make unanswered data count once reviewAfter has passed
	strandTries = 5 // and those that have to go with a whole budget of silence
)

// errStranded ends a stream whose peer has stopped answering.
var errStranded = errors.New("peer no longer acknowledges")

// pulse is what the kernel knows about the far end of a connection.
type pulse struct {
	silent time.Duration // since anything arrived from it, data or acknowledgement
	owed   bool          // data is out that it has not acknowledged
	resent uint8         // times in a row the kernel has sent that again on its timer
}

// stranded reports whether data has gone unanswered through tries resends
// while the peer was not heard from at all for quiet.
func (p pulse) stranded(quiet time.Duration, tries uint8) bool {
	return p.owed && p.resent >= tries && p.silent >= quiet
}

// tcpOf finds the TCP connection under a TLS session or a tracked dial.
func tcpOf(c net.Conn) *net.TCPConn {
	for range 4 {
		switch v := c.(type) {
		case *net.TCPConn:
			return v
		case *tracked:
			c = v.Conn
		case interface{ NetConn() net.Conn }:
			c = v.NetConn()
		default:
			return nil
		}
	}
	return nil
}

// hurry has the kernel find out within a few seconds whether the peer of an
// established connection still answers: an idle one is probed at once, and
// where the system allows it unanswered data is given up on as quickly.
var hurry = func(c net.Conn, within time.Duration) {
	tc := tcpOf(c)
	if tc == nil {
		return
	}
	step := max(within/5, time.Second)
	_ = tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: step, Interval: step, Count: 3})
	if raw, e := tc.SyscallConn(); e == nil {
		_ = raw.Control(func(fd uintptr) { unackedLimit(fd, within) })
	}
}

// calm puts back the patience a connection is given the rest of the time.
var calm = func(c net.Conn, budget time.Duration) {
	if tc := tcpOf(c); tc != nil {
		tune(tc, budget)
	}
}

// track and forget keep the streams of a tunnel that are under way.
func (t *Tunnel) track(s *session) {
	t.Mu.Lock()
	if t.live == nil {
		t.live = map[*session]struct{}{}
	}
	t.live[s] = struct{}{}
	t.Mu.Unlock()
}

func (t *Tunnel) forget(s *session) {
	t.Mu.Lock()
	delete(t.live, s)
	t.Mu.Unlock()
}

func (t *Tunnel) under() []*session {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	if len(t.live) == 0 {
		return nil
	}
	out := make([]*session, 0, len(t.live))
	for s := range t.live {
		out = append(out, s)
	}
	return out
}

// sweep ends every stream one of whose ends has not been heard from for the
// whole keep-alive budget while the kernel kept resending. That is the limit
// TCP_RXT_CONNDROPTIME sets on macOS, kept here where the system has no such
// option that would spare a paused consumer.
func (g *Engine) sweep() {
	for _, t := range g.Tunnels() {
		for _, s := range t.under() {
			for _, c := range [2]net.Conn{s.a, s.b} {
				if p, ok := feel(c); ok && p.stranded(g.KeepAlive, strandTries) {
					s.abort(errStranded)
					break
				}
			}
		}
	}
}

// review looks again at the streams a tunnel was carrying when its device
// registered anew, or, on an access side, when this side reached the relay
// anew. The end of each that crosses the path in question, the device's on a
// relay and the relay's on an access side, is hurried, so the kernel probes
// the idle ones and ends those that do not answer. Whatever is heard from a
// peer after that settles it: the stream is given back its usual patience.
// One that has heard nothing by reviewAfter and has data out that was resent
// in vain is ended here. Another registration in the meantime starts the
// review over.
func (g *Engine) review(t *Tunnel) {
	turn := t.reviews.Add(1)
	if g.KeepAlive <= 0 {
		return
	}
	old := t.under()
	if len(old) == 0 {
		return
	}
	for _, s := range old {
		hurry(s.a, reviewAfter)
	}
	begun := time.Now()
	g.wg.Go(func() {
		tick := time.NewTicker(reviewStep)
		defer tick.Stop()
		for len(old) > 0 {
			select {
			case <-g.ctx.Done():
				return
			case <-tick.C:
			}
			if t.reviews.Load() != turn {
				return
			}
			spent, rest := time.Since(begun), old[:0]
			for _, s := range old {
				p, known := feel(s.a)
				switch {
				case s.over(): // by itself: the kernel's probes went unanswered, or the peers closed it
				case known && p.silent < spent:
					calm(s.a, g.KeepAlive)
				case spent < reviewAfter:
					rest = append(rest, s)
				case known && p.stranded(reviewAfter, reviewTries):
					s.abort(errStranded)
				case spent < 2*reviewAfter:
					// Not known here, or written to a moment ago: the
					// kernel has not tried often enough yet.
					rest = append(rest, s)
				default:
					calm(s.a, g.KeepAlive)
				}
			}
			old = rest
		}
	})
}
