package power

import (
	"strings"
	"testing"
	"time"
)

// stage stands in for the system: it counts what is held and says how the
// pretend computer is powered.
type stage struct {
	held  map[string]int
	state State
	looks int
}

func newStage(t *testing.T, s State) *stage {
	c := &stage{held: map[string]int{}, state: s}
	oldHold, oldNow := Hold, Now
	t.Cleanup(func() { Hold, Now = oldHold, oldNow })
	Hold = func(kind string) (func(), bool) {
		c.held[kind]++
		return func() { c.held[kind]-- }, true
	}
	Now = func() State { c.looks++; return c.state }
	return c
}

func (c *stage) holds(t *testing.T, when string, mains, idle int) {
	t.Helper()
	if c.held[Mains] != mains || c.held[Idle] != idle {
		t.Fatalf("%s：应当保持 -s %d 个、-i %d 个，实际 %v", when, mains, idle, c.held)
	}
}

var (
	onMains   = State{Known: true}
	onBattery = State{Known: true, Battery: true}
	inTheBag  = State{Known: true, Battery: true, Shut: true}
	nearEmpty = State{Known: true, Battery: true, Low: true}
)

// A laptop on its battery with its lid closed is free to sleep, whoever is
// connected and whatever was held a moment ago.
func TestNothingIsHeldOnBatteryWithTheLidClosed(t *testing.T) {
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	step := func(v *Vigil, busy bool) string {
		at = at.Add(3 * time.Second)
		return v.Keep(at, false, busy, false)
	}
	for _, on := range []string{Mains, Idle} {
		// Closed from the start: nothing is ever asked for.
		c := newStage(t, inTheBag)
		v := &Vigil{On: on}
		for range 20 {
			step(v, true)
		}
		c.holds(t, "用电池、合着盖子、有人连接", 0, 0)

		// Open with somebody connected, then closed. The computer goes to
		// sleep at once and the loop stands still. When it next runs, which
		// is in one of the system's own short wakes, it lets go before
		// anything else, and takes nothing up while the lid stays closed.
		c.state = onBattery
		step(v, true)
		c.holds(t, "用电池、开着盖子、有人连接", 0, 1)
		c.state = inTheBag
		at = at.Add(40 * time.Minute)
		note := v.Keep(at, false, true, false)
		c.holds(t, "合盖睡眠之后第一次醒来", 0, 0)
		if !strings.Contains(note, "合上了盖子") {
			t.Fatalf("放手的原因应当写进日志：%q", note)
		}
		for range 20 {
			if note := step(v, true); note != "" {
				t.Fatalf("同一件事不应当反复写进日志：%q", note)
			}
		}
		c.holds(t, "合着盖子时一直有人连接", 0, 0)

		// The lid is closed and the computer does not go to sleep, because
		// something else keeps it up: it is let go of within seconds all
		// the same.
		c.state = onBattery
		at = at.Add(time.Hour)
		v.Keep(at, false, true, false)
		c.holds(t, "重新打开盖子、有人连接", 0, 1)
		c.state = inTheBag
		for range 4 { // twelve seconds
			step(v, true)
		}
		c.holds(t, "合上盖子十几秒之后", 0, 0)

		// Unplugged with the lid closed: what was held for mains power goes.
		c.state = onMains
		at = at.Add(time.Hour)
		v.Keep(at, false, true, false)
		if c.held[on] != 1 {
			t.Fatalf("接着电源时应当保持 %s：%v", on, c.held)
		}
		c.state = inTheBag
		for range 11 { // a little over half a minute
			step(v, true)
		}
		c.holds(t, "合着盖子拔掉电源半分钟之后", 0, 0)
		v.Rest()
	}
}

// On battery the computer is kept awake for somebody who is connected, and
// for nobody else; not on a battery that is nearly empty.
func TestBatteryIsSpentOnlyOnSomebodyConnected(t *testing.T) {
	c := newStage(t, onBattery)
	v := &Vigil{On: Mains}
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	v.Keep(at, false, false, false)
	c.holds(t, "用电池、没有人连接", 0, 0)
	v.Keep(at.Add(3*time.Second), false, true, false)
	v.Keep(at.Add(6*time.Second), false, true, false)
	c.holds(t, "用电池、有人连接", 0, 1)
	// Nobody for a while: let go.
	v.Keep(at.Add(9*time.Second), false, false, false)
	c.holds(t, "刚刚没有人连接", 0, 1)
	v.Keep(at.Add(90*time.Second), false, false, true)
	c.holds(t, "有一阵没有人连接", 0, 0)
	// The battery runs low under somebody who is connected.
	v.Keep(at.Add(93*time.Second), false, true, false)
	c.holds(t, "又有人连接", 0, 1)
	c.state = nearEmpty
	note := v.Keep(at.Add(10*time.Minute), false, true, false)
	c.holds(t, "电量不足", 0, 0)
	if !strings.Contains(note, "电量不足") {
		t.Fatalf("放手的原因应当写进日志：%q", note)
	}
	// Back on mains power the computer is held as before.
	c.state = onMains
	v.Keep(at.Add(20*time.Minute), false, false, false)
	c.holds(t, "重新接上电源", 1, 0)
	v.Keep(at.Add(20*time.Minute+3*time.Second), false, true, false)
	c.holds(t, "接着电源时有人连接", 1, 0)
}

// The owner allowing sleep lets go of everything at once, and the system is
// not even asked how the computer is powered.
func TestAllowingSleepHoldsNothing(t *testing.T) {
	c := newStage(t, onMains)
	v := &Vigil{On: Mains}
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	v.Keep(at, false, true, false)
	c.holds(t, "不允许睡眠", 1, 0)
	looks := c.looks
	v.Keep(at.Add(3*time.Second), true, true, false)
	c.holds(t, "允许睡眠", 0, 0)
	if mains, awake := v.Holding(); mains || awake || c.looks != looks {
		t.Fatalf("允许睡眠之后不应当再保持什么，也不用再看电源：%v %v %d→%d", mains, awake, looks, c.looks)
	}
	// And taken up again when it is no longer allowed.
	v.Keep(at.Add(6*time.Second), false, false, false)
	c.holds(t, "又不允许睡眠", 1, 0)
}

// Where the system does not say how the computer is powered, only what the
// system itself confines to mains power is asked for.
func TestUnknownPowerAsksOnlyForWhatTheSystemConfines(t *testing.T) {
	c := newStage(t, State{})
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	service := &Vigil{On: Mains}
	service.Keep(at, false, true, false)
	c.holds(t, "后台服务不知道电源的情况", 1, 0)
	service.Rest()
	byHand := &Vigil{On: Idle}
	byHand.Keep(at, false, true, false)
	c.holds(t, "手工运行的设备不知道电源的情况", 0, 0)
}

// The system is asked how the computer is powered now and then, not with
// every turn of the loop.
func TestPowerIsLookedAtSparingly(t *testing.T) {
	c := newStage(t, onMains)
	v := &Vigil{On: Mains}
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	for i := range 100 { // five minutes of a loop that turns every three seconds
		v.Keep(at.Add(time.Duration(i)*3*time.Second), false, false, false)
	}
	if c.looks < 8 || c.looks > 12 {
		t.Fatalf("五分钟里应当看十次左右电源，实际 %d 次", c.looks)
	}
	// A clock that is set back does not leave the computer unlooked-at until
	// the old time comes round again.
	looks := c.looks
	if v.Keep(at.Add(-24*time.Hour), false, false, false); c.looks != looks+1 {
		t.Fatalf("时钟被拨回去之后应当马上再看一次电源：%d→%d", looks, c.looks)
	}
}
