package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
			d := gt.pace(shut, 0)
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
	// The rest of an unanswered attempt counts from where it set out. What
	// the relay answered rests in full, however long the attempt took.
	gt.mu.Lock()
	gt.fails, gt.unheard = 3, true
	early, late := gt.pace(time.Second, 100*ms), gt.pace(20*time.Second, 5*time.Second)
	gt.unheard = false
	answered := gt.pace(20*time.Second, 5*time.Second)
	gt.mu.Unlock()
	if early < 25*ms || early > 150*ms || late != 0 || answered < 1000*ms {
		t.Errorf("已经用掉 100 毫秒后歇 %v，等满拨号时限后歇 %v，中继应答过的歇 %v", early, late, answered)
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
		conn, refused, e := g.enroll(tn, roleMonitor, false)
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

// A 0.2.0 relay turns a new monitor connection down for as long as it believes
// the previous one alive, which after a crash of the device is until its next
// heartbeat, up to 15 seconds. It admits slots all the while. A device that
// let only the monitor connection test the gate had no slot for that long.
func TestPoolRegistersWhileAnOlderRelayDeclinesTheMonitor(t *testing.T) {
	l := listener(t)
	defer l.Close()
	addr := l.Addr().String()
	o := options{dir: filepath.Join(t.TempDir(), "kit"), server: addr, listen: addr, target: "127.0.0.1:1", local: "127.0.0.1:1", admin: "127.0.0.1:1", route: "orca"}
	must(t, initialize(o))
	relay := loadTest(t, filepath.Join(o.dir, "relay", "bridge.yaml"))
	before := relay.tls.Clone()
	before.NextProtos = nil // 0.2.0 negotiates no protocol
	var monitors, slots atomic.Int32
	var stale atomic.Bool
	stale.Store(true)
	go func() {
		for {
			raw, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer raw.Close()
				c := tls.Server(raw, before)
				timeout(c, 5*time.Second)
				header := make([]byte, 5+len("orca"))
				if _, e := io.ReadFull(c, header); e != nil {
					return
				}
				switch header[3] {
				case roleMonitor:
					monitors.Add(1)
					if stale.Load() {
						return // closes without a word, as receiveStatus of 0.2.0 does
					}
					send(c, ctlPing)
				case roleWorker:
					slots.Add(1)
					send(c, ctlReady)
				}
				c.SetDeadline(time.Time{})
				io.Copy(io.Discard, c)
			}()
		}
	}()
	s := loadTest(t, filepath.Join(o.dir, "device", "bridge.yaml"))
	s.RetryMin, s.RetryMax = 100*time.Millisecond, time.Second
	g := newEngine(s)
	defer g.stop(false)
	tn := g.routes["orca"]
	monitor := make(chan *tls.Conn, 1)
	go func() { monitor <- g.register(tn, roleMonitor) }()
	within(t, 5*time.Second, "监测连接被旧中继拒绝", func() bool { return monitors.Load() > 0 })
	slot := make(chan *tls.Conn, 1)
	go func() { slot <- g.register(tn, roleWorker) }()
	select {
	case c := <-slot:
		if c == nil {
			t.Fatal("通道没有注册上")
		}
		defer c.Close()
	case <-time.After(5 * time.Second):
		t.Fatalf("旧中继拒绝监测连接期间，通道一直没有注册（监测连接试了 %d 次）", monitors.Load())
	}
	if shut, live := tn.gate.state(); shut || live != 1 {
		t.Fatalf("通道注册之后闸门应当打开：shut=%v live=%d", shut, live)
	}
	// The monitor connection keeps trying at its own pace and gets in once the
	// relay has let go of the old one.
	tried := monitors.Load()
	stale.Store(false)
	select {
	case c := <-monitor:
		if c == nil {
			t.Fatal("监测连接没有注册上")
		}
		c.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("旧中继放开之后，监测连接仍未注册")
	}
	if n := monitors.Load() - tried; n > 3 {
		t.Fatalf("放开之后监测连接又试了 %d 次才成功", n)
	}
	// Once a wb2 relay answers, the monitor connection leads again.
	g.relaySpeaks(true)
	tn.gate.settle(false, false, io.EOF, "")
	if tn.gate.old {
		t.Fatal("中继已经说 wb2，闸门仍按旧中继处理")
	}
}

