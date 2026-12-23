package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os/signal"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type loadOptions struct {
	access, scenario, direction, name, out string
	concurrency, size, count, minimum      int
	bursts, streams                        int
	duration, limit, interval, patience    time.Duration
	quiet, idle, preflight                 time.Duration
	raw                                    bool
}

func (o *loadOptions) register(f *flag.FlagSet) {
	f.StringVar(&o.access, "addr", "127.0.0.1:17681", "access listener")
	f.StringVar(&o.scenario, "scenario", "short", "short, burst, ws, keys, msgs, bulk, duplex, mixed, idle or halfclose")
	f.IntVar(&o.concurrency, "c", 1, "parallel workers or sessions")
	f.DurationVar(&o.duration, "duration", 10*time.Second, "measuring time, for bulk the cap of each direction")
	f.DurationVar(&o.limit, "limit", 0, "hard stop while waiting for -min samples, default 3 x duration")
	f.IntVar(&o.count, "count", 0, "stop after this many attempts, 0 = by time")
	f.IntVar(&o.minimum, "min", 0, "keep going after -duration until this many attempts were made")
	f.IntVar(&o.size, "size", 64, "bytes per request or message, for bulk MiB per direction")
	f.DurationVar(&o.interval, "interval", 0, "pause between requests, or send schedule of sessions")
	f.DurationVar(&o.patience, "timeout", 20*time.Second, "limit of one request or one echo")
	f.IntVar(&o.bursts, "bursts", 5, "burst: number of bursts")
	f.DurationVar(&o.quiet, "quiet", 3*time.Second, "burst: silence before each burst")
	f.DurationVar(&o.idle, "idle", 30*time.Second, "idle: silence before the measured echo")
	f.IntVar(&o.streams, "streams", 1, "mixed: number of bulk downloads")
	f.StringVar(&o.direction, "direction", "both", "bulk: down, up or both (one after the other)")
	f.DurationVar(&o.preflight, "preflight", 30*time.Second, "wait this long for a first working request before measuring")
	f.StringVar(&o.name, "run", "", "8 hex digits naming the run in the target ledger, default random")
	f.BoolVar(&o.raw, "raw", false, "include every latency sample")
	f.StringVar(&o.out, "out", "", "append the JSON result to this file instead of stdout")
}

