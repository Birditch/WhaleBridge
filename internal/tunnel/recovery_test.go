package tunnel

import (
	"maps"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/wire"
)

// These tests pin down the defect this release exists to remove: a request
// must never be handed to a connection that has already died, and whatever
// goes wrong before business data flows must be invisible to the client.
// Every scenario ends with the same audit: nothing reached the target twice.

// within waits for a condition and returns how long it took.
func within(t *testing.T, limit time.Duration, what string, f func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for time.Since(start) < limit {
		if f() {
			return time.Since(start)
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s：%v 内未达成", what, limit)
	return 0
}

func (w *world) gone() bool { s := w.status(); return !s.Online && s.Spare == 0 && !s.Ready }
func (w *world) full() bool { s := w.status(); return s.Ready && s.Spare == 4 }

// A device that stops must vanish from the pool at once, not at the next
// heartbeat. In 0.2.0 its slots stayed assignable for a whole interval.
func TestStoppedDeviceLeavesNoStaleSlot(t *testing.T) {
	w := stage(t, nil) // heartbeat 3s, pong 2s
	if _, e := w.ask(); e != nil {
		t.Fatal(e)
	}
	within(t, 2*time.Second, "通道池补满", w.full)
	w.device.Close()
	w.device = nil
	took := within(t, 500*time.Millisecond, "设备停止后空闲通道清零", w.gone)
	t.Logf("设备停止后 %v 中继已无可分配通道（心跳间隔 3s）", took.Round(time.Millisecond))
}

// A device that restarts must serve the very first request. In 0.2.0 the
// first requests were handed to slots of the old process and came back empty.
func TestRestartedDeviceServesEveryRequest(t *testing.T) {
	w := stage(t, nil)
	for range 3 {
		if _, e := w.ask(); e != nil {
			t.Fatal(e)
		}
		within(t, 2*time.Second, "通道池补满", w.full)
		w.device.Close()
		w.device = nil
		time.Sleep(time.Second)
		w.device = launch(t, w.path("device"))
		out := w.hammer(1500*time.Millisecond, 10*time.Millisecond)
		if n, first := failures(out); n != 0 {
			t.Fatalf("设备重启后有 %d/%d 个请求失败，首个：%v", n, len(out), first)
		}
		t.Logf("设备重启后首个请求耗时 %v，随后 %d 个请求全部成功", out[0].took.Round(time.Millisecond), len(out)-1)
		w.audit(t, out)
	}
}

// Cutting every device connection while nothing is in flight, orderly or by
// reset, must not cost a single request: they queue until the pool is back.
func TestSeveredDevicePathLosesNoRequest(t *testing.T) {
	for _, reset := range []bool{false, true} {
		w := stage(t, nil)
		for range 4 {
			within(t, 2*time.Second, "通道池补满", w.full)
			w.dev.sever(reset)
			out := w.hammer(400*time.Millisecond, 5*time.Millisecond)
			if n, first := failures(out); n != 0 {
				t.Fatalf("reset=%v：切断设备连接后有 %d/%d 个请求失败，首个：%v", reset, n, len(out), first)
			}
			w.audit(t, out)
		}
	}
}

// The same cut on the access side. Warm connections die; requests fall back
// to a fresh connection without the client noticing.
func TestSeveredAccessPathLosesNoRequest(t *testing.T) {
	for _, reset := range []bool{false, true} {
		w := stage(t, nil)
		for range 4 {
			within(t, 2*time.Second, "预热连接补满", func() bool { return w.access.report().Routes[0].Warm == 4 })
			w.acc.sever(reset)
			out := w.hammer(400*time.Millisecond, 5*time.Millisecond)
			if n, first := failures(out); n != 0 {
				t.Fatalf("reset=%v：切断接入连接后有 %d/%d 个请求失败，首个：%v", reset, n, len(out), first)
			}
			w.audit(t, out)
		}
	}
}

// A warm connection that died without a FIN must cost the first request a
// fraction of a second. In 0.2.0 it cost the whole pong limit.
func TestDeadWarmConnectionCostsLittle(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat, c.Pong = 30*time.Second, 5*time.Second })
	w.acc.freeze()
	begin := time.Now()
	id, e := w.ask()
	took := time.Since(begin)
	if e != nil {
		t.Fatalf("预热连接半开时首个请求失败：%v", e)
	}
	if took > 2500*time.Millisecond {
		t.Fatalf("预热连接半开时首个请求耗时 %v，应远小于 pong 时限 5s", took)
	}
	t.Logf("预热连接半开时首个请求耗时 %v（pong 时限 5s）", took.Round(time.Millisecond))
	// The remaining dead connections were distrusted at once: nothing waits on them.
	out := w.hammer(500*time.Millisecond, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("后续 %d 个请求失败，首个：%v", n, first)
	}
	for _, o := range out {
		if o.took > 500*time.Millisecond {
			t.Fatalf("%s 耗时 %v，仍在等待失效的预热连接", o.id, o.took)
		}
	}
	w.audit(t, append(out, outcome{id: id}))
}

