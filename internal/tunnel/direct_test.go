package tunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/datagram"
	"whalebridge/internal/direct"
	"whalebridge/internal/wire"
)

// direct turns the meetings on that the other tests of this package keep off.
func meeting(role string, c *Config) { c.Direct = "" }

func (l *lab) route(s *Service) *Tunnel { return s.Engine().ByRoute[l.Route] }

// directly waits until the access side has its direct connection.
func directly(t *testing.T, access *Tunnel) {
	t.Helper()
	within(t, 10*time.Second, "直连建立", func() bool { return access.Snapshot().DirectState == "up" && access.direct.Load() != nil })
}

func logged(s *Service, code string) bool {
	for _, ev := range s.Journal.Recent(512) {
		if ev.Code == code {
			return true
		}
	}
	return false
}

// A connection made while the two ends are connected directly does not touch
// the relay: it carries nothing and counts nothing. The ends count it, and
// say which part of what they carried went that way.
func TestConnectionsGoDirect(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access, device := l.route(l.access), l.route(l.device)
	directly(t, access)
	big := make([]byte, 2<<20)
	rand.Read(big)
	for _, payload := range [][]byte{[]byte("hello"), big, []byte("again")} {
		must(t, call(l.Local, payload))
	}
	st := l.status()
	if st.Streams != 0 || st.Up != 0 || st.Down != 0 || st.Active != 0 {
		t.Fatalf("中继不应当经手直连上的连接：%d 条流，上行 %d，下行 %d", st.Streams, st.Up, st.Down)
	}
	if st.Direct != 1 {
		t.Fatalf("中继应当记着这一次约见，记了 %d 次", st.Direct)
	}
	for name, side := range map[string]Status{"接入端": access.Snapshot(), "设备": device.Snapshot()} {
		if side.Streams != 3 || side.DirectUp < int64(len(big)) || side.DirectDown < int64(len(big)) || side.Up != side.DirectUp || side.Down != side.DirectDown {
			t.Fatalf("%s 应当数到 3 条直连上的流和它们的字节：%+v", name, side)
		}
		if side.Direct != 1 {
			t.Fatalf("%s 应当有 1 条直连，有 %d 条", name, side.Direct)
		}
	}
	if a := access.Snapshot(); !a.DirectNear || a.DirectRTTms <= 0 {
		t.Fatalf("本机上的直连应当算在同一个网络内，并且量得出往返时间：%+v", a)
	}
	for name, svc := range map[string]*Service{"接入端": l.access, "设备": l.device} {
		if !logged(svc, "direct_up") {
			t.Fatalf("%s的日志里应当有直连建立的记录", name)
		}
	}
	if !logged(l.relay, "meet") {
		t.Fatal("中继的日志里应当有安排直连的记录")
	}
	// The relay still has its slots, and the way through it still works for
	// whoever needs it: nothing of the pool was used up.
	eventually(t, l.ready)
}

// The first connection after the access side starts waits a moment for the
// meeting that is under way, rather than begin on the relay and stay there
// for as long as it lives.
func TestFirstConnectionWaitsForTheMeeting(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Wait = 20 * time.Second // the wait for a meeting is at most half of it
	})
	l.access.Close()
	// As long as the program waits, 1.2 s, is as long as a meeting takes on a
	// machine that is very busy. The wait is made long here: what is looked
	// at is that the connection waits and then goes directly, not how fast a
	// meeting is.
	cfg := loadTest(t, l.path("access"))
	cfg.DirectGrace = 10 * time.Second
	var e error
	within(t, 5*time.Second, "接入端重新启动", func() bool { l.access, e = Serve(cfg, false); return e == nil })
	began := time.Now()
	must(t, call(l.Local, []byte("first")))
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("接入端刚启动时的第一个连接应当等到直连再走，中继却经手了 %d 条流", st.Streams)
	}
	if took := time.Since(began); took >= cfg.DirectGrace {
		t.Fatalf("等直连不应当花 %s", took)
	}
}

// A meeting that is not worth waiting for holds nobody up, and one that is
// holds a connection only for as long as a meeting takes when all goes well.
func TestWaitForAMeetingIsBounded(t *testing.T) {
	l := setupWith(t, 16, nil) // the access side keeps no direct connection of its own here
	cfg := loadTest(t, l.path("access"))
	cfg.Direct, cfg.DirectGrace = "", 300*time.Millisecond
	g := NewEngine(cfg)
	defer g.Stop(false)
	rt := g.ByRoute[l.Route]
	ctx := context.Background()
	// Hope was set when the route was made: a first connection waits, but
	// only for the grace, however long it was willing to.
	began := time.Now()
	if rt.awaitDirect(ctx, time.Minute, false) != nil {
		t.Fatal("没有直连时不应当等出一条来")
	}
	if took := time.Since(began); took < 150*time.Millisecond || took > 2*time.Second {
		t.Fatalf("应当等大约 300ms，等了 %s", took)
	}
	// That meeting has taken longer than one does: the next connection does
	// not wait at all.
	began = time.Now()
	rt.awaitDirect(ctx, time.Minute, false)
	if took := time.Since(began); took > 100*time.Millisecond {
		t.Fatalf("约见超时之后不应当再等，等了 %s", took)
	}
	// One that failed outright wakes whoever waits.
	rt.hope()
	began = time.Now()
	go func() {
		time.Sleep(50 * time.Millisecond)
		rt.hopeUntil.Store(0)
		rt.announce()
	}()
	rt.awaitDirect(ctx, time.Minute, false)
	if took := time.Since(began); took > 250*time.Millisecond {
		t.Fatalf("约见失败应当立刻放行等待的连接，等了 %s", took)
	}
	// Told to go directly or not at all, it waits for as long as it is given.
	began = time.Now()
	rt.awaitDirect(ctx, 400*time.Millisecond, true)
	if took := time.Since(began); took < 300*time.Millisecond {
		t.Fatalf("只走直连时应当等满时限，只等了 %s", took)
	}
}

// Pausing the route in the console ends the direct connection as it ends
// everything else on the route, and the stream that ran on it with it.
func TestPauseReachesTheDirectConnection(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access, device := l.route(l.access), l.route(l.device)
	directly(t, access)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	_, e = c.Write([]byte("ping"))
	must(t, e)
	buf := make([]byte, 4)
	Timeout(c, 5*time.Second)
	_, e = io.ReadFull(c, buf)
	must(t, e)
	if l.status().Streams != 0 {
		t.Fatal("这条流应当在直连上")
	}
	rule := Rule{Key: "route/" + l.Route, Paused: true}
	if code := l.relay.management.edit(l.relay.current.Config, rule); code != 204 {
		t.Fatalf("暂停隧道：%d", code)
	}
	within(t, 5*time.Second, "直连随暂停结束", func() bool {
		return access.direct.Load() == nil && access.Snapshot().Direct == 0 && device.Snapshot().Direct == 0 && l.status().Direct == 0
	})
	Timeout(c, 5*time.Second)
	if _, e := c.Read(buf); e == nil {
		t.Fatal("暂停之后，直连上的流应当被切断")
	}
	if call(l.Local, []byte("paused")) == nil {
		t.Fatal("暂停之后不应当还能连上")
	}
	within(t, 5*time.Second, "接入端说明直连为什么没有了", func() bool { return access.Snapshot().DirectState == "waiting" })
	// Resumed, the route works at once through the relay, and directly again
	// without anybody asking: the access side is back at the relay, which is
	// when it asks for a meeting anew.
	rule.Paused, rule.Revision = false, 1
	if code := l.relay.management.edit(l.relay.current.Config, rule); code != 204 {
		t.Fatalf("恢复隧道：%d", code)
	}
	eventually(t, l.ready)
	eventually(t, func() bool { return call(l.Local, []byte("resumed")) == nil })
	directly(t, access)
}

