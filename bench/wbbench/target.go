package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// target is the fixed service behind the device. One port serves every mode,
// because a WhaleBridge route has exactly one target address.
type target struct{ ledger *ledger }

func runTarget(args []string) error {
	f := newFlags("target")
	listen := f.String("listen", "127.0.0.1:18080", "service address, comma-separated list allowed")
	control := f.String("control", "", "loopback address for GET /ledger, POST /reset and GET /health")
	journal := f.String("ledger", "", "append-only journal, keeps delivery counters across restarts")
	if err := f.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	book, err := openLedger(*journal)
	if err != nil {
		return err
	}
	t := &target{ledger: book}
	for _, addr := range strings.Split(*listen, ",") {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		go t.serve(l)
	}
	if *control != "" {
		l, err := net.Listen("tcp", *control)
		if err != nil {
			return err
		}
		if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
			return errors.New("control must be a loopback address")
		}
		go http.Serve(l, t.control())
	}
	log.Printf("target ready on %s, %d ledger lines restored", *listen, book.stats.Restored)
	<-ctx.Done()
	return nil
}

func (t *target) control() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /ledger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(t.ledger.export(r.URL.Query().Get("run")))
	})
	mux.HandleFunc("POST /reset", func(w http.ResponseWriter, _ *http.Request) { t.ledger.reset(); w.WriteHeader(204) })
	return mux
}

func (t *target) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(10 * time.Millisecond) // out of descriptors, do not spin
			continue
		}
		go func() {
			defer c.Close()
			t.ledger.count(func(s *ledgerStats) { s.Connections++ })
			err := t.handle(c.(*net.TCPConn))
			switch {
			case errors.Is(err, errMismatch):
				t.ledger.count(func(s *ledgerStats) { s.BadData++ })
			case err != nil && !errors.Is(err, io.EOF):
				t.ledger.count(func(s *ledgerStats) { s.Aborted++ })
			}
		}()
	}
}

// sniff peeks byte by byte, so a one-byte echo client is answered immediately
// unless its first byte could still become a known prefix.
func sniff(br *bufio.Reader) (string, error) {
	for n := 1; ; n++ {
		b, err := br.Peek(n)
		if len(b) == 0 {
			return "", err
		}
		for _, prefix := range []string{magic, "GET "} {
			if string(b) == prefix {
				return prefix, nil
			}
			if err == nil && bytes.HasPrefix([]byte(prefix), b) {
				goto more
			}
		}
		return "raw", nil
	more:
	}
}

func (t *target) handle(c *net.TCPConn) error {
	return t.dispatch(c, bufio.NewReaderSize(c, blockSize))
}

// dispatch serves whatever the connection speaks next. It runs a second time
// after an upgrade to /raw, where the bytes that follow the HTTP answer are the
// same protocols a plain connection would have started with.
func (t *target) dispatch(c *net.TCPConn, br *bufio.Reader) error {
	kind, err := sniff(br)
	switch {
	case kind == "":
		if errors.Is(err, io.EOF) {
			t.ledger.count(func(s *ledgerStats) { s.Empty++ })
		}
		return err
	case kind == "GET ":
		return t.serveWebSocket(c, br)
	case kind == "raw":
		t.ledger.count(func(s *ledgerStats) { s.Raw++ })
		return echo(c, br)
	}
	for {
		head := make([]byte, headerSize)
		if _, err := io.ReadFull(br, head); err != nil {
			return err // plain EOF between records is the normal end
		}
		mode, id, size, err := parseHeader(head)
		if err != nil || !t.ledger.begin(id) {
			return errMismatch
		}
		if mode == modeRecord {
			if err = t.record(c, br, head, id, size); err != nil {
				return err
			}
			continue
		}
		return t.stream(c, br, mode, head, id, size)
	}
}

func echo(c *net.TCPConn, br *bufio.Reader) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := br.Read(buf)
		if n > 0 {
			if _, e := c.Write(buf[:n]); e != nil {
				return e
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return c.CloseWrite()
			}
			return err
		}
	}
}

