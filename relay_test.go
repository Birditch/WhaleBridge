package main

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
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

// A computer that has just dropped off is waited for. One that has been away
// for a while is not: whoever asks is told at once and holds no place in the
// queue, through a public address and through an access side alike.
func TestAwayDeviceIsNotWaitedFor(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	_, e := r.enlist(r.newKey(owner), "书房的 Mac", "device", "mini", false)
	must(t, e)
	var list struct{ Bridges []bridgeJSON }
	if code := r.do(owner, "GET", "/api/v1/bridges", nil, &list); code != 200 || len(list.Bridges) != 1 || list.Bridges[0].Address == nil {
		t.Fatalf("隧道列表不对：%d %+v", code, list)
	}
	b := list.Bridges[0]
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })
	path := strings.TrimPrefix(*b.Address, "ws://"+strings.TrimPrefix(r.base, "http://"))
	tunnel := r.relay.engine().peek(b.ID)
	r.services[0].close()
	r.services = nil
	eventually(t, func() bool { return !tunnel.snapshot().Online })

	wait := r.relay.engine().Wait
	begin := time.Now()
	if code := r.status(path); code != 503 {
		t.Fatalf("电脑不在线时应当回答 503：%d", code)
	}
	if took := time.Since(begin); took < wait*2/3 {
		t.Fatalf("刚掉线的电脑应当等它回来，只等了 %v（等待上限 %v）", took, wait)
	}
	gone := func(since time.Time) {
		tunnel.mu.Lock()
		tunnel.status.Since = since
		tunnel.mu.Unlock()
	}
	gone(time.Now().Add(-awayGrace - time.Second))
	before := tunnel.snapshot().QueueTimeouts
	begin = time.Now()
	if code := r.status(path); code != 503 {
		t.Fatalf("电脑离线已久时应当回答 503：%d", code)
	}
	if took := time.Since(begin); took > wait/3 {
		t.Fatalf("离线已久的电脑不应让人等，等了 %v", took)
	}
	if now := tunnel.snapshot(); now.Waiting != 0 || now.QueueTimeouts != before+1 || now.ErrorCode != "device_offline" {
		t.Fatalf("应当记为设备离线：%+v", now)
	}

	// The same on the private path, where the access side holds certificates.
	l := setup(t, 8)
	l.device.close()
	l.device = nil
	eventually(t, func() bool { return !l.status().Online })
	route := l.relay.engine().routes["orca"]
	route.mu.Lock()
	route.status.Since = time.Now().Add(-awayGrace - time.Second)
	route.mu.Unlock()
	if call(l.local, []byte("nobody home")) == nil {
		t.Fatal("设备不在时不应成功")
	}
	eventually(t, func() bool { now := l.status(); return now.ErrorCode == "device_offline" && now.Waiting == 0 })
	// It is waited for again as soon as it is back and drops off anew.
	l.device = launch(t, l.path("device"))
	eventually(t, l.ready)
	must(t, call(l.local, []byte("back")))
}

// A relay that has only just started gives its devices a moment to return.
func TestAwayCountsFromStart(t *testing.T) {
	l := setup(t, 8)
	route := l.relay.engine().routes["orca"]
	route.mu.Lock()
	defer route.mu.Unlock()
	saved := route.status
	defer func() { route.status = saved }()
	now := time.Now()
	route.status.Online, route.status.Since = false, time.Time{}
	if route.awayLocked(now) {
		t.Fatal("中继刚启动时，还没回来的设备应当等一等")
	}
	if !route.awayLocked(route.g.epoch.Add(awayGrace + time.Second)) {
		t.Fatal("启动很久之后还没见过的设备不必再等")
	}
	route.status.Since = now.Add(-time.Second)
	if route.awayLocked(now) {
		t.Fatal("刚掉线的设备应当等一等")
	}
	route.status.Online = true
	route.status.Since = now.Add(-time.Hour)
	if route.awayLocked(now) {
		t.Fatal("在线的设备不算离开")
	}
}

// After a restart of the relay a visitor who is back before the computer is
// waits for it instead of being turned away.
func TestVisitorWaitsThroughRelayRestart(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	dir, e := r.enlist(r.newKey(owner), "书房的 Mac", "device", "mini", false)
	must(t, e)
	var list struct{ Bridges []bridgeJSON }
	if code := r.do(owner, "GET", "/api/v1/bridges", nil, &list); code != 200 || len(list.Bridges) != 1 || list.Bridges[0].Address == nil {
		t.Fatalf("隧道列表不对：%d %+v", code, list)
	}
	b := list.Bridges[0]
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })

	// Both go down; the relay comes back first, with room to wait in.
	r.services[0].close()
	r.services = nil
	r.relay.close()
	path := filepath.Join(r.root, "kit", "relay", "bridge.yaml")
	c := loadTest(t, path).Config
	c.Wait = 8 * time.Second
	writeTest(t, path, c)
	r.relay = launch(t, path)
	r.hub = r.relay.hub
	if r.relay.engine().peek(b.ID) != nil {
		t.Fatal("中继刚启动时不应已有这台电脑的状态")
	}
	answered := make(chan string, 1)
	go func() {
		conn, br, status := r.open(*b.Address, "")
		if status == "HTTP/1.1 101 Switching Protocols" {
			expectEcho(t, conn, br, "again", "earlyagain")
		}
		conn.Close()
		answered <- status
	}()
	select {
	case status := <-answered:
		t.Fatalf("电脑还没回来时访问者应当在等待，却得到了 %q", status)
	case <-time.After(400 * time.Millisecond):
	}
	s := launch(t, filepath.Join(dir, "bridge.yaml"))
	r.services = append(r.services, s)
	select {
	case status := <-answered:
		if status != "HTTP/1.1 101 Switching Protocols" {
			t.Fatalf("电脑回来后访问者应当接通：%q", status)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("电脑回来后访问者仍没有接通")
	}
}