// A silent failure of the whole device path is noticed by the first slot
// whose ping goes unanswered, which then puts every other slot in doubt. The
// pool is empty one heartbeat plus one "late" interval after the failure at
// worst, instead of heartbeat plus pong for each slot on its own.
func TestBlackholedDevicePathIsNoticedEarly(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat, c.Pong = 1500*time.Millisecond, 4*time.Second })
	w.dev.blackhole()
	took := within(t, 1500*time.Millisecond+time.Second+700*time.Millisecond, "黑洞后空闲通道清零", func() bool { return w.status().Spare == 0 })
	t.Logf("设备链路黑洞后 %v 中继已停止分配通道（心跳 1.5s，pong 时限 4s）", took.Round(time.Millisecond))
	w.dev.heal()
	back := within(t, 10*time.Second, "黑洞解除后恢复", w.full)
	t.Logf("黑洞解除后 %v 通道池恢复", back.Round(time.Millisecond))
	out := w.hammer(500*time.Millisecond, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("恢复后有 %d 个请求失败，首个：%v", n, first)
	}
	w.audit(t, out)
}

// A device and an access side each hold one presence connection per tunnel
// and put it under the closer keep-alive. That is what tells them within
// seconds that the path to the relay has fallen silent. The kernel's part is
// tested where there is a kernel to cut off, see
// TestKernelGivesUpASilentPresence.
func TestPresenceIsWatchedClosely(t *testing.T) {
	var mu sync.Mutex
	watched := map[time.Duration]int{}
	real := vigil
	t.Cleanup(func() { vigil = real })
	vigil = func(c net.Conn, budget time.Duration) {
		mu.Lock()
		if tcpOf(c) == nil {
			watched[-1]++ // not a connection the kernel could watch
		}
		watched[budget]++
		mu.Unlock()
		real(c, budget)
	}
	w := stage(t, func(_ string, c *Config) { c.KeepAlive = 30 * time.Second })
	// The device's monitor and the access side's presence.
	within(t, 5*time.Second, "设备端和接入端的监测连接都交给内核看护", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return watched[30*time.Second] >= 2
	})
	mu.Lock()
	if n := watched[-1]; n != 0 {
		t.Errorf("有 %d 条监测连接不是内核能看护的 TCP 连接", n)
	}
	mu.Unlock()
	if _, e := w.ask(); e != nil {
		t.Fatalf("受看护之后请求失败：%v", e)
	}

	k := watching(30 * time.Second)
	if !k.Enable || k.Idle != 2*time.Second || k.Interval != time.Second || k.Count != 5 {
		t.Fatalf("30 秒预算下的看护参数：%+v", k)
	}
	// Given up after seven seconds of silence, well inside one heartbeat, and
	// not before five seconds: a short interruption is ridden out.
	if total := k.Idle + time.Duration(k.Count)*k.Interval; total != 7*time.Second || total >= Defaults().Heartbeat {
		t.Fatalf("静默 %v 后放弃，心跳周期 %v", total, Defaults().Heartbeat)
	}
	if k = watching(3 * time.Second); k.Idle != 2*time.Second || k.Interval != time.Second {
		t.Fatalf("预算很小时探测间隔不低于 1 秒：%+v", k)
	}
	if k = watching(0); k.Enable || k.Idle != 0 {
		t.Fatalf("keepalive 为 0 时不改动系统默认值：%+v", k)
	}
}

