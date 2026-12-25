package main

import (
	"context"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// link is a userspace stand-in for a slow line, used only by the local mode.
// It delays bytes of proxied TCP connections. There is no packet loss, no
// congestion control and no change to the host network. Numbers obtained with
// it compare round trips of two builds, they do not predict a real path.
type link struct {
	dial   string
	mu     sync.Mutex
	rtt    time.Duration
	jitter time.Duration
	down   bool
	dark   bool
	wake   chan struct{} // closed and replaced on every change
	live   map[net.Conn]bool
}

type chunk struct {
	due  time.Time
	data []byte
}

func runLink(args []string) error {
	f := newFlags("link")
	listen := f.String("listen", "", "loopback address to accept on")
	dial := f.String("dial", "", "real relay address")
	rtt := f.Duration("rtt", 0, "round-trip time added to every connection")
	jitter := f.Duration("jitter", 0, "random extra one-way delay, order is kept")
	control := f.String("control", "", "loopback address for POST /set?rtt=50ms&jitter=0s&down=false&dark=false")
	if err := f.Parse(args); err != nil {
		return err
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		return errors.New("link only listens on loopback")
	}
	k := &link{dial: *dial, rtt: *rtt, jitter: *jitter, wake: make(chan struct{}), live: map[net.Conn]bool{}}
	if *control != "" {
		c, err := net.Listen("tcp", *control)
		if err != nil {
			return err
		}
		if !c.Addr().(*net.TCPAddr).IP.IsLoopback() {
			return errors.New("control must be a loopback address")
		}
		go http.Serve(c, http.HandlerFunc(k.set))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, func() { l.Close() })
	log.Printf("link ready, rtt %s, jitter %s", *rtt, *jitter)
	for {
		c, err := l.Accept()
		if err != nil {
			return nil
		}
		go k.serve(c.(*net.TCPConn))
	}
}

func (k *link) set(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/set" {
		w.WriteHeader(404)
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	q := r.URL.Query()
	for key, d := range map[string]*time.Duration{"rtt": &k.rtt, "jitter": &k.jitter} {
		if v, err := time.ParseDuration(q.Get(key)); err == nil {
			*d = v
		}
	}
	for key, b := range map[string]*bool{"down": &k.down, "dark": &k.dark} {
		if v, err := strconv.ParseBool(q.Get(key)); err == nil {
			*b = v
		}
	}
	close(k.wake)
	k.wake = make(chan struct{})
	if k.down {
		for c := range k.live {
			c.(*net.TCPConn).SetLinger(0)
			c.Close()
		}
	}
	w.Header().Set("X-Time", strconv.FormatFloat(unixMS(time.Now()), 'f', 3, 64))
	w.WriteHeader(204)
}

func (k *link) track(c net.Conn) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.down {
		return false
	}
	k.live[c] = true
	return true
}

func (k *link) serve(a *net.TCPConn) {
	defer a.Close()
	if !k.track(a) {
		a.SetLinger(0)
		return
	}
	raw, err := net.DialTimeout("tcp", k.dial, 5*time.Second)
	if err != nil {
		return
	}
	b := raw.(*net.TCPConn)
	defer b.Close()
	defer func() {
		k.mu.Lock()
		delete(k.live, a)
		delete(k.live, b)
		k.mu.Unlock()
	}()
	if !k.track(b) {
		return
	}
	var wg sync.WaitGroup
	// The local handshake with this proxy is instant. A real one costs a round
	// trip before the first byte may leave, so the first chunk pays for it.
	wg.Go(func() { k.pump(b, a, true) })
	wg.Go(func() { k.pump(a, b, false) })
	wg.Wait()
}

func (k *link) delay(first bool) time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	d := k.rtt / 2
	if first {
		d += k.rtt
	}
	if k.jitter > 0 {
		d += time.Duration(rand.Int64N(int64(k.jitter)))
	}
	return d
}

// lit blocks while the link is dark. Data is kept, like a sender that goes on
// retransmitting until the line works again.
func (k *link) lit() {
	for {
		k.mu.Lock()
		dark, wake := k.dark && !k.down, k.wake
		k.mu.Unlock()
		if !dark {
			return
		}
		<-wake
	}
}

func (k *link) pump(dst, src *net.TCPConn, opening bool) {
	queue := make(chan chunk, 1024)
	go func() {
		defer close(queue)
		var last time.Time
		for {
			buf := make([]byte, 32<<10)
			n, err := src.Read(buf)
			due := time.Now().Add(k.delay(opening))
			opening = false
			if due.Before(last) {
				due = last
			}
			last = due
			if n > 0 {
				queue <- chunk{due, buf[:n]}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					queue <- chunk{due, nil}
				} else {
					dst.Close()
				}
				return
			}
		}
	}()
	for c := range queue {
		time.Sleep(time.Until(c.due))
		k.lit()
		if c.data == nil {
			dst.CloseWrite()
			continue
		}
		if _, err := dst.Write(c.data); err != nil {
			src.Close()
			for range queue { // let the reader finish
			}
			return
		}
	}
}
