package datagram

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

// A Stream is the near end of a byte stream that packets travel in, each
// behind its length in two bytes. It stands where a connection would: what is
// read from it is what this side has to send, and what is written to it is
// what the far side sent. Whatever moves bytes between two connections can
// move packets with one of these on one side, and need not know.
//
// A stream keeps the order of what it carries and loses nothing, which is
// more than a datagram asks for and has a price: when one packet is held up
// underneath, those behind it wait. So a Stream never lets its own side wait
// as well. A packet that finds the queue full is dropped, the way a socket
// drops one, and delivery never blocks.
type Stream struct {
	deliver func([]byte)

	out    chan []byte
	rest   []byte // what is left of the packet being read
	in     []byte // bytes written that do not make up a whole packet yet
	once   sync.Once
	ended  chan struct{} // closed when nothing further is to be sent
	closed chan struct{} // closed when the stream is given up
	shut   sync.Once
}

// streamQueue is how many packets wait to be read from a stream. What the
// stream underneath cannot take in time is dropped beyond that.
const streamQueue = 256

// NewStream makes a stream. deliver is called with every packet the far side
// sent, in order, from whatever writes to the stream. It must not block and
// must not keep the slice.
func NewStream(deliver func([]byte)) *Stream {
	return &Stream{deliver: deliver, out: make(chan []byte, streamQueue), ended: make(chan struct{}), closed: make(chan struct{})}
}

// Send queues a packet for the far side and reports whether there was room.
func (s *Stream) Send(p []byte) bool {
	if len(p) == 0 || len(p) > 0xffff {
		return false
	}
	select {
	case <-s.ended:
		return false
	default:
	}
	b := make([]byte, 2, 2+len(p))
	binary.BigEndian.PutUint16(b, uint16(len(p))) //nolint:gosec // G115: checked above
	select {
	case s.out <- append(b, p...):
		return true
	default:
		return false
	}
}

// End says that nothing further will be sent. What is queued is still read,
// then the stream reads as finished.
func (s *Stream) End() { s.once.Do(func() { close(s.ended) }) }

// Done is closed once the stream has ended or was given up.
func (s *Stream) Done() <-chan struct{} { return s.ended }

func (s *Stream) Read(b []byte) (int, error) {
	if len(s.rest) == 0 {
		select {
		case s.rest = <-s.out:
		default:
			select {
			case s.rest = <-s.out:
			case <-s.closed:
				return 0, net.ErrClosed
			case <-s.ended:
				// What was queued before the end still goes out, unless the
				// end is that the stream was given up.
				select {
				case <-s.closed:
					return 0, net.ErrClosed
				default:
				}
				select {
				case s.rest = <-s.out:
				default:
					return 0, io.EOF
				}
			}
		}
	}
	n := copy(b, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

func (s *Stream) Write(b []byte) (int, error) {
	select {
	case <-s.closed:
		return 0, net.ErrClosed
	default:
	}
	s.in = append(s.in, b...)
	for len(s.in) >= 2 {
		size := int(binary.BigEndian.Uint16(s.in))
		if size == 0 {
			return 0, errPacket
		}
		if len(s.in) < 2+size {
			break
		}
		s.deliver(s.in[2 : 2+size])
		s.in = s.in[2+size:]
	}
	if len(s.in) == 0 {
		s.in = nil // let go of what a burst grew
	}
	return len(b), nil
}

// CloseWrite is called when the far side has finished sending. A carrier of
// datagrams has no use for one direction alone, so this side finishes too.
func (s *Stream) CloseWrite() error {
	s.End()
	return nil
}

// Close gives the stream up at once.
func (s *Stream) Close() error {
	s.shut.Do(func() { close(s.closed) })
	s.End()
	return nil
}

type streamAddr struct{}

func (streamAddr) Network() string { return "datagram" }
func (streamAddr) String() string  { return "datagram" }

func (s *Stream) LocalAddr() net.Addr              { return streamAddr{} }
func (s *Stream) RemoteAddr() net.Addr             { return streamAddr{} }
func (s *Stream) SetDeadline(time.Time) error      { return nil }
func (s *Stream) SetReadDeadline(time.Time) error  { return nil }
func (s *Stream) SetWriteDeadline(time.Time) error { return nil }
