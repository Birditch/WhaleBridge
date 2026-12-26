package datagram

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// A flow has no end that anybody announces. It is over when nothing has
// passed for a while, and how long that is depends on what it looked like:
// one question and one answer are forgotten soon, a conversation that went
// back and forth is kept through a pause. These are the times a router keeps
// the mapping of a UDP conversation for, and a flow that outlived them would
// lead to a sender that can no longer be answered. Ages is those two times.
type Ages struct {
	Young   time.Duration // nothing, or one packet, has come back yet: 30 s unless set
	Settled time.Duration // several packets went each way: 2 min unless set
}

func (a Ages) filled() Ages {
	if a.Young <= 0 {
		a.Young = 30 * time.Second
	}
	if a.Settled <= 0 {
		a.Settled = 2 * time.Minute
	}
	return a
}

// FlowLimit is how many flows one side keeps at a time. One more takes the
// place of the one that has been quiet the longest.
const FlowLimit = 1024

const (
	// heldMost is how many bytes of datagrams one table keeps for flows whose
	// socket is not open yet. What comes beyond that is lost. heldOver is
	// what each of them counts for besides its bytes: an empty datagram takes
	// memory too.
	heldMost = 1 << 20
	heldOver = 64
	// unplacedMost is how many flows of a table may be waiting for their
	// socket without a place among the flows yet, see begin.
	unplacedMost = 64
)

// Room is how many flows several tables may have between them: those of one
// service, which all its sessions share. A flow is a socket and a goroutine
// on the machine the service is on. Without a bound that holds across
// sessions, whoever may begin sessions could have as many flows as it took
// to leave that machine without sockets for anything else.
//
// A few flows of every table are its own and take none of that room. A table
// makes room for a new flow by ending one it has. Were the room all there is,
// a session that filled it would leave every other session without a single
// flow, and with none to end for one.
type Room struct {
	left atomic.Int64
	each int
}

// NewRoom makes room for that many flows between the tables, and lets every
// table have each of its own besides.
func NewRoom(flows, each int) *Room {
	r := &Room{each: each}
	r.left.Store(int64(flows))
	return r
}

// own is how many flows of a table take none of the room.
func (r *Room) own() int {
	if r == nil {
		return 0
	}
	return r.each
}

func (r *Room) take() bool {
	if r == nil {
		return true
	}
	if r.left.Add(-1) >= 0 {
		return true
	}
	r.left.Add(1)
	return false
}

func (r *Room) give() {
	if r != nil {
		r.left.Add(1)
	}
}

// Left is how many flows more there is room for.
func (r *Room) Left() int { return int(max(r.left.Load(), 0)) }

// pulse is when a flow last carried something, and how much it has carried.
type pulse struct {
	last      atomic.Int64 // unix nanoseconds
	out, back atomic.Uint32
}

func (p *pulse) touch(back bool) {
	p.last.Store(time.Now().UnixNano())
	n := &p.out
	if back {
		n = &p.back
	}
	if n.Load() < 2 {
		n.Add(1)
	}
}

func (p *pulse) stale(now time.Time, a Ages) bool {
	limit := a.Young
	if p.out.Load() > 1 && p.back.Load() > 1 {
		limit = a.Settled
	}
	return now.UnixNano()-p.last.Load() > int64(limit)
}

// every is how often the flows that have gone quiet are looked for.
func (a Ages) every() time.Duration { return max(a.Young/6, 20*time.Millisecond) }

// A Carrier takes packets to the far side. Send reports whether the packet
// was taken: one that is not is lost, and nobody is told.
type Carrier interface {
	Send(p []byte) bool
}

// --- where the service is -------------------------------------------------------

// A Table is the flows of one session on the side the service is on. Each
// flow has a socket of its own to the service, opened when its first datagram
// arrives, so that the service sees every sender as a peer of its own and
// what it answers goes back to that one.
//
// The session reaches the table through carriers, any number at a time. What
// arrives through any of them is sent to the service. What the service
// answers leaves through the one that ranks highest at that moment.
type Table struct {
	dial func() (net.Conn, error)
	ages Ages
	room *Room

	mu       sync.Mutex
	flows    map[uint32]*served
	opening  map[uint32]*opening // flows whose socket is being opened
	unplaced int                 // how many of those have no place among the flows yet
	held     int                 // what the datagrams that wait for those count for
	own      int                 // how many places are the table's own, see Room
	seats    []*seat
	vacant   time.Time // since when no carrier has been there
	closed   bool
	stop     chan struct{}
	failures atomic.Int64
}

