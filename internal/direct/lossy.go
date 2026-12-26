package direct

import (
	"net"
	"sync/atomic"
)

// lossy, when set, is what the sockets opened from then on are muted by.
var lossy atomic.Pointer[atomic.Bool]

// Lossy has every socket opened from now on lose what it is given to send
// for as long as lost is set, without a word to whoever sends: a path that
// has stopped carrying. It returns what ends that for the sockets opened
// afterwards. Only tests call it, those of this package and of the ones that
// use it; nothing a path does to two ends can be had from two sockets on one
// machine in another way.
func Lossy(lost *atomic.Bool) (undo func()) {
	lossy.Store(lost)
	return func() { lossy.CompareAndSwap(lost, nil) }
}

// muted is a socket that can be told to lose everything it is given to send.
type muted struct {
	*net.UDPConn
	on *atomic.Bool
}

func (m muted) WriteTo(p []byte, to net.Addr) (int, error) {
	if m.on.Load() {
		return len(p), nil
	}
	return m.UDPConn.WriteTo(p, to)
}

func (m muted) WriteMsgUDP(p, oob []byte, to *net.UDPAddr) (int, int, error) {
	if m.on.Load() {
		return len(p), len(oob), nil
	}
	return m.UDPConn.WriteMsgUDP(p, oob, to)
}
