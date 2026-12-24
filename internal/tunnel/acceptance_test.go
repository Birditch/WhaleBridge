package tunnel

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManagement(t *testing.T) {
	l := setup(t, 8)
	cfg := loadTest(t, l.path("relay"))
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	api := func(path string, v any, header bool, want int) []byte {
		t.Helper()
		method := "GET"
		if v != nil {
			method = "POST"
		}
		b, _ := json.Marshal(v)
		req, e := http.NewRequest(method, "http://"+l.Admin+path, bytes.NewReader(b))
		must(t, e)
		req.SetBasicAuth("admin", cfg.Token)
		if header {
			req.Header.Set("X-Whale-Admin", "edit")
			req.Header.Set("Content-Type", "application/json")
		}
		res, e := client.Do(req)
		must(t, e)
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("got HTTP %d want %d", res.StatusCode, want)
		}
		data, e := io.ReadAll(res.Body)
		must(t, e)
		for _, secret := range []string{l.Target, cfg.Token, "PRIVATE KEY", cfg.Pins["home"][0]} {
			if bytes.Contains(data, []byte(secret)) {
				t.Fatal("泄露敏感字段")
			}
		}
		return data
	}
	if !bytes.Contains(api("/", nil, false, 200), []byte("鲸桥")) {
		t.Fatal("控制台缺失")
	}
	api("/diagnose", nil, false, 200)
	api("/rule", Rule{Key: "peer/unknown"}, true, 400)
	v := Rule{Key: "peer/home", Alias: "家用电脑", Paused: true}
	api("/rule", v, false, 403)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 3*time.Second)
	must(t, send(c, 'a'))
	_, e = One(c)
	must(t, e)
	api("/rule", v, true, 204)
	if _, e = One(c); e == nil {
		t.Fatal("暂停应断开接入")
	}
	if l.ready() {
		t.Fatal("所有接入已暂停")
	}
	api("/rule", v, true, 409)
	l.relay.Close()
	l.relay = nil
	l.relay = launch(t, l.path("relay"))
	stored := l.relay.report().Rules[v.Key]
	if stored.Alias != v.Alias || !stored.Paused {
		t.Fatal("SQLite 记录未保留")
	}
	if call(l.Local, []byte("paused")) == nil {
		t.Fatal("暂停后可连接")
	}
	stored.Paused = false
	api("/rule", stored, true, 204)
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("ok")))
	route := Rule{Key: "route/orca", Cap: 1, Paused: true}
	api("/rule", route, true, 204)
	if call(l.Local, []byte("paused")) == nil {
		t.Fatal("隧道暂停后可连接")
	}
	route.Paused = false
	route.Revision++
	api("/rule", route, true, 204)
	eventually(t, l.ready)
}
func TestMultiRouteIsolation(t *testing.T) {
	l := setup(t, 16)
	ca, e := OpenCA(filepath.Join(l.Dir, "offline"))
	must(t, e)
	opts := l.Options
	opts.Role = "access"
	opts.ID = "visitor"
	opts.Dir = filepath.Join(l.Dir, "visitor")
	other, e := Issue(opts, ca)
	must(t, e)
	// A second device and identity are authorized for another route only.
	opts.Route = "second"
	opts.Role = "device"
	opts.ID = "seconddev"
	opts.Dir = filepath.Join(l.Dir, "seconddev")
	second, e := Issue(opts, ca)
	must(t, e)
	p := l.path("relay")
	cfg := loadTest(t, p).Config
	cfg.Routes = append(cfg.Routes, Route{Name: "second", Device: "seconddev", Access: []string{"visitor"}})
	cfg.Pins["visitor"] = []string{other}
	cfg.Pins["seconddev"] = []string{second}
	writeTest(t, p, cfg)
	must(t, l.relay.Reload(p))
	newDev := launch(t, l.path("seconddev"))
	defer newDev.Close()
	eventually(t, func() bool { r := l.relay.report(); return r.Routes[0].Ready && r.Routes[1].Ready })
	must(t, call(l.Local, []byte("first")))
	visitor := NewEngine(loadTest(t, l.path("visitor")))
	defer visitor.Stop(false)
	conn, e := visitor.connect(visitor.ByRoute["orca"], 'A')
	must(t, e)
	if _, e = One(conn); e == nil {
		t.Fatal("跨隧道使用凭证")
	}
	conn.Close()
	p = l.path("visitor")
	v := loadTest(t, p).Config
	v.Routes[0].Name = "second"
	writeTest(t, p, v)
	l.access.Close()
	l.access = nil
	l.access = launch(t, p)
	must(t, call(l.Local, []byte("second")))
}
func TestRotation(t *testing.T) {
	l := setup(t, 8)
	ca, e := OpenCA(filepath.Join(l.Dir, "offline"))
	must(t, e)
	o := l.Options
	o.Role = "access"
	o.ID = "home"
	o.Dir = filepath.Join(l.Dir, "rotated")
	newPin, e := Issue(o, ca)
	must(t, e)
	p := l.path("relay")
	c := loadTest(t, p).Config
	c.Pins["home"] = append(c.Pins["home"], newPin)
	writeTest(t, p, c)
	must(t, l.relay.Reload(p))
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("previous")))
	l.access.Close()
	l.access = nil
	l.access = launch(t, l.path("rotated"))
	must(t, call(l.Local, []byte("current")))
	c.Pins["home"] = []string{newPin}
	writeTest(t, p, c)
	must(t, l.relay.Reload(p))
	eventually(t, l.ready)
	must(t, call(l.Local, []byte("after")))
	l.access.Close()
	l.access = nil
	l.access = launch(t, l.path("access"))
	if call(l.Local, []byte("retired")) == nil {
		t.Fatal("旧证书未失效")
	}
}
func TestWebSocketUpgrade(t *testing.T) {
	l := setup(t, 8)
	l.echo.Close()
	var e error
	l.echo, e = net.Listen("tcp", l.Target)
	must(t, e)
	go func(listener net.Listener) {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				Timeout(c, 3*time.Second)
				b := bufio.NewReader(c)
				req, e := http.ReadRequest(b)
				if e != nil || req.URL.Path != "/mock" || req.Header.Get("Upgrade") != "websocket" {
					return
				}
				io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n")
				var frame [8]byte
				if _, e = io.ReadFull(b, frame[:]); e != nil || frame != [8]byte{0x81, 0x82, 1, 2, 3, 4, 'h' ^ 1, 'i' ^ 2} {
					return
				}
				c.Write([]byte{0x81, 2, 'h', 'i'})
			}()
		}
	}(l.echo)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer c.Close()
	Timeout(c, 4*time.Second)
	_, e = io.WriteString(c, "GET /mock HTTP/1.1\r\nHost: loopback.invalid\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	must(t, e)
	b := bufio.NewReader(c)
	r, e := http.ReadResponse(b, nil)
	must(t, e)
	if r.StatusCode != 101 || r.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatal("upgrade")
	}
	_, e = c.Write([]byte{0x81, 0x82, 1, 2, 3, 4, 'h' ^ 1, 'i' ^ 2})
	must(t, e)
	buf := make([]byte, 4)
	_, e = io.ReadFull(b, buf)
	must(t, e)
	if string(buf) != "\x81\x02hi" {
		t.Fatal("frame")
	}
}
func TestDrain(t *testing.T) {
	l := setup(t, 8)
	c, e := net.Dial("tcp", l.Local)
	must(t, e)
	Timeout(c, 2*time.Second)
	must(t, send(c, 'x'))
	_, e = One(c)
	must(t, e)
	done := make(chan struct{})
	relay := l.relay
	l.relay = nil
	go func() { relay.Close(); close(done) }()
	time.Sleep(30 * time.Millisecond)
	must(t, send(c, 'z'))
	v, e := One(c)
	must(t, e)
	if v != 'z' {
		t.Fatal("排空丢失")
	}
	c.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("排空超时")
	}
}
func TestIdleTimeoutAndRate(t *testing.T) {
	l := setup(t, 8)
	p := l.path("relay")
	c := loadTest(t, p).Config
	c.Idle = 350 * time.Millisecond
	c.Rate = 8192
	writeTest(t, p, c)
	must(t, l.relay.Reload(p))
	eventually(t, l.ready)
	start := time.Now()
	must(t, call(l.Local, []byte(strings.Repeat("z", 8192))))
	if time.Since(start) < 700*time.Millisecond {
		t.Fatal("未限速")
	}
	conn, e := net.Dial("tcp", l.Local)
	must(t, e)
	defer conn.Close()
	Timeout(conn, 2*time.Second)
	must(t, send(conn, 'x'))
	_, e = One(conn)
	must(t, e)
	if _, e = One(conn); e == nil || os.IsTimeout(e) {
		t.Fatal("空闲连接未回收")
	}
}
func TestBackoff(t *testing.T) {
	g := NewEngine(&Settings{Config: Defaults()})
	defer g.Stop(false)
	distinct := map[time.Duration]bool{}
	for i := 0; i < 100; i++ {
		d := g.backoff(i)
		if d < g.RetryMin || d > g.RetryMax {
			t.Fatal(d)
		}
		distinct[d] = true
	}
	if len(distinct) < 5 {
		t.Fatal("无抖动")
	}
}
