//go:build linux

package tunnel

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// These tests ask a real kernel. The first two need nothing special. The
// others cut the loopback interface off with netem for a few seconds, which
// is only done where WB_KERNEL_TEST=1 says that this is a container of its
// own, with CAP_NET_ADMIN:
//
//	GOOS=linux go test -c -o strand.test . && docker run --rm --cap-add NET_ADMIN \
//	  -e WB_KERNEL_TEST=1 -v "$PWD:/w" IMAGE /w/strand.test -test.run Kernel -test.v

func loopPair(t *testing.T) (near, far *net.TCPConn) {
	t.Helper()
	l := listener(t)
	defer l.Close()
	c, e := net.Dial("tcp", l.Addr().String())
	must(t, e)
	s, e := l.Accept()
	must(t, e)
	t.Cleanup(func() { c.Close(); s.Close() })
	_, e = c.Write([]byte("x"))
	must(t, e)
	_, e = s.Read(make([]byte, 1))
	must(t, e)
	return c.(*net.TCPConn), s.(*net.TCPConn)
}

func tcpInfo(t *testing.T, c *net.TCPConn) *unix.TCPInfo {
	t.Helper()
	sc, e := c.SyscallConn()
	must(t, e)
	var info *unix.TCPInfo
	must(t, sc.Control(func(fd uintptr) { info, e = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO) }))
	must(t, e)
	return info
}

func felt(t *testing.T, c net.Conn) pulse {
	t.Helper()
	p, known := feel(c)
	if !known {
		t.Fatal("内核没有给出连接状态")
	}
	return p
}

// An idle connection whose peer is there is heard from as soon as it is
// hurried: the answers to the keep-alive probes count.
func TestKernelHearsAnIdlePeerOnceHurried(t *testing.T) {
	near, _ := loopPair(t)
	time.Sleep(1500 * time.Millisecond)
	if p := felt(t, near); p.owed || p.silent < time.Second {
		t.Fatalf("空闲 1.5 秒的连接：%+v", p)
	}
	hurry(near, 5*time.Second)
	time.Sleep(2500 * time.Millisecond)
	if p := felt(t, near); p.owed || p.silent >= 1500*time.Millisecond || p.stranded(time.Second, 0) {
		t.Fatalf("加急 2.5 秒之后仍然没有听到对端：%+v", p)
	}
}

// A peer that has stopped reading owes nothing: what it took is acknowledged
// and the rest is not sent.
func TestKernelDoesNotTakeAPausedReaderForADeadOne(t *testing.T) {
	near, _ := loopPair(t)
	block := make([]byte, 64<<10)
	near.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	total := 0
	for {
		n, e := near.Write(block)
		total += n
		if e != nil {
			break
		}
		near.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	}
	for i := range 8 {
		time.Sleep(500 * time.Millisecond)
		p, info := felt(t, near), tcpInfo(t, near)
		t.Logf("%.1fs 已写入 %d 字节：%+v unacked=%d retransmits=%d probes=%d backoff=%d notsent=%d", float64(i+1)/2, total, p, info.Unacked, info.Retransmits, info.Probes, info.Backoff, info.Notsent_bytes)
		if p.stranded(time.Second, 1) {
			t.Fatalf("对端只是暂停读取，却被判为失联：%+v", p)
		}
	}
}

func cutLoopback(t *testing.T) (heal func()) {
	t.Helper()
	if os.Getenv("WB_KERNEL_TEST") != "1" {
		t.Skip("需要独立的容器与 CAP_NET_ADMIN，用 WB_KERNEL_TEST=1 打开")
	}
	tc := func(args ...string) error {
		out, e := exec.Command("tc", args...).CombinedOutput()
		if e != nil {
			return errors.New(string(out))
		}
		return nil
	}
	heal = func() { _ = tc("qdisc", "del", "dev", "lo", "root") }
	t.Cleanup(heal)
	// netem swallows the packet and reports it as sent, as a dead path does.
	must(t, tc("qdisc", "add", "dev", "lo", "root", "netem", "loss", "100%"))
	return heal
}

