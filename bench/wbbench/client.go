package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// client opens connections through the tunnel. Several clients may share one
// attempts book, which is the sender's half of the delivery ledger.
type client struct {
	addr    string
	run     uint32
	timeout time.Duration
	*attempts
}

type attempts struct {
	mu    sync.Mutex
	lanes map[uint32]*laneLog
}

type laneLog struct {
	Attempted uint64   `json:"attempted"`
	Failed    []uint64 `json:"failed,omitempty"`
}

func newClient(addr string, run uint32, timeout time.Duration) *client {
	return &client{addr: addr, run: run, timeout: timeout, attempts: &attempts{lanes: map[uint32]*laneLog{}}}
}

func (l *client) next(lane uint32) ident {
	l.attempts.mu.Lock()
	defer l.attempts.mu.Unlock()
	v := l.lanes[lane]
	if v == nil {
		v = &laneLog{}
		l.lanes[lane] = v
	}
	v.Attempted++
	return ident{l.run, lane, v.Attempted - 1}
}

func (l *client) fail(id ident) {
	l.attempts.mu.Lock()
	defer l.attempts.mu.Unlock()
	v := l.lanes[id.lane]
	v.Failed = append(v.Failed, id.seq)
}

// export returns the book keyed by lane number. Callers stop sending first.
func (a *attempts) export() map[string]*laneLog {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]*laneLog{}
	for id, v := range a.lanes {
		out[strconv.FormatUint(uint64(id), 10)] = v
	}
	return out
}

// The connect time only covers the loopback handshake with the access
// listener. It never contains the tunnel, setup and first-byte times do.
type timing struct{ connect, first, total time.Duration }

func (l *client) dial(ctx context.Context) (*net.TCPConn, time.Duration, error) {
	begin := time.Now()
	c, err := (&net.Dialer{Timeout: l.timeout}).DialContext(ctx, "tcp", l.addr)
	if err != nil {
		return nil, time.Since(begin), err
	}
	return c.(*net.TCPConn), time.Since(begin), nil
}