// record accepts one accounted request completely before echoing it.
func (t *target) record(c *net.TCPConn, br *bufio.Reader, head []byte, id ident, size int64) error {
	if size < headerSize || size > 16<<20 {
		return errMismatch
	}
	body := make([]byte, size)
	copy(body, head)
	if n, err := io.ReadFull(br, body[headerSize:]); err != nil {
		t.ledger.broken(id, int64(n)+headerSize)
		return io.ErrUnexpectedEOF
	}
	if k := (checker{}); !k.check(body[headerSize:]) {
		t.ledger.broken(id, size)
		return errMismatch
	}
	t.ledger.complete(id, size)
	_, err := c.Write(body)
	return err
}

// receipt is the target's own account of an upload. The rate derived from it
// ignores everything that is still buffered between client and target.
type receipt struct {
	Bytes     int64 `json:"bytes"`
	OK        bool  `json:"ok"`
	ElapsedUS int64 `json:"elapsed_us"` // first to last received byte
	Final     bool  `json:"final"`      // the client half-closed, everything arrived
}

// receiver verifies pattern data and publishes its progress.
type receiver struct {
	bytes, elapsed atomic.Int64
	bad, ended     atomic.Bool
}

func (v *receiver) receipt() receipt {
	return receipt{Bytes: v.bytes.Load(), ElapsedUS: v.elapsed.Load(), OK: !v.bad.Load()}
}

// run reads until the sender half-closes, or until limit bytes arrived when
// the sender announced a size. The second form needs no half-close, which an
// HTTP proxy in front of a public address does not pass on.
func (v *receiver) run(br *bufio.Reader, limit int64, progress func()) error {
	buf := receiveBuffers.Get().(*[]byte)
	defer receiveBuffers.Put(buf)
	defer v.ended.Store(true)
	var first time.Time
	k := checker{}
	for {
		room := *buf
		if left := limit - v.bytes.Load(); limit > 0 && left < int64(len(room)) {
			if left <= 0 {
				return nil
			}
			room = room[:left]
		}
		n, err := br.Read(room)
		if n > 0 {
			if first.IsZero() {
				first = time.Now()
			}
			if !k.check(room[:n]) {
				v.bad.Store(true)
				return errMismatch
			}
			v.elapsed.Store(time.Since(first).Microseconds())
			v.bytes.Add(int64(n))
			if progress != nil {
				progress()
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

var receiveBuffers = sync.Pool{New: func() any { b := make([]byte, 256<<10); return &b }}

const reportEvery = 50 * time.Millisecond

func (t *target) stream(c *net.TCPConn, br *bufio.Reader, mode byte, head []byte, id ident, size int64) error {
	v := &receiver{}
	switch mode {
	case modeEcho:
		if _, err := c.Write(head); err != nil {
			return err
		}
		return echo(c, br)
	case modeSink:
		out := json.NewEncoder(c)
		last := time.Now()
		err := v.run(br, size, func() {
			if now := time.Now(); now.Sub(last) >= reportEvery {
				last = now
				out.Encode(v.receipt())
			}
		})
		t.ledger.complete(id, v.bytes.Load())
		r := v.receipt()
		r.Final = err == nil
		out.Encode(r)
		if err != nil {
			return err
		}
		return c.CloseWrite()
	case modeSource, modeExchange:
		// The client ends the transfer by closing, or by half-closing after a
		// complete file.
		done := make(chan error, 1)
		go func() { done <- v.run(br, 0, nil) }()
		block := newBlock()
		var sent int64
		for index := uint64(0); (mode == modeExchange || !v.ended.Load()) && (size == 0 || sent < size); index++ {
			setIndex(block, index)
			if mode == modeExchange {
				setReceipt(block, v.receipt())
			}
			n := int64(blockSize)
			if size > 0 {
				n = min(n, size-sent)
			}
			m, err := c.Write(block[:n])
			sent += int64(m)
			if err != nil {
				return err
			}
		}
		t.ledger.complete(id, sent)
		return errors.Join(c.CloseWrite(), <-done)
	}
	return errMismatch
}