// Requests issued into a black hole fail, and they fail cleanly: nothing is
// delivered late, and nothing twice.
func TestBlackholeNeverReplays(t *testing.T) {
	w := stage(t, func(_ string, c *Config) {
		c.Heartbeat, c.Pong, c.Wait, c.Dial = 400*time.Millisecond, 600*time.Millisecond, time.Second, 300*time.Millisecond
	})
	var all []outcome
	for round := range 3 {
		side := w.dev
		if round%2 == 1 {
			side = w.acc
		}
		done := make(chan []outcome)
		go func() { done <- w.hammer(2500*time.Millisecond, 20*time.Millisecond) }()
		time.Sleep(300 * time.Millisecond)
		side.blackhole()
		time.Sleep(1200 * time.Millisecond)
		side.heal()
		out := <-done
		all = append(all, out...)
		within(t, 10*time.Second, "恢复", func() bool { _, e := w.ask(); return e == nil })
	}
	ok := 0
	for _, o := range all {
		if o.err == nil {
			ok++
		}
	}
	t.Logf("三轮黑洞共 %d 个请求，%d 个成功，其余干净失败", len(all), ok)
	w.audit(t, all)
}

// A relay restart is bridged for requests that arrive while it is away, as
// long as it returns within the access side's wait.
func TestRelayRestartIsBridged(t *testing.T) {
	w := stage(t, nil)
	w.relay.Close()
	w.relay = nil
	time.Sleep(300 * time.Millisecond)
	early := make(chan outcome, 1)
	go func() {
		begin := time.Now()
		id, e := w.ask()
		early <- outcome{id: id, took: time.Since(begin), err: e}
	}()
	time.Sleep(300 * time.Millisecond)
	w.relay = launch(t, w.path("relay"))
	first := <-early
	if first.err != nil {
		t.Fatalf("中继重启期间发起的请求失败：%v", first.err)
	}
	t.Logf("中继停机期间发起的请求在 %v 后成功", first.took.Round(time.Millisecond))
	out := w.hammer(time.Second, 5*time.Millisecond)
	if n, e := failures(out); n != 0 {
		t.Fatalf("中继恢复后有 %d 个请求失败，首个：%v", n, e)
	}
	w.audit(t, append(out, first))
}

// A target that is down fails requests cleanly and is used again the moment
// it is back, without waiting for a heartbeat to say so.
func TestTargetOutageIsCleanAndBrief(t *testing.T) {
	w := stage(t, nil)
	addr := w.target.Addr().String()
	w.target.Close()
	id, e := w.ask()
	if e == nil {
		t.Fatal("目标停止后请求仍然成功")
	}
	within(t, time.Second, "目标不可达被记录", func() bool { s := w.status(); return s.Target == "不可达" && !s.Ready })
	l, e := net.Listen("tcp", addr)
	must(t, e)
	defer l.Close()
	go w.book.serve(l)
	next, e := w.ask()
	if e != nil {
		t.Fatalf("目标恢复后首个请求失败：%v", e)
	}
	within(t, time.Second, "目标恢复被记录", func() bool { return w.status().Target == "可达" })
	if w.book.deliveries(id) != 0 || w.book.deliveries(next) != 1 {
		t.Fatal("目标停机期间的请求被投递，或恢复后的请求未恰好投递一次")
	}
}

// A latency spike is not a failure: nothing is dropped and nothing retried.
func TestLatencySpikeLosesNoRequest(t *testing.T) {
	w := stage(t, nil)
	w.acc.delay(150 * time.Millisecond)
	w.dev.delay(50 * time.Millisecond)
	out := w.hammer(3*time.Second, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("延迟突增期间有 %d/%d 个请求失败，首个：%v", n, len(out), first)
	}
	w.acc.delay(0)
	w.dev.delay(0)
	w.audit(t, out)
}

