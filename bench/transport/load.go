package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

const fetchEvery = 1500 * time.Millisecond

// LoadOut is the raw output of the client process. Times are milliseconds
// relative to the start of the measurement window.
type LoadOut struct {
	Window
	// Per stream: [send time, latency]. A negative latency marks a
	// message without an answer, its absolute value is the age at the end.
	Echo      [][][2]float64 `json:"echo"`
	DownBytes int64          `json:"down_bytes"`
	// Pauses of a download longer than 100 ms, as [from, to].
	Gaps   [][2]float64 `json:"gaps"`
	Fetch  []float64    `json:"fetch,omitempty"` // duration of every fetch started in the window
	Usage  Usage        `json:"usage"`
	LagP99 float64      `json:"lag_p99_ms"` // wake-up delay of the senders, a CPU contention indicator
	Errors []string     `json:"errors,omitempty"`
}

func ms(d time.Duration) float64 { return math.Round(float64(d.Microseconds())/10) / 100 }

// pattern makes every payload byte depend on stream and offset, so reordered,
// duplicated or crossed data is detected and not just counted.
func pattern(id int, off int64) byte { return byte(off*131 + off>>8*17 + int64(id)*29) }

type message struct {
	end int64 // stream offset after the last byte
	at  time.Time
}

// talker sends short messages on a fixed schedule and never waits for the
// answer, like a person typing. A message that had to wait behind a blocked
// write counts from its scheduled time, so stalls show up in the numbers
// instead of silently pausing the load (coordinated omission).
type talker struct {
	id   int
	s    io.ReadWriteCloser
	mu   sync.Mutex
	wait []message
	echo [][2]float64
	lag  []float64
	err  error
}

func (t *talker) fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err == nil {
		t.err = fmt.Errorf("stream %d: %w", t.id, err)
	}
}

func upTo(r *rand.Rand, d time.Duration) time.Duration { return time.Duration(r.Int64N(int64(d))) }

func (t *talker) talk(from, until time.Time, r *rand.Rand, silence []Window) {
	var buf [64]byte
	var off int64
	for next := from.Add(upTo(r, 100*time.Millisecond)); next.Before(until); next = next.Add(50*time.Millisecond + upTo(r, 50*time.Millisecond)) {
		for _, w := range silence {
			if next.UnixNano() > w.T0 && next.UnixNano() < w.T1 {
				next = time.Unix(0, w.T1).Add(upTo(r, 100*time.Millisecond))
			}
		}
		at := next
		if d := time.Until(next); d > 0 {
			// Late timer wake-ups are a property of this machine, not of the
			// transport. They are recorded but do not count as latency.
			time.Sleep(d)
			at = time.Now()
			t.lag = append(t.lag, ms(at.Sub(next)))
		}
		msg := buf[:1+r.IntN(len(buf))]
		for i := range msg {
			msg[i] = pattern(t.id, off+int64(i))
		}
		off += int64(len(msg))
		t.mu.Lock()
		t.wait = append(t.wait, message{off, at})
		t.mu.Unlock()
		if _, err := t.s.Write(msg); err != nil {
			t.fail(err)
			return
		}
	}
}

func (t *talker) listen(zero time.Time) {
	buf := make([]byte, 4096)
	var got int64
	for {
		n, err := t.s.Read(buf)
		now := time.Now()
		for i, b := range buf[:n] {
			if b != pattern(t.id, got+int64(i)) {
				t.fail(errors.New("corrupt echo"))
				return
			}
		}
		got += int64(n)
		t.mu.Lock()
		for len(t.wait) > 0 && t.wait[0].end <= got {
			m := t.wait[0]
			t.wait = t.wait[1:]
			t.echo = append(t.echo, [2]float64{ms(m.at.Sub(zero)), ms(now.Sub(m.at))})
		}
		t.mu.Unlock()
		if err != nil {
			t.fail(err)
			return
		}
	}
}

