//go:build darwin

package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The keep-alive of a presence connection as macOS took it, read back from
// the socket. The names of the options differ from Linux; what the kernel
// then does with a silent peer is asked in TestDarwinGivesUpASilentPresence.
func TestDarwinTakesThePresenceKeepAlive(t *testing.T) {
	l := listener(t)
	defer l.Close()
	c, e := net.Dial("tcp", l.Addr().String())
	must(t, e)
	defer c.Close()
	vigil(c, 30*time.Second)
	raw, e := c.(*net.TCPConn).SyscallConn()
	must(t, e)
	// TCP_KEEPALIVE, TCP_KEEPINTVL and TCP_KEEPCNT of <netinet/tcp.h>, in seconds and probes.
	for name, want := range map[int]int{0x10: 2, 0x101: 1, 0x102: 5} {
		var got int
		must(t, raw.Control(func(fd uintptr) { got, e = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, name) }))
		must(t, e)
		if got != want {
			t.Errorf("选项 %#x 是 %d，应当是 %d", name, got, want)
		}
	}
	var on int
	must(t, raw.Control(func(fd uintptr) { on, e = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_KEEPALIVE) }))
	must(t, e)
	if on == 0 {
		t.Error("保活没有打开")
	}
}

// The next two tests ask what the macOS kernel does when the peer of a
// presence connection falls silent. Loopback cannot be cut off without root,
// so the peer has to be on another machine that can be told to stop answering:
//
//	WB_SILENT_PEER  host:port of a TCP listener that accepts and sends nothing by itself
//	WB_SILENT_CUT   a shell command that makes that peer swallow every packet
//	WB_SILENT_HEAL  a command that undoes it
//
// With Docker in a virtual machine that has an address of its own:
//
//	docker run -d --name wb-silent --cap-add NET_ADMIN -p $VM:19099:19099 IMAGE sleep 600   # an image with nc and tc
//	docker exec -d wb-silent nc -lk -p 19099 -e cat
//	WB_SILENT_PEER=$VM:19099 \
//	WB_SILENT_CUT='docker exec wb-silent tc qdisc add dev eth0 root netem loss 100%' \
//	WB_SILENT_HEAL='docker exec wb-silent tc qdisc del dev eth0 root' \
//	go test -run 'TestDarwin(Keeps|GivesUp)' -v .
//
// An interruption of three seconds leaves the connection alone.
func TestDarwinKeepsAPresenceThroughAShortOutage(t *testing.T) {
	peer, cut, heal := os.Getenv("WB_SILENT_PEER"), os.Getenv("WB_SILENT_CUT"), os.Getenv("WB_SILENT_HEAL")
	if peer == "" || cut == "" || heal == "" {
		t.Skip("需要一台可以让它停止应答再恢复的对端，用 WB_SILENT_PEER、WB_SILENT_CUT 和 WB_SILENT_HEAL 指定")
	}
	c, e := net.DialTimeout("tcp", peer, 5*time.Second)
	must(t, e)
	defer c.Close()
	vigil(c, 30*time.Second)
	time.Sleep(2500 * time.Millisecond)
	t.Cleanup(func() { _ = exec.Command("sh", "-c", heal).Run() })
	if out, e := exec.Command("sh", "-c", cut).CombinedOutput(); e != nil {
		t.Fatalf("没能让对端静默：%v %s", e, out)
	}
	time.Sleep(3 * time.Second)
	if out, e := exec.Command("sh", "-c", heal).CombinedOutput(); e != nil {
		t.Fatalf("没能让对端恢复：%v %s", e, out)
	}
	// Past the point at which an unanswered connection would have been given up.
	c.SetReadDeadline(time.Now().Add(6 * time.Second))
	if _, e = c.Read(make([]byte, 1)); !errors.Is(e, os.ErrDeadlineExceeded) {
		t.Fatalf("断网 3 秒之后监测连接没有保住：%v", e)
	}
	c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, e = c.Write([]byte("k")); e != nil {
		t.Fatalf("恢复之后写不出去：%v", e)
	}
}

// Silent for good, it is given up after the seven seconds watching allows at
// the default budget.
func TestDarwinGivesUpASilentPresence(t *testing.T) {
	peer, cut := os.Getenv("WB_SILENT_PEER"), os.Getenv("WB_SILENT_CUT")
	if peer == "" || cut == "" {
		t.Skip("需要一台可以让它不再应答的对端，用 WB_SILENT_PEER 和 WB_SILENT_CUT 指定")
	}
	c, e := net.DialTimeout("tcp", peer, 5*time.Second)
	must(t, e)
	defer c.Close()
	vigil(c, 30*time.Second)
	// Long enough for a first probe to have been answered: an end that is
	// given up now was given up without cause.
	c.SetReadDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Read(make([]byte, 1)); !errors.Is(e, os.ErrDeadlineExceeded) {
		t.Fatalf("路径完好时连接就结束了：%v", e)
	}
	if heal := os.Getenv("WB_SILENT_HEAL"); heal != "" {
		t.Cleanup(func() { _ = exec.Command("sh", "-c", heal).Run() })
	}
	if out, e := exec.Command("sh", "-c", cut).CombinedOutput(); e != nil {
		t.Fatalf("没能让对端静默：%v %s", e, out)
	}
	begun := time.Now()
	c.SetReadDeadline(begun.Add(20 * time.Second))
	_, e = c.Read(make([]byte, 1))
	after := time.Since(begun)
	t.Logf("静默的监测连接在 %.1fs 以 %v 结束", after.Seconds(), e)
	// Two seconds of silence, then five probes a second apart. The last answer
	// came up to two seconds before the cut.
	if !errors.Is(e, syscall.ETIMEDOUT) || after < 4*time.Second || after > 9*time.Second {
		t.Fatalf("静默的监测连接在 %v 以 %v 结束，应当在 7 秒上下由内核放弃", after, e)
	}
	if why := lapse(e); why != "对端不再应答" {
		t.Fatalf("原因写成了 %q", why)
	}
}
