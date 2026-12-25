package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/quic-go/quic-go"
	"github.com/xtaci/smux"
)

const handshakeLimit = 30 * time.Second

// quicConfig keeps the library defaults for windows and congestion control.
// Only the stream limit (default 100) and the keep-alive are set explicitly.
func (c Carrier) quicConfig() *quic.Config {
	return &quic.Config{
		MaxIncomingStreams: 4096, KeepAlivePeriod: 15 * time.Second, Allow0RTT: true,
		MaxIdleTimeout: time.Duration(c.IdleS) * time.Second,
	}
}

func (c Carrier) yamuxConfig() *yamux.Config {
	cfg := yamux.DefaultConfig()
	if c.Window > 0 {
		cfg.MaxStreamWindowSize = uint32(c.Window)
	}
	return cfg
}

func (c Carrier) smuxConfig() *smux.Config {
	cfg := smux.DefaultConfig()
	cfg.Version = 2 // version 1 has no per-stream flow control
	if c.Window > 0 {
		cfg.MaxStreamBuffer = c.Window
	}
	if c.Frame > 0 {
		cfg.MaxFrameSize = c.Frame
	}
	return cfg
}

// dialer owns the pre-established transport connections of the client side.
type dialer struct {
	Carrier
	addr     string
	tls      *tls.Config
	port     int // first local port, 0 = ephemeral
	sessions []func() (io.ReadWriteCloser, error)
	quic     *quic.Conn
}

func dial(ctx context.Context, c Carrier, addr string, conf *tls.Config, port int) (*dialer, error) {
	d := &dialer{Carrier: c, addr: addr, tls: conf, port: port}
	switch c.Kind {
	case "tcp":
	case "yamux", "smux":
		for i := range max(1, c.Conns) {
			conn, err := d.dialTCP(ctx, i)
			if err != nil {
				return nil, err
			}
			if c.Kind == "yamux" {
				s, err := yamux.Client(conn, c.yamuxConfig())
				if err != nil {
					return nil, err
				}
				d.sessions = append(d.sessions, func() (io.ReadWriteCloser, error) { return s.OpenStream() })
			} else {
				s, err := smux.Client(conn, c.smuxConfig())
				if err != nil {
					return nil, err
				}
				d.sessions = append(d.sessions, func() (io.ReadWriteCloser, error) { return s.OpenStream() })
			}
		}
	case "quic":
		conn, err := d.dialQUIC(ctx, false)
		if err != nil {
			return nil, err
		}
		d.quic = conn
	default:
		return nil, fmt.Errorf("unknown carrier kind %q", c.Kind)
	}
	return d, nil
}

func (d *dialer) dialTCP(ctx context.Context, i int) (*tls.Conn, error) {
	nd := net.Dialer{Timeout: handshakeLimit}
	if d.port > 0 {
		nd.LocalAddr = &net.TCPAddr{Port: d.port + i}
	}
	raw, err := nd.DialContext(ctx, "tcp4", d.addr)
	if err != nil {
		return nil, err
	}
	if !d.Relay {
		if err := d.tune(raw.(*net.TCPConn)); err != nil {
			raw.Close()
			return nil, err
		}
	}
	c := tls.Client(raw, d.tls)
	if err := c.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return c, nil
}

func (d *dialer) dialQUIC(ctx context.Context, early bool) (*quic.Conn, error) {
	peer, err := net.ResolveUDPAddr("udp4", d.addr)
	if err != nil {
		return nil, err
	}
	sock, err := net.ListenUDP("udp4", &net.UDPAddr{Port: d.port})
	if err != nil {
		return nil, err
	}
	call := quic.Dial
	if early {
		call = quic.DialEarly
	}
	var pc net.PacketConn = sock
	if d.Shield {
		pc = shielded{sock}
	}
	conn, err := call(ctx, pc, peer, d.tls, d.quicConfig())
	if err != nil {
		sock.Close()
		return nil, err
	}
	context.AfterFunc(conn.Context(), func() { sock.Close() })
	return conn, nil
}