// A relay that restarts takes the direct connections with it, as it takes
// the streams it carries. They are back once it is.
func TestRelayRestartEndsAndRestoresDirect(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access := l.route(l.access)
	directly(t, access)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	_, e = c.Write([]byte("x"))
	must(t, e)
	Timeout(c, 5*time.Second)
	_, e = io.ReadFull(c, make([]byte, 1))
	must(t, e)
	l.relay.Close()
	l.relay = nil
	within(t, 5*time.Second, "直连随中继结束", func() bool { return access.direct.Load() == nil })
	Timeout(c, 5*time.Second)
	if _, e := c.Read(make([]byte, 1)); e == nil {
		t.Fatal("中继停止之后，直连上的流应当被切断")
	}
	l.relay = launch(t, l.path("relay"))
	eventually(t, l.ready)
	directly(t, access)
	must(t, call(l.Local, []byte("back")))
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("直连恢复之后的连接不应当经过中继，经过了 %d 条", st.Streams)
	}
}

// Any of the three can say that it wants no meetings. The connections then
// go through the relay as they always did, and the access side says why.
func TestAnyEndCanDeclineMeetings(t *testing.T) {
	for _, off := range []string{"relay", "device", "access"} {
		t.Run(off, func(t *testing.T) {
			l := setupWith(t, 16, func(role string, c *Config) {
				if role != off {
					c.Direct = ""
				}
			})
			access := l.route(l.access)
			if off != "access" {
				within(t, 5*time.Second, "接入端得知没有直连", func() bool { return access.Snapshot().DirectState == "off" })
			}
			began := time.Now()
			must(t, call(l.Local, []byte("through the relay")))
			if st := l.status(); st.Streams != 1 || st.Direct != 0 {
				t.Fatalf("应当经中继：%d 条流，%d 次约见", st.Streams, st.Direct)
			}
			if took := time.Since(began); took > time.Second {
				t.Fatalf("没有直连可等，连接不应当被耽搁 %s", took)
			}
			if a := access.Snapshot(); a.Direct != 0 || a.DirectUp != 0 {
				t.Fatalf("接入端不应当有直连：%+v", a)
			}
			if got := l.relay.Engine().caps(); (off == "relay") != (len(got) == 0) {
				t.Fatalf("中继在问候里说的能力不对：%v", got)
			}
		})
	}
}

// An access side told to go directly or not at all sends nothing through the
// relay, whatever happens.
func TestOnlyDirect(t *testing.T) {
	// wait is how long a connection waits for the meeting before it is closed.
	only := func(wait time.Duration) func(string, *Config) {
		return func(role string, c *Config) {
			c.Direct = ""
			if role == "access" {
				c.Direct = "only"
				c.Wait = wait
			}
		}
	}
	t.Run("直连可用", func(t *testing.T) {
		// The connection comes before the meeting has come about and waits
		// for it: long enough for a machine that is busy.
		l := setupWith(t, 16, only(3*time.Second))
		must(t, call(l.Local, []byte("direct")))
		if st := l.status(); st.Streams != 0 {
			t.Fatalf("不应当经过中继，经过了 %d 条", st.Streams)
		}
	})
	t.Run("直连不可用", func(t *testing.T) {
		l := setupWith(t, 16, func(role string, c *Config) {
			only(600*time.Millisecond)(role, c)
			if role == "device" {
				c.Direct = "off"
			}
		})
		if call(l.Local, []byte("nowhere")) == nil {
			t.Fatal("没有直连时不应当连上")
		}
		if st := l.status(); st.Streams != 0 {
			t.Fatalf("不应当改走中继，却经过了 %d 条", st.Streams)
		}
		if !logged(l.access, "direct_only") {
			t.Fatal("接入端应当说明连接为什么被关闭")
		}
	})
	if (Config{Role: "device", Direct: "only"}).Meets() != true {
		t.Fatal("Meets 只看是不是 off")
	}
	l := setupWith(t, 16, nil)
	for _, role := range []string{"relay", "device"} {
		c := loadTest(t, l.path(role)).Config
		c.Direct = "only"
		if c.Validate() == nil {
			t.Fatalf("%s 不该能写 direct: only", role)
		}
	}
	c := loadTest(t, l.path("access")).Config
	c.Direct = "sometimes"
	if c.Validate() == nil {
		t.Fatal("direct 只该是 auto、off 或 only")
	}
}

// A device that does not say it heard a stream is on a path that may be
// gone. The connection goes through the relay instead, quickly and without
// the client seeing more than the delay. Here the path is not gone: the
// device stays silent and its end of the connection goes on acknowledging.
// That takes twice as many streams, one after the other, before the direct
// connection is given up.
func TestUnheardStreamFallsBackToTheRelay(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access := l.route(l.access)
	directly(t, access)
	must(t, call(l.Local, []byte("heard")))
	directDeaf.Store(true)
	defer directDeaf.Store(false)
	for i := 1; i <= 2*directStrikes; i++ {
		if i == 2*directStrikes && logged(l.access, "direct_down") {
			t.Fatalf("还在应答确认的直连不应当在第 %d 个连接之前被放弃", i)
		}
		began := time.Now()
		must(t, call(l.Local, []byte("unheard")))
		if took := time.Since(began); took > 2*time.Second {
			t.Fatalf("改走中继花了 %s", took)
		}
		if st := l.status(); st.Streams != int64(i) {
			t.Fatalf("第 %d 个没有应答的连接应当改走中继，中继经手了 %d 条", i, st.Streams)
		}
	}
	if !logged(l.access, "direct_unheard") {
		t.Fatal("接入端应当记下直连没有应答")
	}
	within(t, 5*time.Second, "一再没有应答的直连被放弃", func() bool { return logged(l.access, "direct_down") })
	directDeaf.Store(false)
	directly(t, access)
	must(t, call(l.Local, []byte("heard again")))
}

// Once the device has said that it heard, how long its target takes is the
// device's to say, and this end waits for it on the direct connection for as
// long as the path is alive: longer than its own limit for reaching a target,
// which need not be the device's.
func TestSlowTargetIsWaitedForOnTheDirectConnection(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct, c.Wait = "", 8*time.Second
		if role == "access" {
			c.Dial = 300 * time.Millisecond
		}
	})
	access := l.route(l.access)
	directly(t, access)
	must(t, call(l.Local, []byte("heard")))
	directSlow.Store(int64(2 * time.Second))
	defer directSlow.Store(0)
	began := time.Now()
	must(t, call(l.Local, []byte("slowly")))
	if took := time.Since(began); took < 1500*time.Millisecond || took > 6*time.Second {
		t.Fatalf("目标两秒才接通，这个连接用了 %s", took)
	}
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("路径还通着，应当在直连上等目标接通，中继却经手了 %d 条", st.Streams)
	}
	if logged(l.access, "direct_down") || logged(l.access, "direct_unheard") {
		t.Fatal("目标慢不算直连没有应答，直连也不应当被放弃")
	}
}

