package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Recycle fixed-size buffers across both directions and short-lived sessions.
var copyBlocks = sync.Pool{New: func() any { return new([32 << 10]byte) }}

// lingerLimit bounds a half-closed stream that has gone silent. One direction
// has ended in an orderly way, so what remains is far more likely a peer that
// never answers the close than a transfer still in progress.
const lingerLimit = 10 * time.Minute

var (
	errIdle     = errors.New("idle timeout")
	errStopping = errors.New("engine stopped")
	errProtocol = errors.New("unexpected control byte")
)

// session is one confirmed business stream between two connections. Each
// direction is pumped by the goroutine that already owns the reading side, so
// a stream costs no goroutine beyond the two connection handlers.
//
// A single activity clock for both directions keeps one-way streams alive.
// Each pump reads at most one block ahead of its writer, so a slow receiver
// pushes back through TCP on exactly this stream and no other.
type session struct {
	g     *Engine
	t     *Tunnel
	a, b  net.Conn
	start time.Time
	last  atomic.Int64 // nanoseconds after start of the latest progress
	left  atomic.Int32
	moved atomic.Bool // a business byte was forwarded
	half  atomic.Bool // one direction has ended
	arm   sync.Once
	stop  chan struct{} // closed on abort
	done  chan struct{} // closed once both pumps returned or the stream was aborted

	mu     sync.Mutex
	closed bool
	err    error
	idle   *time.Timer
	unhook func() bool
}

