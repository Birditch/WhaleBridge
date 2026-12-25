package tunnel

import (
	"net"
	"testing"
	"time"
)

func TestWarmPoolAuthAndDoctor(t *testing.T) {
	l := setup(t, 12)
	eventually(t, func() bool { return l.status().Warm == 4 && l.status().Spare == 4 })
	if l.status().Active != 0 || l.status().Waiting != 0 {
		t.Fatal("待命连接占用了业务槽")
	}
	cfg := loadTest(t, l.path("access"))
	must(t, Doctor(cfg))
	must(t, Doctor(cfg))
	eventually(t, func() bool { return l.status().Resumed > 0 })
	if !l.status().LastOK.IsZero() || l.status().Bytes != 0 {
		t.Fatal("探测不应计为业务流量")
	}
	rule := Rule{Key: "peer/home", Paused: true}
	if l.relay.management.edit(l.relay.current.Config, rule) != 204 {
		t.Fatal("pause")
	}
	eventually(t, func() bool { return l.status().Warm == 0 })
	if Doctor(cfg) == nil || call(l.Local, []byte("blocked")) == nil {
		t.Fatal("暂停后仍可使用已认证连接")
	}
	rule.Paused = false
	rule.Revision++
	if l.relay.management.edit(l.relay.current.Config, rule) != 204 {
		t.Fatal("resume")
	}
	eventually(t, func() bool { return l.status().Warm > 0 })
	must(t, call(l.Local, []byte("resumed")))
	l.echo.Close()
	if Doctor(cfg) == nil {
		t.Fatal("目标已关闭但 doctor 报告成功")
	}
}
func TestWarmPoolRouteCap(t *testing.T) {
	l := setup(t, 12)
	eventually(t, func() bool { return l.status().Warm == 4 })
	if l.relay.management.edit(l.relay.current.Config, Rule{Key: "route/orca", Cap: 1}) != 204 {
		t.Fatal("limit")
	}
	conn, e := net.DialTimeout("tcp", l.Local, time.Second)
	must(t, e)
	defer conn.Close()
	Timeout(conn, 3*time.Second)
	must(t, send(conn, 'a'))
	_, e = One(conn)
	must(t, e)
	if call(l.Local, []byte("over limit")) == nil {
		t.Fatal("已预热的访问不得突破配额")
	}
	if Doctor(loadTest(t, l.path("access"))) == nil {
		t.Fatal("探测不得绕过访问限额")
	}
	conn.Close()
	eventually(t, func() bool { return l.status().Active == 0 })
	eventually(t, func() bool { return call(l.Local, []byte("free")) == nil })
}

// The relay holds no more connections ready for access sides than it has room
// for. One that asks for more keeps what it got, goes on asking for the rest,
// and what comes to it meanwhile is carried all the same: by a connection
// that was ready, or by one made for it.
func TestStandbyBeyondWhatTheRelayHolds(t *testing.T) {
	l := setup(t, 2) // room for two, and the access side keeps two
	eventually(t, func() bool { return l.status().Warm == 2 })
	p := l.path("access")
	c := loadTest(t, p).Config
	c.Pool = 6
	writeTest(t, p, c)
	must(t, l.access.Reload(p))
	eventually(t, func() bool { return l.access.Engine().Log.Count("register_failed") > 0 })
	for range 8 {
		must(t, call(l.Local, []byte("carried all the same")))
		if n := l.status().Warm; n > 2 {
			t.Fatalf("中继只有 2 条预备连接的名额，却保持了 %d 条", n)
		}
	}
	eventually(t, func() bool { return l.status().Warm == 2 })
}
func TestDoctorRequiresAccess(t *testing.T) {
	if Doctor(&Settings{Config: Config{Role: "relay"}}) == nil {
		t.Fatal("invalid role")
	}
}
func TestOpeningRejectsNoBusiness(t *testing.T) {
	l := setup(t, 8)
	l.echo.Close()
	if call(l.Local, []byte("test")) == nil {
		t.Fatal("closed target")
	}
	if !l.status().LastOK.IsZero() || l.status().Bytes > 0 {
		t.Fatal("target failure cannot be a successful forward")
	}
}

func TestBurstGrowsAndRetires(t *testing.T) {
	l := setup(t, 24)
	for _, role := range []string{"relay", "device"} {
		p := l.path(role)
		c := loadTest(t, p).Config
		c.BurstPool = 6
		c.BurstHold = time.Second
		writeTest(t, p, c)
		s := l.relay
		if role == "device" {
			s = l.device
		}
		must(t, s.Reload(p))
	}
	eventually(t, l.ready)
	for range 8 {
		must(t, call(l.Local, []byte("burst")))
	}
	eventually(t, func() bool { s := l.status(); return s.Spare == 10 && s.Extra == 6 })
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 5*time.Second)
	must(t, send(c, 'x'))
	_, e = One(c)
	must(t, e)
	eventually(t, func() bool { s := l.status(); return s.Spare == 4 && s.Extra == 0 })
	must(t, send(c, 'y'))
	v, e := One(c)
	must(t, e)
	if v != 'y' {
		t.Fatal("pool retirement affected an active stream")
	}
}