type seat struct {
	c    Carrier
	rank int
}

type served struct {
	pulse
	id     uint32
	conn   net.Conn
	shared bool // takes of the room the tables share
}

// opening is a flow whose socket is being opened, and the datagrams that
// have arrived for it since, in their order.
type opening struct {
	placed bool // has its place among the flows
	shared bool // and that is of the room the tables share
	wait   [][]byte
}

// NewTable makes a table. dial opens one more socket to the service. room,
// when there is one, is shared with the other tables of the same service.
func NewTable(dial func() (net.Conn, error), ages Ages, room *Room) *Table {
	t := &Table{dial: dial, ages: ages.filled(), room: room, flows: map[uint32]*served{}, opening: map[uint32]*opening{}, vacant: time.Now(), stop: make(chan struct{})}
	go t.age()
	return t
}

// Join adds a carrier. Of several, the one with the highest rank takes what
// the service answers; among equals the one that came last. The function
// returned takes the carrier away again.
func (t *Table) Join(c Carrier, rank int) (leave func()) {
	s := &seat{c: c, rank: rank}
	t.mu.Lock()
	t.seats = append(t.seats, s)
	t.vacant = time.Time{}
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		for i, o := range t.seats {
			if o == s {
				t.seats = append(t.seats[:i], t.seats[i+1:]...)
				break
			}
		}
		if len(t.seats) == 0 && t.vacant.IsZero() {
			t.vacant = time.Now()
		}
	}
}

// Vacant reports since when the table has been without a carrier, and whether
// it is.
func (t *Table) Vacant() (since time.Time, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.vacant, !t.vacant.IsZero()
}

// Flows is how many flows are under way, those that are just beginning
// included.
func (t *Table) Flows() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.flows) + len(t.opening) - t.unplaced
}

// Failures is how many datagrams could not be handed to the service: no
// socket to it could be opened, or there was no room for their flow.
func (t *Table) Failures() int64 { return t.failures.Load() }

func (t *Table) best() Carrier {
	t.mu.Lock()
	defer t.mu.Unlock()
	var top *seat
	for _, s := range t.seats {
		if top == nil || s.rank >= top.rank {
			top = s
		}
	}
	if top == nil {
		return nil
	}
	return top.c
}

// Receive takes the packet of a whole datagram that came from the far side
// and sends the datagram to the service. It does not wait for anything: the
// one who calls it has the datagrams of every other flow to bring.
func (t *Table) Receive(p []byte) {
	id, payload, ok := Open(p)
	if !ok {
		return
	}
	t.mu.Lock()
	f := t.flows[id]
	if f == nil {
		t.begin(id, payload)
	}
	t.mu.Unlock()
	if f == nil {
		return
	}
	f.touch(false)
	// A socket that was told nobody listens says so on the next call. The
	// datagram after that is sent all the same.
	_, _ = f.conn.Write(payload)
}

// begin takes a datagram of a flow that has no socket yet. The first one has
// the socket opened, by somebody else: where the target is a name, opening it
// is a question to a resolver, and the answer may take seconds. The datagram
// waits for the socket, and those that follow it wait behind it. One that
// finds no room, for its flow or to wait in, is lost. The caller holds the
// lock.
//
// A place that is free is the new flow's at once. Where there is none, a
// flow that is under way has to go for it, and goes when the new one has its
// socket and not before: a socket that cannot be opened would have ended it
// for nothing.
func (t *Table) begin(id uint32, payload []byte) {
	if t.closed {
		return
	}
	o := t.opening[id]
	if o == nil {
		shared, placed := t.admit(false)
		if !placed && t.unplaced >= unplacedMost {
			t.failures.Add(1)
			return
		}
		if !placed {
			t.unplaced++
		}
		o = &opening{placed: placed, shared: shared}
		t.opening[id] = o
		go t.open(id, o)
	}
	if t.held+len(payload)+heldOver > heldMost {
		t.failures.Add(1)
		return
	}
	// Whoever brought the datagram may use its memory again.
	o.wait = append(o.wait, bytes.Clone(payload))
	t.held += len(payload) + heldOver
}