// shielded turns the send errors of a host without network into plain packet
// loss. quic-go v0.67.0 ends the connection on every send error except EMSGSIZE
// (send_queue.go, Run), while TCP keeps retransmitting.
type shielded struct{ *net.UDPConn }

func (s shielded) WriteMsgUDP(b, oob []byte, to *net.UDPAddr) (int, int, error) {
	n, m, err := s.UDPConn.WriteMsgUDP(b, oob, to)
	for _, soft := range []error{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN, syscall.EADDRNOTAVAIL} {
		if errors.Is(err, soft) {
			return len(b), len(oob), nil
		}
	}
	return n, m, err
}

// open returns stream i. Streams of a multiplexer are spread round-robin over
// the underlying connections; stream 0 always lives on connection 0.
func (d *dialer) open(ctx context.Context, i int) (io.ReadWriteCloser, error) {
	switch {
	case d.quic != nil:
		s, err := d.quic.OpenStreamSync(ctx)
		if err != nil {
			return nil, err
		}
		return quicStream{s}, nil
	case len(d.sessions) > 0:
		return d.sessions[i%len(d.sessions)]()
	default:
		return d.dialTCP(ctx, i)
	}
}

// quicStream closes both directions, like the other stream types do.
type quicStream struct{ *quic.Stream }

func (s quicStream) Close() error {
	s.CancelRead(0)
	return s.Stream.Close()
}

// listen accepts transport connections and calls handle for every stream until
// the listener fails. It reports readiness through ready.
func (c Carrier) listen(addr string, conf *tls.Config, early bool, ready func(net.Addr), handle func(io.ReadWriteCloser)) error {
	if c.Kind == "quic" {
		return c.listenQUIC(addr, conf, early, ready, handle)
	}
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	ready(l.Addr())
	for {
		raw, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer raw.Close()
			if err := c.tune(raw.(*net.TCPConn)); err != nil {
				fmt.Fprintln(os.Stderr, "server socket options:", err)
				return
			}
			conn := tls.Server(raw, conf)
			conn.SetDeadline(time.Now().Add(handshakeLimit))
			if err := conn.Handshake(); err != nil {
				fmt.Fprintln(os.Stderr, "server handshake:", err)
				return
			}
			conn.SetDeadline(time.Time{})
			var streams sync.WaitGroup
			switch c.Kind {
			case "tcp":
				handle(conn)
			case "yamux":
				s, err := yamux.Server(conn, c.yamuxConfig())
				for err == nil {
					var st *yamux.Stream
					if st, err = s.AcceptStream(); err == nil {
						streams.Go(func() { handle(st) })
					}
				}
			case "smux":
				s, err := smux.Server(conn, c.smuxConfig())
				for err == nil {
					var st *smux.Stream
					if st, err = s.AcceptStream(); err == nil {
						streams.Go(func() { handle(st) })
					}
				}
			}
			streams.Wait()
		}()
	}
}

func (c Carrier) listenQUIC(addr string, conf *tls.Config, early bool, ready func(net.Addr), handle func(io.ReadWriteCloser)) error {
	var accept func(context.Context) (*quic.Conn, error)
	if early {
		l, err := quic.ListenAddrEarly(addr, conf, c.quicConfig())
		if err != nil {
			return err
		}
		accept = l.Accept
		ready(l.Addr())
	} else {
		l, err := quic.ListenAddr(addr, conf, c.quicConfig())
		if err != nil {
			return err
		}
		accept = l.Accept
		ready(l.Addr())
	}
	ctx := context.Background()
	for {
		conn, err := accept(ctx)
		if err != nil {
			return err
		}
		go func() {
			for {
				s, err := conn.AcceptStream(ctx)
				if err != nil {
					// A close before the handshake is confirmed arrives as a
					// transport error with the code APPLICATION_ERROR.
					var app *quic.ApplicationError
					var early *quic.TransportError
					if !errors.As(err, &app) && !(errors.As(err, &early) && early.ErrorCode == quic.ApplicationErrorErrorCode) {
						fmt.Fprintln(os.Stderr, "quic connection ended:", err)
					}
					return
				}
				go handle(quicStream{s})
			}
		}()
	}
}