// A path that dies after the device has said that it heard is found out by
// what no longer comes back, not by a limit running out: the connection goes
// through the relay with time to spare.
func TestPathThatDiesAfterTheDeviceHeardIsFoundOut(t *testing.T) {
	var lossy atomic.Bool
	t.Cleanup(direct.Lossy(&lossy)) // in force until the lab below is closed
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct, c.Wait = "", 8*time.Second
	})
	access := l.route(l.access)
	directly(t, access)
	must(t, call(l.Local, []byte("heard")))
	directSlow.Store(int64(30 * time.Second))
	defer directSlow.Store(0)
	began := time.Now()
	done := make(chan error, 1)
	go func() { done <- call(l.Local, []byte("heard and then nothing")) }()
	time.Sleep(300 * time.Millisecond) // the device has said that it heard
	lossy.Store(true)
	select {
	case e := <-done:
		must(t, e)
	case <-time.After(7 * time.Second):
		t.Fatal("路径断了之后，这个连接迟迟没有改走中继")
	}
	lossy.Store(false)
	directSlow.Store(0)
	if took := time.Since(began); took > 4*time.Second {
		t.Fatalf("路径在设备应答之后断了，改走中继花了 %s", took)
	}
	if st := l.status(); st.Streams != 1 {
		t.Fatalf("这个连接应当改走中继，中继经手了 %d 条", st.Streams)
	}
	if !logged(l.access, "direct_unheard") {
		t.Fatal("接入端应当记下直连没有应答")
	}
}

// Connections that are made at the same moment and go unheard together say
// one thing between them. However many they are, the direct connection stays,
// and so does what is running on it.
func TestStreamsUnheardTogetherAreOneFinding(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access := l.route(l.access)
	directly(t, access)
	link := access.direct.Load()
	held, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer held.Close()
	say := func(word string) {
		t.Helper()
		Timeout(held, 5*time.Second)
		_, e := held.Write([]byte(word))
		must(t, e)
		buf := make([]byte, len(word))
		if _, e = io.ReadFull(held, buf); e != nil || string(buf) != word {
			t.Fatalf("%q 没有原样回来：%q（%v）", word, buf, e)
		}
	}
	say("before")
	directDeaf.Store(true)
	defer directDeaf.Store(false)
	const together = 2 * directStrikes
	failed := make(chan error, together)
	for range together {
		go func() { failed <- call(l.Local, []byte("unheard")) }()
	}
	for range together {
		must(t, <-failed)
	}
	directDeaf.Store(false)
	if st := l.status(); st.Streams != together {
		t.Fatalf("这 %d 个连接都应当改走中继，中继经手了 %d 条", together, st.Streams)
	}
	say("after")
	must(t, call(l.Local, []byte("heard")))
	if st := l.status(); st.Streams != together {
		t.Fatalf("之后的连接应当仍然直连，中继却经手了 %d 条", st.Streams)
	}
	if logged(l.access, "direct_down") || access.direct.Load() != link {
		t.Fatal("同时发起、一起没有应答的连接不应当让直连被放弃")
	}
}

// What gives a direct connection up is streams that go unheard one after the
// other with nothing arriving in between.
func TestStrikes(t *testing.T) {
	const at = int64(time.Hour)
	later := func(d time.Duration) int64 { return at + int64(d) }
	var s strikes
	if s.unheard(at, later(time.Second), 10) {
		t.Fatal("一条没有应答的流不足以放弃直连")
	}
	// Begun before the first was given up: the same finding.
	if s.unheard(later(500*time.Millisecond), later(1500*time.Millisecond), 10) || s.unheard(later(time.Second), later(2*time.Second), 10) {
		t.Fatal("在上一条被放弃之前就开始的流不应当另算一次")
	}
	// Begun after, and nothing has arrived since: the path is gone.
	if !s.unheard(later(1100*time.Millisecond), later(2100*time.Millisecond), 10) {
		t.Fatal("先后两条没有应答、其间什么也没收到，应当放弃直连")
	}
	// A packet that was late and the last: the two streams after it have
	// nothing between them, and that is what counts, not what came before.
	s = strikes{}
	s.unheard(at, later(time.Second), 10)
	if s.unheard(later(2*time.Second), later(3*time.Second), 11) {
		t.Fatal("两条之间收到过东西，还不能放弃")
	}
	if !s.unheard(later(4*time.Second), later(5*time.Second), 11) {
		t.Fatal("之后的两条之间什么也没收到，应当放弃直连")
	}
	// A path that still acknowledges takes twice as many.
	s = strikes{}
	for i := range 2 * directStrikes {
		began := later(time.Duration(i) * time.Second)
		gone := s.unheard(began, began+int64(500*time.Millisecond), uint64(10+i))
		if want := i == 2*directStrikes-1; gone != want {
			t.Fatalf("对方还在确认时，第 %d 条没有应答：放弃=%v，应当是 %v", i+1, gone, want)
		}
	}
	// One stream that is heard starts the count again.
	s = strikes{}
	s.unheard(at, later(time.Second), 10)
	s.answered()
	if s.unheard(later(2*time.Second), later(3*time.Second), 10) {
		t.Fatal("有应答之后应当重新数起")
	}
}

// The target being down is the device's own word, on a direct connection as
// on a slot. The connection is closed, and is not tried again through the
// relay, where the answer would be the same.
func TestTargetDownIsSaidDirectly(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access := l.route(l.access)
	directly(t, access)
	l.echo.Close()
	if call(l.Local, []byte("down")) == nil {
		t.Fatal("目标不在时不应当连上")
	}
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("目标不在是设备自己说的，不应当再经中继试一次：%d 条", st.Streams)
	}
	if got := l.route(l.device).Snapshot().Target; got != "不可达" {
		t.Fatalf("设备应当记下目标不可达，记的是 %q", got)
	}
	var e error
	l.echo, e = net.Listen("tcp", l.Target)
	must(t, e)
	go echoServer(l.echo)
	eventually(t, func() bool { return call(l.Local, []byte("up")) == nil })
	if access.direct.Load() == nil {
		t.Fatal("目标不在不应当让直连断开")
	}
}

// A stream that is given up takes with it what it has not delivered. The
// device's no is followed by an orderly end instead, so it always arrives:
// none of these connections is tried again through the relay.
func TestRefusalAlwaysArrivesOnTheDirectConnection(t *testing.T) {
	l := setupWith(t, 64, meeting)
	access := l.route(l.access)
	directly(t, access)
	l.echo.Close()
	const rounds, each = 12, 8
	for range rounds {
		refused := make(chan bool, each)
		for range each {
			go func() { refused <- call(l.Local, []byte("down")) != nil }()
		}
		for range each {
			if !<-refused {
				t.Fatal("目标不在时不应当连上")
			}
		}
	}
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("设备在直连上说了目标不在，%d 个连接里却有 %d 个又经中继试了一次", rounds*each, st.Streams)
	}
	if access.direct.Load() == nil || logged(l.access, "direct_unheard") {
		t.Fatal("目标不在不应当让直连断开，也不算直连没有应答")
	}
}

