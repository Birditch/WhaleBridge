package tunnel

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// kernel stands in for what the system reports about a peer, and records
// which connections were hurried and calmed. It must be set up before the
// roles start, so that nothing of theirs is running when the hooks change.
type kernel struct {
	mu              sync.Mutex
	says            map[net.Conn]func() (pulse, bool)
	hurried, calmed map[net.Conn]int
}

func fakeKernel(t *testing.T, after, step time.Duration) *kernel {
	t.Helper()
	k := &kernel{says: map[net.Conn]func() (pulse, bool){}, hurried: map[net.Conn]int{}, calmed: map[net.Conn]int{}}
	feels, hurries, calms, a, s := feel, hurry, calm, reviewAfter, reviewStep
	t.Cleanup(func() { feel, hurry, calm, reviewAfter, reviewStep = feels, hurries, calms, a, s })
	reviewAfter, reviewStep = after, step
	feel = func(c net.Conn) (pulse, bool) {
		k.mu.Lock()
		f := k.says[c]
		k.mu.Unlock()
		if f == nil {
			return pulse{}, true // heard from this very moment
		}
		return f()
	}
	hurry = func(c net.Conn, _ time.Duration) { k.count(k.hurried, c) }
	calm = func(c net.Conn, _ time.Duration) { k.count(k.calmed, c) }
	return k
}

func (k *kernel) count(m map[net.Conn]int, c net.Conn) {
	k.mu.Lock()
	m[c]++
	k.mu.Unlock()
}

func (k *kernel) say(c net.Conn, f func() (pulse, bool)) {
	k.mu.Lock()
	k.says[c] = f
	k.mu.Unlock()
}

func (k *kernel) seen(m map[net.Conn]int, c net.Conn) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return m[c]
}

// typist opens a stream through the access port and proves that it carries
// data, as a terminal that stays open does.
func typist(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, e := net.DialTimeout("tcp", addr, 2*time.Second)
	must(t, e)
	t.Cleanup(func() { c.Close() })
	must(t, echoes(c))
	return c
}

func echoes(c net.Conn) error {
	c.SetDeadline(time.Now().Add(2 * time.Second))
	defer c.SetDeadline(time.Time{})
	if _, e := c.Write([]byte("k")); e != nil {
		return e
	}
	var b [1]byte
	_, e := io.ReadFull(c, b[:])
	return e
}

// remain counts the connections that still echo, once no more than want do. A
// stream is called ended a moment before its connections are closed, see
// session.abort, and a byte sent in between still comes back. On a machine
// that is busy the moment is long enough for a test to get there first.
func remain(want int, conns ...net.Conn) (n int) {
	n = stillEchoing(conns...)
	for until := time.Now().Add(2 * time.Second); n > want && time.Now().Before(until); n = stillEchoing(conns...) {
		time.Sleep(5 * time.Millisecond)
	}
	return n
}

func stillEchoing(conns ...net.Conn) (n int) {
	for _, c := range conns {
		if echoes(c) == nil {
			n++
		}
	}
	return n
}

func ended(t *testing.T, s *session) time.Time {
	t.Helper()
	select {
	case <-s.done:
		return time.Now()
	case <-time.After(5 * time.Second):
		t.Fatal("连接没有被断开")
		return time.Time{}
	}
}

func TestStrandedNeedsUnansweredDataResendsAndSilence(t *testing.T) {
	gone := pulse{silent: 30 * time.Second, owed: true, resent: 5}
	if !gone.stranded(30*time.Second, 5) {
		t.Fatal("数据重发 5 次、30 秒没有任何应答，没有被判为失联")
	}
	for name, p := range map[string]pulse{
		"对方只是暂停读取：没有未确认的数据": {silent: time.Hour, resent: 9},
		"刚写出去：内核还没有重发够次数":   {silent: time.Hour, owed: true, resent: 4},
		"对方不久前还有应答":         {silent: 29 * time.Second, owed: true, resent: 9},
	} {
		if p.stranded(30*time.Second, 5) {
			t.Errorf("%s，却被判为失联", name)
		}
	}
}