func parseRun(s string) (uint32, error) {
	if s == "" {
		return rand.Uint32(), nil
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 8 {
		return 0, errors.New("run must be 8 hex digits")
	}
	return uint32(v), nil
}

type loadResult struct {
	Tool       string              `json:"tool"`
	Schema     int                 `json:"schema"`
	Quantile   string              `json:"quantile"`
	Scenario   string              `json:"scenario"`
	Run        string              `json:"run"`
	Params     map[string]any      `json:"params"`
	Preflight  int                 `json:"preflight_failures"`
	Start      float64             `json:"start_ms"`
	End        float64             `json:"end_ms"`
	Components map[string]report   `json:"components"`
	Lanes      map[string]*laneLog `json:"lanes"`
}

const quantileRule = "nearest-rank: ascending order, item ceil(p*n)"

type loader struct {
	*client
	loadOptions
	mu         sync.Mutex
	components map[string]*component
}

func (l *loader) component(name, primary string) *component {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := newComponent(primary)
	l.components[name] = c
	return c
}

func runLoad(args []string) error {
	var o loadOptions
	f := newFlags("load")
	o.register(f)
	if err := f.Parse(args); err != nil {
		return err
	}
	run, err := parseRun(o.name)
	if err != nil {
		return err
	}
	scenarios := map[string]func(*loader, context.Context){
		"short": (*loader).short, "burst": (*loader).burst, "ws": (*loader).webSocket, "keys": (*loader).keys,
		"msgs": (*loader).messages, "bulk": (*loader).bulk, "duplex": (*loader).duplex, "mixed": (*loader).mixed,
		"idle": (*loader).idleEcho, "halfclose": (*loader).halfClose,
	}
	play := scenarios[o.scenario]
	if play == nil {
		return fmt.Errorf("unknown scenario %q", o.scenario)
	}
	if o.scenario != "bulk" && o.scenario != "halfclose" && (o.size < 1 || o.size > 1<<20) ||
		(o.scenario == "short" || o.scenario == "burst") && o.size < headerSize {
		return errors.New("size out of range for this scenario, short requests need at least 64 bytes")
	}
	if o.limit == 0 {
		o.limit = 3 * o.duration
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	l := &loader{client: newClient(o.access, run, o.patience), loadOptions: o, components: map[string]*component{}}
	result := loadResult{Tool: "wbbench", Schema: schema, Quantile: quantileRule, Scenario: o.scenario, Run: fmt.Sprintf("%08x", run)}
	result.Params = map[string]any{"concurrency": o.concurrency, "duration_s": o.duration.Seconds(), "size": o.size, "interval_ms": ms(o.interval), "timeout_s": o.patience.Seconds(), "min": o.minimum}
	switch o.scenario {
	case "burst":
		result.Params["bursts"], result.Params["quiet_s"] = o.bursts, o.quiet.Seconds()
	case "idle":
		result.Params["idle_s"] = o.idle.Seconds()
	case "mixed":
		result.Params["streams"] = o.streams
	case "bulk":
		result.Params["direction"] = o.direction
	}
	if result.Preflight, err = l.ready(ctx); err != nil {
		return err
	}
	result.Start = unixMS(time.Now())
	play(l, ctx)
	result.End = unixMS(time.Now())
	result.Components = map[string]report{}
	for name, c := range l.components {
		result.Components[name] = c.report(o.raw)
	}
	result.Lanes = l.export()
	w, err := output(o.out)
	if err != nil {
		return err
	}
	defer w.Close()
	return writeJSON(w, result)
}

// Lane numbers partition the ledger. Preflight requests use their own lane so
// that their expected failures never count against a scenario.
const (
	lanePreflight = 1 << 20
	laneBulk      = 2 << 20
)

func (l *loader) ready(ctx context.Context) (failures int, err error) {
	if l.preflight <= 0 {
		return 0, nil
	}
	for end := time.Now().Add(l.preflight); ; failures++ {
		if _, err = l.request(ctx, l.next(lanePreflight), headerSize); err == nil {
			return failures, nil
		}
		if time.Now().After(end) || ctx.Err() != nil {
			return failures, fmt.Errorf("tunnel not usable before the measurement: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func pause(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (l *loader) workers(run func(lane uint32)) {
	var wg sync.WaitGroup
	for i := range l.concurrency {
		wg.Go(func() { run(uint32(i)) })
	}
	wg.Wait()
}

func (c *component) timings(t timing, err error) {
	c.finish(err, t.total)
	if err == nil {
		c.observe("connect_ms", ms(t.connect))
		c.observe("first_byte_ms", ms(t.first))
		c.observe("total_ms", ms(t.total))
	}
}

// short repeats connect, send 64 bytes, read the echo, close.
func (l *loader) short(ctx context.Context) {
	comp := l.component("short", "total_ms")
	tickets := struct {
		sync.Mutex
		used int
	}{}
	more := func() bool {
		tickets.Lock()
		defer tickets.Unlock()
		elapsed := time.Since(comp.start)
		if l.count > 0 && tickets.used >= l.count || elapsed > l.limit ||
			l.count == 0 && elapsed > l.duration && tickets.used >= l.minimum {
			return false
		}
		tickets.used++
		return true
	}
	l.workers(func(lane uint32) {
		for ctx.Err() == nil && more() {
			t, err := l.request(ctx, l.next(lane), l.size)
			comp.timings(t, err)
			if !pause(ctx, l.interval) {
				return
			}
		}
	})
}

// burst fires all workers at the same moment after a silent period.
func (l *loader) burst(ctx context.Context) {
	comp := l.component("burst", "total_ms")
	for range l.bursts {
		if !pause(ctx, l.quiet) {
			return
		}
		begin := time.Now()
		l.workers(func(lane uint32) {
			t, err := l.request(ctx, l.next(lane), l.size)
			comp.timings(t, err)
		})
		comp.observe("all_done_ms", ms(time.Since(begin)))
	}
}

type opener func(ctx context.Context, id ident, size int) (stream, timing, error)

// pulse keeps one session open and sends numbered messages on a fixed
// schedule, independent of the echoes. Latency runs from the write to the
// verified echo, so a stalled tunnel shows up in every message sent meanwhile.
func (l *loader) pulse(ctx context.Context, comp *component, lane uint32, open opener, size int, interval time.Duration, until time.Time) {
	for ctx.Err() == nil && time.Now().Before(until) {
		s, t, err := open(ctx, l.next(lane), size)
		if err != nil {
			comp.finish(err, t.total)
			comp.count("setup_failed", 1)
			pause(ctx, 200*time.Millisecond)
			continue
		}
		comp.observe("connect_ms", ms(t.connect))
		comp.observe("setup_ms", ms(t.first))
		comp.count("sessions", 1)
		err = l.drive(ctx, comp, s, interval, until)
		s.net().Close()
		if err == nil {
			return // the schedule is complete, only broken sessions are replaced
		}
		comp.count("sessions_broken", 1)
		comp.count("broken_"+classify(err), 1)
	}
}

func (c *component) count(key string, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, _ := c.extra[key].(int)
	c.extra[key] = v + n
}

func (l *loader) drive(ctx context.Context, comp *component, s stream, interval time.Duration, until time.Time) error {
	marks := make(chan time.Time, 1<<16)
	ended := make(chan error, 1)
	received := 0
	go func() {
		for seq := uint64(0); ; seq++ {
			at, more := <-marks
			if !more {
				ended <- nil
				return
			}
			s.net().SetReadDeadline(at.Add(l.timeout))
			if err := s.recv(seq); err != nil {
				ended <- err
				return
			}
			received++
			took := time.Since(at)
			comp.finish(nil, took)
			comp.observe("echo_ms", ms(took))
		}
	}()
	sent := 0
	abandon := func(err error) error {
		s.net().Close()
		if err == nil {
			err = <-ended
		} else {
			<-ended
		}
		for range sent - received {
			comp.finish(err, 0)
		}
		return err
	}
	begin := time.Now()
	for {
		due := begin.Add(time.Duration(sent) * interval)
		if due.After(until) {
			break
		}
		if !pause(ctx, time.Until(due)) {
			break
		}
		select {
		case err := <-ended:
			ended <- err
			return abandon(nil)
		default:
		}
		now := time.Now()
		marks <- now
		sent++
		s.net().SetWriteDeadline(now.Add(l.timeout))
		if err := s.send(uint64(sent - 1)); err != nil {
			close(marks)
			return abandon(err)
		}
	}
	close(marks)
	if err := <-ended; err != nil {
		ended <- err
		return abandon(nil)
	}
	s.net().SetDeadline(time.Now().Add(l.timeout))
	return s.finish()
}

func (l *loader) sessions(ctx context.Context, name string, open opener, size int, interval time.Duration) {
	comp := l.component(name, "echo_ms")
	until := time.Now().Add(l.duration)
	l.workers(func(lane uint32) {
		// Spread the schedules, real users do not type in lockstep.
		at := interval * time.Duration(lane) / time.Duration(l.concurrency)
		if pause(ctx, at) {
			l.pulse(ctx, comp, lane, open, size, interval, until)
		}
	})
}

func (l *loader) every(d time.Duration) time.Duration {
	if l.interval > 0 {
		return l.interval
	}
	return d
}

func (l *loader) keys(ctx context.Context) {
	l.sessions(ctx, "keys", l.openEcho, 1, l.every(50*time.Millisecond))
}
func (l *loader) messages(ctx context.Context) {
	l.sessions(ctx, "msgs", l.openEcho, l.size, l.every(5*time.Millisecond))
}

// webSocket opens all sessions at once, so setup_ms includes the connection
// storm of an application restart.
func (l *loader) webSocket(ctx context.Context) {
	comp := l.component("ws", "echo_ms")
	interval := l.every(200 * time.Millisecond)
	until := time.Now().Add(l.duration)
	l.workers(func(lane uint32) { l.pulse(ctx, comp, lane, l.openWebSocket, l.size, interval, until) })
}

func (c *component) transferred(direction string, r transfer, err error) {
	c.finish(err, r.total)
	if direction == "down" {
		c.traffic(0, r.bytes)
	} else {
		c.traffic(r.bytes, 0)
	}
	if err != nil {
		return
	}
	c.observe("mib_s", r.rate)
	c.observe("steady_mib_s", r.steady)
	c.observe("total_ms", ms(r.total))
	if direction == "down" {
		c.observe("first_byte_ms", ms(r.first))
	}
}

// bulk moves one file per worker and direction. -size is in MiB here.
func (l *loader) bulk(ctx context.Context) {
	size := int64(l.size) * mib
	if l.direction != "up" {
		comp := l.component("down", "mib_s")
		l.workers(func(lane uint32) {
			r, err := l.download(ctx, l.next(laneBulk+lane), size, l.duration, nil)
			comp.transferred("down", r, err)
		})
	}
	if l.direction != "down" {
		comp := l.component("up", "mib_s")
		l.workers(func(lane uint32) {
			r, err := l.upload(ctx, l.next(laneBulk+lane), size, l.duration)
			comp.transferred("up", r, err)
		})
	}
}

func (l *loader) duplex(ctx context.Context) {
	down, up := l.component("down", "mib_s"), l.component("up", "mib_s")
	l.workers(func(lane uint32) {
		u, d, err := l.exchange(ctx, l.next(laneBulk+lane), l.duration)
		up.transferred("up", u, err)
		down.transferred("down", d, err)
	})
}

// mixed measures typing latency while downloads saturate the same tunnel. The
// first second only lets the downloads leave slow start.
func (l *loader) mixed(ctx context.Context) {
	down := l.component("down", "mib_s")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range l.streams {
		wg.Go(func() {
			r, err := l.download(ctx, l.next(laneBulk+uint32(i)), 0, l.duration+time.Minute, stop)
			down.transferred("down", r, err)
		})
	}
	pause(ctx, time.Second)
	l.keys(ctx)
	close(stop)
	wg.Wait()
}

// idleEcho verifies that a silent session still works and measures its first
// echo. Every session is one attempt.
func (l *loader) idleEcho(ctx context.Context) {
	comp := l.component("idle", "after_idle_ms")
	l.workers(func(lane uint32) {
		begin := time.Now()
		s, t, err := l.openEcho(ctx, l.next(lane), 1)
		if err != nil {
			comp.finish(err, t.total)
			return
		}
		defer s.net().Close()
		ping := func(seq uint64, metric string) error {
			at := time.Now()
			s.net().SetDeadline(at.Add(l.timeout))
			err := s.send(seq)
			if err == nil {
				err = s.recv(seq)
			}
			if err == nil {
				comp.observe(metric, ms(time.Since(at)))
			}
			return err
		}
		if err = ping(0, "before_idle_ms"); err == nil {
			pause(ctx, l.idle)
			if err = ping(1, "after_idle_ms"); err == nil {
				err = s.finish()
			}
		}
		comp.finish(err, time.Since(begin))
	})
}

// halfClose sends a body, closes only the sending side and must then read the
// identical body followed by EOF. -size is in KiB here.
func (l *loader) halfClose(ctx context.Context) {
	comp := l.component("halfclose", "total_ms")
	body := make([]byte, l.size<<10)
	fill(body, 0)
	l.workers(func(lane uint32) {
		for n := 0; ctx.Err() == nil && time.Since(comp.start) < l.duration && (l.count == 0 || n < l.count); n++ {
			begin := time.Now()
			id := l.next(lane)
			got, err := l.reflect(ctx, id, body)
			comp.finish(err, time.Since(begin))
			comp.traffic(int64(len(body)), int64(got))
			if err == nil {
				comp.observe("total_ms", ms(time.Since(begin)))
			}
		}
	})
}

func (l *loader) reflect(ctx context.Context, id ident, body []byte) (int, error) {
	s, _, err := l.openEcho(ctx, id, 1)
	if err != nil {
		return 0, err
	}
	c := s.net()
	defer c.Close()
	c.SetDeadline(time.Now().Add(l.timeout))
	sent := make(chan error, 1)
	go func() {
		_, err := c.Write(body)
		if err == nil {
			err = c.CloseWrite()
		}
		sent <- err
	}()
	got, err := io.ReadAll(s.(*echoStream).br)
	if err == nil {
		err = <-sent
	}
	switch {
	case err != nil:
	case len(got) < len(body) && bytes.HasPrefix(body, got):
		err = io.ErrUnexpectedEOF
	case !slices.Equal(got, body):
		err = errMismatch
	}
	if err != nil {
		l.fail(id)
	}
	return len(got), err
}