// Only an identity the route admits is given a meeting, and the connection
// the relay joins the two ends with is good for arranging one and nothing
// else.
func TestMeetingIsForTheAdmittedAndForNothingElse(t *testing.T) {
	l := setupWith(t, 64, func(role string, c *Config) {
		if role != "access" {
			c.Direct = "" // the test plays the access side itself
		}
	})
	// The device's own identity is no access identity of the route.
	dev := NewEngine(loadTest(t, l.path("device")))
	defer dev.Stop(false)
	c, e := dev.connect(dev.ByRoute[l.Route], wire.RoleMeet)
	must(t, e)
	Timeout(c, 3*time.Second)
	if b, e := One(c); e == nil {
		t.Fatalf("没有被准入的身份不应当得到任何答复，得到 %q", b)
	}
	c.Close()

	acc := NewEngine(loadTest(t, l.path("access")))
	defer acc.Stop(false)
	ask := func() net.Conn {
		t.Helper()
		var c net.Conn
		// Nobody queues for a meeting: with every slot of the device taken
		// for a moment it is declined, and asked for again.
		within(t, 5*time.Second, "约见被受理", func() bool {
			tc, e := acc.connect(acc.ByRoute[l.Route], wire.RoleMeet)
			must(t, e)
			Timeout(tc, 5*time.Second)
			b, e := One(tc)
			if e == nil && b == wire.WhyWait {
				tc.Close()
				return false
			}
			if e != nil || b != wire.CtlReady {
				t.Fatalf("约见应当被受理，得到 %q（%v）", b, e)
			}
			c = tc
			return true
		})
		t.Cleanup(func() { c.Close() })
		name, key, e := wire.ReadVouch(c)
		must(t, e)
		if leaf := loadTest(t, l.path("device")).Leaf; name != leaf.Subject.CommonName || key != KeyPin(leaf) {
			t.Fatalf("中继应当说明设备是谁：%q %q", name, key)
		}
		return c
	}
	// What is said through it is passed on: an offer gets its answer.
	c1 := ask()
	must(t, direct.Write(c1, direct.Offer{Secret: direct.NewSecret(), At: []string{"127.0.0.1:9"}}))
	var answer direct.Answer
	must(t, direct.Read(c1, &answer))
	if len(answer.At) == 0 {
		t.Fatal("设备应当说出它的地址")
	}
	within(t, 3*time.Second, "中继记着这次约见", func() bool { return l.status().Direct == 1 })
	// Used for anything else it is closed, and what went through it is not
	// counted as traffic of the route.
	junk := make([]byte, 4096)
	for i := 0; i < 64; i++ {
		c1.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, e = c1.Write(junk); e != nil {
			break
		}
	}
	Timeout(c1, 3*time.Second)
	if _, e := io.Copy(io.Discard, c1); e != nil && strings.Contains(e.Error(), "timeout") {
		t.Fatal("被拿来传别的东西的约见连接应当被中继关闭")
	}
	within(t, 3*time.Second, "约见结束", func() bool { return l.status().Direct == 0 })
	if st := l.status(); st.Streams != 0 || st.Up != 0 || st.Down != 0 {
		t.Fatalf("约见连接上的字节不应当算作隧道的流量：%+v", st)
	}
	// No more are held at a time than the route allows.
	for range leasesMost {
		ask()
	}
	within(t, 5*time.Second, "约见数到达上限", func() bool { return l.status().Direct == leasesMost })
	over, e := acc.connect(acc.ByRoute[l.Route], wire.RoleMeet)
	must(t, e)
	defer over.Close()
	Timeout(over, 5*time.Second)
	if b, e := One(over); e != nil || b != wire.WhyFull {
		t.Fatalf("超出上限的约见应当被告知已满，得到 %q（%v）", b, e)
	}
	// And the route still carries streams meanwhile.
	must(t, call(l.Local, []byte("still there")))
}

// Each end asks the relay where it sees their socket, and a relay behind a
// firewall that lets no datagram in never answers. Two ends that reach each
// other anyway, here on one machine, do not wait for it: each has said where
// its own machine has it before the answer could be late.
func TestSilentRelayDoesNotHoldUpAMeeting(t *testing.T) {
	answering, patience := reflecting, reflectWait
	reflecting = func(*net.UDPConn) {}
	// An end that did wait for the answer would wait this long, and the first
	// connection waits a third of it for the meeting. With the times of the
	// program, 1.2 s and at most as much, this test could not tell such an end
	// from a machine that is busy: a meeting took longer than the 275 ms it
	// was given here, once, on a machine that was.
	reflectWait = 30 * time.Second
	t.Cleanup(func() { reflecting, reflectWait = answering, patience })
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Wait = 20 * time.Second // the wait for a meeting is at most half of it
	})
	directly(t, l.route(l.access))
	l.access.Close()
	cfg := loadTest(t, l.path("access"))
	cfg.DirectGrace = 10 * time.Second
	var e error
	within(t, 5*time.Second, "接入端重新启动", func() bool { l.access, e = Serve(cfg, false); return e == nil })
	began := time.Now()
	must(t, call(l.Local, []byte("first")))
	took := time.Since(began)
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("中继的 UDP 不通时，同一台机器上的两端仍应当立刻直连，第一个连接却走了中继（%s）", took)
	}
	if took >= cfg.DirectGrace {
		t.Fatalf("不应当等中继的回答，等了 %s", took)
	}
}

// What an end learns of itself after it has spoken follows in a message of
// its own, and only what is new.
func TestWhatAnEndLearnsLateFollowsItsFirstWord(t *testing.T) {
	l := setupWith(t, 16, nil)
	g := NewEngine(loadTest(t, l.path("access")))
	defer g.Stop(false)
	ep, e := direct.Open("127.0.0.1")
	must(t, e)
	defer ep.Close()
	public := netip.MustParseAddrPort("203.0.113.7:4321")
	own := ep.Local(netip.Addr{})
	if len(own) == 0 {
		t.Fatal("本机上的端点应当有自己的地址")
	}
	near, far := net.Pipe()
	defer near.Close()
	defer far.Close()
	nothing := func(what string) {
		t.Helper()
		far.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		var late direct.More
		if message, e := direct.Next(far, &late); e == nil {
			t.Fatalf("%s：不应当再发什么，却发了 %v %+v", what, message, late)
		}
	}
	// Known in time, it is all in the first message.
	seen := make(chan []netip.AddrPort, 1)
	seen <- append([]netip.AddrPort{public}, own...)
	at, after := g.whereabouts(near, ep, netip.Addr{}, seen)
	if len(at) != len(own)+1 || !slices.Contains(at, public.String()) {
		t.Fatalf("中继已经答复时，第一条消息里应当有全部地址：%v", at)
	}
	after()
	nothing("地址都说过了")
	// Known late, it follows.
	seen = make(chan []netip.AddrPort, 1)
	at, after = g.whereabouts(near, ep, netip.Addr{}, seen)
	if len(at) != len(own) || slices.Contains(at, public.String()) {
		t.Fatalf("中继还没答复时，第一条消息里只有本机的地址：%v", at)
	}
	after()
	seen <- append(slices.Clone(own), public)
	far.SetReadDeadline(time.Now().Add(3 * time.Second))
	var late direct.More
	if message, e := direct.Next(far, &late); e != nil || !message || len(late.At) != 1 || late.At[0] != public.String() {
		t.Fatalf("晚到的地址应当单独补发，且只发新的：%v %v %+v", message, e, late)
	}
	// Never known, or nothing new in it, nothing follows.
	for _, answer := range [][]netip.AddrPort{nil, own} {
		seen = make(chan []netip.AddrPort, 1)
		_, after = g.whereabouts(near, ep, netip.Addr{}, seen)
		after()
		seen <- answer
		nothing("没有新地址")
	}
}

// The device probes what the access side adds to its offer.
func TestDeviceProbesWhatItIsToldLate(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) {
		if role != "access" {
			c.Direct = "" // the test plays the access side itself
		}
	})
	acc := NewEngine(loadTest(t, l.path("access")))
	defer acc.Stop(false)
	var c net.Conn
	within(t, 5*time.Second, "约见被受理", func() bool {
		tc, e := acc.connect(acc.ByRoute[l.Route], wire.RoleMeet)
		must(t, e)
		Timeout(tc, 5*time.Second)
		if b, e := One(tc); e != nil || b != wire.CtlReady {
			tc.Close()
			return false
		}
		c = tc
		return true
	})
	defer c.Close()
	_, _, e := wire.ReadVouch(c)
	must(t, e)
	here, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	defer here.Close()
	// The offer names no address at all: the device has nothing to probe.
	must(t, direct.Write(c, direct.Offer{Secret: direct.NewSecret()}))
	var answer direct.Answer
	must(t, direct.Read(c, &answer))
	here.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	buf := make([]byte, 1500)
	if n, from, e := here.ReadFromUDPAddrPort(buf); e == nil {
		t.Fatalf("还没说地址，不应当有探测包到来：%d 字节，来自 %v", n, from)
	}
	must(t, direct.Beat(c))
	must(t, direct.Write(c, direct.More{At: []string{here.LocalAddr().String(), "not an address", "224.0.0.1:5"}}))
	here.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, from, e := here.ReadFromUDPAddrPort(buf)
	if e != nil || n == 0 {
		t.Fatalf("设备应当探测补发的地址：%v", e)
	}
	if !slices.Contains(answer.At, from.String()) {
		t.Fatalf("探测包应当来自设备说过的地址 %v，来自 %v", answer.At, from) // the first of them: where it reaches the relay from
	}
}