func (t *talker) pending() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.wait) > 0 && t.err == nil
}

// begin selects the mode of a fresh stream and waits for the end-to-end answer.
func begin(s io.ReadWriter, mode byte) error {
	if _, err := s.Write([]byte{mode}); err != nil {
		return err
	}
	var ok [1]byte
	if _, err := io.ReadFull(s, ok[:]); err != nil {
		return err
	}
	if ok[0] != '+' {
		return errors.New("unexpected answer")
	}
	return nil
}

// fetch requests size bytes on a stream and waits for the last one.
func fetch(s io.ReadWriter, size int, buf []byte) error {
	if _, err := s.Write(binary.BigEndian.AppendUint32([]byte{modeFetch}, uint32(size))); err != nil {
		return err
	}
	for left := size + 1; left > 0; { // the answer byte precedes the data
		n, err := s.Read(buf[:min(left, len(buf))])
		left -= n
		if err != nil && left > 0 {
			return err
		}
	}
	return nil
}

func loadChild() {
	var job Job
	fatal(json.NewDecoder(os.Stdin).Decode(&job))
	_, conf, err := job.PKI.configs()
	fatal(err)
	out, err := runLoad(job.Spec, func() (*dialer, error) {
		ctx, cancel := context.WithTimeout(context.Background(), handshakeLimit)
		defer cancel()
		return dial(ctx, carriers[job.Spec.Carrier], job.Addr, conf, job.Port)
	}, func(w Window) { json.NewEncoder(os.Stdout).Encode(w) })
	fatal(err)
	fatal(json.NewEncoder(os.Stdout).Encode(out))
}

