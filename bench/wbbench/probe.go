package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// prober watches a tunnel from the application side while faults happen. New
// requests start on a fixed schedule whether or not earlier ones returned, so
// a hanging tunnel cannot hide behind a waiting client.
type prober struct {
	mu        sync.Mutex
	w         *bufio.Writer
	interval  time.Duration
	typing    time.Duration
	stall     time.Duration
	routes    []*client
	perRoute  int
	requests  sync.WaitGroup
	keepAlive sync.WaitGroup
}

type probeLine struct {
	Kind    string  `json:"k"` // meta, req, ses, end
	Route   int     `json:"route"`
	Seq     uint64  `json:"seq,omitempty"`
	ID      int     `json:"id,omitempty"`
	Event   string  `json:"ev,omitempty"` // ses: open, alive, stall, lost, refused
	Start   float64 `json:"start,omitempty"`
	T       float64 `json:"t"` // completion or event time, unix milliseconds
	OK      bool    `json:"ok,omitempty"`
	Error   string  `json:"err,omitempty"`
	Connect float64 `json:"connect_ms,omitempty"`
	First   float64 `json:"first_ms,omitempty"`
	Total   float64 `json:"total_ms,omitempty"`
	MS      float64 `json:"ms,omitempty"`
	Failed  int     `json:"failed,omitempty"`
}

func (p *prober) emit(v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	writeJSON(p.w, v)
	p.w.Flush()
}

const laneSession = 3 << 20

func runProbe(args []string) error {
	f := newFlags("probe")
	addrs := f.String("addr", "127.0.0.1:17681", "access listeners, comma separated, one per route")
	interval := f.Duration("interval", 400*time.Millisecond, "a new request per route every interval. 400 ms keeps fewer than 32 requests waiting under the default 12 s wait")
	timeout := f.Duration("timeout", 15*time.Second, "limit of one request")
	sessions := f.Int("sessions", 1, "long typing sessions per route, reconnecting after a loss")
	typing := f.Duration("typing", 200*time.Millisecond, "key interval of the long sessions")
	stall := f.Duration("stall", time.Second, "an echo slower than this is reported as a stall")
	duration := f.Duration("duration", 0, "stop after this time, 0 = until stdin closes or a signal arrives")
	grace := f.Duration("grace", 2*time.Second, "wait this long for running requests at the end, then abandon them")
	name := f.String("run", "", "8 hex digits naming the run in the target ledger")
	out := f.String("out", "", "append to this file instead of stdout")
	if err := f.Parse(args); err != nil {
		return err
	}
	run, err := parseRun(*name)
	if err != nil {
		return err
	}
	w, err := output(*out)
	if err != nil {
		return err
	}
	defer w.Close()
	p := &prober{w: bufio.NewWriter(w), interval: *interval, typing: *typing, stall: *stall, perRoute: *sessions}
	for _, a := range strings.Split(*addrs, ",") {
		c := newClient(a, run, *timeout)
		if len(p.routes) > 0 {
			c.attempts = p.routes[0].attempts // the route index is part of the lane
		}
		p.routes = append(p.routes, c)
	}
	sig, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	launch, stopLaunch := context.WithCancel(sig)
	defer stopLaunch()
	hard, abandon := context.WithCancel(context.Background())
	defer abandon()
	p.emit(map[string]any{"k": "meta", "t": unixMS(time.Now()), "run": fmt.Sprintf("%08x", run), "routes": len(p.routes), "interval_ms": ms(*interval), "timeout_ms": ms(*timeout), "sessions": *sessions, "typing_ms": ms(*typing), "stall_ms": ms(*stall)})
	var loops sync.WaitGroup
	for i, c := range p.routes {
		loops.Go(func() { p.schedule(launch, hard, i, c) })
		for id := range *sessions {
			p.keepAlive.Go(func() { p.session(launch, i, id, c) })
		}
	}
	var after <-chan time.Time
	if *duration > 0 {
		after = time.After(*duration)
	}
	select {
	case <-sig.Done():
	case <-untilEOF(*duration == 0):
	case <-after:
	}
	stopLaunch()
	loops.Wait()
	finished := make(chan struct{})
	go func() { p.requests.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(*grace):
		abandon()
		<-finished
	}
	p.keepAlive.Wait()
	p.emit(map[string]any{"k": "end", "t": unixMS(time.Now()), "lanes": p.routes[0].export()})
	return nil
}

