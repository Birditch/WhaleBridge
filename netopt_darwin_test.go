package main

import (
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The retransmission limit must not cut a stream whose consumer has merely
// stopped reading. With a 3 s budget the receiver stays silent for 8 s while
// the sender is blocked on a full window, and the connection must survive.
func TestUnackedLimitSparesStalledConsumer(t *testing.T) {
	if testing.Short() {
		t.Skip("耗时约 10 秒")
	}
	l := listener(t)
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, e := l.Accept()
		if e == nil {
			accepted <- c
		}
	}()
	sender, e := net.Dial("tcp", l.Addr().String())
	must(t, e)
	defer sender.Close()
	receiver := <-accepted
	defer receiver.Close()
	const budget = 3 * time.Second
	tune(sender, budget)
	raw, e := sender.(*net.TCPConn).SyscallConn()
	must(t, e)
	var got int
	raw.Control(func(fd uintptr) { got, e = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, 0x80) })
	if e != nil || got != 3 {
		t.Fatalf("TCP_RXT_CONNDROPTIME 未生效：%d %v", got, e)
	}
	// Fill the window until the kernel stops accepting more.
	block := make([]byte, 64<<10)
	sent := 0
	for {
		sender.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		n, e := sender.Write(block)
		sent += n
		if e != nil {
			if !isTimeout(e) {
				t.Fatalf("写入在窗口填满前失败：%v", e)
			}
			break
		}
	}
	time.Sleep(8 * time.Second) // more than twice the budget, with a zero window
	done := make(chan int, 1)
	go func() {
		n, _ := io.Copy(io.Discard, receiver)
		done <- int(n)
	}()
	sender.SetWriteDeadline(time.Now().Add(5 * time.Second))
	n, e := sender.Write([]byte("still here"))
	if e != nil {
		t.Fatalf("消费方暂停 8 秒后连接被切断（预算 %v）：%v", budget, e)
	}
	sent += n
	must(t, sender.(*net.TCPConn).CloseWrite())
	if read := <-done; read != sent {
		t.Fatalf("发送 %d 字节，接收 %d 字节", sent, read)
	}
	t.Logf("零窗口停顿 8 秒后连接完好，共传输 %d 字节（重传放弃时限 %v）", sent, budget)
}

// The device asks macOS not to idle-sleep while it runs, and the request ends
// with the process.
func TestKeepAwakeHoldsAndReleases(t *testing.T) {
	release, ok := keepAwake()
	if !ok {
		t.Skip("本机没有 caffeinate")
	}
	held := func() bool {
		out, _ := exec.Command("/usr/bin/pmset", "-g", "assertions").Output()
		return strings.Contains(string(out), "caffeinate command-line tool") && strings.Contains(string(out), "PreventUserIdleSystemSleep")
	}
	eventually(t, held)
	out, _ := exec.Command("/usr/bin/pgrep", "-f", "caffeinate -i -w "+strconv.Itoa(syscall.Getpid())).Output()
	if strings.TrimSpace(string(out)) == "" {
		t.Fatal("没有找到绑定到本进程的 caffeinate")
	}
	release()
	out, _ = exec.Command("/usr/bin/pgrep", "-f", "caffeinate -i -w "+strconv.Itoa(syscall.Getpid())).Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatal("释放后 caffeinate 仍在运行")
	}
}