// A stream whose peer has not been heard from for the whole keep-alive budget
// while its data was resent in vain is ended, at whichever end that is. The
// others are left alone.
func TestSweepEndsStreamsWhosePeerWentSilent(t *testing.T) {
	k := fakeKernel(t, reviewAfter, reviewStep)
	l := setup(t, 8)
	one, two := typist(t, l.Local), typist(t, l.Local)
	g := l.relay.Engine()
	tn := g.ByRoute["orca"]
	eventually(t, func() bool { return len(tn.under()) == 2 })

	g.sweep()
	if n := stillEchoing(one, two); n != 2 {
		t.Fatalf("两端都在应答，却只剩 %d 条连接能用", n)
	}
	gone := func() (pulse, bool) { return pulse{silent: g.KeepAlive, owed: true, resent: strandTries}, true }
	victim := tn.under()[0]
	k.say(victim.a, func() (pulse, bool) {
		return pulse{silent: g.KeepAlive - time.Second, owed: true, resent: strandTries}, true
	})
	g.sweep()
	if victim.over() {
		t.Fatal("对端的沉默还没有满 keepalive 时长，连接就被断开了")
	}
	k.say(victim.a, gone)
	g.sweep()
	ended(t, victim)
	if n := remain(1, one, two); n != 1 {
		t.Fatalf("设备一侧失联的那条连接断开之后，应当还剩 1 条能用，实际 %d 条", n)
	}
	eventually(t, func() bool { return l.relay.Journal.Count("stream_stranded") == 1 })
	if s := l.status(); s.ErrorCode != "stream_stranded" {
		t.Fatalf("状态里没有记下原因：%q %q", s.ErrorCode, s.LastError)
	}
	eventually(t, func() bool { return len(tn.under()) == 1 })

	rest := tn.under()[0]
	k.say(rest.b, gone)
	g.sweep()
	ended(t, rest)
	if n := remain(0, one, two); n != 0 {
		t.Fatalf("访问一侧失联的连接没有被断开，还有 %d 条能用", n)
	}
	eventually(t, func() bool { return l.relay.Journal.Count("stream_stranded") == 2 && len(tn.under()) == 0 })
}

// After a device has registered anew, a stream from before is ended when its
// data stays unanswered, and no sooner than it was given. One that is heard
// from keeps running, and so does one the system tells nothing about.
func TestReviewEndsStreamsThatStayUnanswered(t *testing.T) {
	const after = 300 * time.Millisecond
	k := fakeKernel(t, after, 20*time.Millisecond)
	l := setup(t, 8)
	conns := []net.Conn{typist(t, l.Local), typist(t, l.Local), typist(t, l.Local), typist(t, l.Local)}
	g := l.relay.Engine()
	tn := g.ByRoute["orca"]
	eventually(t, func() bool { return len(tn.under()) == len(conns) })
	all := tn.under()
	dead, late, mute, well := all[0], all[1], all[2], all[3]

	begun := time.Now()
	unanswered := func(resent uint8) (pulse, bool) {
		return pulse{silent: time.Minute + time.Since(begun), owed: true, resent: resent}, true
	}
	k.say(dead.a, func() (pulse, bool) { return unanswered(reviewTries) })
	// Written to shortly before the time was up: the kernel has resent it
	// once by then, and a second time a little later.
	k.say(late.a, func() (pulse, bool) {
		if time.Since(begun) < after*3/2 {
			return unanswered(reviewTries - 1)
		}
		return unanswered(reviewTries)
	})
	k.say(mute.a, func() (pulse, bool) { return pulse{}, false })
	g.review(tn)

	if took := ended(t, dead).Sub(begun); took < after {
		t.Fatalf("只过了 %v 就断开了，约定的是 %v", took, after)
	}
	if took := ended(t, late).Sub(begun); took < after*3/2 {
		t.Fatalf("内核只重发过一次的连接在 %v 就被断开了", took)
	}
	eventually(t, func() bool { return k.seen(k.calmed, mute.a) == 1 })
	if took := time.Since(begun); took < 2*after {
		t.Fatalf("系统说不出状态的连接只被加急了 %v", took)
	}
	for _, s := range all {
		if n := k.seen(k.hurried, s.a); n != 1 {
			t.Fatalf("每条连接应当被加急一次，有一条是 %d 次", n)
		}
	}
	if a, b, c, d := k.seen(k.calmed, well.a), k.seen(k.calmed, mute.a), k.seen(k.calmed, dead.a), k.seen(k.calmed, late.a); a != 1 || b != 1 || c != 0 || d != 0 {
		t.Fatalf("恢复平常耐心的次数不对：应答的 %d、未知的 %d、失联的 %d 和 %d", a, b, c, d)
	}
	if well.over() || mute.over() {
		t.Fatal("没有失联的连接被断开了")
	}
	if n := remain(2, conns...); n != 2 {
		t.Fatalf("应当还剩 2 条连接能用，实际 %d 条", n)
	}
	eventually(t, func() bool { return l.relay.Journal.Count("stream_stranded") == 2 })
}