// A graceful stop lets a stream on the direct connection finish.
func TestGracefulStopSparesDirectStreams(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Drain = 3 * time.Second
	})
	directly(t, l.route(l.access))
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	say := func(word string) {
		t.Helper()
		Timeout(c, 5*time.Second)
		_, e := c.Write([]byte(word))
		must(t, e)
		buf := make([]byte, len(word))
		if _, e = io.ReadFull(c, buf); e != nil || string(buf) != word {
			t.Fatalf("%q 没有原样回来：%q（%v）", word, buf, e)
		}
	}
	say("before")
	device := l.device
	l.device = nil
	stopped := make(chan struct{})
	go func() { device.Close(); close(stopped) }()
	time.Sleep(300 * time.Millisecond)
	say("during")
	must(t, c.(*net.TCPConn).CloseWrite())
	Timeout(c, 5*time.Second)
	if _, e := io.Copy(io.Discard, c); e != nil {
		t.Fatalf("流应当有序结束：%v", e)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("流结束之后设备应当随即停下，不必等满 drain")
	}
}

// An end that stops waits for the other to have passed everything on. It
// does not wait for one that is no longer there: a goodbye nothing comes back
// for, not even the acknowledgement, was said to nobody.
func TestStoppingEndDoesNotWaitForNobody(t *testing.T) {
	for _, stops := range []string{"设备", "接入端"} {
		t.Run(stops, func(t *testing.T) {
			var lost atomic.Bool
			t.Cleanup(direct.Lossy(&lost)) // in force until the lab below is closed
			l := setupWith(t, 16, func(role string, c *Config) {
				c.Direct = ""
				c.Drain = 20 * time.Second
			})
			directly(t, l.route(l.access))
			must(t, call(l.Local, []byte("direct")))
			stopping := l.device
			if stops == "接入端" {
				stopping, l.access = l.access, nil
			} else {
				l.device = nil
			}
			lost.Store(true)
			began := time.Now()
			stopping.Close()
			if took := time.Since(began); took > 5*time.Second {
				t.Fatalf("对方已经收不到任何东西，停下来却等了 %s", took)
			}
		})
	}
}

// Datagrams take the direct connection when there is one and the relay when
// there is not, and the service sees the same peer throughout.
func TestDatagramsChangeWaysUnseen(t *testing.T) {
	ages := datagram.Ages{Young: 400 * time.Millisecond, Settled: time.Minute}
	l := packets(t, ages, meeting)
	access, device := l.access.Engine().ByRoute["game"], l.device.Engine().ByRoute["game"]
	s := l.sender()
	// The first datagram may leave before the meeting has come about. It
	// goes through the relay then, and that is fine.
	port := s.ask([]byte("first"))
	directly(t, access)
	before := l.status()
	sizes := []int{1, 1200, 9000}
	for _, size := range sizes {
		payload := bytes.Repeat([]byte{byte(size)}, size)
		if got := s.ask(payload); got != port {
			t.Fatalf("%d 字节：直连建立之后，服务看到的发送方变了：%d → %d", size, port, got)
		}
	}
	after := l.status()
	if after.Up != before.Up || after.Down != before.Down {
		t.Fatalf("有直连时数据报不应当再经过中继：上行 %d → %d，下行 %d → %d", before.Up, after.Up, before.Down, after.Down)
	}
	if a, d := access.Snapshot(), device.Snapshot(); a.DirectUp < 10000 || a.DirectDown < 10000 || d.DirectUp < 10000 || d.DirectDown < 10000 {
		t.Fatalf("两端应当数到直连上的字节：接入端 %d/%d，设备 %d/%d", a.DirectUp, a.DirectDown, d.DirectUp, d.DirectDown)
	}
	// The stream through the relay, if the first datagram opened one, is
	// given back: nothing uses it.
	within(t, 5*time.Second, "经中继的那条流被收回", func() bool { return l.status().Active == 0 })
	if got := s.ask([]byte("still direct")); got != port {
		t.Fatalf("经中继的流收回之后，服务看到的发送方变了：%d → %d", port, got)
	}
	// The relay restarts and takes the direct connection with it. The flow
	// goes on through the relay once that is back, and directly again after.
	l.relay.Close()
	l.relay = l.start("relay")
	if got := s.ask([]byte("through whatever there is")); got != port {
		t.Fatalf("中继重启之后，服务看到的发送方变了：%d → %d", port, got)
	}
	directly(t, access)
	if got := s.ask([]byte("direct again")); got != port {
		t.Fatalf("直连恢复之后，服务看到的发送方变了：%d → %d", port, got)
	}
	if n := device.Flows(); n != 1 {
		t.Fatalf("设备上自始至终应当是同一条流，现在有 %d 条", n)
	}
}

// When the direct connection ends while flows are under way, the access side
// opens the way through the relay by itself, so the service's next datagram
// has somewhere to go before the sender says anything.
func TestFlowsAreHandedBackToTheRelay(t *testing.T) {
	l := packets(t, datagram.Ages{Young: 2 * time.Second, Settled: 10 * time.Second}, meeting)
	access := l.access.Engine().ByRoute["game"]
	directly(t, access)
	s := l.sender()
	s.ask([]byte("direct"))
	within(t, 5*time.Second, "经中继的流空闲收回或从未打开", func() bool { return l.status().Active == 0 })
	// The direct connection goes, by the device's doing and without the
	// relay being any the wiser about the flows.
	link := access.direct.Load()
	if link == nil {
		t.Fatal("此时应当有直连")
	}
	link.s.Close()
	within(t, 5*time.Second, "接入端自己经中继接上了流", func() bool { return l.status().Active == 1 })
}

// The stream that carries packets through the relay is the way that is
// always there. It does not wait for a meeting that is under way, and it is
// not tried on a direct connection that is there: the packets choose their
// way one by one, and the device answers no stream on the direct connection
// of a route that carries datagrams.
func TestPacketStreamIsNeverTakenDirect(t *testing.T) {
	l := packets(t, datagram.Ages{Young: 2 * time.Second, Settled: 10 * time.Second}, meeting)
	access := l.access.Engine().ByRoute["game"]
	directly(t, access)
	within(t, 5*time.Second, "经中继的流空闲收回或从未打开", func() bool { return l.status().Active == 0 })
	link := access.direct.Load()
	access.viaRelay(nil)
	within(t, 5*time.Second, "经中继的流接上", func() bool { return l.status().Active == 1 })
	if logged(l.access, "direct_unheard") {
		t.Fatal("承载数据报的流不应当先到直连上试一次")
	}
	if access.direct.Load() != link {
		t.Fatal("打开经中继的流不应当动到直连")
	}
	// A meeting under way: a connection of a stream route would wait for it,
	// this one does not.
	cfg := loadTest(t, l.path("access"))
	cfg.Direct, cfg.DirectGrace = "", 3*time.Second
	g := NewEngine(cfg)
	defer g.Stop(false)
	rt := g.ByRoute["game"]
	here, there := net.Pipe()
	defer here.Close()
	defer there.Close()
	began := time.Now()
	if g.localDirect(context.Background(), rt, here) {
		t.Fatal("承载数据报的流应当交给中继")
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("承载数据报的流不应当等约见，等了 %s", took)
	}
}

