//go:build linux

package tunnel

import (
	"net"
	"time"

	"golang.org/x/sys/unix"
)

// seesStranded says that feel works here.
const seesStranded = true

// feel asks the kernel about the peer of c. Tests replace it.
var feel = func(c net.Conn) (p pulse, known bool) {
	tc := tcpOf(c)
	if tc == nil {
		return p, false
	}
	raw, e := tc.SyscallConn()
	if e != nil {
		return p, false
	}
	var info *unix.TCPInfo
	if raw.Control(func(fd uintptr) { info, e = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO) }) != nil || e != nil {
		return p, false
	}
	// As the kernel's own keep-alive counts it: an acknowledgement is news of
	// the peer, and so is data from it that acknowledges nothing.
	heard := time.Duration(min(info.Last_ack_recv, info.Last_data_recv)) * time.Millisecond
	return pulse{silent: heard, owed: info.Unacked > 0, resent: info.Retransmits}, true
}
