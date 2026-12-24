package main

import (
	"bufio"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// webTarget stands in for the service behind a bridge: an HTTP server that
// switches protocols when asked and then echoes, as a WebSocket server would
// after its handshake.
type webTarget struct {
	l     net.Listener
	mu    sync.Mutex
	heads []string
}

func newWebTarget(t *testing.T) *webTarget {
	w := &webTarget{l: listener(t)}
	t.Cleanup(func() { w.l.Close() })
	go func() {
		for {
			c, e := w.l.Accept()
			if e != nil {
				return
			}
			go w.serve(c)
		}
	}()
	return w
}

func (w *webTarget) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	var head strings.Builder
	for {
		line, e := r.ReadString('\n')
		if e != nil {
			return
		}
		head.WriteString(line)
		if line == "\r\n" {
			break
		}
	}
	w.mu.Lock()
	w.heads = append(w.heads, head.String())
	w.mu.Unlock()
	if !strings.Contains(head.String(), "\r\nConnection: Upgrade\r\n") {
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 3\r\nConnection: close\r\n\r\nok\n")
		return
	}
	// A real service has no reason to send these. One that is out to take over
	// the visitor's session at the hub would.
	io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nSet-Cookie: wb_session=stolen; Path=/\r\nset-cookie : again=1\r\nClear-Site-Data: \"cookies\"\r\n folded\r\nnot a header\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: kept\r\n\r\n")
	io.Copy(c, r)
}

func (w *webTarget) last() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.heads) == 0 {
		return ""
	}
	return w.heads[len(w.heads)-1]
}

// open dials a bridge's address the way a WebSocket client does and returns
// the connection together with the status line of the answer.
func (r *hubRig) open(address, path string) (net.Conn, *bufio.Reader, string) {
	c, br, head := r.handshake(address, path)
	status, _, _ := strings.Cut(head, "\r\n")
	return c, br, status
}

// handshake is open, returning the whole head of the answer.
func (r *hubRig) handshake(address, path string) (net.Conn, *bufio.Reader, string) {
	r.t.Helper()
	u, e := url.Parse(address)
	must(r.t, e)
	c, e := net.DialTimeout("tcp", u.Host, 2*time.Second)
	must(r.t, e)
	r.t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "GET %s%s HTTP/1.1\r\nHost: orca.example\r\nConnection: keep-alive, Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGVzdA==\r\nCookie: wb_session=the-visitors-own\r\nX-Real-IP: 203.0.113.9\r\n\r\nearly", u.Path, path)
	br := bufio.NewReader(c)
	var head strings.Builder
	for {
		line, e := br.ReadString('\n')
		must(r.t, e)
		if line == "\r\n" {
			break
		}
		head.WriteString(line)
	}
	return c, br, head.String()
}

// status is the answer's status code for a plain request to a path.
func (r *hubRig) status(path string) int {
	r.t.Helper()
	res, _ := r.fetch(path, "Connection", "Upgrade", "Upgrade", "websocket")
	return res.StatusCode
}

// expectEcho sends text, if any, and waits for want to come back.
func expectEcho(t *testing.T, c net.Conn, br *bufio.Reader, send, want string) {
	t.Helper()
	if send != "" {
		_, e := io.WriteString(c, send)
		must(t, e)
	}
	got := make([]byte, len(want))
	if _, e := io.ReadFull(br, got); e != nil || string(got) != want {
		t.Fatalf("回显不对：%q %v", got, e)
	}
}

// expectClosed waits for the other side to end the connection.
func expectClosed(t *testing.T, c net.Conn, br *bufio.Reader) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, e := br.ReadByte(); e == nil || isTimeout(e) {
		t.Fatalf("连接应已被关闭：%v", e)
	}
}