// An end that stops has written all it had when its streams are done, and
// what it wrote may still be on its way or lie unread at the other end. The
// direct connection is kept until the other end has passed it all on. Here
// one side of a connection has said all it has to say and reads slowly what
// the other sends, and the end next to the one that sends stops while that
// is under way: every byte arrives.
func TestStoppingEndWaitsForWhatItSent(t *testing.T) {
	// slowly reads to the end at about a megabyte and a half a second.
	slowly := func(c net.Conn, first func()) ([]byte, error) {
		var got []byte
		buf := make([]byte, 32<<10)
		for {
			n, e := c.Read(buf)
			if got = append(got, buf[:n]...); len(got) == n && n > 0 && first != nil {
				first()
			}
			if e == io.EOF {
				return got, nil
			}
			if e != nil {
				return got, e
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, stops := range []string{"设备", "接入端"} {
		t.Run(stops, func(t *testing.T) {
			l := setupWith(t, 16, func(role string, c *Config) {
				c.Direct = ""
				c.Drain = 20 * time.Second
			})
			payload := make([]byte, 2<<20)
			rand.Read(payload)
			access, stopping := l.route(l.access), l.device
			if stops == "接入端" {
				stopping, l.access = l.access, nil
			} else {
				l.device = nil
			}
			stopped, begun := make(chan struct{}), make(chan struct{})
			var once sync.Once
			halt := func() { once.Do(func() { stopping.Close(); close(stopped) }) }
			t.Cleanup(halt)
			stop := func() {
				close(begun)
				go halt()
			}
			type arrived struct {
				b []byte
				e error
			}
			served := make(chan arrived, 1)
			// The service either hears its client out and then sends
			// everything, or says nothing and takes everything in.
			serve := func(c net.Conn) {
				defer c.Close()
				Timeout(c, 30*time.Second)
				if stops == "设备" {
					_, _ = io.Copy(io.Discard, c)
					_, _ = c.Write(payload)
					return
				}
				_ = c.(*net.TCPConn).CloseWrite()
				// The device looks now and then whether its target is there,
				// with a connection that carries nothing.
				if got, e := slowly(c, stop); len(got) > 0 {
					served <- arrived{got, e}
				}
			}
			l.echo.Close()
			var e error
			for range 40 {
				if l.echo, e = net.Listen("tcp", l.Target); e == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			must(t, e)
			go func(ln net.Listener) {
				for {
					c, e := ln.Accept()
					if e != nil {
						return
					}
					go serve(c)
				}
			}(l.echo)
			directly(t, access)
			c, e := net.Dial("tcp", l.Local)
			must(t, e)
			defer c.Close()
			Timeout(c, 30*time.Second)
			var got []byte
			if stops == "设备" {
				must(t, c.(*net.TCPConn).CloseWrite())
				got, e = slowly(c, stop)
			} else {
				_, e = c.Write(payload)
				must(t, e)
				must(t, c.(*net.TCPConn).CloseWrite())
				if _, e = io.Copy(io.Discard, c); e != nil {
					t.Fatalf("流应当有序结束：%v", e)
				}
				select {
				case a := <-served:
					got, e = a.b, a.e
				case <-time.After(30 * time.Second):
					t.Fatal("服务没有等到流的结束")
				}
			}
			if e != nil {
				t.Fatalf("收到 %d / %d 字节之后连接断了：%v", len(got), len(payload), e)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("应当收到全部 %d 字节，收到 %d 字节", len(payload), len(got))
			}
			if st := l.status(); st.Streams != 0 {
				t.Fatalf("这个连接应当走直连，中继却经手了 %d 条", st.Streams)
			}
			select {
			case <-begun:
			default:
				t.Fatal("这个测试应当在传输当中停下一端")
			}
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("数据送完之后应当随即停下，不必等满 drain")
			}
		})
	}
}

// A relay that keeps its version and its system to itself is still taken at
// its word on what it can do: the two ends meet through it all the same.
func TestRelayNeedNotNameItsVersionToArrangeMeetings(t *testing.T) {
	l := setupWith(t, 16, nil)
	g := NewEngine(loadTest(t, l.path("access")))
	defer g.Stop(false)
	g.learn(wire.Hello{Heartbeat: 1000, Caps: []string{wire.CapMeet}})
	if h := g.relayInfo.Load(); h == nil || !h.Can(wire.CapMeet) {
		t.Fatal("中继没有报版本，但说了能安排直连，应当照此办")
	}
	g.learn(wire.Hello{Version: "0.4.0", Heartbeat: 1000})
	if h := g.relayInfo.Load(); h == nil || h.Can(wire.CapMeet) {
		t.Fatal("报了版本、没说能安排直连的中继，应当记下它说过话，而它不安排直连")
	}
}

// A relay that says nothing of itself has spoken all the same: it arranges
// no meetings, and the access end is told so instead of being left to wait.
// Until the relay has spoken nothing is concluded, and when it comes back
// able to arrange meetings the wait is over.
func TestRelayThatSaysNothingOfItselfArrangesNoMeetings(t *testing.T) {
	l := setupWith(t, 16, nil)
	g := NewEngine(loadTest(t, l.path("access")))
	defer g.Stop(false)
	route := g.ByRoute[l.Route]
	state := func() string { return route.Snapshot().DirectState }
	met := make(chan bool, 1)
	go func() { met <- g.awaitRelay(route) }()

	g.relaySpeaks(true) // the handshake is done, its hello has not been read yet
	time.Sleep(50 * time.Millisecond)
	if got := state(); got == "off" {
		t.Fatal("中继还没说话，不应当先断定它不安排直连")
	}
	g.learn(wire.Hello{Heartbeat: 1000})
	within(t, 5*time.Second, "接入端得知中继不安排直连", func() bool { return state() == "off" })
	select {
	case <-met:
		t.Fatal("中继没说能安排直连，不应当去约见")
	case <-time.After(50 * time.Millisecond):
	}
	g.learn(wire.Hello{Heartbeat: 1000, Caps: []string{wire.CapMeet}})
	select {
	case ok := <-met:
		if !ok {
			t.Fatal("中继说了能安排直连，应当去约见")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("中继说了能安排直连，接入端还在等")
	}
}

// A direct connection that comes about and carries nothing was made to an
// address that answers probes and passes nothing else on. Once may be chance.
// The second time the address is left out: the two ends meet at another one
// if they have one, and go on through the relay if not.
//
// Whichever end sends into such a path finds it out. Where that is the
// device, the access side learns it from the device, through the relay: it
// may see no more of it than a connection the other end closed, or, when not
// even that gets through, one the relay no longer stands by.
//
// A change of network gives an address that is left out one more chance. One
// that was noticed while the connection was up does not undo the death that
// follows it.
func TestAddressThatKeepsDyingYoungIsLeftOut(t *testing.T) {
	for _, finds := range []string{"接入端发现", "设备发现", "设备发现而路径已经不通", "其间发现过网络变化"} {
		t.Run(finds, func(t *testing.T) {
			var lossy atomic.Bool
			t.Cleanup(direct.Lossy(&lossy)) // in force until the lab below is closed
			l := setupWith(t, 16, meeting)
			access, device := l.route(l.access), l.route(l.device)
			deaths := map[netip.Addr]int{}
			var last *directLink
			for range 6 {
				within(t, 15*time.Second, "直连再次建立", func() bool {
					link := access.direct.Load()
					return link != nil && link != last && access.Snapshot().DirectState == "up"
				})
				last = access.direct.Load()
				must(t, call(l.Local, []byte("direct")))
				deaths[last.s.Remote().Addr()]++
				// What is closed once the access side has drawn its conclusion
				// from the end of this connection.
				access.Mu.Lock()
				concluded := access.news
				access.Mu.Unlock()
				switch finds {
				case "接入端发现":
					last.s.GiveUp()
				case "其间发现过网络变化":
					access.remeet()
					last.s.GiveUp()
				default:
					lossy.Store(finds != "设备发现")
					var theirs []*directLink
					within(t, 5*time.Second, "设备也有这条直连", func() bool {
						device.Mu.Lock()
						defer device.Mu.Unlock()
						for link := range device.directs {
							theirs = append(theirs, link)
						}
						return len(theirs) > 0
					})
					for _, link := range theirs {
						link.s.GiveUp()
					}
				}
				within(t, 5*time.Second, "接入端知道直连结束了", func() bool { return access.direct.Load() != last })
				lossy.Store(false)
				// Nobody waits for a meeting after that: whatever there is carries.
				began := time.Now()
				must(t, call(l.Local, []byte("whichever way")))
				if took := time.Since(began); took > 2*time.Second {
					t.Fatalf("直连刚失效时的连接不应当等它回来，等了 %s", took)
				}
				select {
				case <-concluded:
				case <-time.After(10 * time.Second):
					t.Fatal("直连结束之后，接入端迟迟没有记下这一次")
				}
				if logged(l.access, "direct_shunned") {
					break
				}
			}
			if !logged(l.access, "direct_shunned") {
				t.Fatalf("同一个地址上的直连两次刚建立就失效，应当记下不再往那里直连：%v", deaths)
			}
			var out []netip.Addr
			for at, n := range deaths {
				if n >= 2 {
					out = append(out, at)
				}
			}
			if len(out) != 1 {
				t.Fatalf("应当正好有一个地址失效了两次：%v", deaths)
			}
			// The next meeting is at another address, or finds none.
			within(t, 20*time.Second, "下一次约见有了结果", func() bool {
				link, state := access.direct.Load(), access.Snapshot().DirectState
				return state == "none" || link != nil && link != last && state == "up"
			})
			if link := access.direct.Load(); link != nil && link.s.Remote().Addr() == out[0] {
				t.Fatalf("不应当再直连到 %s", out[0])
			}
			must(t, call(l.Local, []byte("after")))
		})
	}
}

// A change of network that was noticed while a direct connection was up is
// no reason to ask for the next one at once when that one dies young: the
// pause before the next meeting is kept.
func TestEarlierChangeOfNetworkDoesNotSkipThePause(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		if role == "access" {
			c.RetryMin, c.RetryMax = time.Second, 2*time.Second
		}
	})
	access := l.route(l.access)
	directly(t, access)
	link := access.direct.Load()
	access.remeet() // nothing to do about it while the connection is up
	link.s.GiveUp()
	within(t, 5*time.Second, "直连结束", func() bool { return access.direct.Load() != link })
	ended := time.Now()
	within(t, 20*time.Second, "直连再次建立", func() bool {
		again := access.direct.Load()
		return again != nil && again != link
	})
	if after := time.Since(ended); after < 1200*time.Millisecond {
		t.Fatalf("刚建好就断的直连应当隔两秒再约，只隔了 %s", after)
	}
}

// When this end gives a session up for a dead path, the other end sees the
// session end and lets go of the connection through the relay. By the time
// this end looks, both have happened, and which of the two it finds first is
// chance. The reason is the path either way: the pause before the next
// meeting and the count kept of the address both depend on it.
func TestGivenUpSessionEndsForThePathWhicheverIsFoundFirst(t *testing.T) {
	l := setupWith(t, 16, func(role string, c *Config) { c.Direct = "" })
	access := l.route(l.access)
	directly(t, access)
	link := access.direct.Load()
	link.s.GiveUp()
	select {
	case <-link.s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("放弃之后，直连迟迟没有结束")
	}
	gone := make(chan struct{})
	close(gone)
	for i := range 200 {
		if why := link.keep(access.g, gone); why != endPath {
			t.Fatalf("自己放弃的直连，结束的原因应当是路径断了；第 %d 次得到的是：%s", i+1, why)
		}
	}
}

func TestShunned(t *testing.T) {
	var s shunned
	a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")
	s.lived(a)
	if s.died(a) || len(s.now()) != 0 {
		t.Fatal("一次不算数")
	}
	// A connection that lasts clears the address.
	s.lived(a)
	if s.died(a) || s.died(b) || len(s.now()) != 0 {
		t.Fatal("中间有过一条长久的直连，应当重新数起；别的地址各算各的")
	}
	if !s.died(a) || !slices.Equal(s.now(), []netip.Addr{a}) {
		t.Fatalf("第二次应当把这个地址排除在外：%v", s.now())
	}
	// And so does time.
	s[a].until = time.Now().Add(-time.Second)
	if len(s.now()) != 0 || s.died(a) {
		t.Fatal("过了期限应当重新数起")
	}
	// A change of network gives an address that is left out one more chance,
	// and one only.
	if s.died(a); !s.died(a) || len(s.now()) != 1 {
		t.Fatal("又是两次，应当再排除在外")
	}
	s.parole()
	if len(s.now()) != 0 {
		t.Fatal("换了网络，排除在外的地址应当再给一次机会")
	}
	if !s.died(a) || !slices.Equal(s.now(), []netip.Addr{a}) {
		t.Fatal("给过机会之后再有一次，就应当又排除在外")
	}
	// It does not grow without bound.
	for i := range 200 {
		s.died(netip.AddrFrom4([4]byte{198, 51, 100, byte(i)}))
	}
	if len(s) > 64 {
		t.Fatalf("记下的地址应当有上限，现在有 %d 个", len(s))
	}
}

// nowhere puts a network between the two ends that lets no probe through.
// It is called before anything starts.
func nowhere(t *testing.T) {
	was := reachable
	reachable = func([]netip.AddrPort) []netip.AddrPort {
		return []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9")}
	}
	t.Cleanup(func() { reachable = was })
}

func count(s *Service, code string) (n int) {
	for _, ev := range s.Journal.Recent(512) {
		if ev.Code == code {
			n++
		}
	}
	return n
}

// Two ends that find no way to each other look for as long as looking takes,
// say so once, and leave it at that for a good while. The connections of the
// meantime and of afterwards go through the relay. The looking takes several
// times as long here as either end waits for the other's beat: a meeting must
// not pass for broken because of that, and be asked for again at once.
func TestNoPathIsFoundOutOnceAndSaid(t *testing.T) {
	nowhere(t)
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Wait = 4 * time.Second
	})
	access := l.route(l.access)
	if patience := l.access.Engine().leasePatience(); patience > punchLimit/2 {
		t.Fatalf("这个测试要求等心跳的时间（%s）远短于探测的时间", patience)
	}
	began := time.Now()
	must(t, call(l.Local, []byte("meanwhile")))
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("约见期间的连接最多等一小会儿，等了 %s", took)
	}
	within(t, punchLimit+6*time.Second, "打不通有了结论", func() bool { return access.Snapshot().DirectState == "none" })
	if took := time.Since(began); took < punchLimit-time.Second {
		t.Fatalf("只找了 %s 就说打不通", took)
	}
	if !logged(l.access, "direct_none") || logged(l.access, "direct_up") {
		t.Fatal("接入端应当记下没能直连")
	}
	if n := count(l.relay, "meet"); n != 1 {
		t.Fatalf("打不通之前应当只约了一次，中继安排了 %d 次", n)
	}
	began = time.Now()
	must(t, call(l.Local, []byte("afterwards")))
	if took := time.Since(began); took > time.Second {
		t.Fatalf("知道打不通之后的连接不应当再等，等了 %s", took)
	}
	if st := l.status(); st.Streams != 2 {
		t.Fatalf("两个连接都应当经中继，中继经手了 %d 条", st.Streams)
	}
	// It is not asked for again at once.
	time.Sleep(time.Second)
	if n := count(l.relay, "meet"); n != 1 {
		t.Fatalf("打不通之后不应当马上再约，中继安排了 %d 次", n)
	}
}