// When the gate opens, the waiting slots return spread over a short window, so
// that many devices do not all dial the relay in the same instant. One of them
// goes at once: on a device the connection that opened the gate carries no
// stream, and the first slot is what brings service back.
func TestOneWaitingSlotPassesAtOnceWhenTheGateOpens(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 400*time.Millisecond, 2*time.Second
	// Without the exception a slot waits up to 200 ms, and gets through in
	// under 40 ms one time in five: eight times in a row is one in 400,000.
	for round := range 8 {
		g := newEngine(s)
		gt := g.routes["orca"].gate
		if probe, ok := gt.enter(true); !probe || !ok {
			t.Fatal("监测连接没有轮到探测")
		}
		passed := make(chan time.Time, 2)
		for range 2 {
			go func() {
				if probe, ok := gt.enter(false); !probe && ok {
					passed <- time.Now()
				}
			}()
		}
		time.Sleep(20 * time.Millisecond) // both are waiting by now
		opened := time.Now()
		gt.settle(true, true, nil, "")
		if d := (<-passed).Sub(opened); d > 40*time.Millisecond {
			t.Fatalf("第 %d 次：闸门打开后第一条通道等了 %v 才放行", round+1, d)
		}
		<-passed
		gt.mu.Lock()
		first := gt.first
		gt.mu.Unlock()
		if first {
			t.Fatal("两条通道都已放行，免等的名额还在")
		}
		g.stop(false)
	}
}

type closeNoted struct {
	net.Conn
	closed atomic.Bool
}

func (c *closeNoted) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}

// The attempt that tests a shut gate does not wait for one hanging connection:
// while nothing comes back, another sets out every beat, and whatever returns
// first decides.
func TestStaggeredAttemptsWhileThePathIsSilent(t *testing.T) {
	const beat = 50 * time.Millisecond
	pipe := func() *closeNoted {
		a, b := net.Pipe()
		t.Cleanup(func() { a.Close(); b.Close() })
		return &closeNoted{Conn: a}
	}
	var attempts atomic.Int32
	var running sync.WaitGroup
	counted := func(dial func(ctx context.Context, n int32) (net.Conn, error)) func(context.Context) (net.Conn, error) {
		attempts.Store(0)
		return func(ctx context.Context) (net.Conn, error) {
			running.Add(1)
			defer running.Done()
			return dial(ctx, attempts.Add(1))
		}
	}
	settled := func(what string) {
		t.Helper()
		done := make(chan struct{})
		go func() { running.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s：还有拨号没有结束", what)
		}
	}
	hang := func(ctx context.Context) (net.Conn, error) {
		<-ctx.Done()
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: ctx.Err()}
	}

	// A path that answers: one attempt, a connection.
	first := pipe()
	c, e := staggered(context.Background(), time.Second, beat, counted(func(context.Context, int32) (net.Conn, error) { return first, nil }))
	settled("立即连上")
	if c != first || e != nil || attempts.Load() != 1 || first.closed.Load() {
		t.Fatalf("立即连上：%v %v，拨了 %d 次", c, e, attempts.Load())
	}

	// A path that refuses: that is an answer too, and it comes back at once.
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	began := time.Now()
	c, e = staggered(context.Background(), time.Second, beat, counted(func(context.Context, int32) (net.Conn, error) { return nil, refused }))
	settled("被拒绝")
	if c != nil || e != error(refused) || attempts.Load() != 1 || time.Since(began) > beat/2 {
		t.Fatalf("被拒绝：%v %v，拨了 %d 次，用了 %v", c, e, attempts.Load(), time.Since(began))
	}

	// A path that swallows everything and comes back after 180 ms. The
	// attempts under way hang on; the next one to set out gets through.
	healed := time.Now().Add(180 * time.Millisecond)
	fresh := pipe()
	began = time.Now()
	c, e = staggered(context.Background(), 2*time.Second, beat, counted(func(ctx context.Context, n int32) (net.Conn, error) {
		if time.Now().Before(healed) {
			return hang(ctx)
		}
		return fresh, nil
	}))
	settled("中途恢复")
	if took := time.Since(began); c != fresh || e != nil || took < 180*time.Millisecond || took > 180*time.Millisecond+2*beat || attempts.Load() < 3 || fresh.closed.Load() {
		t.Fatalf("中途恢复：%v %v，拨了 %d 次，用了 %v", c, e, attempts.Load(), took)
	}

	// Two attempts get through in the same instant. One is the result, the
	// other is closed instead of being left behind.
	both := []*closeNoted{pipe(), pipe()}
	release := make(chan struct{})
	time.AfterFunc(2*beat, func() { close(release) })
	c, e = staggered(context.Background(), 2*time.Second, beat, counted(func(ctx context.Context, n int32) (net.Conn, error) {
		if n > 2 {
			return hang(ctx)
		}
		<-release
		return both[n-1], nil
	}))
	settled("同时连上两条")
	if e != nil || (c != both[0] && c != both[1]) {
		t.Fatalf("同时连上两条：%v %v", c, e)
	}
	within(t, time.Second, "多出来的那条连接被关闭", func() bool { return both[0].closed.Load() != both[1].closed.Load() })
	if c.(*closeNoted).closed.Load() {
		t.Fatal("被采用的连接也被关闭了")
	}

	// A path that stays silent: every attempt ends at the limit, with an
	// error that reads as "no answer".
	began = time.Now()
	c, e = staggered(context.Background(), 6*beat, beat, counted(func(ctx context.Context, n int32) (net.Conn, error) { return hang(ctx) }))
	settled("始终没有应答")
	if took := time.Since(began); c != nil || !unheard(e) || took < 6*beat || took > 8*beat || attempts.Load() < 4 || attempts.Load() > 9 {
		t.Fatalf("始终没有应答：%v %v，拨了 %d 次，用了 %v", c, e, attempts.Load(), took)
	}
}