// A short outage that TCP repairs must leave idle connections and a running
// stream alone.
func TestShortStallKeepsEverything(t *testing.T) {
	w := stage(t, nil)
	c, e := net.DialTimeout("tcp", w.Local, 2*time.Second)
	must(t, e)
	defer c.Close()
	Timeout(c, 8*time.Second)
	_, e = c.Write([]byte("request-stall-a"))
	must(t, e)
	within(t, 2*time.Second, "流建立", func() bool { return w.status().Active == 1 })
	before := w.status()
	w.dev.stall()
	w.acc.stall()
	time.Sleep(800 * time.Millisecond) // well inside pong
	w.dev.resume()
	w.acc.resume()
	must(t, c.(*net.TCPConn).CloseWrite())
	buf := make([]byte, 64)
	n, _ := c.Read(buf)
	if string(buf[:n]) != "request-stall-a" {
		t.Fatalf("短暂停顿后流未继续，读到 %q", buf[:n])
	}
	after := w.status()
	if after.Reconnects != before.Reconnects || after.Evictions != before.Evictions {
		t.Fatalf("短暂停顿导致重连：%+v", after)
	}
	within(t, 2*time.Second, "通道池保持", w.full)
}

// A machine that slept re-verifies at once instead of at its next heartbeat.
func TestResumeReverifiesAtOnce(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat, c.Pong = 30*time.Second, time.Second })
	// Registering the device put the pool in doubt a moment ago, and a second
	// call within 50ms is folded into that one. Nothing had failed then, so
	// the machine must not wake up inside that window.
	within(t, 5*time.Second, "上一轮复核的合并窗口结束", func() bool {
		for _, s := range []*Service{w.relay, w.access} {
			g := s.current
			t := g.ByRoute["orca"]
			t.Mu.Lock()
			last := max(t.suspect, t.doubt)
			t.Mu.Unlock()
			if last != 0 && g.now()-last <= int64(50*time.Millisecond) {
				return false
			}
		}
		return w.settled()
	})
	w.dev.blackhole()
	w.acc.freeze()
	w.relay.current.reverify()
	w.access.current.reverify()
	took := within(t, 300*time.Millisecond, "唤醒后中继立即停止分配未复核通道", func() bool { return w.status().Spare == 0 })
	t.Logf("唤醒复核后 %v 中继已无可分配通道（心跳 30s）", took.Round(time.Millisecond))
	w.dev.heal()
	w.device.current.reverify()
	back := within(t, 5*time.Second, "唤醒后恢复", w.full)
	t.Logf("设备唤醒后 %v 通道池恢复", back.Round(time.Millisecond))
	out := w.hammer(500*time.Millisecond, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("唤醒恢复后有 %d 个请求失败，首个：%v", n, first)
	}
	w.audit(t, out)
}

// slots returns the device's idle slots and when the relay last pinged each,
// by the clock of the device's engine.
func (w *world) slots() map[net.Conn]int64 {
	t := w.device.current.ByRoute["orca"]
	t.Mu.Lock()
	defer t.Mu.Unlock()
	return maps.Clone(t.holding)
}

// settled reports whether no slot owes the relay an answer.
func (w *world) settled() bool {
	t := w.relay.current.ByRoute["orca"]
	t.Mu.Lock()
	idle := slices.Clone(t.idle)
	t.Mu.Unlock()
	for _, s := range idle {
		s.mu.Lock()
		busy := s.pinged.Load() != 0 || s.owed != 0
		s.mu.Unlock()
		if busy {
			return false
		}
	}
	return len(idle) == 4
}

