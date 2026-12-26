package tunnel

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type lab struct {
	Options
	relay, device, access *Service
	echo                  net.Listener
}

func (l *lab) path(role string) string   { return filepath.Join(l.Dir, role, "bridge.yaml") }
func (l *lab) status() Status            { return l.relay.report().Routes[0] }
func (l *lab) ready() bool               { return l.status().Ready }
func setup(t *testing.T, limit int) *lab { t.Helper(); return setupWith(t, limit, nil) }

// setupWith is setup with the three configurations adjusted before anything
// starts.
func setupWith(t *testing.T, limit int, adjust func(role string, c *Config)) *lab {
	t.Helper()
	relay, admin, local, target := listener(t), listener(t), listener(t), listener(t)
	l := &lab{Options: Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: relay.Addr().String(), Listen: relay.Addr().String(), Target: target.Addr().String(), Local: local.Addr().String(), Admin: admin.Addr().String(), Route: "orca"}, echo: target}
	go echoServer(target)
	must(t, Initialize(l.Options))
	for _, role := range []string{"device", "access", "relay"} {
		p := l.path(role)
		c := loadTest(t, p).Config
		c.Pool = min(limit, 4)
		c.BurstPool = 0
		c.Limit = limit
		c.Queue = min(limit, 24)
		c.Heartbeat = 120 * time.Millisecond
		c.Pong = time.Second
		c.Handshake = 2 * time.Second
		c.Dial = time.Second
		c.Wait = 550 * time.Millisecond
		c.Drain = 250 * time.Millisecond
		c.RetryMin = 100 * time.Millisecond
		c.RetryMax = 400 * time.Millisecond
		if role == "access" {
			c.Limit = 64
		}
		// These tests are about the way through the relay. What two ends do
		// when they can meet is in direct_test.go.
		c.Direct = "off"
		if adjust != nil {
			adjust(role, &c)
		}
		writeTest(t, p, c)
	}
	relay.Close()
	admin.Close()
	local.Close()
	t.Cleanup(func() {
		if l.access != nil {
			l.access.Close()
		}
		if l.device != nil {
			l.device.Close()
		}
		if l.relay != nil {
			l.relay.Close()
		}
		l.echo.Close()
	})
	l.relay = launch(t, l.path("relay"))
	l.device = launch(t, l.path("device"))
	l.access = launch(t, l.path("access"))
	eventually(t, l.ready)
	return l
}
func TestConfig(t *testing.T) {
	l := setup(t, 8)
	for _, bad := range []string{"role: invalid", "role: device\nunknown: secret", "role: access\n---\nrole: device", "pool: -1", "idle: broken"} {
		p := l.path("access")
		must(t, os.WriteFile(p, []byte(bad), 0600))
		if _, e := Load(p); e == nil || strings.Contains(e.Error(), "secret") {
			t.Fatal("错误校验或泄露值")
		}
	}
	if Addr("0.0.0.0:80", true) || Addr("localhost:88", true) || Addr("127.0.0.1:0", true) {
		t.Fatal("非法地址通过")
	}
	if Initialize(l.Options) == nil {
		t.Fatal("不得覆盖已有密钥")
	}
}
func TestRoundTripHalfCloseAndConcurrency(t *testing.T) {
	l := setup(t, 32)
	must(t, call(l.Local, bytes.Repeat([]byte{0, 255, 1, 7}, 65536)))
	for range 8 {
		must(t, call(l.Local, []byte("short")))
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if e := call(l.Local, []byte(fmt.Sprint(i))); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	eventually(t, func() bool {
		s := l.status()
		return s.Active == 0 && s.Spare == 4 && !s.LastOK.IsZero() && s.Bytes > 524288
	})
}
func TestIdleAndRestart(t *testing.T) {
	l := setup(t, 8)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 6*time.Second)
	for i := range 2 {
		if i == 1 {
			time.Sleep(1300 * time.Millisecond)
		}
		must(t, send(c, '!'))
		v, e := One(c)
		must(t, e)
		if v != '!' {
			t.Fatal(v)
		}
	}
	l.relay.Close()
	l.relay = nil
	if _, e = One(c); e == nil {
		t.Fatal("旧连接应关闭")
	}
	time.Sleep(300 * time.Millisecond)
	l.relay = launch(t, l.path("relay"))
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("after restart")))
}
func TestLimitAndDown(t *testing.T) {
	l := setup(t, 1)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 4*time.Second)
	must(t, send(c, 'a'))
	_, e = One(c)
	must(t, e)
	eventually(t, func() bool { return l.status().Active == 1 && l.status().Spare == 0 })
	if call(l.Local, []byte("busy")) == nil {
		t.Fatal("突破上限")
	}
	c.Close()
	eventually(t, l.ready)
	l.echo.Close()
	eventually(t, func() bool { return l.status().Online && l.status().Target == "不可达" && !l.ready() })
	if call(l.Local, []byte("down")) == nil {
		t.Fatal("错误的成功")
	}
	l.echo, e = net.Listen("tcp", l.Target)
	must(t, e)
	go echoServer(l.echo)
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("up")))
}
func TestTLSAndRevocation(t *testing.T) {
	l := setup(t, 8)
	a := loadTest(t, l.path("access"))
	if a.TLS.MinVersion != tls.VersionTLS13 {
		t.Fatal("TLS version")
	}
	other := l.Options
	other.Dir = filepath.Join(t.TempDir(), "other")
	must(t, Initialize(other))
	for _, mode := range []string{"wrongca", "wronghost", "nocert", "device"} {
		cfg := a.TLS.Clone()
		switch mode {
		case "wrongca":
			cfg.Certificates = loadTest(t, filepath.Join(other.Dir, "access", "bridge.yaml")).TLS.Certificates
		case "wronghost":
			cfg.ServerName = "wrong.invalid"
		case "nocert":
			cfg.Certificates = nil
		case "device":
			cfg.Certificates = loadTest(t, l.path("device")).TLS.Certificates
		}
		c, e := tls.Dial("tcp", l.Server, cfg)
		if e == nil {
			Timeout(c, time.Second)
			c.Write([]byte("WB\x01A\x04orca"))
			v, e := One(c)
			c.Close()
			if v == '+' || e == nil {
				t.Fatal(mode)
			}
		}
	}
	path := l.path("relay")
	orig := loadTest(t, path).Config
	must(t, os.WriteFile(path, []byte("bad: hidden"), 0600))
	if l.relay.Reload(path) == nil || !l.relay.report().ReloadFailed {
		t.Fatal("invalid update")
	}
	must(t, call(l.Local, []byte("still authorised")))
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 3*time.Second)
	must(t, send(c, 'X'))
	_, e = One(c)
	must(t, e)
	orig.Pins["home"] = []string{strings.Repeat("0", 64)}
	writeTest(t, path, orig)
	must(t, l.relay.Reload(path))
	eventually(t, l.ready)
	if _, e := One(c); e == nil {
		t.Fatal("撤销未断开旧连接")
	}
	if call(l.Local, []byte("x")) == nil {
		t.Fatal("撤销后仍可访问")
	}
	orig.Pins["home"] = []string{Pin(a.Leaf)}
	writeTest(t, path, orig)
	must(t, l.relay.Reload(path))
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("back")))
}
func TestAdmin(t *testing.T) {
	l := setup(t, 8)
	r, e := http.Get("http://" + l.Admin + "/diagnose")
	must(t, e)
	r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatal("匿名访问")
	}
	must(t, Inspect(loadTest(t, l.path("relay")), "health"))
}