// The relay starts that review by itself when the device comes in on a new
// monitor connection, and a second registration takes the first review over.
func TestRelayReviewsStreamsWhenTheDeviceRegistersAnew(t *testing.T) {
	// Long enough for the second registration to arrive well before the
	// first review would have run out by itself.
	const after, step = 2 * time.Second, 20 * time.Millisecond
	k := fakeKernel(t, after, step)
	l := setup(t, 8)
	c := typist(t, l.Local)
	g := l.relay.Engine()
	tn := g.ByRoute["orca"]
	eventually(t, func() bool { return len(tn.under()) == 1 })
	s := tn.under()[0]
	if n := k.seen(k.hurried, s.a); n != 0 {
		t.Fatalf("设备没有重新登记，连接却被加急了 %d 次", n)
	}
	// Nothing is heard from the device on this stream for now.
	var silent sync.Mutex
	quiet := true
	k.say(s.a, func() (pulse, bool) {
		silent.Lock()
		defer silent.Unlock()
		if quiet {
			return pulse{silent: time.Hour}, true
		}
		return pulse{}, true
	})
	reconnect := func(want int) {
		t.Helper()
		tn.Mu.Lock()
		m := tn.monitor
		tn.Mu.Unlock()
		if m == nil {
			t.Fatal("设备不在线")
		}
		m.raw.Close()
		eventually(t, func() bool { return k.seen(k.hurried, s.a) == want })
	}
	reconnect(1)
	reconnect(2)
	silent.Lock()
	quiet = false
	silent.Unlock()
	eventually(t, func() bool { return k.seen(k.calmed, s.a) >= 1 })
	time.Sleep(10 * step) // a review that had not stepped aside would have calmed it as well by now
	if n := k.seen(k.calmed, s.a); n != 1 {
		t.Fatalf("两次登记只应当留下一次复核，连接却被恢复了 %d 次", n)
	}
	if s.over() || echoes(c) != nil {
		t.Fatal("设备重新登记之后，仍在应答的连接被断开了")
	}
	if n := l.relay.Journal.Count("stream_stranded"); n != 0 {
		t.Fatalf("记下了 %d 次失联", n)
	}
}

// An access side does the same with its own streams when it had to reach the
// relay anew: the one that answers keeps running, the one whose data stays
// unanswered is ended, and the application behind it can connect again.
func TestAccessReviewsStreamsWhenItReachesTheRelayAnew(t *testing.T) {
	const after = 300 * time.Millisecond
	k := fakeKernel(t, after, 20*time.Millisecond)
	l := setup(t, 8)
	conns := []net.Conn{typist(t, l.Local), typist(t, l.Local)}
	g := l.access.Engine()
	tn := g.ByRoute["orca"]
	eventually(t, func() bool { return len(tn.under()) == len(conns) })
	// Which stream serves the first application connection.
	var dead, well *session
	for _, s := range tn.under() {
		if s.b.RemoteAddr().String() == conns[0].LocalAddr().String() {
			dead = s
		} else {
			well = s
		}
	}
	if dead == nil || well == nil {
		t.Fatal("没有找到两条连接各自的流")
	}
	if n := k.seen(k.hurried, dead.a) + k.seen(k.hurried, well.a); n != 0 {
		t.Fatalf("在线连接没有重建，流却被加急了 %d 次", n)
	}
	// The presence connection is there before it is dropped. One that came
	// only afterwards would be the first, which is not reaching the relay
	// anew, and nothing would be reviewed.
	eventually(t, func() bool {
		tn.Mu.Lock()
		defer tn.Mu.Unlock()
		return tn.link != nil
	})
	begun := time.Now()
	k.say(dead.a, func() (pulse, bool) {
		return pulse{silent: time.Minute + time.Since(begun), owed: true, resent: reviewTries}, true
	})
	tn.relink()

	if took := ended(t, dead).Sub(begun); took < after {
		t.Fatalf("只过了 %v 就断开了，约定的是 %v", took, after)
	}
	eventually(t, func() bool { return k.seen(k.calmed, well.a) == 1 })
	if a, b := k.seen(k.hurried, dead.a), k.seen(k.hurried, well.a); a != 1 || b != 1 {
		t.Fatalf("每条流应当被加急一次，实际 %d 和 %d 次", a, b)
	}
	if well.over() || echoes(conns[1]) != nil {
		t.Fatal("仍在应答的流被断开了")
	}
	if remain(0, conns[0]) != 0 {
		t.Fatal("失联的流没有断开，本机的连接还开着")
	}
	eventually(t, func() bool { return l.access.Journal.Count("stream_stranded") == 1 })
	// The application reconnects and is served on a fresh stream.
	if e := echoes(typist(t, l.Local)); e != nil {
		t.Fatalf("断开之后重新连接失败：%v", e)
	}
}