// request is one short connection: connect, send, read the full echo, close.
func (l *client) request(ctx context.Context, id ident, size int) (t timing, err error) {
	begin := time.Now()
	defer func() {
		t.total = time.Since(begin)
		if err != nil {
			l.fail(id)
		}
	}()
	c, connect, err := l.dial(ctx)
	t.connect = connect
	if err != nil {
		return t, err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	c.SetDeadline(begin.Add(l.timeout))
	body := make([]byte, size)
	copy(body, header(modeRecord, id, int64(size)))
	fill(body[headerSize:], 0)
	if _, err = c.Write(body); err != nil {
		return t, err
	}
	got := make([]byte, size)
	n, err := c.Read(got)
	t.first = time.Since(begin)
	if err != nil {
		return t, err
	}
	if _, err = io.ReadFull(c, got[n:]); err != nil {
		return t, err
	}
	if !bytes.Equal(got, body) {
		return t, errMismatch
	}
	return t, nil
}

// stream is a long connection on which numbered messages are echoed in order.
type stream interface {
	send(seq uint64) error
	recv(seq uint64) error
	finish() error // orderly end, verifies that nothing extra arrives
	net() *net.TCPConn
}

// message builds the expected content of one numbered message. A single byte
// still cycles through 251 values, so loss and repetition shift the sequence.
func message(b []byte, seq uint64) {
	if len(b) < 8 {
		for i := range b {
			b[i] = byte((seq + uint64(i)) % 251)
		}
		return
	}
	binary.BigEndian.PutUint64(b, seq)
	copy(b[8:], noise[8:])
}

type echoStream struct {
	c       *net.TCPConn
	br      *bufio.Reader
	out, in []byte
	want    []byte
}

func (l *client) openEcho(ctx context.Context, id ident, size int) (stream, timing, error) {
	var t timing
	begin := time.Now()
	c, connect, err := l.dial(ctx)
	t.connect = connect
	if err == nil {
		c.SetDeadline(begin.Add(l.timeout))
		s := &echoStream{c: c, br: bufio.NewReader(c), out: make([]byte, size), in: make([]byte, size), want: make([]byte, size)}
		head := header(modeEcho, id, 0)
		ack := make([]byte, headerSize)
		if _, err = c.Write(head); err == nil {
			if _, err = io.ReadFull(s.br, ack); err == nil {
				if bytes.Equal(ack, head) {
					c.SetDeadline(time.Time{})
					t.first = time.Since(begin)
					t.total = t.first
					return s, t, nil
				}
				err = errMismatch
			}
		}
		c.Close()
	}
	t.total = time.Since(begin)
	l.fail(id)
	return nil, t, err
}

func (s *echoStream) net() *net.TCPConn { return s.c }
func (s *echoStream) send(seq uint64) error {
	message(s.out, seq)
	_, err := s.c.Write(s.out)
	return err
}
func (s *echoStream) recv(seq uint64) error {
	if _, err := io.ReadFull(s.br, s.in); err != nil {
		return err
	}
	message(s.want, seq)
	if !bytes.Equal(s.in, s.want) {
		return errMismatch
	}
	return nil
}
func (s *echoStream) finish() error {
	if err := s.c.CloseWrite(); err != nil {
		return err
	}
	if _, err := s.br.ReadByte(); !errors.Is(err, io.EOF) {
		if err == nil {
			return errMismatch
		}
		return err
	}
	return nil
}

type wsStream struct {
	c         *net.TCPConn
	br        *bufio.Reader
	out, want []byte
}

func (l *client) openWebSocket(ctx context.Context, id ident, size int) (stream, timing, error) {
	var t timing
	begin := time.Now()
	c, connect, err := l.dial(ctx)
	t.connect = connect
	if err == nil {
		c.SetDeadline(begin.Add(l.timeout))
		s := &wsStream{c: c, br: bufio.NewReader(c), out: make([]byte, size), want: make([]byte, size)}
		if err = upgrade(c, s.br, id); err == nil {
			c.SetDeadline(time.Time{})
			t.first = time.Since(begin)
			t.total = t.first
			return s, t, nil
		}
		c.Close()
	}
	t.total = time.Since(begin)
	l.fail(id)
	return nil, t, err
}

func (s *wsStream) net() *net.TCPConn { return s.c }
func (s *wsStream) send(seq uint64) error {
	message(s.out, seq)
	return writeFrame(s.c, opBinary, s.out, true)
}
func (s *wsStream) recv(seq uint64) error {
	op, payload, err := readFrame(s.br, false)
	if err != nil {
		return err
	}
	message(s.want, seq)
	if op != opBinary || !bytes.Equal(payload, s.want) {
		return errMismatch
	}
	return nil
}
func (s *wsStream) finish() error {
	if err := writeFrame(s.c, opClose, []byte{3, 232}, true); err != nil {
		return err
	}
	op, _, err := readFrame(s.br, false)
	if err == nil && op != opClose {
		return errMismatch
	}
	return err
}

const mib = 1 << 20

// transfer reports one bulk direction. The rate runs from the first to the last
// byte at the receiving end, connection setup is only part of first. Steady
// covers the second half of that time, which excludes most of TCP slow start.
type transfer struct {
	bytes        int64
	first, total time.Duration
	rate, steady float64 // MiB/s
}

type progress struct {
	at    time.Time
	bytes int64
}

func rates(origin time.Time, marks []progress) (rate, steady float64) {
	if len(marks) == 0 {
		return 0, 0
	}
	last := marks[len(marks)-1]
	speed := func(a, b progress) float64 {
		if s := b.at.Sub(a.at).Seconds(); s > 0 {
			return float64(b.bytes-a.bytes) / mib / s
		}
		return 0
	}
	rate = speed(progress{origin, 0}, last)
	middle := origin.Add(last.at.Sub(origin) / 2)
	for _, m := range marks {
		if !m.at.Before(middle) {
			return rate, speed(m, last)
		}
	}
	return rate, 0
}

// download reads verified data until size bytes arrived, limit passed or stop
// closed. A transfer that ends by time is simply cut off: waiting for buffered
// data on a slow line would neither change the rate nor prove anything.
func (l *client) download(ctx context.Context, id ident, size int64, limit time.Duration, stop <-chan struct{}) (r transfer, err error) {
	defer func() {
		if err != nil {
			l.fail(id)
		}
	}()
	begin := time.Now()
	c, _, err := l.dial(ctx)
	if err != nil {
		return r, err
	}
	defer c.Close()
	if _, err = c.Write(header(modeSource, id, size)); err != nil {
		return r, err
	}
	var over atomic.Bool
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case <-quit:
			return
		case <-timer.C:
		case <-stop:
		}
		over.Store(true)
		c.SetReadDeadline(time.Now())
	}()
	buf := make([]byte, 256<<10)
	k := checker{}
	var marks []progress
	for {
		n, e := c.Read(buf)
		if n > 0 {
			now := time.Now()
			if r.bytes == 0 {
				r.first = now.Sub(begin)
			}
			r.bytes += int64(n)
			if !k.check(buf[:n]) {
				return r, errMismatch
			}
			if len(marks) == 0 || now.Sub(marks[len(marks)-1].at) > 5*time.Millisecond || size > 0 && r.bytes == size {
				marks = append(marks, progress{now, r.bytes})
			}
		}
		if e == nil {
			continue
		}
		r.total = time.Since(begin)
		r.rate, r.steady = rates(begin.Add(r.first), marks)
		switch {
		case size > 0 && r.bytes == size && errors.Is(e, io.EOF):
			return r, nil
		case over.Load() && errors.Is(e, os.ErrDeadlineExceeded) && r.bytes > 0:
			return r, nil
		}
		return r, e
	}
}

