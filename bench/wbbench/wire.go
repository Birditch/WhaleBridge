package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Every accounted exchange starts with one 64-byte ASCII line:
//
//	WBB1 <mode> <run:8 hex><lane:8 hex><seq:16 hex> <size:12 digits> <padding>\n
//
// so the classic "send 64 bytes, read 64 bytes" request already carries a
// unique ID. Anything that does not start with this magic or "GET " is echoed
// verbatim, which keeps the target usable with nc and older scripts.
const (
	headerSize = 64
	magic      = "WBB1 "

	modeRecord   = 'R' // size bytes including this header, stored in the ledger, echoed back, repeatable
	modeEcho     = 'E' // header is acknowledged, afterwards a raw echo stream
	modeSink     = 'S' // verified upload, answered with JSON progress lines
	modeSource   = 'G' // download of size bytes, 0 = until the client closes
	modeExchange = 'D' // both directions at once until the client closes, blocks carry the upload progress
)

type ident struct {
	run, lane uint32
	seq       uint64
}

func (id ident) String() string { return fmt.Sprintf("%08x%08x%016x", id.run, id.lane, id.seq) }

func parseIdent(s string) (ident, error) {
	if len(s) != 32 {
		return ident{}, errors.New("bad id length")
	}
	run, e1 := strconv.ParseUint(s[:8], 16, 32)
	lane, e2 := strconv.ParseUint(s[8:16], 16, 32)
	seq, e3 := strconv.ParseUint(s[16:], 16, 64)
	return ident{uint32(run), uint32(lane), seq}, errors.Join(e1, e2, e3)
}

func header(mode byte, id ident, size int64) []byte {
	b := fmt.Appendf(make([]byte, 0, headerSize), "%s%c %s %012d ", magic, mode, id, size)
	for len(b) < headerSize-1 {
		b = append(b, '.')
	}
	return append(b, '\n')
}

func parseHeader(b []byte) (mode byte, id ident, size int64, err error) {
	bad := errors.New("bad header")
	if len(b) != headerSize || b[headerSize-1] != '\n' || !bytes.HasPrefix(b, []byte(magic)) {
		return 0, id, 0, bad
	}
	f := strings.Fields(string(b))
	if len(f) != 5 || len(f[1]) != 1 {
		return 0, id, 0, bad
	}
	if id, err = parseIdent(f[2]); err != nil {
		return 0, id, 0, bad
	}
	if size, err = strconv.ParseInt(f[3], 10, 64); err != nil || size < 0 {
		return 0, id, 0, bad
	}
	return f[1][0], id, size, nil
}

// Bulk data is a sequence of 64 KiB blocks. Each starts with its big-endian
// index followed by fixed pseudo-random bytes, so a lost, repeated or swapped
// piece of any length is detected without hashing.
const blockSize = 64 << 10

// Blocks of an exchange use 16 more bytes for the target's receipt of the
// opposite direction: received bytes and microseconds, all ones after damage.
const exchangeHeader = 24

func setReceipt(block []byte, r receipt) {
	if !r.OK {
		r.Bytes = -1
	}
	binary.BigEndian.PutUint64(block[8:], uint64(r.Bytes))
	binary.BigEndian.PutUint64(block[16:], uint64(r.ElapsedUS))
}

func readReceipt(block []byte) receipt {
	r := receipt{Bytes: int64(binary.BigEndian.Uint64(block[8:])), ElapsedUS: int64(binary.BigEndian.Uint64(block[16:]))}
	r.OK = r.Bytes >= 0
	return r
}

var noise = func() []byte {
	b := make([]byte, blockSize)
	seed := [32]byte{'w', 'h', 'a', 'l', 'e', 'b', 'e', 'n', 'c', 'h'}
	rand.NewChaCha8(seed).Read(b)
	return b
}()

func newBlock() []byte { return bytes.Clone(noise) }

func setIndex(block []byte, index uint64) { binary.BigEndian.PutUint64(block, index) }

// checker verifies a pattern stream delivered in arbitrary pieces.
type checker struct{ off uint64 }

func (k *checker) check(b []byte) bool {
	for len(b) > 0 {
		pos := int(k.off % blockSize)
		n := min(len(b), blockSize-pos)
		piece := b[:n]
		if pos < 8 {
			var index [8]byte
			binary.BigEndian.PutUint64(index[:], k.off/blockSize)
			m := min(8-pos, n)
			if !bytes.Equal(piece[:m], index[pos:pos+m]) || !bytes.Equal(piece[m:], noise[pos+m:pos+n]) {
				return false
			}
		} else if !bytes.Equal(piece, noise[pos:pos+n]) {
			return false
		}
		k.off += uint64(n)
		b = b[n:]
	}
	return true
}

// fill writes the pattern at the given stream offset.
func fill(b []byte, off uint64) {
	for len(b) > 0 {
		pos := int(off % blockSize)
		n := copy(b, noise[pos:])
		if pos < 8 {
			var index [8]byte
			binary.BigEndian.PutUint64(index[:], off/blockSize)
			copy(b[:n], index[pos:])
		}
		b = b[n:]
		off += uint64(n)
	}
}
