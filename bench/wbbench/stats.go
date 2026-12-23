package main

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"
)

// quantile is the nearest-rank definition: ascending order, item ceil(p*n).
// The epsilon only absorbs binary rounding such as 0.95*n landing just above
// an integer, it never moves the rank for real inputs.
func quantile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(p*float64(len(sorted)) - 1e-9))
	return sorted[min(max(rank, 1), len(sorted))-1]
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

type summary struct {
	N     int     `json:"n"`
	Min   float64 `json:"min"`
	Mean  float64 `json:"mean"`
	Stdev float64 `json:"stdev"`
	P50   float64 `json:"p50"`
	P90   float64 `json:"p90"`
	P95   float64 `json:"p95"`
	P99   float64 `json:"p99"`
	Max   float64 `json:"max"`
}

func summarize(values []float64) summary {
	if len(values) == 0 {
		return summary{}
	}
	v := slices.Clone(values)
	slices.Sort(v)
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	mean := sum / float64(len(v))
	sq := 0.0
	for _, x := range v {
		sq += (x - mean) * (x - mean)
	}
	return summary{
		N: len(v), Min: round3(v[0]), Mean: round3(mean), Stdev: round3(math.Sqrt(sq / float64(len(v)))),
		P50: round3(quantile(v, .50)), P90: round3(quantile(v, .90)), P95: round3(quantile(v, .95)),
		P99: round3(quantile(v, .99)), Max: round3(v[len(v)-1]),
	}
}

var errMismatch = errors.New("echoed data differs from sent data")

// Error classes. "local" means the generator itself ran out of ports or
// descriptors, which says nothing about the tunnel.
var classes = []string{"refused", "eof", "reset", "timeout", "mismatch", "local", "other"}

func classify(err error) string {
	var timeout interface{ Timeout() bool }
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errMismatch):
		return "mismatch"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.EADDRINUSE), errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE):
		return "local"
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE), errors.Is(err, net.ErrClosed):
		return "reset"
	}
	return "other"
}

type sample struct{ at, value float64 } // seconds since the start, metric value

// component collects one traffic class of a scenario, for example the typing
// sessions inside a mixed run.
type component struct {
	mu       sync.Mutex
	start    time.Time
	primary  string // metric used for the time series
	attempts int
	ok       int
	errors   map[string]int
	metrics  map[string][]sample
	events   []sample // completion time and failure flag
	up, down int64
	extra    map[string]any
}

func newComponent(primary string) *component {
	return &component{start: time.Now(), primary: primary, errors: map[string]int{}, metrics: map[string][]sample{}, extra: map[string]any{}}
}

func (c *component) observe(metric string, value float64) {
	at := time.Since(c.start).Seconds()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.metrics[metric] = append(c.metrics[metric], sample{at, value})
}

// finish counts one attempt. A failure also records how long the caller waited
// for it, since a fast refusal and a silent hang are different problems.
func (c *component) finish(err error, took time.Duration) {
	at := time.Since(c.start).Seconds()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.attempts++
	if err == nil {
		c.ok++
		c.events = append(c.events, sample{at, 0})
		return
	}
	c.errors[classify(err)]++
	c.events = append(c.events, sample{at, 1})
	c.metrics["fail_ms"] = append(c.metrics["fail_ms"], sample{at, ms(took)})
}

func (c *component) traffic(up, down int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.up += up
	c.down += down
}

func (c *component) note(key string, v any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.extra[key] = v
}

type bucket struct {
	T   int     `json:"t"`
	N   int     `json:"n"`
	OK  int     `json:"ok"`
	Err int     `json:"err"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	Max float64 `json:"max"`
}

type report struct {
	Attempts    int                  `json:"attempts"`
	OK          int                  `json:"ok"`
	Failed      int                  `json:"failed"`
	FailureRate float64              `json:"failure_rate"`
	Errors      map[string]int       `json:"errors"`
	Latency     map[string]summary   `json:"latency"`
	PerSecond   float64              `json:"ok_per_second"`
	BytesUp     int64                `json:"bytes_up"`
	BytesDown   int64                `json:"bytes_down"`
	Extra       map[string]any       `json:"extra,omitempty"`
	Series      []bucket             `json:"series,omitempty"`
	Raw         map[string][]float64 `json:"raw,omitempty"`
}

func (c *component) report(raw bool) report {
	elapsed := time.Since(c.start).Seconds()
	c.mu.Lock()
	defer c.mu.Unlock()
	r := report{Attempts: c.attempts, OK: c.ok, Failed: c.attempts - c.ok, Errors: map[string]int{}, Latency: map[string]summary{}, BytesUp: c.up, BytesDown: c.down, Extra: c.extra}
	for _, k := range classes {
		r.Errors[k] = c.errors[k]
	}
	if c.attempts > 0 {
		r.FailureRate = float64(r.Failed) / float64(c.attempts)
	}
	if elapsed > 0 {
		r.PerSecond = round3(float64(c.ok) / elapsed)
	}
	for name, rows := range c.metrics {
		values := make([]float64, len(rows))
		for i, s := range rows {
			values[i] = s.value
		}
		r.Latency[name] = summarize(values)
		if raw {
			if r.Raw == nil {
				r.Raw = map[string][]float64{}
			}
			for i := range values {
				values[i] = round3(values[i])
			}
			r.Raw[name] = values
		}
	}
	r.Series = series(c.metrics[c.primary], c.events)
	return r
}

// series groups the primary metric and the outcomes by whole seconds.
func series(rows, events []sample) []bucket {
	last := -1
	for _, s := range rows {
		last = max(last, int(s.at))
	}
	for _, s := range events {
		last = max(last, int(s.at))
	}
	if last < 0 {
		return nil
	}
	out := make([]bucket, last+1)
	groups := make([][]float64, last+1)
	for i := range out {
		out[i].T = i
	}
	for _, s := range rows {
		groups[int(s.at)] = append(groups[int(s.at)], s.value)
	}
	for _, s := range events {
		if s.value == 0 {
			out[int(s.at)].OK++
		} else {
			out[int(s.at)].Err++
		}
	}
	for i, g := range groups {
		slices.Sort(g)
		out[i].N = len(g)
		if len(g) > 0 {
			out[i].P50, out[i].P95, out[i].Max = round3(quantile(g, .5)), round3(quantile(g, .95)), round3(g[len(g)-1])
		}
	}
	return out
}
