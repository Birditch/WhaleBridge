package tunnel

import (
	"sync"
	"testing"
	"time"
)

// The engine orders what happened by the readings of its clock: a slot may be
// used once it has answered after the latest sign of trouble. Where the
// system's clock stands still between two steps, as the one of Windows does
// for up to 15.6 ms, a question and its answer over a short path read the
// same value. These tests run the engine on such a clock and expect what a
// fine one gives.

// steps makes the clock every engine reads move in steps of the given length
// until the test ends.
func steps(t *testing.T, step time.Duration) {
	t.Helper()
	f := func(since time.Time) time.Duration { d := time.Since(since); return d - d%step }
	clockSource.Store(&f)
	t.Cleanup(func() { clockSource.Store(nil) })
}

func TestClockNeverReadsTheSameTwice(t *testing.T) {
	steps(t, time.Hour) // it stands at zero for the whole test
	g := &Engine{Epoch: time.Now()}
	readings := make([][]int64, 4)
	var wg sync.WaitGroup
	for i := range readings {
		wg.Go(func() {
			for range 5000 {
				readings[i] = append(readings[i], g.now())
			}
		})
	}
	wg.Wait()
	seen := map[int64]bool{}
	for _, list := range readings {
		for i, n := range list {
			switch {
			case n <= 0:
				t.Fatalf("时钟读数是 %d，应当大于零", n)
			case seen[n]:
				t.Fatalf("时钟读数 %d 出现了两次", n)
			case i > 0 && n <= list[i-1]:
				t.Fatalf("后一次读数 %d 不比前一次的 %d 大", n, list[i-1])
			}
			seen[n] = true
		}
	}
}

// Counting on must not carry the clock away from the system's, and one
// engine's readings are no business of another's. A reading is as close as
// one step of the system's clock, which is allowed for here.
func TestClockFollowsTheSystemWhereThatMoves(t *testing.T) {
	const step = 50 * time.Millisecond
	old := &Engine{Epoch: time.Now().Add(-time.Hour)}
	if d := time.Duration(old.now()); d < time.Hour-step || d > time.Hour+time.Minute {
		t.Fatalf("一小时前启动的引擎，时钟读数是 %v", d)
	}
	g := &Engine{Epoch: time.Now()}
	a := g.now()
	if d := time.Duration(a); d > time.Minute {
		t.Fatalf("刚启动的引擎，时钟读数是 %v", d)
	}
	time.Sleep(200 * time.Millisecond)
	if d := time.Duration(g.now() - a); d < 200*time.Millisecond-step || d > 5*time.Second {
		t.Fatalf("系统时钟走了 200ms 以上，引擎的时钟走了 %v", d)
	}
}

// A round of re-verification on the relay. Every slot is pinged and answers
// within a fraction of a millisecond, which on this clock is the reading the
// round was marked with. The slots have answered after it all the same and
// are usable at once, not at their next heartbeat ten minutes on. Where the
// clock does not move at all, the time a ping was sent must still not read as
// "none sent", or its answer is taken for a byte nobody asked for.
func TestSlotsAnsweringWithinOneStepOfTheClockAreUsable(t *testing.T) {
	for _, clock := range []struct {
		name string
		step time.Duration
	}{{"每 200 毫秒走一格", 200 * time.Millisecond}, {"整个测试都不走", time.Hour}} {
		t.Run(clock.name, func(t *testing.T) {
			steps(t, clock.step)
			w := stage(t, func(_ string, c *Config) { c.Heartbeat = 10 * time.Minute })
			if !w.relay.current.ByRoute["orca"].suspectAll(true) {
				t.Fatal("没有发起复核")
			}
			took := within(t, time.Second, "复核之后通道重新可用", func() bool {
				s := w.status()
				return s.Ready && s.Spare == 4 && s.Unverified == 0
			})
			if n := w.relay.Journal.Count("slot_lost") + w.relay.Journal.Count("slot_silent"); n != 0 {
				t.Fatalf("复核期间中继丢了 %d 次通道", n)
			}
			t.Logf("复核之后 %v 四条通道重新可用（心跳 10 分钟）", took.Round(time.Millisecond))
		})
	}
}

// The same on the access side, for its warm connections.
func TestWarmConnectionsAnsweringWithinOneStepOfTheClockAreFresh(t *testing.T) {
	steps(t, 200*time.Millisecond)
	w := stage(t, func(_ string, c *Config) { c.Heartbeat = 10 * time.Minute })
	a := w.access.current
	at := a.ByRoute["orca"]
	// A doubt raised within 50 ms of the previous one is taken for part of it,
	// and until the clock has moved for the first time that is every one.
	within(t, 2*time.Second, "引擎的时钟走过第一格", func() bool { return a.now() > int64(100*time.Millisecond) })
	if !at.doubtWarm() {
		t.Fatal("没有发起复核")
	}
	took := within(t, time.Second, "复核之后预热连接重新可用", func() bool {
		s := w.access.report().Routes[0]
		return s.Warm == 4 && s.Unverified == 0
	})
	if n := w.access.Journal.Count("warm_silent"); n != 0 {
		t.Fatalf("复核期间接入端丢了 %d 次预热连接", n)
	}
	t.Logf("复核之后 %v 四条预热连接重新可用（心跳 10 分钟）", took.Round(time.Millisecond))
}