// When the presence connection is registered anew, the device must tell idle
// slots that survived the outage from those that did not, whatever they
// answered shortly before. Healthy ones used to be given up when an earlier
// answer was still on its way, because the relay then skipped its ping. Dead
// ones used to stay for a whole heartbeat when they had answered within the
// last second.
func TestReconnectSortsLiveSlotsFromDead(t *testing.T) {
	for _, tc := range []struct {
		name string
		lost bool          // the presence connection fails before the slots answer, not after
		rest time.Duration // at least this long between the answers and the new registration
		dead bool          // the slots die right after answering
	}{
		{"答复滞留后监测断开", false, 1100 * time.Millisecond, false},
		{"监测断开后答复滞留", true, 1100 * time.Millisecond, false},
		{"监测断开后答复再失效", true, 0, true},
		{"答复后立即失效", false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := stage(t, func(_ string, c *Config) { c.Heartbeat, c.Pong = 30*time.Second, 10*time.Second })
			within(t, 5*time.Second, "空闲通道无未决应答", w.settled)
			before, reconnects := w.slots(), w.device.report().Routes[0].Reconnects
			deliver := w.dev.backlog()
			defer deliver()
			admit := w.dev.queueDials()
			defer admit()
			mark := w.device.current.now()
			if tc.lost {
				w.device.current.reverify()
				within(t, 5*time.Second, "中继发现监测断开", func() bool { return !w.status().Online })
			}
			// Every slot answers a ping. The answers do not reach the relay.
			within(t, 5*time.Second, "全部通道应答一次", func() bool {
				w.relay.current.reverify()
				for c := range before {
					if w.slots()[c] <= mark {
						return false
					}
				}
				return true
			})
			if tc.dead {
				w.dev.freeze()
			}
			time.Sleep(tc.rest)
			mark = w.device.current.now()
			if !tc.lost {
				w.device.current.reverify()
			}
			admit()
			within(t, 8*time.Second, "监测连接重新建立", func() bool { return w.device.report().Routes[0].Reconnects > reconnects })
			if tc.dead {
				gone := within(t, 6*time.Second, "失效通道被放弃", func() bool {
					now := w.slots()
					for c := range before {
						if _, held := now[c]; held {
							return false
						}
					}
					return true
				})
				// Not one of them heard the ping that came with the new
				// registration, so they go together a moment after it and
				// not at the end of the "late" interval, which is 1 s here.
				if gone > 800*time.Millisecond {
					t.Fatalf("监测连接重新建立后 %v 才放弃全部失效的通道，应远小于迟到界线 1s", gone.Round(time.Millisecond))
				}
				took := gone + within(t, 6*time.Second, "失效通道被替换", func() bool { return len(w.slots()) == 4 && w.full() })
				t.Logf("重连后 %v 放弃失效通道，%v 全部换新（心跳 30s，迟到界线 1s）", gone.Round(time.Millisecond), took.Round(time.Millisecond))
				return
			}
			survived := func() bool {
				now, asked := w.slots(), true
				for c := range before {
					at, held := now[c]
					if !held {
						t.Fatal("健康的空闲通道被误判失效")
					}
					asked = asked && at > mark
				}
				return asked
			}
			within(t, 5*time.Second, "重新注册后每条通道都被复核", survived)
			deliver()
			within(t, 5*time.Second, "滞留的应答全部被中继接受", w.settled)
			survived()
			out := w.hammer(200*time.Millisecond, 10*time.Millisecond)
			if n, first := failures(out); n != 0 {
				t.Fatalf("重连后有 %d 个请求失败，首个：%v", n, first)
			}
			w.audit(t, out)
		})
	}
}

// After a new registration, slots that have not heard the relay since are in
// doubt. When most of them are still silent a moment later, lost packets do
// not explain it, and the silent ones are given up after a fraction of the
// "late" interval. A slot that heard its ping does not speak for them: as a
// rule it was dialled anew shortly before. It used to, and then every dead
// slot stayed for the whole interval. When the silent ones are the fewer, or
// as many, each keeps the interval, which is what a lost packet needs.
func TestSilentSlotsAreGivenUpTogether(t *testing.T) {
	const late = 800 * time.Millisecond
	l := setup(t, 8)
	for _, tc := range []struct {
		silent, heard int
		early         bool
	}{
		{3, 0, true}, {5, 3, true}, {1, 1, false}, {3, 5, false},
	} {
		g := NewEngine(loadTest(t, l.path("device")))
		g.relaySpeaks(true)
		rt := g.ByRoute["orca"]
		rt.late.Store(int64(late))
		rt.hailed = g.now()
		type end struct {
			heard bool
			took  time.Duration
		}
		ended := make(chan end, tc.silent+tc.heard)
		var slots []net.Conn
		begin := time.Now()
		for i := range tc.silent + tc.heard {
			near, far := net.Pipe()
			defer near.Close()
			defer far.Close()
			slots = append(slots, near)
			rt.Mu.Lock()
			rt.holding[near] = rt.hailed - int64(time.Second) // welcomed before the registration
			rt.Mu.Unlock()
			go func() {
				_, _ = near.Read(make([]byte, 1))
				ended <- end{i >= tc.silent, time.Since(begin)}
			}()
		}
		rt.distrust()
		// What hold does when a ping arrives.
		for _, c := range slots[tc.silent:] {
			rt.Mu.Lock()
			rt.holding[c] = g.now()
			c.SetReadDeadline(time.Now().Add(time.Minute))
			rt.Mu.Unlock()
		}
		for range tc.silent {
			select {
			case e := <-ended:
				took := e.took.Round(time.Millisecond)
				switch {
				case e.heard:
					t.Errorf("%d 条没有回音、%d 条等到了复核：等到了的通道在 %v 后被放弃", tc.silent, tc.heard, took)
				case tc.early && e.took > late/2:
					t.Errorf("%d 条没有回音、%d 条等到了复核：没有回音的占多数，却过了 %v 才放弃，迟到界线是 %v", tc.silent, tc.heard, took, late)
				case !tc.early && e.took < late*9/10:
					t.Errorf("%d 条没有回音、%d 条等到了复核：没有回音的不占多数，却只等了 %v 就被放弃，迟到界线是 %v", tc.silent, tc.heard, took, late)
				}
			case <-time.After(5 * late):
				t.Fatalf("%d 条没有回音、%d 条等到了复核：没有回音的通道一直没有被放弃", tc.silent, tc.heard)
			}
		}
		select {
		case e := <-ended:
			t.Errorf("%d 条没有回音、%d 条等到了复核：等到了的通道在 %v 后被放弃", tc.silent, tc.heard, e.took.Round(time.Millisecond))
		case <-time.After(late / 2):
		}
		g.Stop(false)
	}
}

