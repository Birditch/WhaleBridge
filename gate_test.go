package main

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// While the path gives no answer at all the prober rests only briefly, so the
// tunnel is back within a moment of the path. An attempt the relay answered
// and turned down, or an outage that has lasted for minutes, is paced by the
// usual backoff.
func TestProberRestsBrieflyWhileThePathGivesNoAnswer(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 40*time.Millisecond, 2*time.Second
	g := newEngine(s)
	defer g.stop(false)
	gt := g.routes["orca"].gate
	rest := func(e error) time.Duration {
		t.Helper()
		begun := time.Now()
		if probe, ok := gt.enter(true); !probe || !ok {
			t.Fatalf("闸门关着，却没有轮到探测：%v %v", probe, ok)
		}
		took := time.Since(begun)
		gt.settle(true, false, e, "")
		return took
	}
	silent := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	if !unheard(silent) || unheard(io.EOF) || unheard(&net.OpError{Op: "read", Err: syscall.ECONNRESET}) || unheard(nil) {
		t.Fatal("没有分清“没连上”和“连上之后失败”")
	}
	if !unheard(errors.Join(errSilent, io.EOF)) || unheard(errors.Join(errRefused, io.EOF)) {
		t.Fatal("没有分清“握手前被断开”和“握手后被拒绝”")
	}
	rest(silent) // the first attempt goes out at once
	for i := range 10 {
		if d := rest(silent); d > 300*time.Millisecond {
			t.Fatalf("对端毫无应答时第 %d 次探测前歇了 %v，应当只有 retry_min 上下", i+2, d)
		}
	}
	// The relay answered and the attempt still failed: that one backs off,
	// by now to the upper half of retry_max.
	rest(io.EOF)
	if d := rest(silent); d < 900*time.Millisecond {
		t.Fatalf("中继应答之后的失败只歇了 %v，应当按 retry_max 退避", d)
	}
	if d := rest(silent); d > 300*time.Millisecond {
		t.Fatalf("重新变成毫无应答之后歇了 %v", d)
	}
	// An outage that has lasted long is no longer tried that often.
	gt.mu.Lock()
	gt.since = time.Now().Add(-eager)
	gt.mu.Unlock()
	if d := rest(silent); d < 900*time.Millisecond {
		t.Fatalf("断线已经超过 %v，探测前只歇了 %v", eager, d)
	}
}

// For the first seconds after the gate shut, an unanswered path is tried
// several times a second: that is when a restarting relay comes back. After
// that about every retry_min for some minutes, then the usual backoff. An
// attempt the relay answered never takes the short rests.
func TestProberPaceFollowsTheAgeOfTheOutage(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 500*time.Millisecond, 5*time.Second
	g := newEngine(s)
	defer g.stop(false)
	gt := g.routes["orca"].gate
	span := func(fails int, unheard bool, shut time.Duration) (lo, hi time.Duration) {
		gt.mu.Lock()
		defer gt.mu.Unlock()
		gt.fails, gt.unheard = fails, unheard
		lo = time.Hour
		for range 400 {
			d := gt.pace(shut)
			lo, hi = min(lo, d), max(hi, d)
		}
		return
	}
	ms := time.Millisecond
	for _, c := range []struct {
		what    string
		fails   int
		unheard bool
		shut    time.Duration
		lo, hi  time.Duration
	}{
		{"尚未失败", 0, true, 0, 0, 0},
		{"毫无应答，第 1 次失败后", 1, true, time.Second, 125 * ms, 250 * ms},
		{"毫无应答，头 10 秒内", 7, true, 9 * time.Second, 125 * ms, 250 * ms},
		{"毫无应答，10 秒之后", 30, true, 11 * time.Second, 500 * ms, 1000 * ms},
		{"毫无应答，5 分钟之后", 300, true, 6 * time.Minute, 2500 * ms, 5000 * ms},
		{"中继应答过，第 1 次失败后", 1, false, time.Second, 250 * ms, 500 * ms},
		{"中继应答过，第 2 次失败后", 2, false, 2 * time.Second, 500 * ms, 1000 * ms},
		{"中继应答过，多次失败后", 9, false, 5 * time.Second, 2500 * ms, 5000 * ms},
	} {
		if lo, hi := span(c.fails, c.unheard, c.shut); lo < c.lo || hi > c.hi || hi-lo < (c.hi-c.lo)/2 {
			t.Errorf("%s：歇 %v–%v，应当在 %v–%v 之间散开", c.what, lo, hi, c.lo, c.hi)
		}
	}
	// A retry_min below 400 ms does not take the rest of the first seconds
	// under 100 ms, and it is never longer than retry_min itself.
	g.RetryMin = 100 * ms
	if lo, hi := span(3, true, time.Second); lo < 100*ms || hi > 200*ms {
		t.Errorf("retry_min 100ms：歇 %v–%v", lo, hi)
	}
}

// A connection that is accepted and then cut before the relay has said a word
// cost the relay nothing: a forwarder whose target is down, a relay that sheds
// load before it reads, a reset from the path. Such an attempt is paced like a
// path that gives no answer. One that the relay took through the handshake and
// then dropped was turned down, and backs off.
func TestConnectionCutBeforeTheHandshakeCountsAsNoAnswer(t *testing.T) {
	l := listener(t)
	defer l.Close()
	addr := l.Addr().String()
	o := options{dir: filepath.Join(t.TempDir(), "kit"), server: addr, listen: addr, target: "127.0.0.1:1", local: "127.0.0.1:1", admin: "127.0.0.1:1", route: "orca"}
	must(t, initialize(o))
	relay := loadTest(t, filepath.Join(o.dir, "relay", "bridge.yaml"))
	behave := make(chan string, 1)
	go func() {
		for {
			raw, e := l.Accept()
			if e != nil {
				return
			}
			switch <-behave {
			case "close":
			case "reset":
				raw.(*net.TCPConn).SetLinger(0)
			case "drop after the handshake":
				c := tls.Server(raw, relay.tls)
				timeout(c, 2*time.Second)
				c.Read(make([]byte, 64))
			}
			raw.Close()
		}
	}()
	g := newEngine(loadTest(t, filepath.Join(o.dir, "device", "bridge.yaml")))
	defer g.stop(false)
	tn := g.routes["orca"]
	for _, c := range []struct {
		how    string
		silent bool
	}{{"close", true}, {"reset", true}, {"drop after the handshake", false}} {
		behave <- c.how
		conn, refused, e := g.enroll(tn, roleMonitor)
		if conn != nil || e == nil {
			t.Fatalf("%s：注册不应成功", c.how)
		}
		if unheard(e) != c.silent {
			t.Fatalf("%s：unheard=%v，错误是 %v", c.how, unheard(e), e)
		}
		if why := g.diagnose(refused, e); c.silent != strings.Contains(why, "未等到握手应答") {
			t.Fatalf("%s：诊断是“%s”", c.how, why)
		}
	}
}
