package main

import (
	"context"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Recycle fixed-size buffers across both directions and short-lived sessions.
var copyBlocks = sync.Pool{New: func() any { return new([32 << 10]byte) }}

// A single activity clock for both directions keeps one-way streams alive.
// Each pump reads at most one block ahead of its writer.
func bridge(ctx context.Context, a, b net.Conn, c Config, count func(int64)) error {
	var last atomic.Int64
	now := time.Now()
	last.Store(0)
	abort := func() {
		// Terminal errors can race with clearing the device dial deadline.
		// Closing the transport is irrevocable and interrupts both pumps.
		for _, c := range []net.Conn{a, b} {
			if tlsConn, ok := c.(interface{ NetConn() net.Conn }); ok {
				c = tlsConn.NetConn()
			}
			c.Close()
		}
	}
	stop := context.AfterFunc(ctx, abort)
	defer stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTimer(c.Idle)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				left := c.Idle - (time.Since(now) - time.Duration(last.Load()))
				if left <= 0 {
					abort()
					return
				}
				t.Reset(left)
			}
		}
	}()
	result := make(chan error, 2)
	pump := func(dst, src net.Conn) {
		block := copyBlocks.Get().(*[32 << 10]byte)
		defer copyBlocks.Put(block)
		buf := block[:min(int64(len(block)), max(1, c.Rate/10))]
		// Allow up to 100 ms of credit, capped at 256 KiB. Carry scheduler
		// overshoot forward rather than sleeping for every TLS record.
		burst := min(100*time.Millisecond, time.Duration(256<<10)*time.Second/time.Duration(c.Rate))
		due := now.Add(-burst)
		var timer *time.Timer
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			n, e := src.Read(buf)
			if n > 0 {
				last.Store(time.Since(now).Nanoseconds())
				at := time.Now()
				if due.Before(at.Add(-burst)) {
					due = at.Add(-burst)
				}
				due = due.Add(time.Duration(n) * time.Second / time.Duration(c.Rate))
				if delay := due.Sub(at); delay > 0 {
					if timer == nil {
						timer = time.NewTimer(delay)
					} else {
						timer.Reset(delay)
					}
					select {
					case <-ctx.Done():
						result <- ctx.Err()
						return
					case <-timer.C:
					}
				}

				m, err := dst.Write(buf[:n])
				if m > 0 {
					count(int64(m))
					last.Store(time.Since(now).Nanoseconds())
				}
				if err != nil {
					result <- err
					return
				}
				if m != n {
					result <- io.ErrShortWrite
					return
				}
			}
			if e != nil {
				if e == io.EOF {
					e = dst.(interface{ CloseWrite() error }).CloseWrite()
				}
				result <- e
				return
			}
		}
	}
	go pump(a, b)
	go pump(b, a)
	first := <-result
	if first != nil {
		abort()
	}
	second := <-result
	if first != nil {
		return first
	}
	return second
}
func send(c net.Conn, b byte) error       { _, e := c.Write([]byte{b}); return e }
func one(c net.Conn) (byte, error)        { var b [1]byte; _, e := io.ReadFull(c, b[:]); return b[0], e }
func timeout(c net.Conn, d time.Duration) { c.SetDeadline(time.Now().Add(d)) }
func clearDeadline(c net.Conn)            { c.SetDeadline(time.Time{}) }
func acquire(ch chan struct{}) bool {
	select {
	case ch <- struct{}{}:
		return true
	default:
		return false
	}
}
func release(ch chan struct{}) { <-ch }
