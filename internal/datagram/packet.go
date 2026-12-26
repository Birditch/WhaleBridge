package datagram

import (
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

// What a packet starts with.
const (
	kindData  = 0 // a whole datagram: the flow, then what was sent
	kindPiece = 1 // a part of one: the flow, which datagram, which part of how many, then the part
	kindHello = 2 // the first packet of a stream: which session its flows belong to
)

const (
	dataHead  = 5 // kind and flow
	pieceHead = 9 // and the datagram's number, the part's index, the count

	// Most is the largest datagram UDP can carry over IPv4.
	Most = 65507

	// SessionSize is the length of what names a session.
	SessionSize = 16
)

var errPacket = errors.New("malformed packet")

// Data makes the packet of a whole datagram.
func Data(flow uint32, payload []byte) []byte {
	p := make([]byte, dataHead, dataHead+len(payload))
	p[0] = kindData
	binary.BigEndian.PutUint32(p[1:], flow)
	return append(p, payload...)
}

// Hello makes the packet a stream begins with.
func Hello(session [SessionSize]byte) []byte {
	return append([]byte{kindHello}, session[:]...)
}

// AsHello reads the packet a stream begins with.
func AsHello(p []byte) (session [SessionSize]byte, ok bool) {
	if len(p) != 1+SessionSize || p[0] != kindHello {
		return session, false
	}
	copy(session[:], p[1:])
	return session, true
}

// Open reads a packet that holds a whole datagram. The payload is a part of
// the packet, not a copy.
func Open(p []byte) (flow uint32, payload []byte, ok bool) {
	if len(p) < dataHead || p[0] != kindData {
		return 0, nil, false
	}
	return binary.BigEndian.Uint32(p[1:]), p[dataHead:], true
}

// Split cuts a packet that holds a whole datagram into packets of at most
// limit bytes each. One that fits is returned as it is. serial tells the
// pieces of this datagram from those of the sender's others: it has to differ
// from the last few thousand it gave the same flow.
func Split(p []byte, serial uint16, limit int) ([][]byte, error) {
	if len(p) <= limit {
		return [][]byte{p}, nil
	}
	flow, payload, ok := Open(p)
	room := limit - pieceHead
	if !ok || room < 1 {
		return nil, errPacket
	}
	count := (len(payload) + room - 1) / room
	if count > 255 {
		return nil, errPacket
	}
	out := make([][]byte, 0, count)
	for i := range count {
		part := payload[i*room : min(len(payload), (i+1)*room)]
		b := make([]byte, pieceHead, pieceHead+len(part))
		b[0] = kindPiece
		binary.BigEndian.PutUint32(b[1:], flow)
		binary.BigEndian.PutUint16(b[5:], serial)
		b[7], b[8] = byte(i), byte(count) //nolint:gosec // G115: count is at most 255, checked above
		out = append(out, append(b, part...))
	}
	return out, nil
}

// A Joiner puts the pieces of datagrams back together. What arrives whole
// passes through it untouched. A datagram one piece of which is lost is lost,
// as it would have been had it travelled in one: nothing asks for a piece
// again.
type Joiner struct {
	mu      sync.Mutex
	partial map[pieceKey]*assembly
	order   []pieceKey // oldest first
}

type pieceKey struct {
	flow   uint32
	serial uint16
}

type assembly struct {
	parts [][]byte
	have  int
	size  int
	since time.Time
}

const (
	// joinPending is how many unfinished datagrams are kept at once. The
	// oldest makes room for a new one.
	joinPending = 64
	// joinPatience is how long the pieces of one datagram may take to arrive.
	joinPatience = 3 * time.Second
)

// Add takes one packet as it arrived and returns the packet of a whole
// datagram once there is one: the same packet when it held a whole one, or
// what its pieces add up to when it was the last of them to come.
func (j *Joiner) Add(p []byte) (whole []byte, ok bool) {
	if len(p) == 0 {
		return nil, false
	}
	if p[0] != kindPiece {
		return p, p[0] == kindData && len(p) >= dataHead
	}
	if len(p) <= pieceHead {
		return nil, false
	}
	key := pieceKey{binary.BigEndian.Uint32(p[1:]), binary.BigEndian.Uint16(p[5:])}
	index, count := int(p[7]), int(p[8])
	if count < 2 || index >= count {
		return nil, false
	}
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.partial == nil {
		j.partial = map[pieceKey]*assembly{}
	}
	for len(j.order) > 0 && now.Sub(j.partial[j.order[0]].since) > joinPatience {
		j.drop(0)
	}
	a := j.partial[key]
	if a == nil {
		if len(j.order) >= joinPending {
			j.drop(0)
		}
		a = &assembly{parts: make([][]byte, count), since: now}
		j.partial[key] = a
		j.order = append(j.order, key)
	}
	// A number that came round again, or a piece that came twice.
	if len(a.parts) != count || a.parts[index] != nil || a.size+len(p)-pieceHead > Most {
		return nil, false
	}
	a.parts[index] = append([]byte(nil), p[pieceHead:]...)
	a.have++
	a.size += len(p) - pieceHead
	if a.have < count {
		return nil, false
	}
	for i, k := range j.order {
		if k == key {
			j.drop(i)
			break
		}
	}
	whole = make([]byte, dataHead, dataHead+a.size)
	whole[0] = kindData
	binary.BigEndian.PutUint32(whole[1:], key.flow)
	for _, part := range a.parts {
		whole = append(whole, part...)
	}
	return whole, true
}

// drop forgets the unfinished datagram at a place in the order. The caller
// holds the lock.
func (j *Joiner) drop(i int) {
	delete(j.partial, j.order[i])
	j.order = append(j.order[:i], j.order[i+1:]...)
}
