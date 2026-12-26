package direct

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
)

// A probe is the small datagram two ends send each other to find a pair of
// addresses that works. One that arrives shows that the way there is open.
// The answer to it shows the same for the way back, and a connection is only
// ever made where both were seen.
//
// The two ends share a secret for one meeting, handed over through the relay.
// A probe is signed with it, so a stranger who learns the port can make
// neither end answer or connect anywhere. The secret proves nothing more than
// having been at that meeting: who the other end is, the certificates of the
// connection settle.

const (
	// probeMark starts a probe. A QUIC packet starts with a byte of 0x40 or
	// more, a question to the relay with 0 or 1.
	probeMark = 0x1f

	probeSize = 3 + nonceSize + macSize
	nonceSize = 8
	macSize   = 16

	kindPing = 1
	kindPong = 2

	// Which end a probe is from. One that comes back to its sender, as from a
	// router that turns datagrams round, is not taken for the other end's.
	fromAccess = 'a'
	fromDevice = 'd'
)

func mac(secret []byte, head []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write(head)
	return h.Sum(nil)[:macSize]
}

// seal makes a probe.
func seal(secret []byte, from, kind byte, nonce [nonceSize]byte) []byte {
	p := make([]byte, 3+nonceSize, probeSize)
	p[0], p[1], p[2] = probeMark, from, kind
	copy(p[3:], nonce[:])
	return append(p, mac(secret, p)...)
}

// unseal reads a probe that the other end of the meeting made.
func unseal(secret []byte, p []byte, from byte) (kind byte, nonce [nonceSize]byte, ok bool) {
	if len(p) != probeSize || p[0] != probeMark || p[1] != from || p[2] != kindPing && p[2] != kindPong {
		return 0, nonce, false
	}
	if subtle.ConstantTimeCompare(p[3+nonceSize:], mac(secret, p[:3+nonceSize])) != 1 {
		return 0, nonce, false
	}
	copy(nonce[:], p[3:])
	return p[2], nonce, true
}