func runLoad(spec Spec, connect func() (*dialer, error), started func(Window)) (*LoadOut, error) {
	var use sampler
	go use.run()
	d, err := connect()
	if err != nil {
		return nil, err
	}
	// Every transport connection and stream exists before the clock starts,
	// which is what the warm pool of WhaleBridge provides.
	modes := make([]byte, 0, spec.Streams+spec.Bulk)
	for range spec.Streams {
		modes = append(modes, modeEcho)
	}
	modes = append(modes, []byte{modeDownload, modeUpload}[:spec.Bulk]...)
	streams := make([]io.ReadWriteCloser, len(modes))
	ready := make(chan error, len(modes))
	for i, mode := range modes {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), handshakeLimit)
			defer cancel()
			s, err := d.open(ctx, i)
			if err == nil {
				streams[i], err = s, begin(s, mode)
			}
			ready <- err
		}()
	}
	for range modes {
		if err := <-ready; err != nil {
			return nil, fmt.Errorf("prepare streams: %w", err)
		}
	}

	// Fetches take their connections from a warm pool as well.
	var warm []io.ReadWriteCloser
	if spec.FetchKB > 0 && d.Kind == "tcp" {
		warm = make([]io.ReadWriteCloser, (spec.WarmMS+spec.DurMS)/int(fetchEvery.Milliseconds())+1)
		for i := range warm {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), handshakeLimit)
				defer cancel()
				var err error
				warm[i], err = d.open(ctx, 0)
				ready <- err
			}()
		}
		for range warm {
			if err := <-ready; err != nil {
				return nil, fmt.Errorf("prepare pool: %w", err)
			}
		}
	}

	from := time.Now().Add(100 * time.Millisecond)
	zero := from.Add(time.Duration(spec.WarmMS) * time.Millisecond)
	until := zero.Add(time.Duration(spec.DurMS) * time.Millisecond)
	out := &LoadOut{Window: Window{zero.UnixNano(), until.UnixNano()}}
	started(out.Window)
	var silence []Window
	if spec.Quiet {
		for _, cut := range spec.Outages {
			at := out.T0 + int64(cut[0])*1e6
			silence = append(silence, Window{at + 1e9, at + int64(cut[1])*1e6})
		}
	}

	var mu sync.Mutex
	problem := func(err error) { mu.Lock(); out.Errors = append(out.Errors, err.Error()); mu.Unlock() }
	var talkers []*talker
	for i, mode := range modes {
		s := streams[i]
		switch {
		case spec.Idle:
		case mode == modeEcho:
			t := &talker{id: i, s: s}
			talkers = append(talkers, t)
			go t.listen(zero)
			go t.talk(from, until, rand.New(rand.NewPCG(spec.Seed, uint64(i))), silence)
		case mode == modeDownload:
			go func() {
				time.Sleep(time.Until(from))
				if _, err := s.Write([]byte{'g'}); err != nil {
					problem(err)
					return
				}
				buf := make([]byte, blockSize)
				last := time.Now()
				for {
					n, err := s.Read(buf)
					now := time.Now()
					use.moved.Add(int64(n))
					if now.Sub(last) > 100*time.Millisecond {
						mu.Lock()
						out.Gaps = append(out.Gaps, [2]float64{ms(last.Sub(zero)), ms(now.Sub(zero))})
						mu.Unlock()
					}
					last = now
					if err != nil {
						problem(fmt.Errorf("download: %w", err))
						return
					}
				}
			}()
		case mode == modeUpload:
			go func() {
				time.Sleep(time.Until(from))
				block := noise()
				for {
					if _, err := s.Write(block); err != nil {
						problem(fmt.Errorf("upload: %w", err))
						return
					}
				}
			}()
		}
	}

	var fetching atomic.Bool
	if spec.FetchKB > 0 {
		fetching.Store(true)
		go func() {
			defer fetching.Store(false)
			buf := make([]byte, blockSize)
			time.Sleep(time.Until(from))
			for i := 0; time.Now().Before(until); i++ {
				at := time.Now()
				var s io.ReadWriteCloser
				var err error
				if d.Kind != "tcp" {
					s, err = d.open(context.Background(), len(modes)+i)
				} else if i < len(warm) {
					s = warm[i]
				} else {
					return
				}
				if err == nil {
					err = fetch(s, spec.FetchKB<<10, buf)
				}
				took := time.Since(at)
				if err != nil {
					problem(fmt.Errorf("fetch: %w", err))
					return
				}
				if !at.Before(zero) {
					mu.Lock()
					out.Fetch = append(out.Fetch, ms(took))
					mu.Unlock()
				}
				s.Close()
				time.Sleep(max(200*time.Millisecond, fetchEvery-took))
			}
		}()
	}

	time.Sleep(time.Until(until))
	if spec.Idle {
		debug.FreeOSMemory()
		out.T1 = use.take().at
	}
	// Bulk transfers keep running while late answers trickle in; otherwise the
	// slowest messages would be measured on an idle path.
	time.Sleep(20 * time.Millisecond)
	for end := time.Now().Add(time.Duration(spec.GraceMS) * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		busy := fetching.Load()
		for _, t := range talkers {
			busy = busy || t.pending()
		}
		if !busy {
			break
		}
	}
	time.Sleep(110 * time.Millisecond) // one more sample behind the window

	mu.Lock()
	defer mu.Unlock()
	var lag []float64
	for _, t := range talkers {
		t.mu.Lock()
		if t.err != nil {
			out.Errors = append(out.Errors, t.err.Error())
		}
		for _, m := range t.wait {
			t.echo = append(t.echo, [2]float64{ms(m.at.Sub(zero)), -ms(time.Since(m.at))})
		}
		kept := t.echo[:0]
		for _, e := range t.echo {
			if e[0] >= 0 {
				kept = append(kept, e)
			}
		}
		out.Echo = append(out.Echo, kept)
		lag = append(lag, t.lag...)
		t.mu.Unlock()
	}
	out.LagP99 = quantile(lag, 0.99)
	out.Usage, out.DownBytes = use.between(out.T0, out.T1)
	return out, nil
}