func (g *Engine) newSession(t *Tunnel, a, b net.Conn) *session {
	s := &session{g: g, t: t, a: a, b: b, start: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	s.left.Store(2)
	return s
}

func (s *session) begin() {
	clearDeadline(s.a)
	clearDeadline(s.b)
	s.mu.Lock()
	if !s.closed {
		s.idle = time.AfterFunc(s.g.Idle, s.watch)
		s.unhook = context.AfterFunc(s.g.life, func() { s.abort(errStopping) })
		s.t.track(s)
	}
	s.mu.Unlock()
}

func (s *session) limit() time.Duration {
	if s.half.Load() {
		return min(s.g.Idle, lingerLimit)
	}
	return s.g.Idle
}

// carried reports whether the stream forwarded any business byte.
func (s *session) carried() bool { return s.moved.Load() }

func (s *session) watch() {
	left := s.limit() - (time.Since(s.start) - time.Duration(s.last.Load()))
	if left <= 0 {
		s.abort(errIdle)
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.idle.Reset(left)
	}
	s.mu.Unlock()
}

// finish releases the timers. The first caller decides the outcome.
func (s *session) finish(err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.closed, s.err = true, err
	if s.idle != nil {
		s.idle.Stop()
		s.t.forget(s)
	}
	if s.unhook != nil {
		s.unhook()
	}
	close(s.done)
	return true
}

// abort ends the stream at once and reports whether it was this call that
// ended it. Terminal errors can race with a peer that is still writing;
// closing the transport is irrevocable and interrupts both pumps. Nothing is
// retried or replayed afterwards.
func (s *session) abort(err error) bool {
	if !s.finish(err) {
		return false
	}
	close(s.stop)
	hardClose(s.a)
	hardClose(s.b)
	return true
}

// over reports whether the stream has ended.
func (s *session) over() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// wait blocks until the stream is over and reports why it ended, nil for an
// orderly close in both directions.
func (s *session) wait() error {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// pump copies src to dst in the calling goroutine until src ends or the
// stream is aborted. An orderly end of src is forwarded as a half-close.
func (s *session) pump(dst, src net.Conn, bytes *atomic.Int64) {
	s.arm.Do(s.begin)
	defer func() {
		if s.left.Add(-1) == 0 {
			s.finish(nil)
			return
		}
		// The other direction is still open. Count the idle limit from now.
		s.mu.Lock()
		if !s.closed && s.idle != nil {
			s.half.Store(true)
			s.last.Store(int64(time.Since(s.start)))
			s.idle.Reset(s.limit())
		}
		s.mu.Unlock()
	}()
	block := copyBlocks.Get().(*[32 << 10]byte)
	defer copyBlocks.Put(block)
	rate := s.g.Rate
	if r := s.t.rate.Load(); r > 0 && r < rate {
		rate = r
	}
	buf := block[:min(int64(len(block)), max(1, rate/10))]
	// Allow up to 100 ms of credit, capped at 256 KiB. Carry scheduler
	// overshoot forward rather than sleeping for every TLS record.
	burst := min(100*time.Millisecond, time.Duration(256<<10)*time.Second/time.Duration(rate))
	due := s.start.Add(-burst)
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	seen := false
	for {
		n, e := src.Read(buf)
		if n > 0 {
			at := time.Now()
			s.last.Store(int64(at.Sub(s.start)))
			if due.Before(at.Add(-burst)) {
				due = at.Add(-burst)
			}
			due = due.Add(time.Duration(n) * time.Second / time.Duration(rate))
			if delay := due.Sub(at); delay > 0 {
				if timer == nil {
					timer = time.NewTimer(delay)
				} else {
					timer.Reset(delay)
				}
				select {
				case <-s.stop:
					return
				case <-timer.C:
				}
			}
			m, err := dst.Write(buf[:n])
			if m > 0 {
				if !seen {
					seen = true
					s.moved.Store(true)
				}
				at = time.Now()
				bytes.Add(int64(m))
				s.last.Store(int64(at.Sub(s.start)))
				s.t.forwarded.Store(at.UnixNano())
			}
			if err == nil && m != n {
				err = io.ErrShortWrite
			}
			if err != nil {
				s.abort(err)
				return
			}
		}
		if e != nil {
			if e == io.EOF { //nolint:errorlint // only the plain end of input closes a direction cleanly; anything wrapping it is a failure
				if cw, ok := dst.(interface{ CloseWrite() error }); ok {
					if e = cw.CloseWrite(); e == nil {
						return
					}
				} else {
					return
				}
			}
			s.abort(e)
			return
		}
	}
}

// ending classifies why a stream stopped, for counters and the event log.
// Only "broken" is an anomaly worth an operator's attention.
func ending(err error) (code, text string, broken bool) {
	var ne net.Error
	switch {
	case err == nil:
		return "closed", "", false
	case errors.Is(err, errIdle):
		return "idle_timeout", "连接双向空闲超过 idle 时长，已回收", false
	case errors.Is(err, errStopping):
		return "stopped", "", false
	case errors.Is(err, errStranded):
		return "stream_stranded", "数据连接的对端不再应答，发出的数据一直没有被确认，已断开", true
	case reset(err), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return "peer_reset", "数据连接被一端重置", false
	case errors.Is(err, os.ErrDeadlineExceeded), gaveUp(err), errors.As(err, &ne) && ne.Timeout():
		return "stream_timeout", "数据连接对端失联，已在限期内断开", true
	}
	return "stream_broken", "数据连接异常中断", true
}

func hardClose(c net.Conn) {
	if t, ok := c.(interface{ NetConn() net.Conn }); ok {
		c = t.NetConn()
	}
	c.Close()
}

func send(c net.Conn, b byte) error       { _, e := c.Write([]byte{b}); return e }
func One(c net.Conn) (byte, error)        { var b [1]byte; _, e := io.ReadFull(c, b[:]); return b[0], e }
func Timeout(c net.Conn, d time.Duration) { c.SetDeadline(time.Now().Add(d)) }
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

// Cause is why a connection ended: a word a program can tell apart, and the
// same in operator terms.
type Cause struct{ Code, Text string }

// lapse explains a control-channel failure in operator terms.
func lapse(e error) string { return causeOf(e).Text }

func causeOf(e error) Cause {
	var ne net.Error
	switch {
	case e == nil:
		return Cause{"garbled", "对端发来意外的控制字节"}
	case gaveUp(e):
		return Cause{"silent", "对端不再应答"}
	case errors.Is(e, os.ErrDeadlineExceeded) || errors.As(e, &ne) && ne.Timeout():
		return Cause{"timeout", "心跳应答超时"}
	case errors.Is(e, io.EOF), errors.Is(e, io.ErrUnexpectedEOF):
		return Cause{"closed", "对端关闭了连接"}
	case reset(e):
		return Cause{"reset", "连接被重置"}
	case errors.Is(e, net.ErrClosed):
		return Cause{"cut", "连接已被本端关闭"}
	}
	return Cause{"broken", "连接中断"}
}