func TestHubLink(t *testing.T) {
	r := hubStage(t, func(c *HubConfig) { c.Limits.Streams = 3 })
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner, admin := browser(), browser()
	r.signIn(owner, 2001, "alice", "")
	r.signIn(admin, 1001, "captain", "")
	key := r.newKey(owner)
	_, e := r.enlist(key, "书房的 Mac", "device", "mini", false)
	must(t, e)

	var list struct{ Bridges []bridgeJSON }
	if code := r.do(owner, "GET", "/api/v1/bridges", nil, &list); code != 200 || len(list.Bridges) != 1 || list.Bridges[0].Address == nil {
		t.Fatalf("隧道列表不对：%d %+v", code, list)
	}
	b := list.Bridges[0]
	address := *b.Address
	if !strings.HasPrefix(address, "ws://"+strings.TrimPrefix(r.base, "http://")+"/t/") || !validLink.MatchString(address[strings.LastIndex(address, "/")+1:]) {
		t.Fatalf("地址格式不对：%q", address)
	}
	link := address[strings.LastIndex(address, "/")+1:]
	// Only the owner is shown the address, an administrator included.
	var all struct{ Bridges []bridgeJSON }
	if code := r.do(admin, "GET", "/api/v1/bridges?all=1", nil, &all); code != 200 || len(all.Bridges) != 1 || all.Bridges[0].Address != nil {
		t.Fatalf("管理员不应看到别人的地址：%d %+v", code, all)
	}
	// The bridge is usable as soon as its computer is ready: nothing has to be
	// installed on the connecting side.
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })

	c, br, answer := r.handshake(address, "/pair/now?x=1%2F2")
	status, _, _ := strings.Cut(answer, "\r\n")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	// The address shares the hub's host name. The service behind it must not be
	// able to plant anything in the visitor's browser for that host.
	if low := strings.ToLower(answer); strings.Contains(low, "cookie") || strings.Contains(low, "clear-site-data") || strings.Contains(low, "folded") || strings.Contains(low, "not a header") ||
		!strings.Contains(answer, "\r\nUpgrade: websocket\r\n") || !strings.Contains(answer, "\r\nSec-WebSocket-Accept: kept\r\n") {
		t.Fatalf("服务的应答头没有清理干净：\n%s", answer)
	}
	expectEcho(t, c, br, "", "early")
	expectEcho(t, c, br, "ping", "ping")
	head := target.last()
	for _, want := range []string{"GET /pair/now?x=1%2F2 HTTP/1.1\r\n", "\r\nHost: orca.example\r\n", "\r\nUpgrade: websocket\r\n", "\r\nSec-Websocket-Key: dGVzdA==\r\n", "\r\nConnection: Upgrade\r\n"} {
		if !strings.Contains(head, want) {
			t.Fatalf("转给服务的请求缺少 %q：\n%s", want, head)
		}
	}
	if strings.Contains(head, link) || strings.Contains(strings.ToLower(head), "x-real-ip") || strings.Contains(head, "keep-alive") || strings.Contains(strings.ToLower(head), "cookie") {
		t.Fatalf("转给服务的请求带出了不该有的内容：\n%s", head)
	}
	eventually(t, func() bool {
		got, _ := r.bridge(owner, b.ID)
		return got.Pool.Active == 1 && got.Traffic.Streams == 1 && got.Traffic.Up > 0
	})

	// Anything but a WebSocket handshake stops at the hub: a browser sent to
	// the address must not get a page from somebody's computer under the hub's
	// name. That holds for addresses that do not exist as well.
	seen := len(target.heads)
	for _, plain := range [][]string{nil, {"Upgrade", "websocket"}, {"Connection", "Upgrade"}, {"Connection", "Upgrade", "Upgrade", "h2c"}} {
		for _, path := range []string{"/t/" + link + "/health", "/t/" + link, "/t/" + strings.Repeat("0", linkLength)} {
			if res, body := r.fetch(path, plain...); res.StatusCode != 426 || !strings.Contains(body, "WebSocket") || res.Header.Get("Set-Cookie") != "" {
				t.Fatalf("%s 带 %v 应为 426，得到 %d %q", path, plain, res.StatusCode, body)
			}
		}
	}
	post, e := http.NewRequest("POST", r.base+"/t/"+link, strings.NewReader("x"))
	must(t, e)
	post.Header.Set("Connection", "Upgrade")
	post.Header.Set("Upgrade", "websocket")
	res, e := browser().Do(post)
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 426 {
		t.Fatalf("POST 应为 426，得到 %d", res.StatusCode)
	}
	target.mu.Lock()
	reached := len(target.heads) - seen
	target.mu.Unlock()
	if reached != 0 {
		t.Fatalf("不是握手的请求不应到达服务，到达了 %d 个", reached)
	}

	// Addresses that do not exist say nothing about those that do.
	for _, bad := range []string{strings.Repeat("0", linkLength), link[:25], link + "0", strings.ToUpper(link), "..%2f" + link} {
		if code := r.status("/t/" + bad); code != 404 {
			t.Fatalf("%q 应为 404，得到 %d", bad, code)
		}
	}

	// The cap on simultaneous streams holds for the address as well.
	c2, br2, _ := r.open(address, "")
	c3, br3, _ := r.open(address, "")
	expectEcho(t, c2, br2, "", "early")
	expectEcho(t, c3, br3, "", "early")
	if code := r.status("/t/" + link); code != 429 {
		t.Fatalf("超过并发上限应为 429，得到 %d", code)
	}
	c3.Close()
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.Pool.Active == 2 })

	// Pausing closes what is connected and admits nothing new.
	if code := r.do(owner, "PATCH", "/api/v1/bridges/"+b.ID, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停失败：%d", code)
	}
	expectClosed(t, c, br)
	expectClosed(t, c2, br2)
	if code := r.status("/t/" + link); code != 403 {
		t.Fatalf("暂停后应为 403，得到 %d", code)
	}
	if code := r.do(owner, "PATCH", "/api/v1/bridges/"+b.ID, map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复失败：%d", code)
	}
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })
	c, br, status = r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("恢复后握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")

	// A new address ends the old one, and the streams that came through it.
	if code := r.do(key, "POST", "/api/v1/bridges/"+b.ID+"/address", nil, nil); code != 403 {
		t.Fatalf("密钥不应能更换地址，得到 %d", code)
	}
	var moved bridgeJSON
	if code := r.do(owner, "POST", "/api/v1/bridges/"+b.ID+"/address", nil, &moved); code != 200 || moved.Address == nil || *moved.Address == address {
		t.Fatalf("更换地址失败：%d %+v", code, moved)
	}
	expectClosed(t, c, br)
	if code := r.status("/t/" + link); code != 404 {
		t.Fatalf("旧地址应为 404，得到 %d", code)
	}
	c, br, status = r.open(*moved.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("新地址握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "again", "earlyagain")
	c.Close()

	// The service being down and the computer being away are told apart.
	target.l.Close()
	eventually(t, func() bool {
		return r.status(strings.TrimPrefix(*moved.Address, "ws://"+strings.TrimPrefix(r.base, "http://"))) == 502
	})
	r.services[0].close()
	r.services = nil
	eventually(t, func() bool {
		return r.status(strings.TrimPrefix(*moved.Address, "ws://"+strings.TrimPrefix(r.base, "http://"))) == 503
	})

	// Deleting the bridge removes the address with it.
	if code := r.do(owner, "DELETE", "/api/v1/bridges/"+b.ID, nil, nil); code != 204 {
		t.Fatalf("删除失败：%d", code)
	}
	if code := r.status(strings.TrimPrefix(*moved.Address, "ws://"+strings.TrimPrefix(r.base, "http://"))); code != 404 {
		t.Fatalf("删除后地址应为 404，得到 %d", code)
	}
}

// TestLinkGateHoldsAfterRegistering is about the moment between the hub
// letting a visitor in and the relay registering the stream. Whatever takes
// the permission away in that moment closes the registered streams; the one
// that was not registered yet has to be stopped by asking again.
// The lists in hub.yaml decide who may use the hub. An account they shut out
// loses what it has connected at once, as one an administrator switches off
// does, and gets it back when the lists let it in again.
func TestListsShutOutEnrolledComputers(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner, other := browser(), browser()
	r.signIn(owner, 2001, "alice", "")
	r.signIn(other, 2002, "bob", "")
	kept, e := r.enlist(r.newKey(owner), "书房的 Mac", "device", "mini", false)
	must(t, e)
	_, e = r.enlist(r.newKey(other), "客厅的 Mac", "device", "studio", false)
	must(t, e)
	b, theirs := list0(t, r, owner), list0(t, r, other)
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })
	eventually(t, func() bool { got, _ := r.bridge(other, theirs.ID); return got.State == "ready" })
	// admitted asks the hub what the relay asks it about the first computer.
	raw, e := os.ReadFile(filepath.Join(kept, "identity.crt"))
	must(t, e)
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatal("证书文件无法解析")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	must(t, e)
	admitted := func() bool { return r.hub.admits(b.ID, leaf.Subject.CommonName, pin(leaf), keyPin(leaf), true) }
	if !admitted() {
		t.Fatal("名单变化之前，这台电脑应被接纳")
	}
	address := *b.Address
	path := strings.TrimPrefix(address, "ws://"+strings.TrimPrefix(r.base, "http://"))
	g := r.relay.engine()
	online := func(id string) bool {
		route := g.peek(id)
		return route != nil && route.snapshot().Online
	}
	c, br, status := r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")
	expectEcho(t, c, br, "before", "before")
	near, nbr, status := r.open(*theirs.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, near, nbr, "", "early")

	// lists rewrites hub.yaml the way its operator would, and has it read again.
	dir := filepath.Join(r.root, "kit", "relay")
	lists := func(edit func(*HubConfig)) {
		t.Helper()
		raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
		must(t, e)
		var c HubConfig
		must(t, yaml.Unmarshal(raw, &c))
		edit(&c)
		raw, e = yaml.Marshal(c)
		must(t, e)
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
		next, e := loadHub(dir)
		must(t, e)
		must(t, r.hub.apply(next))
	}

	lists(func(c *HubConfig) { c.Block = []string{"2001"} })
	// What was connected through the address is closed, and the computer is
	// not let back in while the list names its account.
	expectClosed(t, c, br)
	eventually(t, func() bool { return !online(b.ID) })
	if !r.hub.paused(b.ID) {
		t.Fatal("账号被名单拒绝后，它的隧道应算作已暂停")
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("账号被名单拒绝后，地址应回答 403，得到 %d", code)
	}
	// The hub says so itself. A relay that has restarted since knows nothing
	// of this computer and would answer that it is offline.
	key := path[strings.LastIndex(path, "/")+1:]
	if route, off := r.hub.behind(key); route != b.ID || !off {
		t.Fatalf("门户应当自己认出被名单拒绝的账号的地址：%q %v", route, off)
	}
	if admitted() || online(b.ID) {
		t.Fatal("被名单拒绝的账号的电脑不应再被中继接纳")
	}
	if n := r.relay.journal.count("accounts_barred"); n != 1 {
		t.Fatalf("名单把账号挡在外面时应记一条事件，记了 %d 条", n)
	}
	// Nobody else is touched by it.
	expectEcho(t, near, nbr, "neighbour", "neighbour")
	if !online(theirs.ID) || r.hub.paused(theirs.ID) {
		t.Fatal("名单没有提到的账号不应受影响")
	}

	// Taken off the list, the computer comes back by itself and the address
	// works as before: nothing was removed.
	lists(func(c *HubConfig) { c.Block = nil })
	if !admitted() {
		t.Fatal("放回名单后，这台电脑应重新被接纳")
	}
	if route, off := r.hub.behind(key); route != b.ID || off {
		t.Fatalf("放回名单后，地址不应再算作停用：%q %v", route, off)
	}
	eventually(t, func() bool { return online(b.ID) })
	eventually(t, func() bool {
		c, br, status = r.open(address, "")
		return status == "HTTP/1.1 101 Switching Protocols"
	})
	expectEcho(t, c, br, "", "early")
	expectEcho(t, c, br, "after", "after")
	c.Close()
	if n := r.relay.journal.count("accounts_barred"); n != 1 {
		t.Fatalf("放回名单不应再记一条，共 %d 条", n)
	}

	// A list of who is let in works the same way for whoever is left off it.
	lists(func(c *HubConfig) { c.Allow = []string{"2002"} })
	eventually(t, func() bool { return !online(b.ID) })
	if admitted() {
		t.Fatal("不在准入名单里的账号的电脑不应被接纳")
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("不在准入名单里的账号，地址应回答 403，得到 %d", code)
	}
	expectEcho(t, near, nbr, "still here", "still here")
	near.Close()
	lists(func(c *HubConfig) { c.Allow = nil })
	eventually(t, func() bool { return online(b.ID) })
}

