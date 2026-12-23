package main

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// A single activity clock for both directions keeps one-way streams alive.
// Each pump reads at most one block ahead of its writer.
func bridge(ctx context.Context, a, b net.Conn, c Config, count func(int64)) error {
	var last atomic.Int64
	now := time.Now()
	last.Store(0)
	abort := func() { a.SetDeadline(time.Now()); b.SetDeadline(time.Now()) }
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
		buf := make([]byte, min(32768, max(1, c.Rate/10)))
		var due time.Time
		for {
			n, e := src.Read(buf)
			if n > 0 {
				last.Store(time.Since(now).Nanoseconds())
				if delay := time.Until(due); delay > 0 {
					select {
					case <-ctx.Done():
						result <- ctx.Err()
						return
					case <-time.After(delay):
					}
				}
				due = time.Now().Add(time.Duration(n) * time.Second / time.Duration(c.Rate))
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