// An attempt on a silent path listens for the whole dial timeout. A rest on
// top of that is a hole in which the path may return unnoticed, so the next
// attempt follows at once. An attempt that was turned away at once still
// rests, and so does one the relay answered.
func TestSilentAttemptIsPacedFromWhereItSetOut(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 100*time.Millisecond, 400*time.Millisecond
	g := newEngine(s)
	defer g.stop(false)
	gt := g.routes["orca"].gate
	attempt := func(lasting time.Duration, e error) time.Duration {
		t.Helper()
		begun := time.Now()
		if probe, ok := gt.enter(true); !probe || !ok {
			t.Fatalf("闸门关着，却没有轮到探测：%v %v", probe, ok)
		}
		rested := time.Since(begun)
		time.Sleep(lasting)
		gt.settle(true, false, e, "")
		return rested
	}
	silent := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ETIMEDOUT}
	attempt(0, silent)
	if d := attempt(300*time.Millisecond, silent); d < 90*time.Millisecond {
		t.Fatalf("立即失败之后只歇了 %v", d)
	}
	if d := attempt(300*time.Millisecond, io.EOF); d > 50*time.Millisecond {
		t.Fatalf("上一次拨号已经等了 300 毫秒没有回音，下一次之前又歇了 %v", d)
	}
	if d := attempt(0, silent); d < 190*time.Millisecond {
		t.Fatalf("中继应答过的那次用了 300 毫秒，之后只歇了 %v，应当照常退避", d)
	}
}

// With the default settings the attempts on a silent path set out 0.4 s
// apart, so that the SYN the kernel repeats after one second falls halfway
// between two fresh ones. A rhythm that divides a second would put it on top
// of one.
func TestSoundingRhythmLeavesRoomForTheRepeatedSYN(t *testing.T) {
	l := setup(t, 8)
	g := newEngine(loadTest(t, l.path("device")))
	defer g.stop(false)
	g.RetryMin = defaults().RetryMin
	beat := g.rhythm()
	if beat != 400*time.Millisecond || time.Second%beat*2 != beat {
		t.Fatalf("默认配置下每 %v 发起一次", beat)
	}
	g.RetryMin = 100 * time.Millisecond
	if beat = g.rhythm(); beat != 200*time.Millisecond {
		t.Fatalf("retry_min 100ms 时每 %v 发起一次，不应密于 200 毫秒", beat)
	}
	// The attempts keep to the rhythm closely: it is what the spacing relies on.
	var mu sync.Mutex
	var at []time.Time
	const step = 80 * time.Millisecond
	staggered(context.Background(), 5*step+step/2, step, func(ctx context.Context) (net.Conn, error) {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	mu.Lock()
	defer mu.Unlock()
	if len(at) < 5 {
		t.Fatalf("5 拍半里只发起了 %d 次", len(at))
	}
	for i := 1; i < len(at); i++ {
		if d := at[i].Sub(at[i-1]); d < step*19/20 {
			t.Fatalf("第 %d 次与上一次只隔了 %v，节奏是 %v", i+1, d, step)
		}
	}
	if span := at[4].Sub(at[0]); span > 4*step*23/20 {
		t.Fatalf("前 5 次用了 %v，节奏是 %v", span, step)
	}
}
