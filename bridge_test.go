package main

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func listener(t *testing.T) net.Listener {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	return l
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func eventually(t *testing.T, f func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("等待状态超时")
}

type lab struct {
	options
	relay, device, access *service
	echo                  net.Listener
}

func echoServer(l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		go func() { defer c.Close(); io.Copy(c, c) }()
	}
}
func (l *lab) path(role string) string { return filepath.Join(l.dir, role, "bridge.yaml") }
func (l *lab) status() Status          { return l.relay.report().Routes[0] }
func (l *lab) ready() bool             { return l.status().Ready }
func loadTest(t *testing.T, file string) *settings {
	t.Helper()
	s, e := load(file)
	must(t, e)
	return s
}
func writeTest(t *testing.T, path string, c Config) {
	t.Helper()
	b, e := yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(path, b, 0600))
}
func launch(t *testing.T, path string) *service {
	t.Helper()
	s, e := serve(loadTest(t, path), false)
	must(t, e)
	return s
}
func setup(t *testing.T, limit int) *lab {
	t.Helper()
	relay, admin, local, target := listener(t), listener(t), listener(t), listener(t)
	l := &lab{options: options{dir: filepath.Join(t.TempDir(), "kit"), server: relay.Addr().String(), listen: relay.Addr().String(), target: target.Addr().String(), local: local.Addr().String(), admin: admin.Addr().String(), route: "orca"}, echo: target}
	go echoServer(target)
	must(t, initialize(l.options))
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
		writeTest(t, p, c)
	}
	relay.Close()
	admin.Close()
	local.Close()
	t.Cleanup(func() {
		if l.access != nil {
			l.access.close()
		}
		if l.device != nil {
			l.device.close()
		}
		if l.relay != nil {
			l.relay.close()
		}
		l.echo.Close()
	})
	l.relay = launch(t, l.path("relay"))
	l.device = launch(t, l.path("device"))
	l.access = launch(t, l.path("access"))
	eventually(t, l.ready)
	return l
}
func call(addr string, b []byte) error {
	c, e := net.DialTimeout("tcp", addr, 2*time.Second)
	if e != nil {
		return e
	}
	defer c.Close()
	timeout(c, 4*time.Second)
	if _, e = c.Write(b); e != nil {
		return e
	}
	if e = c.(*net.TCPConn).CloseWrite(); e != nil {
		return e
	}
	out, e := io.ReadAll(c)
	if e != nil {
		return e
	}
	if !bytes.Equal(out, b) {
		return fmt.Errorf("expected %d, got %d", len(b), len(out))
	}
	return nil
}
func TestConfig(t *testing.T) {
	l := setup(t, 8)
	for _, bad := range []string{"role: invalid", "role: device\nunknown: secret", "role: access\n---\nrole: device", "pool: -1", "idle: broken"} {
		p := l.path("access")
		must(t, os.WriteFile(p, []byte(bad), 0600))
		if _, e := load(p); e == nil || strings.Contains(e.Error(), "secret") {
			t.Fatal("错误校验或泄露值")
		}
	}
	if addr("0.0.0.0:80", true) || addr("localhost:88", true) || addr("127.0.0.1:0", true) {
		t.Fatal("非法地址通过")
	}
	if initialize(l.options) == nil {
		t.Fatal("不得覆盖已有密钥")
	}
}
func TestRoundTripHalfCloseAndConcurrency(t *testing.T) {
	l := setup(t, 32)
	must(t, call(l.local, bytes.Repeat([]byte{0, 255, 1, 7}, 65536)))
	for range 8 {
		must(t, call(l.local, []byte("short")))
	}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if e := call(l.local, []byte(fmt.Sprint(i))); e != nil {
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
	c, e := net.Dial("tcp", l.local)
	must(t, e)
	defer c.Close()
	timeout(c, 6*time.Second)
	for i := range 2 {
		if i == 1 {
			time.Sleep(1300 * time.Millisecond)
		}
		must(t, send(c, '!'))
		v, e := one(c)
		must(t, e)
		if v != '!' {
			t.Fatal(v)
		}
	}
	l.relay.close()
	l.relay = nil
	if _, e = one(c); e == nil {
		t.Fatal("旧连接应关闭")
	}
	time.Sleep(300 * time.Millisecond)
	l.relay = launch(t, l.path("relay"))
	eventually(t, l.ready)
	must(t, call(l.local, []byte("after restart")))
}
func TestLimitAndDown(t *testing.T) {
	l := setup(t, 1)
	c, e := net.Dial("tcp", l.local)
	must(t, e)
	defer c.Close()
	timeout(c, 4*time.Second)
	must(t, send(c, 'a'))
	_, e = one(c)
	must(t, e)
	eventually(t, func() bool { return l.status().Active == 1 && l.status().Spare == 0 })
	if call(l.local, []byte("busy")) == nil {
		t.Fatal("突破上限")
	}
	c.Close()
	eventually(t, l.ready)
	l.echo.Close()
	eventually(t, func() bool { return l.status().Online && l.status().Target == "不可达" && !l.ready() })
	if call(l.local, []byte("down")) == nil {
		t.Fatal("错误的成功")
	}
	l.echo, e = net.Listen("tcp", l.target)
	must(t, e)
	go echoServer(l.echo)
	eventually(t, l.ready)
	must(t, call(l.local, []byte("up")))
}
func TestTLSAndRevocation(t *testing.T) {
	l := setup(t, 8)
	a := loadTest(t, l.path("access"))
	if a.tls.MinVersion != tls.VersionTLS13 {
		t.Fatal("TLS version")
	}
	other := l.options
	other.dir = filepath.Join(t.TempDir(), "other")
	must(t, initialize(other))
	for _, mode := range []string{"wrongca", "wronghost", "nocert", "device"} {
		cfg := a.tls.Clone()
		switch mode {
		case "wrongca":
			cfg.Certificates = loadTest(t, filepath.Join(other.dir, "access", "bridge.yaml")).tls.Certificates
		case "wronghost":
			cfg.ServerName = "wrong.invalid"
		case "nocert":
			cfg.Certificates = nil
		case "device":
			cfg.Certificates = loadTest(t, l.path("device")).tls.Certificates
		}
		c, e := tls.Dial("tcp", l.server, cfg)
		if e == nil {
			timeout(c, time.Second)
			c.Write([]byte("WB\x01A\x04orca"))
			v, e := one(c)
			c.Close()
			if v == '+' || e == nil {
				t.Fatal(mode)
			}
		}
	}
	path := l.path("relay")
	orig := loadTest(t, path).Config
	must(t, os.WriteFile(path, []byte("bad: hidden"), 0600))
	if l.relay.reload(path) == nil || !l.relay.report().ReloadFailed {
		t.Fatal("invalid update")
	}
	must(t, call(l.local, []byte("still authorised")))
	c, e := net.Dial("tcp", l.local)
	must(t, e)
	defer c.Close()
	timeout(c, 3*time.Second)
	must(t, send(c, 'X'))
	_, e = one(c)
	must(t, e)
	orig.Pins["home"] = []string{strings.Repeat("0", 64)}
	writeTest(t, path, orig)
	must(t, l.relay.reload(path))
	eventually(t, l.ready)
	if _, e := one(c); e == nil {
		t.Fatal("撤销未断开旧连接")
	}
	if call(l.local, []byte("x")) == nil {
		t.Fatal("撤销后仍可访问")
	}
	orig.Pins["home"] = []string{pin(a.leaf)}
	writeTest(t, path, orig)
	must(t, l.relay.reload(path))
	eventually(t, l.ready)
	must(t, call(l.local, []byte("back")))
}
func TestAdmin(t *testing.T) {
	l := setup(t, 8)
	r, e := http.Get("http://" + l.admin + "/diagnose")
	must(t, e)
	r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatal("匿名访问")
	}
	must(t, inspect(loadTest(t, l.path("relay")), "health"))
}