// upload sends verified data until size bytes are confirmed or limit passed.
// Rates use the target's own clock and count, so data that is only buffered
// somewhere in the tunnel does not inflate them.
func (l *client) upload(ctx context.Context, id ident, size int64, limit time.Duration) (r transfer, err error) {
	defer func() {
		if err != nil {
			l.fail(id)
		}
	}()
	begin := time.Now()
	c, _, err := l.dial(ctx)
	if err != nil {
		return r, err
	}
	defer c.Close()
	c.SetWriteDeadline(begin.Add(limit))
	// The size lets the target confirm the last byte without waiting for a half-close.
	if _, err = c.Write(header(modeSink, id, size)); err != nil {
		return r, err
	}
	var mu sync.Mutex
	var last receipt
	var marks []progress
	ended := make(chan error, 1)
	go func() {
		in := json.NewDecoder(c)
		for {
			var got receipt
			if err := in.Decode(&got); err != nil {
				ended <- err
				return
			}
			mu.Lock()
			last = got
			marks = append(marks, progress{begin.Add(time.Duration(got.ElapsedUS) * time.Microsecond), got.Bytes})
			mu.Unlock()
			if !got.OK {
				ended <- errMismatch
				return
			}
			if got.Final {
				ended <- nil
				return
			}
		}
	}()
	block := newBlock()
	var sent int64
	complete := true
	for index := uint64(0); sent < size; index++ {
		setIndex(block, index)
		n, e := c.Write(block[:min(blockSize, size-sent)])
		sent += int64(n)
		if e != nil {
			if !errors.Is(e, os.ErrDeadlineExceeded) {
				return r, e
			}
			complete = false
			break
		}
	}
	if complete {
		if err = c.CloseWrite(); err != nil {
			return r, err
		}
		select {
		case err = <-ended:
			if err != nil {
				return r, err
			}
		case <-time.After(time.Until(begin.Add(limit))):
			complete = false // sent, but the line is still draining at the cap
		}
	}
	r.total = time.Since(begin)
	mu.Lock()
	defer mu.Unlock()
	r.bytes = last.Bytes
	switch {
	case !last.OK && last.Bytes > 0:
		return r, errMismatch
	case complete && last.Bytes != size:
		return r, errMismatch
	case last.Bytes == 0:
		return r, os.ErrDeadlineExceeded
	}
	r.rate, r.steady = rates(begin, marks)
	return r, nil
}

// exchange keeps both directions of one connection busy for the given time.
func (l *client) exchange(ctx context.Context, id ident, limit time.Duration) (up, down transfer, err error) {
	defer func() {
		if err != nil {
			l.fail(id)
		}
	}()
	begin := time.Now()
	c, _, err := l.dial(ctx)
	if err != nil {
		return up, down, err
	}
	c.SetDeadline(begin.Add(limit))
	sent := make(chan struct{})
	defer func() { c.Close(); <-sent }()
	go func() {
		defer close(sent)
		if _, err := c.Write(header(modeExchange, id, 0)); err != nil {
			return
		}
		block := newBlock()
		for index := uint64(0); ; index++ {
			setIndex(block, index)
			if _, err := c.Write(block); err != nil {
				return // the deadline, or a failure that the reader reports
			}
		}
	}()
	br := bufio.NewReaderSize(c, 256<<10)
	block := make([]byte, blockSize)
	var ups, downs []progress
	for index := uint64(0); ; index++ {
		if _, err = io.ReadFull(br, block); err != nil {
			break
		}
		got := readReceipt(block)
		if !got.OK || binary.BigEndian.Uint64(block) != index || !bytes.Equal(block[exchangeHeader:], noise[exchangeHeader:]) {
			return up, down, errMismatch
		}
		if down.bytes == 0 {
			down.first = time.Since(begin)
		}
		down.bytes += blockSize
		downs = append(downs, progress{time.Now(), down.bytes})
		if got.Bytes > up.bytes {
			up.bytes = got.Bytes
			ups = append(ups, progress{begin.Add(time.Duration(got.ElapsedUS) * time.Microsecond), got.Bytes})
		}
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) || up.bytes == 0 || down.bytes == 0 {
		return up, down, err
	}
	down.total = time.Since(begin)
	up.total = down.total
	down.rate, down.steady = rates(begin.Add(down.first), downs)
	up.rate, up.steady = rates(begin, ups)
	return up, down, nil
}