// On a path that swallows everything, data that was written counts as
// stranded once the kernel has resent it, and an idle connection that is
// hurried is ended by the kernel's own probes.
func TestKernelFindsADeadPath(t *testing.T) {
	busy, _ := loopPair(t)
	idle, _ := loopPair(t)
	cutLoopback(t)
	begun := time.Now()
	_, e := busy.Write([]byte("k"))
	must(t, e)
	if p := felt(t, busy); p.stranded(time.Second, reviewTries) {
		t.Fatalf("刚写出去就被判为失联：%+v", p)
	}
	hurry(idle, 5*time.Second)
	type end struct {
		after time.Duration
		why   error
	}
	gone := make(chan end, 1)
	go func() { _, e := idle.Read(make([]byte, 1)); gone <- end{time.Since(begun), e} }()

	var at time.Duration
	for at == 0 && time.Since(begun) < 10*time.Second {
		time.Sleep(200 * time.Millisecond)
		p, info := felt(t, busy), tcpInfo(t, busy)
		t.Logf("%.1fs %+v unacked=%d retransmits=%d backoff=%d rto=%dms", time.Since(begun).Seconds(), p, info.Unacked, info.Retransmits, info.Backoff, info.Rto/1000)
		if p.stranded(time.Second, reviewTries) {
			at = time.Since(begun)
		}
	}
	if at == 0 || at > 3*time.Second {
		t.Fatalf("写出去的数据一直没有被确认，%v 后仍未判为失联", time.Since(begun))
	}
	// The same connection after the full budget of the periodic look.
	for time.Since(begun) < 8*time.Second {
		time.Sleep(200 * time.Millisecond)
	}
	if p := felt(t, busy); !p.stranded(7*time.Second, strandTries) {
		t.Fatalf("8 秒没有任何应答，重发次数却不够：%+v", p)
	}
	select {
	case e := <-gone:
		// One second of idleness, then three probes a second apart.
		if !errors.Is(e.why, syscall.ETIMEDOUT) || e.after < 3*time.Second || e.after > 6*time.Second {
			t.Fatalf("空闲连接在 %v 以 %v 结束", e.after, e.why)
		}
		if code, _, broken := ending(e.why); code != "stream_timeout" || !broken {
			t.Fatalf("归类为 %s", code)
		}
		t.Logf("被加急的空闲连接在 %.1fs 由内核结束：%v", e.after.Seconds(), e.why)
	case <-time.After(time.Second):
		t.Fatal("被加急的空闲连接 9 秒后仍未结束")
	}
}

// A presence connection whose path swallows everything is given up by the
// kernel after the seven seconds that watching allows at the default budget:
// two of silence, then five probes a second apart that nobody answers.
func TestKernelGivesUpASilentPresence(t *testing.T) {
	near, _ := loopPair(t)
	vigil(near, 30*time.Second)
	// Long enough for a first probe to have been answered.
	time.Sleep(2500 * time.Millisecond)
	if p := felt(t, near); p.silent > time.Second {
		t.Fatalf("路径完好时探测没有得到应答：%+v", p)
	}
	cutLoopback(t)
	begun := time.Now()
	near.SetReadDeadline(begun.Add(12 * time.Second))
	_, e := near.Read(make([]byte, 1))
	after := time.Since(begun)
	// The last answer came up to two seconds before the cut.
	if !errors.Is(e, syscall.ETIMEDOUT) || after < 4500*time.Millisecond || after > 7500*time.Millisecond {
		t.Fatalf("静默的监测连接在 %v 以 %v 结束", after, e)
	}
	if why := causeOf(e); why != (Cause{"silent", "对端不再应答"}) {
		t.Fatalf("原因写成了 %q", why)
	}
	t.Logf("静默的监测连接在 %.1fs 由内核结束：%v", after.Seconds(), e)
}

// An interruption of three seconds leaves it alone: fewer than five probes
// went unanswered, and the next one is.
func TestKernelKeepsAPresenceThroughAShortOutage(t *testing.T) {
	near, far := loopPair(t)
	vigil(near, 30*time.Second)
	vigil(far, 30*time.Second)
	time.Sleep(2500 * time.Millisecond)
	heal := cutLoopback(t)
	time.Sleep(3 * time.Second)
	heal()
	time.Sleep(3 * time.Second)
	if p := felt(t, near); p.silent > 2500*time.Millisecond {
		t.Fatalf("恢复 3 秒后仍然没有听到对端：%+v", p)
	}
	_, e := far.Write([]byte("k"))
	must(t, e)
	near.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, e = near.Read(make([]byte, 1)); e != nil {
		t.Fatalf("断网 3 秒之后监测连接没有保住：%v", e)
	}
}

// When the path comes back in time the kernel's next resend gets through,
// the peer is heard from again and nothing is ended.
func TestKernelHearsThePeerAgainAfterAShortOutage(t *testing.T) {
	busy, far := loopPair(t)
	idle, _ := loopPair(t)
	heal := cutLoopback(t)
	_, e := busy.Write([]byte("k"))
	must(t, e)
	time.Sleep(1200 * time.Millisecond)
	if p := felt(t, busy); !p.owed || p.resent == 0 {
		t.Fatalf("断网 1.2 秒：%+v", p)
	}
	heal()
	begun := time.Now()
	hurry(busy, 5*time.Second)
	hurry(idle, 5*time.Second)
	for _, c := range []*net.TCPConn{busy, idle} {
		for {
			spent := time.Since(begun)
			p := felt(t, c)
			if p.silent < spent {
				t.Logf("恢复后 %.1fs 听到对端：%+v", spent.Seconds(), p)
				break
			}
			if spent > 5*time.Second {
				t.Fatalf("网络恢复 5 秒后仍然没有听到对端：%+v", p)
			}
			if p.stranded(reviewAfter, reviewTries) {
				t.Fatalf("网络已经恢复，连接却被判为失联：%+v", p)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	far.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, e := far.Read(make([]byte, 1)); e != nil {
		t.Fatalf("断网期间写出的数据没有送到：%v", e)
	}
}