// A slot the relay welcomed after the device asked to register anew has heard
// the relay since then. It has no ping to prove itself with: the round went
// out before it joined the pool. It used to count as silent, so a slot that
// was dialled at the same time as the presence connection could be given up
// in full health, and the relay verified its whole pool once more for it. A
// slot welcomed before that moment is in doubt, as it always was.
func TestSlotWelcomedSinceRegistrationIsKept(t *testing.T) {
	// Wide enough for a loaded machine: the slot in doubt goes after an eighth
	// of this and has half of it to be gone.
	const late = 800 * time.Millisecond
	// The relay must send no ping of its own while this runs.
	w := stage(t, func(_ string, c *Config) { c.Heartbeat, c.Pong = 7*24*time.Hour, time.Minute })
	w.device.Close()
	w.device = nil
	within(t, 5*time.Second, "设备离线", w.gone)
	// The slot in doubt goes first: once it is closed the relay pings what is
	// left, and that would speak for it.
	for _, since := range []bool{false, true} {
		g := NewEngine(loadTest(t, w.path("device")))
		rt := g.ByRoute["orca"]
		rt.late.Store(int64(late))
		if since {
			rt.hailed = g.now()
		}
		c, e := g.connect(rt, wire.RoleWorker)
		must(t, e)
		Timeout(c, 5*time.Second)
		if b, e := One(c); e != nil || b != wire.CtlReady {
			t.Fatalf("设备通道入池：期望 %q，得到 %q（%v）", byte(wire.CtlReady), b, e)
		}
		ended := make(chan time.Time, 1)
		go func() {
			_, _ = g.hold(rt, c)
			ended <- time.Now()
		}()
		within(t, 2*time.Second, "通道进入空闲池", func() bool {
			rt.Mu.Lock()
			defer rt.Mu.Unlock()
			return len(rt.holding) == 1
		})
		if !since {
			time.Sleep(5 * time.Millisecond)
			rt.hailed = g.now()
		}
		begin := time.Now()
		rt.distrust()
		select {
		case at := <-ended:
			if took := at.Sub(begin).Round(time.Millisecond); since {
				t.Errorf("中继在重新登记之后才接纳的通道，%v 后被当成没有回音而放弃", took)
			} else if took > late/2 {
				t.Errorf("重新登记之前接纳、之后没有回音的通道过了 %v 才被放弃，迟到界线是 %v", took, late)
			}
		case <-time.After(2 * late):
			if !since {
				t.Errorf("重新登记之前接纳、之后没有回音的通道没有被放弃")
			}
		}
		c.Close()
		g.Stop(false)
	}
}

