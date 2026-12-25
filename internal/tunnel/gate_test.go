package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"whalebridge/internal/wire"
)

// While the path gives no answer at all the prober rests only briefly, so the
// tunnel is back within a moment of the path. An attempt the relay answered
// and turned down, or an outage that has lasted for minutes, is paced by the
// usual backoff.
func TestProberRestsBrieflyWhileThePathGivesNoAnswer(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 40*time.Millisecond, 2*time.Second
	g := NewEngine(s)
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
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

// For the first half minute after the gate shut, an unanswered path is tried
// several times a second: that is when a restarting relay comes back. After
// that about every retry_min for some minutes, then the usual backoff. An
// attempt that never left this machine keeps the short rest through those
// minutes. One the relay answered never takes the short rests.
func TestProberPaceFollowsTheAgeOfTheOutage(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 500*time.Millisecond, 5*time.Second
	g := NewEngine(s)
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
	span := func(fails int, unheard, offline bool, shut time.Duration) (lo, hi time.Duration) {
		gt.mu.Lock()
		defer gt.mu.Unlock()
		gt.fails, gt.unheard, gt.offline = fails, unheard, offline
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
		offline bool
		shut    time.Duration
		lo, hi  time.Duration
	}{
		{"尚未失败", 0, true, false, 0, 0, 0},
		{"毫无应答，第 1 次失败后", 1, true, false, time.Second, 125 * ms, 250 * ms},
		{"毫无应答，头 30 秒内", 90, true, false, 29 * time.Second, 125 * ms, 250 * ms},
		{"毫无应答，30 秒之后", 100, true, false, 31 * time.Second, 500 * ms, 1000 * ms},
		{"毫无应答，5 分钟之后", 300, true, false, 6 * time.Minute, 2500 * ms, 5000 * ms},
		{"没有出本机，30 秒之后", 100, true, true, 2 * time.Minute, 125 * ms, 250 * ms},
		{"没有出本机，5 分钟之后", 300, true, true, 6 * time.Minute, 2500 * ms, 5000 * ms},
		{"中继应答过，第 1 次失败后", 1, false, false, time.Second, 250 * ms, 500 * ms},
		{"中继应答过，第 2 次失败后", 2, false, false, 2 * time.Second, 500 * ms, 1000 * ms},
		{"中继应答过，多次失败后", 9, false, false, 5 * time.Second, 2500 * ms, 5000 * ms},
	} {
		if lo, hi := span(c.fails, c.unheard, c.offline, c.shut); lo < c.lo || hi > c.hi || hi-lo < (c.hi-c.lo)/2 {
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
	if lo, hi := span(3, true, false, time.Second); lo < 100*ms || hi > 200*ms {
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
	o := Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: addr, Listen: addr, Target: "127.0.0.1:1", Local: "127.0.0.1:1", Admin: "127.0.0.1:1", Route: "orca"}
	must(t, Initialize(o))
	relay := loadTest(t, filepath.Join(o.Dir, "relay", "bridge.yaml"))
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
				c := tls.Server(raw, relay.TLS)
				Timeout(c, 2*time.Second)
				c.Read(make([]byte, 64))
			}
			raw.Close()
		}
	}()
	g := NewEngine(loadTest(t, filepath.Join(o.Dir, "device", "bridge.yaml")))
	defer g.Stop(false)
	tn := g.ByRoute["orca"]
	for _, c := range []struct {
		how    string
		silent bool
	}{{"close", true}, {"reset", true}, {"drop after the handshake", false}} {
		behave <- c.how
		conn, refused, e := g.enroll(tn, wire.RoleMonitor, false)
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

// The same cut can come so soon that the system reports a connection that was
// never made. It is still the cut: told apart from a port nobody listens on
// and from a path that does not answer, and explained like the cut it is.
func TestCutReportedAsAFailedDialIsStillACut(t *testing.T) {
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
	}
	g := &Engine{Settings: &Settings{}}
	e := unmade(dial(syscall.ECONNRESET))
	if !errors.Is(e, errSilent) || !unheard(e) || offline(e) {
		t.Fatalf("刚建好就被重置的连接应当算作握手前被切断：%v", e)
	}
	if why := g.diagnose(0, e); !strings.Contains(why, "未等到握手应答") {
		t.Fatalf("诊断是“%s”", why)
	}
	for _, errno := range []syscall.Errno{syscall.ECONNREFUSED, syscall.ETIMEDOUT, syscall.ENETUNREACH} {
		e := unmade(dial(errno))
		if errors.Is(e, errSilent) || !unheard(e) {
			t.Errorf("%v 是没有连上，不是连上之后被切断", errno)
		}
		if why := g.diagnose(0, e); strings.Contains(why, "未等到握手应答") {
			t.Errorf("%v：诊断是“%s”", errno, why)
		}
	}
	if unmade(nil) != nil {
		t.Error("没有出错的不应当变成出错")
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
	o := Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: addr, Listen: addr, Target: "127.0.0.1:1", Local: "127.0.0.1:1", Admin: "127.0.0.1:1", Route: "orca"}
	must(t, Initialize(o))
	relay := loadTest(t, filepath.Join(o.Dir, "relay", "bridge.yaml"))
	before := relay.TLS.Clone()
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
				Timeout(c, 5*time.Second)
				header := make([]byte, 5+len("orca"))
				if _, e := io.ReadFull(c, header); e != nil {
					return
				}
				switch header[3] {
				case wire.RoleMonitor:
					monitors.Add(1)
					if stale.Load() {
						return // closes without a word, as receiveStatus of 0.2.0 does
					}
					send(c, wire.CtlPing)
				case wire.RoleWorker:
					slots.Add(1)
					send(c, wire.CtlReady)
				}
				c.SetDeadline(time.Time{})
				io.Copy(io.Discard, c)
			}()
		}
	}()
	s := loadTest(t, filepath.Join(o.Dir, "device", "bridge.yaml"))
	s.RetryMin, s.RetryMax = 100*time.Millisecond, time.Second
	g := NewEngine(s)
	defer g.Stop(false)
	tn := g.ByRoute["orca"]
	monitor := make(chan *tls.Conn, 1)
	go func() { monitor <- g.register(tn, wire.RoleMonitor) }()
	within(t, 5*time.Second, "监测连接被旧中继拒绝", func() bool { return monitors.Load() > 0 })
	slot := make(chan *tls.Conn, 1)
	go func() { slot <- g.register(tn, wire.RoleWorker) }()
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
		g := NewEngine(s)
		gt := g.ByRoute["orca"].gate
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
		g.Stop(false)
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
	synctest.Test(t, func(t *testing.T) {
		const beat = 50 * time.Millisecond
		pipe := func() *closeNoted {
			a, b := net.Pipe()
			t.Cleanup(func() { a.Close(); b.Close() })
			return &closeNoted{Conn: a}
		}
		var attempts, running atomic.Int32
		counted := func(dial func(ctx context.Context, n int32) (net.Conn, error)) func(context.Context) (net.Conn, error) {
			attempts.Store(0)
			return func(ctx context.Context) (net.Conn, error) {
				running.Add(1)
				defer running.Add(-1)
				return dial(ctx, attempts.Add(1))
			}
		}
		settled := func(what string) {
			t.Helper()
			// Returns when nothing that was started here can go any further, an
			// attempt that had only just set out included.
			synctest.Wait()
			if n := running.Load(); n != 0 {
				t.Fatalf("%s：还有 %d 次拨号没有结束", what, n)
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
	})
}

// An attempt on a silent path listens for the whole dial timeout. A rest on
// top of that is a hole in which the path may return unnoticed, so the next
// attempt follows at once. An attempt that was turned away at once still
// rests, and so does one the relay answered.
func TestSilentAttemptIsPacedFromWhereItSetOut(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 100*time.Millisecond, 400*time.Millisecond
	g := NewEngine(s)
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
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

// The prober's registration takes three round trips, and what it proves is
// known after the first: something answers. One waiting slot is let through
// at that moment, and only one. A pass nobody took ends with the attempt.
func TestOneSlotGoesBesideTheProbeOnceThePathAnswers(t *testing.T) {
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 100*time.Millisecond, time.Second
	g := NewEngine(s)
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
	probe := func() {
		t.Helper()
		if probe, ok := gt.enter(true); !probe || !ok {
			t.Fatal("监测连接没有轮到探测")
		}
	}
	passed := make(chan struct{}, 4)
	slot := func() {
		go func() {
			if probe, ok := gt.enter(false); !probe && ok {
				passed <- struct{}{}
			}
		}()
	}
	none := func(what string) {
		t.Helper()
		select {
		case <-passed:
			t.Fatal(what)
		case <-time.After(60 * time.Millisecond):
		}
	}
	one := func(what string) {
		t.Helper()
		select {
		case <-passed:
		case <-time.After(2 * time.Second):
			t.Fatal(what)
		}
	}

	probe()
	gt.heard()
	gt.settle(true, false, io.EOF, "") // answered, then turned away
	slot()
	slot()
	none("探测已经失败，它留下的放行名额还在")

	probe()
	none("路径还没有应答，通道就被放行了")
	gt.heard()
	one("探测的连接已经建立，却没有通道被放行")
	none("探测的连接只建立了一次，却放行了不止一条通道")

	// The slot registers while the prober is still being answered. That
	// opens the gate for everybody.
	gt.settle(false, true, nil, "")
	one("通道已经注册，闸门却没有打开")
	if shut, live := gt.state(); shut || live != 1 {
		t.Fatalf("shut=%v live=%d", shut, live)
	}
	gt.settle(true, true, nil, "")

	// Behind a forwarder that accepts for a relay which is not there, a
	// connection proves nothing: it is cut before the handshake every time.
	// There nobody goes beside the prober, or every attempt would cost two
	// connections. Once an attempt ends another way, the pass is back.
	gt.left()
	gt.left()
	gt.settle(false, false, errors.Join(errSilent, io.EOF), "") // the last connection is gone, the gate shuts
	slot()
	probe()
	gt.heard()
	none("连接建立后总在握手前被断开，探测时仍然放行了一条通道")
	gt.settle(true, false, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, "")
	probe()
	gt.heard()
	one("上一次探测是被拒绝而不是被断开，这一次连接建立后应当放行一条通道")
}

// On the access side the waiter is a local request: one of them dials as soon
// as the prober's connection is answered. A warm connection is not what the
// user is waiting for and stays behind the gate.
func TestOneRequestGoesBesideTheProbeOnTheAccessSide(t *testing.T) {
	l := setup(t, 8)
	g := NewEngine(loadTest(t, l.path("access")))
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
	gt.settle(false, false, io.EOF, "") // nothing is registered: this shuts the gate
	if probe, ok := gt.enter(false); !probe || !ok {
		t.Fatal("闸门关上之后没有连接去探测")
	}
	warm := make(chan struct{}, 1)
	go func() {
		if probe, ok := gt.enter(false); !probe && ok {
			warm <- struct{}{}
		}
	}()
	type pass struct{ early, ok bool }
	request := make(chan pass, 2)
	for range 2 {
		go func() {
			early, ok := gt.await(context.Background())
			request <- pass{early, ok}
		}()
	}
	select {
	case <-request:
		t.Fatal("路径还没有应答，请求就被放行了")
	case <-warm:
		t.Fatal("路径还没有应答，预热连接就被放行了")
	case <-time.After(60 * time.Millisecond):
	}
	gt.heard()
	select {
	case p := <-request:
		if !p.early || !p.ok {
			t.Fatalf("放行的方式不对：%+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("探测的连接已经建立，却没有请求被放行")
	}
	select {
	case <-request:
		t.Fatal("探测的连接只建立了一次，却放行了不止一个请求")
	case <-warm:
		t.Fatal("预热连接跟着探测被放行了")
	case <-time.After(60 * time.Millisecond):
	}
	gt.settle(true, true, nil, "")
	select {
	case p := <-request:
		if p.early || !p.ok {
			t.Fatalf("闸门打开后的放行方式不对：%+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("闸门打开后，还在等的请求没有被放行")
	}
	select {
	case <-warm:
	case <-time.After(2 * time.Second):
		t.Fatal("闸门打开后，预热连接没有被放行")
	}
}

// The same from end to end: a relay that takes its time to answer the monitor
// connection. The first slot must not wait for that answer.
func TestSlotRegistersWhileTheMonitorIsStillBeingAnswered(t *testing.T) {
	l := listener(t)
	defer l.Close()
	addr := l.Addr().String()
	o := Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: addr, Listen: addr, Target: "127.0.0.1:1", Local: "127.0.0.1:1", Admin: "127.0.0.1:1", Route: "orca"}
	must(t, Initialize(o))
	relay := loadTest(t, filepath.Join(o.Dir, "relay", "bridge.yaml"))
	const slow = 600 * time.Millisecond
	go func() {
		for {
			raw, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer raw.Close()
				c := tls.Server(raw, relay.TLS)
				Timeout(c, 5*time.Second)
				header := make([]byte, 5+len("orca"))
				if _, e := io.ReadFull(c, header); e != nil {
					return
				}
				switch header[3] {
				case wire.RoleMonitor:
					if _, _, e := wire.ReadHello(c); e != nil {
						return
					}
					time.Sleep(slow)
					if wire.WriteHello(c, wire.LocalHello(15*time.Second)) != nil || send(c, wire.CtlPing) != nil {
						return
					}
				case wire.RoleWorker:
					if send(c, wire.CtlReady) != nil {
						return
					}
				}
				c.SetDeadline(time.Time{})
				io.Copy(io.Discard, c)
			}()
		}
	}()
	g := NewEngine(loadTest(t, filepath.Join(o.Dir, "device", "bridge.yaml")))
	defer g.Stop(false)
	tn := g.ByRoute["orca"]
	began := time.Now()
	registered := func(role byte) chan time.Duration {
		done := make(chan time.Duration, 1)
		go func() {
			if c := g.register(tn, role); c != nil {
				done <- time.Since(began)
				<-g.ctx.Done()
				c.Close()
			}
		}()
		return done
	}
	monitor, slot := registered(wire.RoleMonitor), registered(wire.RoleWorker)
	select {
	case d := <-slot:
		if d > slow*2/3 {
			t.Fatalf("通道用了 %v 才注册上，是等监测连接注册完才拨的号", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("通道没有注册上")
	}
	select {
	case d := <-monitor:
		if d < slow {
			t.Fatalf("监测连接 %v 就注册上了，这个中继应当让它等 %v", d, slow)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("监测连接没有注册上")
	}
	if shut, live := tn.gate.state(); shut || live != 2 {
		t.Fatalf("shut=%v live=%d", shut, live)
	}
}

// With the default settings the attempts on a silent path set out 0.4 s
// apart, so that the SYN the kernel repeats after one second falls halfway
// between two fresh ones. A rhythm that divides a second would put it on top
// of one.
func TestSoundingRhythmLeavesRoomForTheRepeatedSYN(t *testing.T) {
	l := setup(t, 8)
	g := NewEngine(loadTest(t, l.path("device")))
	defer g.Stop(false)
	g.RetryMin = Defaults().RetryMin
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

// On a device, losing the presence connection shuts the gate at once, even
// while slots still look alive: its return is then a probe from the first
// attempt on, which goes out without a rest, and a slot that fails meanwhile
// waits for it. Against a relay older than wb2 the gate stays open, because
// there the pool would have to test it and a healthy pool does not dial.
func TestLosingTheMonitorShutsTheGate(t *testing.T) {
	l := setup(t, 8)
	g := NewEngine(loadTest(t, l.path("device")))
	gt := g.ByRoute["orca"].gate
	if probe, ok := gt.enter(true); !probe || !ok {
		t.Fatal("监测连接没有轮到探测")
	}
	gt.settle(true, true, nil, "")
	gt.settle(false, true, nil, "") // a slot beside it
	gt.lost()
	if shut, live := gt.state(); !shut || live != 1 {
		t.Fatalf("监测连接断开后 shut=%v live=%d", shut, live)
	}
	waiting := make(chan bool, 1)
	go func() {
		probe, ok := gt.enter(false)
		waiting <- !probe && ok
	}()
	select {
	case <-waiting:
		t.Fatal("监测连接还没有回来，一条通道就过了闸门")
	case <-time.After(50 * time.Millisecond):
	}
	begun := time.Now()
	if probe, ok := gt.enter(true); !probe || !ok || time.Since(begun) > 50*time.Millisecond {
		t.Fatalf("重新注册的那一次应当立即作为探测出发：probe=%v ok=%v，等了 %v", probe, ok, time.Since(begun))
	}
	if !gt.searching() {
		t.Fatal("刚断开的监测连接应当密集探测")
	}
	gt.settle(true, true, nil, "")
	if shut, live := gt.state(); shut || live != 2 {
		t.Fatalf("重新注册后 shut=%v live=%d", shut, live)
	}
	select {
	case through := <-waiting:
		if !through {
			t.Fatal("闸门打开后等着的通道没有通过")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("闸门打开后等着的通道仍在等")
	}
	g.Stop(false)

	g = NewEngine(loadTest(t, l.path("device")))
	defer g.Stop(false)
	gt = g.ByRoute["orca"].gate
	g.relaySpeaks(false)
	if probe, ok := gt.enter(true); !probe || !ok {
		t.Fatal("首次注册没有轮到监测连接")
	}
	gt.settle(true, true, nil, "") // the relay turns out to be an old one
	if !gt.old {
		t.Fatal("中继没有说 wb2，闸门却没有按旧中继处理")
	}
	gt.lost()
	if shut, _ := gt.state(); shut {
		t.Fatal("对着旧中继，监测连接断开不应当关上闸门")
	}
}

// A dial that fails for want of a route, an interface or an answer to the
// relay's name never left this machine. The gate tells it from one that was
// refused or went unanswered, and goes on trying it several times a second
// after the first half minute, so that the tunnel is back the moment the
// network is.
func TestAttemptThatNeverLeftTheMachineIsRetriedSoon(t *testing.T) {
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
	}
	for _, errno := range []syscall.Errno{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN} {
		if !offline(dial(errno)) || !unheard(dial(errno)) {
			t.Errorf("%v 应当算作没有出本机的失败", errno)
		}
	}
	if e := error(&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "relay.example", IsNotFound: true}}); !offline(e) || !unheard(e) {
		t.Error("名字解析不出来应当算作没有出本机的失败")
	}
	for _, e := range []error{dial(syscall.ECONNREFUSED), dial(syscall.ETIMEDOUT), errSilent, errRefused, context.DeadlineExceeded} {
		if offline(e) {
			t.Errorf("%v 不应当算作没有出本机的失败", e)
		}
	}
	l := setup(t, 8)
	s := loadTest(t, l.path("device"))
	s.RetryMin, s.RetryMax = 500*time.Millisecond, 5*time.Second
	g := NewEngine(s)
	defer g.Stop(false)
	gt := g.ByRoute["orca"].gate
	rest := func(e error) time.Duration {
		if probe, ok := gt.enter(true); !probe || !ok {
			t.Fatal("监测连接没有轮到探测")
		}
		gt.settle(true, false, e, "")
		gt.mu.Lock()
		defer gt.mu.Unlock()
		gt.fails = 200
		return gt.pace(2*time.Minute, 0)
	}
	if d := rest(dial(syscall.ENETUNREACH)); d > 250*time.Millisecond {
		t.Errorf("本机没有出口，断线 2 分钟时探测前歇了 %v", d)
	}
	if d := rest(dial(syscall.ECONNREFUSED)); d < 500*time.Millisecond {
		t.Errorf("端口关着，断线 2 分钟时探测前只歇了 %v", d)
	}
	// Once the relay is reached, what the last failure was is forgotten.
	if probe, ok := gt.enter(true); !probe || !ok {
		t.Fatal("监测连接没有轮到探测")
	}
	gt.settle(true, false, dial(syscall.ENETUNREACH), "")
	gt.kick()
	if probe, ok := gt.enter(true); !probe || !ok {
		t.Fatal("监测连接没有轮到探测")
	}
	gt.settle(true, true, nil, "")
	gt.mu.Lock()
	kept := gt.offline
	gt.mu.Unlock()
	if kept {
		t.Error("闸门打开后仍记着上一次失败没有出本机")
	}
}
