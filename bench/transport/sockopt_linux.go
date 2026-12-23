package main

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// tune applies the optional settings of the ablation runs to one connection.
// With a plain carrier the socket keeps the kernel and Go defaults. Listening
// sockets are no substitute: Go opens them with MPTCP, and connections accepted
// there start with default options.
func (c Carrier) tune(conn syscall.Conn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	if e := raw.Control(func(fd uintptr) {
		if c.CC != "" {
			err = unix.SetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION, c.CC)
		}
		if err == nil && c.LowAt > 0 {
			err = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, c.LowAt)
		}
		if err == nil && c.Thin {
			err = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_THIN_LINEAR_TIMEOUTS, 1)
		}
	}); e != nil {
		return e
	}
	return err
}
