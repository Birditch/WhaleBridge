package main

import (
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// fromConn is a connection that says it comes from somewhere else.
type fromConn struct {
	net.Conn
	from net.Addr
}

func (c fromConn) RemoteAddr() net.Addr { return c.from }

// knock connects a stranger from the given address to the relay and returns
// the stranger's end. Nothing is sent, so the relay waits for a handshake.
func knock(g *engine, from string) net.Conn {
	ours, theirs := net.Pipe()
	g.accept(fromConn{theirs, &net.TCPAddr{IP: net.ParseIP(from), Port: 40000}}, "")
	return ours
}

// shut reports whether the relay closed a connection without a word.
func shut(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	_, e := c.Read(make([]byte, 1))
	return e != nil && !errors.Is(e, os.ErrDeadlineExceeded) && (errors.Is(e, io.EOF) || errors.Is(e, io.ErrClosedPipe))
}

// One source cannot take every place the relay has for connections that have
// not shown a certificate yet.
func TestRelayDoorPerSource(t *testing.T) {
	for address, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "127.0.0.1": "", "10.1.2.3": "", "192.168.1.5": "", "172.20.0.1": "", "169.254.1.1": "",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::", "2001:db8:1:2::1": "2001:db8:1:2::", "fd00::1": "", "::1": "", "fe80::1": "",
	} {
		if got := source(&net.TCPAddr{IP: net.ParseIP(address)}); got != want {
			t.Fatalf("%s 的来源应当记作 %q，得到 %q", address, want, got)
		}
	}
	if source(&net.UnixAddr{Name: "x"}) != "" {
		t.Fatal("不是 TCP 的连接不按来源计数")
	}

	l := setup(t, 512)
	g := l.relay.engine()
	crowd := "203.0.113.9"
	held := make([]net.Conn, 0, knocksPerSource)
	for range knocksPerSource {
		held = append(held, knock(g, crowd))
	}
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	extra := knock(g, crowd)
	defer extra.Close()
	if !shut(extra) {
		t.Fatal("同一来源超过上限的连接应当立即被关闭")
	}
	if n := l.relay.journal.count("source_limit"); n != 1 {
		t.Fatalf("拒绝应当记进事件：%d", n)
	}
	// Everybody else is still welcome, and so is the real traffic.
	other := knock(g, "198.51.100.7")
	defer other.Close()
	if shut(other) {
		t.Fatal("别的来源不应受影响")
	}
	must(t, call(l.local, []byte("still served")))

	// The places come back as the strangers leave.
	for _, c := range held {
		c.Close()
	}
	eventually(t, func() bool {
		g.knocks.mu.Lock()
		defer g.knocks.mu.Unlock()
		return g.knocks.n[crowd] == 0
	})
	again := knock(g, crowd)
	defer again.Close()
	if shut(again) {
		t.Fatal("名额空出来后同一来源应当能再连")
	}
	other.Close()
	again.Close()
	eventually(t, func() bool {
		g.knocks.mu.Lock()
		defer g.knocks.mu.Unlock()
		return len(g.knocks.n) == 0 && len(g.handshakes) == 0
	})
}