// open opens the socket of a flow, sends what has waited for it, and from
// then on passes on what the service answers.
func (t *Table) open(id uint32, o *opening) {
	conn, e := t.dial()
	t.mu.Lock()
	// The table may have been closed meanwhile. It has then given back what
	// the flow took, and the flow is no longer among those that are opening.
	if e == nil && t.opening[id] == o && !o.placed {
		if o.shared, o.placed = t.admit(true); o.placed {
			t.unplaced--
		}
	}
	if t.opening[id] == o && (e != nil || !o.placed) {
		t.failures.Add(int64(len(o.wait)))
		t.quit(id, o)
	}
	var f *served
	if e == nil && t.opening[id] == o {
		// A flow is as old as its latest datagram, and this one has had none
		// yet: it begins now, not at the beginning of time.
		f = &served{id: id, conn: conn, shared: o.shared}
		f.last.Store(time.Now().UnixNano())
	}
	// What arrives while the waiting datagrams are sent waits behind them, so
	// the service gets them in the order they came in.
	for f != nil && t.opening[id] == o && len(o.wait) > 0 {
		waiting := o.wait
		o.wait = nil
		for _, payload := range waiting {
			t.held -= len(payload) + heldOver
		}
		t.mu.Unlock()
		for _, payload := range waiting {
			f.touch(false)
			_, _ = conn.Write(payload)
		}
		t.mu.Lock()
	}
	begun := f != nil && t.opening[id] == o
	if begun {
		delete(t.opening, id)
		t.flows[id] = f
	}
	t.mu.Unlock()
	switch {
	case begun:
		t.answer(f)
	case e == nil:
		_ = conn.Close()
	}
}

// quit gives back what a flow took that never got its socket, or never got
// to use it. The caller holds the lock.
func (t *Table) quit(id uint32, o *opening) {
	delete(t.opening, id)
	for _, payload := range o.wait {
		t.held -= len(payload) + heldOver
	}
	o.wait = nil
	if o.placed {
		t.release(o.shared)
	} else {
		t.unplaced--
	}
}

// admit finds the place of one flow more and reports whether it is of the
// room the tables share. Where there is none and it is to make one, the new
// flow takes the place of the one that has been quiet the longest, in this
// table: what the others hold is theirs. The caller holds the lock.
func (t *Table) admit(make bool) (shared, ok bool) {
	for {
		if len(t.flows)+len(t.opening)-t.unplaced < FlowLimit {
			if t.own < t.room.own() {
				t.own++
				return false, true
			}
			if t.room.take() {
				return true, true
			}
		}
		if !make || !t.evict() {
			return false, false
		}
	}
}

// release gives back the place admit found. The caller holds the lock.
func (t *Table) release(shared bool) {
	if shared {
		t.room.give()
	} else if t.own > 0 {
		t.own--
	}
}

// drop ends a flow of the table. The caller holds the lock.
func (t *Table) drop(f *served) {
	delete(t.flows, f.id)
	_ = f.conn.Close()
	t.release(f.shared)
}

// answer passes on what the service sends back on one flow.
func (t *Table) answer(f *served) {
	buf := make([]byte, Most+1)
	for failed := 0; failed < 32; {
		n, e := f.conn.Read(buf)
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return
			}
			// The service was not there a moment ago, or the datagram was
			// larger than any can be. Neither ends the flow.
			failed++
			continue
		}
		failed = 0
		f.touch(true)
		if c := t.best(); c != nil {
			c.Send(Data(f.id, buf[:n]))
		}
	}
	t.forget(f)
}

func (t *Table) forget(f *served) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.flows[f.id] == f {
		t.drop(f)
	}
}

