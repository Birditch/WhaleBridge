package tunnel

import (
	"errors"
	"io"
	"net"
	"time"
)

// pipeEnd is one end of a connection inside this process: what one end writes
// the other reads. Either direction can be closed by itself, as with TCP,
// which is what a relay stream expects of both its ends.
type pipeEnd struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func Duplex() (*pipeEnd, *pipeEnd) {
	ar, bw := io.Pipe()
	br, aw := io.Pipe()
	return &pipeEnd{ar, aw}, &pipeEnd{br, bw}
}

// closedPipe names an end that was closed on this side the way a socket would.
func closedPipe(e error) error {
	if errors.Is(e, io.ErrClosedPipe) {
		return net.ErrClosed
	}
	return e
}

func (p *pipeEnd) Read(b []byte) (int, error)  { n, e := p.r.Read(b); return n, closedPipe(e) }
func (p *pipeEnd) Write(b []byte) (int, error) { n, e := p.w.Write(b); return n, closedPipe(e) }
func (p *pipeEnd) CloseWrite() error           { return p.w.Close() }

// Close ends both directions: the other end reads the end of the stream, and
// is told that the connection is closed when it writes.
func (p *pipeEnd) Close() error {
	_ = p.w.Close() // closing a pipe does not fail
	return p.r.CloseWithError(net.ErrClosed)
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "pipe" }

func (p *pipeEnd) LocalAddr() net.Addr              { return pipeAddr{} }
func (p *pipeEnd) RemoteAddr() net.Addr             { return pipeAddr{} }
func (p *pipeEnd) SetDeadline(time.Time) error      { return nil }
func (p *pipeEnd) SetReadDeadline(time.Time) error  { return nil }
func (p *pipeEnd) SetWriteDeadline(time.Time) error { return nil }
