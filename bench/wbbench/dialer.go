package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// dialer stands where a browser or the Orca client would. It accepts plain TCP
// on loopback and carries every connection through a public WhaleBridge
// address, wss://hub/t/<secret>: TCP, TLS, the WebSocket handshake, then bytes
// both ways. load, probe and soak point at it the way they point at an access
// listener, so one set of scenarios measures both ways into a tunnel.
//
// What it does not copy from a real client: after the handshake it sends the
// lab's own protocols instead of WebSocket frames. Nothing between the two
// ends reads frames, so the tunnel does the same work either way.
//
// A proxy in front of the hub ends an upgraded connection as soon as the client
// half-closes. WebSocket never does that, the lab's clients do. The dialer
// therefore keeps its side open after a local half-close until the far end
// closes or stays silent for the linger time.
type dialer struct {
	host, addr, path string
	listen           string
	tls              *tls.Config
	linger           time.Duration
	timeout          time.Duration
	out              io.Writer
	mu               sync.Mutex
	opened, refused  atomic.Int64
}

// dialed is one line of the timings file.
type dialed struct {
	At      float64 `json:"at_ms"`
	TCP     float64 `json:"tcp_ms,omitempty"`     // connect
	TLS     float64 `json:"tls_ms,omitempty"`     // handshake after connect
	Upgrade float64 `json:"upgrade_ms,omitempty"` // request sent until the answer arrived
	Total   float64 `json:"total_ms"`
	Resumed bool    `json:"resumed,omitempty"`
	Status  int     `json:"status,omitempty"`
	Error   string  `json:"error,omitempty"`
}

func runDialer(args []string) error {
	f := newFlags("dialer")
	listen := f.String("listen", "127.0.0.1:17690", "loopback address to accept on")
	path := f.String("path", "/raw", "path below the address, /raw selects the lab protocols of the target")
	timings := f.String("timings", "", "append one JSON line per connection: tcp_ms, tls_ms, upgrade_ms, or why it failed")
	resume := f.Bool("resume", false, "resume TLS sessions, as browsers do")
	linger := f.Duration("linger", 400*time.Millisecond, "after a local half-close, close once the far end was silent this long")
	timeout := f.Duration("timeout", 20*time.Second, "limit for connect, TLS and the handshake together")
	if err := f.Parse(args); err != nil {
		return err
	}
	// The address is a secret. It comes from the environment so that it shows
	// up neither in the process list nor in shell history.
	u, err := url.Parse(os.Getenv("WBBENCH_URL"))
	if err != nil || u.Scheme != "wss" || u.Host == "" || !strings.HasPrefix(u.Path, "/t/") {
		return errors.New("set WBBENCH_URL to the public address, wss://host/t/…")
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "443"
	}
	// Resolve once: every connection goes to the same server, and name lookups
	// stay out of the timings.
	ips, err := net.DefaultResolver.LookupHost(context.Background(), host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("cannot resolve %s", host)
	}
	d := &dialer{host: u.Host, addr: net.JoinHostPort(ips[0], port), path: strings.TrimRight(u.Path, "/") + *path,
		tls: &tls.Config{ServerName: host, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12}, linger: *linger, timeout: *timeout}
	if *resume {
		d.tls.ClientSessionCache = tls.NewLRUClientSessionCache(64)
	}
	if *timings != "" {
		w, err := output(*timings)
		if err != nil {
			return err
		}
		defer w.Close()
		d.out = w
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		return errors.New("listen must be a loopback address")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	log.Printf("dialer ready on %s, carrying to %s (%s)", l.Addr(), host, d.addr)
	d.serve(ctx, l)
	log.Printf("dialer done: %d carried, %d refused", d.opened.Load(), d.refused.Load())
	return nil
}

func (d *dialer) serve(ctx context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		go d.carry(ctx, c.(*net.TCPConn))
	}
}

func (d *dialer) note(v dialed) {
	if d.out == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	writeJSON(d.out, v)
}

// open performs everything a client does before its first own byte.
func (d *dialer) open(ctx context.Context) (*tls.Conn, *bufio.Reader, error) {
	begin := time.Now()
	v := dialed{At: unixMS(begin)}
	fail := func(err error) (*tls.Conn, *bufio.Reader, error) {
		v.Total, v.Error = ms(time.Since(begin)), classify(err)
		d.refused.Add(1)
		d.note(v)
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", d.addr)
	if err != nil {
		return fail(err)
	}
	raw.(*net.TCPConn).SetNoDelay(true)
	v.TCP = ms(time.Since(begin))
	c := tls.Client(raw, d.tls)
	if err = c.HandshakeContext(ctx); err != nil {
		raw.Close()
		return fail(err)
	}
	v.TLS = ms(time.Since(begin)) - v.TCP
	v.Resumed = c.ConnectionState().DidResume
	var nonce [16]byte
	rand.Read(nonce[:])
	key := base64.StdEncoding.EncodeToString(nonce[:])
	asked := time.Now()
	c.SetDeadline(begin.Add(d.timeout))
	if _, err = fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", d.path, d.host, key); err != nil {
		c.Close()
		return fail(err)
	}
	br := bufio.NewReaderSize(c, 64<<10)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		return fail(err)
	}
	v.Upgrade, v.Status = ms(time.Since(asked)), res.StatusCode
	if res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		c.Close()
		return fail(fmt.Errorf("the address answered HTTP %d", res.StatusCode))
	}
	c.SetDeadline(time.Time{})
	v.Total = ms(time.Since(begin))
	d.opened.Add(1)
	d.note(v)
	return c, br, nil
}

func (d *dialer) carry(ctx context.Context, local *net.TCPConn) {
	defer local.Close()
	far, br, err := d.open(ctx)
	if err != nil {
		// A reset tells the lab client apart from an orderly end.
		local.SetLinger(0)
		return
	}
	defer far.Close()
	var half atomic.Bool
	go func() {
		// A read deadline set from here interrupts the copy below.
		_, err := io.Copy(far, local)
		if err != nil {
			far.Close()
			return
		}
		half.Store(true)
		far.SetReadDeadline(time.Now().Add(d.linger))
	}()
	buf := make([]byte, 256<<10)
	for {
		n, err := br.Read(buf)
		if n > 0 {
			if half.Load() {
				far.SetReadDeadline(time.Now().Add(d.linger))
			}
			if _, e := local.Write(buf[:n]); e != nil {
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrDeadlineExceeded) && half.Load() {
				local.CloseWrite()
				// Let the local client read what is on its way before the close.
				local.SetReadDeadline(time.Now().Add(2 * time.Second))
				io.Copy(io.Discard, local)
				return
			}
			local.SetLinger(0)
			return
		}
	}
}