// A device does not make a direct connection it could carry nothing on. The
// two ends have to mean the same by the route: here the device's carries
// datagrams and the access side asks for streams. The device says no, and
// the access side leaves it at that.
func TestDeviceDeclinesAMeetingItCouldCarryNothingOn(t *testing.T) {
	l := packets(t, datagram.Ages{}, func(role string, c *Config) {
		c.Direct = ""
		if role == "access" {
			c.Routes[0].Proto = ""
		}
	})
	access := l.access.Engine().ByRoute["game"]
	within(t, 10*time.Second, "设备回绝了约见", func() bool { return access.Snapshot().DirectState == "off" })
	if access.direct.Load() != nil || logged(l.access, "direct_up") || logged(l.device, "direct_up") {
		t.Fatal("两端对这条线路的理解不一致时不应当建立直连")
	}
	if n := count(l.relay, "meet"); n != 1 {
		t.Fatalf("设备回绝之后不应当马上再约，中继安排了 %d 次", n)
	}
}

type sink struct{}

func (sink) Send([]byte) bool { return true }

// A route of datagrams keeps the flows of so many access sides. One more is
// seated when one of them has nothing carrying to it any more, and not
// otherwise: the device says so before a direct connection is made for it.
func TestSeats(t *testing.T) {
	l := packets(t, datagram.Ages{}, nil)
	g := NewEngine(loadTest(t, l.path("device")))
	defer g.Stop(false)
	rt := g.ByRoute["game"]
	session := func(i int) (id [datagram.SessionSize]byte) {
		id[0], id[1] = byte(i), byte(i>>8)
		return id
	}
	var leaves []func()
	for i := range sessionsMost {
		if !rt.seatable(session(i)) {
			t.Fatalf("第 %d 个会话应当有位置", i+1)
		}
		tb, out := rt.seat(session(i), sink{}, rankRelay)
		if tb == nil {
			t.Fatalf("第 %d 个会话应当入座", i+1)
		}
		leaves = append(leaves, out)
	}
	if rt.seatable(session(sessionsMost)) {
		t.Fatal("满了之后不应当还有位置")
	}
	if tb, _ := rt.seat(session(sessionsMost), sink{}, rankDirect); tb != nil {
		t.Fatal("满了之后不应当还能入座")
	}
	if !rt.seatable(session(0)) {
		t.Fatal("已经在座的会话多一条路不占位置")
	}
	// Three are without a way, one after the other. The one that has been so
	// the longest goes for the newcomer, and only that one: the others may be
	// back in a moment, as after a change of network.
	// Apart by more than a clock steps: on Windows that is some 16 ms.
	for _, i := range []int{5, 9, 2} {
		leaves[i]()
		time.Sleep(50 * time.Millisecond)
	}
	if !rt.seatable(session(sessionsMost)) {
		t.Fatal("有会话没有路了，应当腾得出位置")
	}
	if tb, _ := rt.seat(session(sessionsMost), sink{}, rankDirect); tb == nil {
		t.Fatal("腾出位置之后应当能入座")
	}
	rt.Mu.Lock()
	_, first := rt.tables[session(5)]
	_, second := rt.tables[session(9)]
	_, third := rt.tables[session(2)]
	n := len(rt.tables)
	rt.Mu.Unlock()
	if first || !second || !third || n != sessionsMost {
		t.Fatalf("只应当关掉没有路最久的那个会话：%v %v %v，共 %d 个", first, second, third, n)
	}
}

