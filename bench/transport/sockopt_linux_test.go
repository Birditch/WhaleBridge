package main

import (
	"context"
	"net"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// The options have to reach the accepted side as well, because most of the
// measured data flows from server to client.
func TestOptionsReachBothSides(t *testing.T) {
	c := Carrier{Kind: "tcp", CC: "reno", LowAt: 16 << 10, Thin: true}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dialed, err := (&net.Dialer{}).DialContext(context.Background(), "tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dialed.Close()
	accepted, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	for name, conn := range map[string]net.Conn{"dialed": dialed, "accepted": accepted} {
		if err := c.tune(conn.(*net.TCPConn)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, err := conn.(syscall.Conn).SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		raw.Control(func(fd uintptr) {
			low, _ := unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT)
			thin, _ := unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_THIN_LINEAR_TIMEOUTS)
			cc, _ := unix.GetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION)
			if low != 16<<10 || thin != 1 || cc != "reno" {
				t.Errorf("%s: lowat=%d thin=%d cc=%q", name, low, thin, cc)
			}
		})
	}
}