// evict closes the flow that has been quiet the longest and reports whether
// there was one. The caller holds the lock.
func (t *Table) evict() bool {
	var oldest *served
	for _, f := range t.flows {
		if oldest == nil || f.last.Load() < oldest.last.Load() {
			oldest = f
		}
	}
	if oldest == nil {
		return false
	}
	t.drop(oldest)
	return true
}

func (t *Table) age() {
	tick := time.NewTicker(t.ages.every())
	defer tick.Stop()
	for {
		select {
		case <-t.stop:
			return
		case now := <-tick.C:
			t.mu.Lock()
			for _, f := range t.flows {
				if f.stale(now, t.ages) {
					t.drop(f)
				}
			}
			t.mu.Unlock()
		}
	}
}

// Close ends every flow.
func (t *Table) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	close(t.stop)
	for _, f := range t.flows {
		t.drop(f)
	}
	for id, o := range t.opening {
		t.quit(id, o)
	}
}

// --- where people send from -----------------------------------------------------

// Senders is the flows of one session on the side people send from: one for
// every local address a datagram has come from. It gives each a number, which
// is all the far side learns of the sender, and finds the sender again when
// an answer names that number.
type Senders struct {
	answer func(payload []byte, to netip.AddrPort)
	ages   Ages

	mu     sync.Mutex
	byAddr map[netip.AddrPort]*sender
	byID   map[uint32]*sender
	next   uint32
	stop   chan struct{}
	closed bool
}

type sender struct {
	pulse
	id   uint32
	addr netip.AddrPort
}

// NewSenders makes the flows of a session. answer is called with what the
// service sent and the local address it is for.
func NewSenders(answer func(payload []byte, to netip.AddrPort), ages Ages) *Senders {
	//nolint:gosec // G404: where the numbering of flows starts is no secret
	s := &Senders{answer: answer, ages: ages.filled(), byAddr: map[netip.AddrPort]*sender{}, byID: map[uint32]*sender{}, next: rand.Uint32(), stop: make(chan struct{})}
	go s.age()
	return s
}

// Outbound takes a datagram a local sender sent and returns the packet to
// carry to the far side.
func (s *Senders) Outbound(from netip.AddrPort, payload []byte) []byte {
	if len(payload) > Most {
		return nil
	}
	s.mu.Lock()
	f := s.byAddr[from]
	if f == nil {
		if s.closed {
			s.mu.Unlock()
			return nil
		}
		if len(s.byAddr) >= FlowLimit {
			s.evict()
		}
		for s.byID[s.next] != nil {
			s.next++
		}
		f = &sender{id: s.next, addr: from}
		s.next++
		s.byAddr[from], s.byID[f.id] = f, f
	}
	s.mu.Unlock()
	f.touch(false)
	return Data(f.id, payload)
}

// Inbound takes the packet of a whole datagram that came from the far side
// and hands the datagram to the sender it answers. One for a flow that is
// over is dropped: there is nobody to give it to.
func (s *Senders) Inbound(p []byte) bool {
	id, payload, ok := Open(p)
	if !ok {
		return false
	}
	s.mu.Lock()
	f := s.byID[id]
	s.mu.Unlock()
	if f == nil {
		return false
	}
	f.touch(true)
	s.answer(payload, f.addr)
	return true
}

// Flows is how many flows are under way.
func (s *Senders) Flows() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byAddr)
}

func (s *Senders) evict() {
	var oldest *sender
	for _, f := range s.byAddr {
		if oldest == nil || f.last.Load() < oldest.last.Load() {
			oldest = f
		}
	}
	if oldest != nil {
		delete(s.byAddr, oldest.addr)
		delete(s.byID, oldest.id)
	}
}

func (s *Senders) age() {
	tick := time.NewTicker(s.ages.every())
	defer tick.Stop()
	for {
		select {
		case <-s.stop:
			return
		case now := <-tick.C:
			s.mu.Lock()
			for addr, f := range s.byAddr {
				if f.stale(now, s.ages) {
					delete(s.byAddr, addr)
					delete(s.byID, f.id)
				}
			}
			s.mu.Unlock()
		}
	}
}

// Close forgets every flow.
func (s *Senders) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.stop)
	}
}