// The wait for a meeting comes out of the time a local connection has to get
// its go-ahead, and never uses it up: where that time is short, a connection
// made while two ends look for each other still gets through the relay.
func TestWaitForAMeetingLeavesTimeForTheRelay(t *testing.T) {
	nowhere(t)
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Wait = time.Second // less than a connection waits for a meeting when it has the time
	})
	access := l.route(l.access)
	began := time.Now()
	must(t, call(l.Local, []byte("in time")))
	if took := time.Since(began); took < 300*time.Millisecond || took > 950*time.Millisecond {
		t.Fatalf("应当等约见大约半秒再经中继，用了 %s", took)
	}
	if st := l.status(); st.Streams != 1 || access.direct.Load() != nil {
		t.Fatalf("这个连接应当经中继：%d 条", st.Streams)
	}
	if logged(l.access, "relay_timeout") {
		t.Fatal("等约见不应当把连中继的时间用完")
	}
}

// Two ends that take their time to find each other still have their meeting
// when they do, and keep it. Here each end begins to look three seconds
// late, which is several times as long as the other waits for a beat.
func TestPathFoundLateIsKept(t *testing.T) {
	was := reachable
	reachable = func(at []netip.AddrPort) []netip.AddrPort {
		time.Sleep(3 * time.Second)
		return at
	}
	t.Cleanup(func() { reachable = was })
	l := setupWith(t, 16, func(role string, c *Config) {
		c.Direct = ""
		c.Wait = 4 * time.Second
	})
	access := l.route(l.access)
	patience := l.access.Engine().leasePatience()
	if patience > 2*time.Second {
		t.Fatalf("这个测试要求等心跳的时间（%s）短于两端开始找的时间", patience)
	}
	began := time.Now()
	directly(t, access)
	if took := time.Since(began); took < 2500*time.Millisecond {
		t.Fatalf("两端应当过了三秒才找到对方，只用了 %s", took)
	}
	link := access.direct.Load()
	time.Sleep(3 * patience)
	if access.direct.Load() != link || logged(l.access, "direct_down") {
		t.Fatal("晚一点才打通的直连不应当随后被收回")
	}
	if n := count(l.relay, "meet"); n != 1 {
		t.Fatalf("应当一次就约成，中继安排了 %d 次", n)
	}
	must(t, call(l.Local, []byte("direct")))
	if st := l.status(); st.Streams != 0 {
		t.Fatalf("这个连接应当走直连，中继却经手了 %d 条", st.Streams)
	}
}

// A connection made at the moment the direct connection ends goes through
// the relay like any other, and nothing is held against the path for it: an
// end that closed was heard, not lost.
func TestStreamOnAnEndedConnectionIsNoStrike(t *testing.T) {
	l := setupWith(t, 16, meeting)
	access := l.route(l.access)
	directly(t, access)
	link := access.direct.Load()
	link.s.Close()
	g := l.access.Engine()
	for range 2 * directStrikes {
		if c, refused := g.openDirect(context.Background(), access, link); c != nil || refused != 0 {
			t.Fatal("结束了的直连上不应当开得出流")
		}
	}
	if link.s.Lost() || logged(l.access, "direct_unheard") || logged(l.access, "direct_shunned") {
		t.Fatal("直连已经结束时开不出流，不算对方没有应答，也不算路径不通")
	}
	must(t, call(l.Local, []byte("whichever way")))
}