// A connection that registers while the pool is being re-verified is in doubt
// but was not in the pool to be pinged. It must be pinged as it joins, not at
// its own first beat, which may be a whole heartbeat away. The test puts the
// moment of doubt slightly ahead so that it falls into that gap every time.
func TestJoiningDuringReverifyIsPinged(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat = 10 * time.Minute })

	w.device.Close()
	w.device = nil
	within(t, 5*time.Second, "设备离线", w.gone)
	g := NewEngine(loadTest(t, w.path("device")))
	defer g.Stop(false)
	rt := w.relay.current.ByRoute["orca"]
	rt.Mu.Lock()
	rt.suspect = w.relay.current.now() + int64(time.Minute)
	rt.Mu.Unlock()
	c, e := g.connect(g.ByRoute["orca"], wire.RoleWorker)
	must(t, e)
	defer c.Close()
	Timeout(c, 5*time.Second)
	for _, want := range []byte{wire.CtlReady, wire.CtlPing} {
		if b, e := One(c); e != nil || b != want {
			t.Fatalf("设备通道入池：期望 %q，得到 %q（%v）", want, b, e)
		}
	}

	a := NewEngine(loadTest(t, w.path("access")))
	defer a.Stop(false)
	at := a.ByRoute["orca"]
	c = a.register(at, wire.RoleStandby)
	at.Mu.Lock()
	at.doubt = a.now() + int64(time.Minute)
	at.Mu.Unlock()
	sb := &standby{g: a, t: at, c: c, result: make(chan byte, 1)}
	a.wg.Go(func() { sb.serve() })
	// An answer shows as a heartbeat taken. How long the round trip was says
	// nothing here, and over a path this short a clock that moves in steps
	// reads it as no time at all.
	within(t, 5*time.Second, "预热连接入池时被复核", func() bool { return !at.Snapshot().Beat.IsZero() })
}

// While the relay is unreachable a device makes one attempt per backoff
// interval, not one per slot, and the whole pool is back right after the
// first attempt that succeeds.
func TestOutageCostsOneDialPerInterval(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.RetryMin, c.RetryMax = 100*time.Millisecond, 400*time.Millisecond })
	w.relay.Close()
	w.relay = nil
	time.Sleep(300 * time.Millisecond)
	before := w.dev.dials.Load()
	time.Sleep(3 * time.Second)
	dials := w.dev.dials.Load() - before
	// The proxy in front of the relay accepts and then closes: no answer. In
	// the first seconds of an outage one prober rests 100 to 200 ms between
	// such attempts, which makes 15 to 30 of them in 3 s. Five connections
	// each on their own schedule would make five times that, and a slot
	// dialling beside every attempt twice.
	if dials > 31 {
		t.Fatalf("中继不可达的 3 秒内设备拨号 %d 次，应只有单个探测者", dials)
	}
	t.Logf("中继不可达的 3 秒内设备共拨号 %d 次（1 条监测 + 4 条通道）", dials)
	w.relay = launch(t, w.path("relay"))
	back := within(t, 2*time.Second, "中继恢复后通道池恢复", w.full)
	t.Logf("中继恢复后 %v 通道池恢复（retry_max 400ms）", back.Round(time.Millisecond))
}