func (p *prober) schedule(launch, hard context.Context, route int, c *client) {
	begin := time.Now().Add(p.interval * time.Duration(route) / time.Duration(len(p.routes)))
	for n := 0; ; n++ {
		if !pause(launch, time.Until(begin.Add(time.Duration(n)*p.interval))) {
			return
		}
		p.requests.Go(func() {
			id := c.next(uint32(route))
			start := time.Now()
			t, err := c.request(hard, id, headerSize)
			class := classify(err)
			if err != nil && hard.Err() != nil {
				class = "abandoned" // the observation ended first, not a verdict
			}
			p.emit(probeLine{Kind: "req", Route: route, Seq: id.seq, Start: unixMS(start), T: unixMS(time.Now()), OK: err == nil, Error: class, Connect: round3(ms(t.connect)), First: round3(ms(t.first)), Total: round3(ms(t.total))})
		})
	}
}

// session plays a user who keeps typing in one terminal. It never gives up on
// its own: how long the tunnel leaves a dead session hanging is a result.
func (p *prober) session(ctx context.Context, route, id int, c *client) {
	lane := uint32(laneSession + route*256 + id)
	refused := 0
	for ctx.Err() == nil {
		s, t, err := c.openEcho(ctx, c.next(lane), 1)
		if err != nil {
			if refused == 0 && ctx.Err() == nil {
				p.emit(probeLine{Kind: "ses", Route: route, ID: id, Event: "refused", T: unixMS(time.Now()), Error: classify(err)})
			}
			refused++
			pause(ctx, 500*time.Millisecond)
			continue
		}
		p.emit(probeLine{Kind: "ses", Route: route, ID: id, Event: "open", T: unixMS(time.Now()), First: round3(ms(t.first)), Failed: refused})
		refused = 0
		alive := time.Now()
		last, err := typeUntil(ctx, s, p.typing, p.stall, func(at, now time.Time, stalled bool) {
			// One sign of life per second separates a session that was never
			// touched from one that still hangs.
			if now.Sub(alive) >= time.Second {
				alive = now
				p.emit(probeLine{Kind: "ses", Route: route, ID: id, Event: "alive", Start: unixMS(at), T: unixMS(now)})
			}
			if stalled {
				p.emit(probeLine{Kind: "ses", Route: route, ID: id, Event: "stall", Start: unixMS(at), T: unixMS(now), MS: round3(ms(now.Sub(at)))})
			}
		})
		if ctx.Err() == nil {
			p.emit(probeLine{Kind: "ses", Route: route, ID: id, Event: "lost", Start: unixMS(last), T: unixMS(time.Now()), Error: classify(err), MS: round3(ms(time.Since(last)))})
		}
	}
}

// typeUntil sends one key per interval and reports each verified echo. The
// first echo that needed longer than stall is flagged, the backlog delivered
// behind it belongs to the same interruption and is not. It returns the time
// of the last good echo.
func typeUntil(ctx context.Context, s stream, interval, stall time.Duration, seen func(at, now time.Time, stalled bool)) (time.Time, error) {
	c := s.net()
	defer c.Close()
	marks := make(chan time.Time, 1<<18)
	ended := make(chan error, 1)
	last := time.Now()
	go func() {
		var resumed time.Time
		for seq := uint64(0); ; seq++ {
			at, more := <-marks
			if !more {
				ended <- nil
				return
			}
			if err := s.recv(seq); err != nil {
				ended <- err
				return
			}
			last = time.Now()
			stalled := last.Sub(at) > stall && !at.Before(resumed)
			if stalled {
				resumed = last
			}
			seen(at, last, stalled)
		}
	}()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for seq := uint64(0); ; seq++ {
		select {
		case <-ctx.Done():
			c.Close()
			close(marks)
			<-ended
			return last, ctx.Err()
		case err := <-ended:
			return last, err
		case <-tick.C:
		}
		select {
		case marks <- time.Now():
		default:
			c.Close()
			close(marks)
			<-ended
			return last, io.ErrShortWrite
		}
		// A full send buffer blocks here. The echo reader still notices a reset
		// and closes the connection below through its own error.
		if err := s.send(seq); err != nil {
			close(marks)
			<-ended
			return last, err
		}
	}
}