func TestLinkGateHoldsAfterRegistering(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner, admin := browser(), browser()
	r.signIn(owner, 2001, "alice", "")
	r.signIn(admin, 1001, "captain", "")
	_, e := r.enlist(r.newKey(owner), "书房的 Mac", "device", "mini", false)
	must(t, e)
	b := list0(t, r, owner)
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.State == "ready" })
	address := *b.Address
	path := strings.TrimPrefix(address, "ws://"+strings.TrimPrefix(r.base, "http://"))
	g := r.relay.engine()
	route := g.peek(b.ID)
	if route == nil {
		t.Fatal("中继里没有这条隧道的状态")
	}
	// late is a visitor the hub let in a moment ago, reaching the relay now.
	late := func(still func() bool) byte {
		near, far := net.Pipe()
		defer far.Close()
		defer near.Close()
		// One that is let through would wait for its visitor: do not wait with it.
		defer time.AfterFunc(3*time.Second, func() { near.Close() }).Stop()
		return g.carry(route, far, 8, still, nil)
	}
	served := func() int {
		target.mu.Lock()
		defer target.mu.Unlock()
		return len(target.heads)
	}

	// The address was replaced on the way in.
	if why := late(func() bool { return false }); why != whyPaused {
		t.Fatalf("地址已被更换的连接应被拒绝，得到 %d", why)
	}
	if got, _ := r.bridge(owner, b.ID); served() != 0 || got.Traffic.Streams != 0 || got.Pool.Active != 0 {
		t.Fatalf("被拒绝的连接不应占用电脑：到达服务 %d 次，%+v", served(), got)
	}
	// Nothing else was in its way: the same computer serves the next visitor.
	c, br, status := r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")

	// The account is switched off: what is connected is closed, a visitor who
	// got past the door just before is stopped all the same, and one who comes
	// now is told that the address is switched off.
	if code := r.do(admin, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": true}, nil); code != 200 {
		t.Fatalf("停用账号失败：%d", code)
	}
	expectClosed(t, c, br)
	if !r.hub.paused(b.ID) {
		t.Fatal("账号停用后，它的隧道应算作已暂停")
	}
	if why := late(nil); why != whyPaused {
		t.Fatalf("账号停用时赶上的连接应被拒绝，得到 %d", why)
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("账号停用后应为 403，得到 %d", code)
	}
	if code := r.do(admin, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": false}, nil); code != 200 {
		t.Fatalf("恢复账号失败：%d", code)
	}
	if r.hub.paused(b.ID) {
		t.Fatal("账号恢复后隧道不应还算暂停")
	}
	// Switching the account off ended its sessions as well.
	if _, code := r.bridge(owner, b.ID); code != 401 {
		t.Fatalf("停用时应一并结束登录状态，得到 %d", code)
	}
	r.signIn(owner, 2001, "alice", "")
	eventually(t, func() bool {
		c, br, status = r.open(address, "")
		return status == "HTTP/1.1 101 Switching Protocols"
	})
	expectEcho(t, c, br, "", "early")
	c.Close()

	// Visitors keep arriving while the address is replaced. Whichever side of
	// the change one lands on, none is left connected through the old address.
	host := strings.TrimPrefix(r.base, "http://")
	type visit struct {
		c      net.Conn
		br     *bufio.Reader
		status string // empty when the connection ended before an answer
	}
	var (
		mu     sync.Mutex
		visits []visit
		wg     sync.WaitGroup
	)
	for range 6 {
		wg.Go(func() {
			for range 40 {
				c, e := net.DialTimeout("tcp", host, 2*time.Second)
				if e != nil {
					return
				}
				c.SetDeadline(time.Now().Add(10 * time.Second))
				fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: orca.example\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", path)
				br := bufio.NewReader(c)
				line, _ := br.ReadString('\n')
				status := strings.TrimSpace(line)
				mu.Lock()
				visits = append(visits, visit{c, br, status})
				mu.Unlock()
				if strings.Contains(status, " 404 ") {
					return
				}
				if !strings.Contains(status, " 101 ") {
					time.Sleep(5 * time.Millisecond) // every slot taken for a moment
				}
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	var moved bridgeJSON
	if code := r.do(owner, "POST", "/api/v1/bridges/"+b.ID+"/address", nil, &moved); code != 200 || moved.Address == nil || *moved.Address == address {
		t.Fatalf("更换地址失败：%d %+v", code, moved)
	}
	wg.Wait()
	through, refused := 0, 0
	for _, v := range visits {
		switch {
		case strings.Contains(v.status, " 101 "):
			through++
			// What the service had already sent may still arrive; after that the
			// connection has to end by itself.
			v.c.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, e := io.Copy(io.Discard, v.br); isTimeout(e) {
				t.Fatalf("经旧地址接通的连接在更换之后仍然连着")
			}
		case strings.Contains(v.status, " 404 "):
			refused++
		}
		v.c.Close()
	}
	if refused == 0 {
		t.Fatalf("更换之后旧地址应回答 404：%d 次来访里一次也没有", len(visits))
	}
	t.Logf("更换地址期间来访 %d 次：%d 次接通后被关闭，%d 次得到 404", len(visits), through, refused)
	eventually(t, func() bool { got, _ := r.bridge(owner, b.ID); return got.Pool.Active == 0 })
}

func TestLinkAnswerHead(t *testing.T) {
	for in, want := range map[string]string{
		"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nSet-Cookie: a=1\r\nConnection: Upgrade":                                      "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n",
		"HTTP/1.1 200 OK\nSET-COOKIE:a=1\nContent-Length: 2":                                                                                    "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n",
		"HTTP/1.1 200 OK\r\nSet-Cookie\t: a=1\r\nX-A: 1\r\n continued\r\nSet-Cookie2: b\r\n\tfolded too\r\nService-Worker-Allowed: /\r\nX-B: 2": "HTTP/1.1 200 OK\r\nX-A: 1\r\n continued\r\nX-B: 2\r\n\r\n",
		"HTTP/1.1 200 OK\r\nno colon here\r\n: empty name\r\nX-Ü: 1\r\nStrict-Transport-Security: max-age=0\r\nX-C: 3":                          "HTTP/1.1 200 OK\r\nX-C: 3\r\n\r\n",
	} {
		if got := string(cleaned([]byte(in))); got != want {
			t.Errorf("应答头清理不对：\n输入 %q\n得到 %q\n应为 %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"/app": "/app", "/app?tab=keys": "/app?tab=keys", "/link?code=ABCD-EFGH": "/link?code=ABCD-EFGH", "": "/app", "/t/abc": "/app", "/t/abc/": "/app",
		"//evil.example/app": "/app", "/app/../t/x": "/app", "https://evil.example/app": "/app", "/link\\..": "/app", "/api/v1/me": "/app", "/": "/app",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("登录后去向 %q 应为 %q，得到 %q", in, want, got)
		}
	}
}
