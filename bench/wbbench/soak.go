package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// soaker produces the long mixed workload. It writes one line per window and
// keeps no per-request history, so 72 hours need as much memory as 2 minutes.
type soaker struct {
	*client
	mu     sync.Mutex
	parts  map[string]*window
	totals map[string]*totals
}

type window struct {
	values []float64
	totals
}

type totals struct {
	OK     int            `json:"ok"`
	Failed int            `json:"failed"`
	Errors map[string]int `json:"errors,omitempty"`
	Opened int            `json:"opened,omitempty"`
	Broken int            `json:"broken,omitempty"`
	Stalls int            `json:"stalls,omitempty"`
	Bytes  int64          `json:"bytes,omitempty"`
}

type windowLine struct {
	summary
	totals
}

func (w *totals) add(v totals) {
	w.OK += v.OK
	w.Failed += v.Failed
	w.Opened += v.Opened
	w.Broken += v.Broken
	w.Stalls += v.Stalls
	w.Bytes += v.Bytes
	for k, n := range v.Errors {
		if w.Errors == nil {
			w.Errors = map[string]int{}
		}
		w.Errors[k] += n
	}
}

func (s *soaker) with(part string, f func(*window)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.parts[part]
	if w == nil {
		w = &window{}
		s.parts[part] = w
	}
	f(w)
}

func (s *soaker) failed(part string, err error) {
	s.with(part, func(w *window) {
		w.Failed++
		if w.Errors == nil {
			w.Errors = map[string]int{}
		}
		w.Errors[classify(err)]++
	})
}

func (s *soaker) flush(final bool) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	parts := map[string]windowLine{}
	for name, w := range s.parts {
		parts[name] = windowLine{summarize(w.values), w.totals}
		t := s.totals[name]
		if t == nil {
			t = &totals{}
			s.totals[name] = t
		}
		t.add(w.totals)
	}
	s.parts = map[string]*window{}
	line := map[string]any{"k": "win", "t": unixMS(time.Now()), "parts": parts}
	if final {
		line["k"] = "end"
		line["totals"] = s.totals
	}
	return line
}

func runSoak(args []string) error {
	f := newFlags("soak")
	addr := f.String("addr", "127.0.0.1:17681", "access listener")
	duration := f.Duration("duration", 30*time.Minute, "total time")
	report := f.Duration("window", time.Minute, "reporting window")
	terminals := f.Int("terminals", 4, "long typing sessions, reopened after a loss")
	typing := f.Duration("typing", 200*time.Millisecond, "key interval of each session")
	sockets := f.Int("sockets", 4, "long WebSocket sessions, reopened after a loss")
	message := f.Duration("message", time.Second, "message interval of each WebSocket session")
	short := f.Duration("short", 2*time.Second, "interval of single short connections")
	bulk := f.Duration("bulk", 5*time.Minute, "interval of file transfers, 0 = none")
	size := f.Int("bulk-mib", 16, "size of each file transfer, first down, then up")
	timeout := f.Duration("timeout", 20*time.Second, "limit of one request")
	name := f.String("run", "", "8 hex digits naming the run in the target ledger")
	out := f.String("out", "", "append JSON lines to this file instead of stdout")
	lanesOut := f.String("lanes", "", "write the final attempt book to this file")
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
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	s := &soaker{client: newClient(*addr, run, *timeout), parts: map[string]*window{}, totals: map[string]*totals{}}
	writeJSON(w, map[string]any{"k": "meta", "t": unixMS(time.Now()), "run": fmt.Sprintf("%08x", run), "quantile": quantileRule, "window_s": report.Seconds(), "duration_s": duration.Seconds(),
		"terminals": *terminals, "typing_ms": ms(*typing), "sockets": *sockets, "message_ms": ms(*message), "short_ms": ms(*short), "bulk_s": bulk.Seconds(), "bulk_mib": *size})
	var wg sync.WaitGroup
	hold := func(part string, lane uint32, open opener, size int, every time.Duration) {
		wg.Go(func() {
			for ctx.Err() == nil {
				id := s.next(lane)
				conn, _, err := open(ctx, id, size)
				if err != nil {
					if ctx.Err() == nil {
						s.failed(part, err)
					}
					pause(ctx, time.Second)
					continue
				}
				s.with(part, func(w *window) { w.Opened++ })
				_, err = typeUntil(ctx, conn, every, time.Second, func(at, now time.Time, stalled bool) {
					s.with(part, func(w *window) {
						w.OK++
						w.values = append(w.values, ms(now.Sub(at)))
						if stalled {
							w.Stalls++
						}
					})
				})
				if ctx.Err() == nil {
					s.failed(part, err)
					s.with(part, func(w *window) { w.Broken++ })
				}
			}
		})
	}
	for i := range *terminals {
		hold("keys", laneSession+uint32(i), s.openEcho, 1, *typing)
	}
	for i := range *sockets {
		hold("ws", laneSession+1024+uint32(i), s.openWebSocket, 128, *message)
	}
	wg.Go(func() {
		for pause(ctx, *short) {
			// A request that is still running at the end finishes normally.
			t, err := s.request(context.WithoutCancel(ctx), s.next(0), headerSize)
			if err != nil {
				s.failed("short", err)
				continue
			}
			s.with("short", func(w *window) { w.OK++; w.values = append(w.values, ms(t.total)) })
		}
	})
	if *bulk > 0 {
		wg.Go(func() {
			for n := 0; pause(ctx, *bulk); n++ {
				background := context.WithoutCancel(ctx)
				bytes := int64(*size) * mib
				part, id := "down", s.next(laneBulk)
				var r transfer
				var err error
				if n%2 == 0 {
					r, err = s.download(background, id, bytes, 5*time.Minute, nil)
				} else {
					part = "up"
					r, err = s.upload(background, id, bytes, 5*time.Minute)
				}
				if err != nil {
					s.failed(part, err)
					continue
				}
				s.with(part, func(w *window) { w.OK++; w.Bytes += r.bytes; w.values = append(w.values, r.rate) })
			}
		})
	}
	tick := time.NewTicker(*report)
	defer tick.Stop()
	for running := true; running; {
		select {
		case <-tick.C:
			if err := writeJSON(w, s.flush(false)); err != nil {
				return err
			}
		case <-ctx.Done():
			running = false
		}
	}
	wg.Wait()
	if *lanesOut != "" {
		b, _ := json.Marshal(map[string]any{"run": fmt.Sprintf("%08x", run), "lanes": s.export()})
		if err := os.WriteFile(*lanesOut, append(b, '\n'), 0o600); err != nil {
			return err
		}
	}
	return writeJSON(w, s.flush(true))
}
