package main

import (
	"io"
	"net"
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