// An address that comes or goes beside the way to the relay changes nothing
// of what is held: a machine that runs containers gets and loses such
// addresses every few seconds, and registering anew each time would show the
// device as gone and back again, over and over, for nothing. When the way
// itself has changed, what is held is given up as before, although its own
// address is still there.
func TestAddressBesideTheWayChangesNothing(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat = 30 * time.Second })
	c, e := net.DialTimeout("tcp", w.Local, 2*time.Second)
	must(t, e)
	defer c.Close()
	_, e = c.Write([]byte("request-held"))
	must(t, e)
	within(t, 2*time.Second, "流建立", func() bool { return w.status().Active == 1 })
	within(t, 5*time.Second, "通道池就绪", func() bool { return w.status().Spare >= 3 })
	here := func(more ...string) *func() ([]net.Addr, error) {
		list := []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)}}
		for _, ip := range more {
			list = append(list, &net.IPNet{IP: net.ParseIP(ip), Mask: net.CIDRMask(16, 32)})
		}
		f := func() ([]net.Addr, error) { return list, nil }
		return &f
	}
	defer addressSource.Store(nil)
	defer routeSource.Store(nil)
	registered := func() int64 { return w.relay.Journal.Count("device_online") }
	lost := func() int64 {
		return w.relay.Journal.Count("monitor_lost") + w.device.Journal.Count("monitor_lost") + w.access.Journal.Count("monitor_lost")
	}
	// What the machine has when the test begins is not what it is told to
	// have from here on, so the first look is a change as well.
	before, slots := registered(), w.slots()
	for round, more := range [][]string{{"172.18.0.1"}, {"172.18.0.1", "172.19.0.1"}, {}, {"10.99.0.1"}} {
		seen := w.device.Journal.Count("network_beside") + w.access.Journal.Count("network_beside")
		addressSource.Store(here(more...))
		within(t, 5*time.Second, "两端都看到了地址变化", func() bool {
			return w.device.Journal.Count("network_beside")+w.access.Journal.Count("network_beside") >= seen+2
		})
		if n := w.device.Journal.Count("network_changed") + w.access.Journal.Count("network_changed"); n != 0 {
			t.Fatalf("第 %d 次：与中继无关的地址变化被当成了换网络，%d 次", round, n)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := registered(); n != before || lost() != 0 {
		t.Fatalf("与中继无关的地址来去之后，设备重新登记了 %d 次，监测连接断了 %d 次", n-before, lost())
	}
	for conn := range slots {
		if _, still := w.slots()[conn]; !still {
			t.Fatal("与中继无关的地址来去之后，空闲通道被换掉了")
		}
	}
	if _, e = c.Write([]byte("request-still")); e != nil {
		t.Fatalf("进行中的流断了：%v", e)
	}
	out := w.hammer(500*time.Millisecond, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("地址变化之后有 %d 个请求失败，首个：%v", n, first)
	}

	// The way to the relay now leaves from elsewhere: a VPN took it over.
	elsewhere := func(*net.TCPAddr) net.IP { return net.ParseIP("10.8.0.2") }
	routeSource.Store(&elsewhere)
	addressSource.Store(here("10.8.0.2"))
	within(t, 5*time.Second, "两端都按换了网络处理", func() bool {
		return w.device.Journal.Count("network_changed") > 0 && w.access.Journal.Count("network_changed") > 0
	})
	within(t, 5*time.Second, "设备重新登记", func() bool { return registered() > before })
	routeSource.Store(nil)
	within(t, 5*time.Second, "之后恢复", w.full)
	w.audit(t, out)
}

// A machine that changes networks loses the local address its connections are
// bound to. Those connections can never carry another byte, so they are
// closed at once: the client sees the end of its stream immediately instead
// of discovering it by timeout, and new requests go through on new ones.
func TestAddressChangeEndsStrandedStreams(t *testing.T) {
	w := stage(t, func(_ string, c *Config) { c.Heartbeat = 30 * time.Second })
	c, e := net.DialTimeout("tcp", w.Local, 2*time.Second)
	must(t, e)
	defer c.Close()
	_, e = c.Write([]byte("request-roaming"))
	must(t, e)
	within(t, 2*time.Second, "流建立", func() bool { return w.status().Active == 1 })
	elsewhere := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.7"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	addressSource.Store(&elsewhere)
	defer addressSource.Store(nil)
	begin := time.Now()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, e = c.Read(make([]byte, 1)); e == nil || isTimeout(e) {
		t.Fatalf("源地址失效后本机连接没有被立即关闭：%v", e)
	}
	t.Logf("本机地址变化后 %v 关闭了滞留的连接（心跳 30s）", time.Since(begin).Round(time.Millisecond))
	// Each process looks at its addresses on its own one-second tick. Until both
	// have noticed, the other one may still cut a stream, and rightly so.
	within(t, 5*time.Second, "两端都已处理网络切换", func() bool {
		return w.device.Journal.Count("network_changed") > 0 && w.access.Journal.Count("network_changed") > 0
	})
	out := w.hammer(time.Second, 5*time.Millisecond)
	if n, first := failures(out); n != 0 {
		t.Fatalf("网络切换后有 %d 个请求失败，首个：%v", n, first)
	}
	addressSource.Store(nil)
	within(t, 5*time.Second, "网络切换后恢复", w.full)
	w.audit(t, out)
}
