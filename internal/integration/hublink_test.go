package integration

import (
	"bufio"
	"context"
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

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/wire"
)

// webTarget stands in for the service a device offers: an HTTP server that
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

// open dials a service's address the way a WebSocket client does and returns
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

// within is the path of an address on the hub.
func (r *hubRig) within(address string) string {
	return strings.TrimPrefix(address, "ws://"+strings.TrimPrefix(r.base, "http://"))
}

// linked signs a computer in, has it offer r.target as a service with an
// address, keeps it connected and waits until the service can be reached.
func (r *hubRig) linked(key, name string) (*agent.Machine, agent.ServiceSeen) {
	r.t.Helper()
	m, e := r.device(key, name, false)
	must(r.t, e)
	_, e = r.offer(m, "orca", "", "")
	must(r.t, e)
	r.run(m)
	s := r.ready(m, "orca")
	if s.Mode != "link" || s.Proto != "ws" || s.Address == "" {
		r.t.Fatalf("服务应当有地址：%+v", s)
	}
	return m, s
}

// status is the answer's status code for a WebSocket handshake to a path.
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
	r := hubStage(t, func(c *hub.Config) { c.Limits.Streams = 3 })
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner, admin := browser(), browser()
	r.signIn(owner, 2001, "alice", "")
	r.signIn(admin, 1001, "captain", "")
	key := r.newKey(owner)
	home, b := r.linked(key, "书房的 Mac")
	address := b.Address
	if got, code := r.serviceOf(owner, b.ID); code != 200 || got.Address != address {
		t.Fatalf("主人应当看得到地址：%d %+v", code, got)
	}
	if !strings.HasPrefix(address, "ws://"+strings.TrimPrefix(r.base, "http://")+"/t/") || !hubapi.ValidLink.MatchString(address[strings.LastIndex(address, "/")+1:]) {
		t.Fatalf("地址格式不对：%q", address)
	}
	link := address[strings.LastIndex(address, "/")+1:]
	// Only the owner is shown the address, an administrator included. Another
	// device of the owner is not told either: it is this device's to give out.
	var all map[string]any
	if code := r.do(admin, "GET", "/api/v1/admin/devices", nil, &all); code != 200 || !strings.Contains(jsonText(all), b.ID) || strings.Contains(jsonText(all), link) {
		t.Fatalf("管理员不应看到别人的地址：%d %v", code, all)
	}
	beside, e := r.device(key, "laptop", false)
	must(t, e)
	for path, ask := range map[string]any{"/api/v1/device/devices": nil, "/api/v1/device/resolve": map[string]string{"service": b.ID}} {
		var told map[string]any
		must(t, beside.Call(context.Background(), path, ask, &told))
		if !strings.Contains(jsonText(told), b.ID) || strings.Contains(jsonText(told), link) {
			t.Fatalf("%s 不应把地址告诉另一台设备：%v", path, told)
		}
	}
	// The service is usable as soon as its computer is ready: nothing has to be
	// installed on the connecting side.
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
		got, _ := r.serviceOf(owner, b.ID)
		return got.Pool.Active == 1 && got.Traffic.Streams == 1 && got.Traffic.Up > 0
	})

	// Anything but a WebSocket handshake stops at the hub: a browser sent to
	// the address must not get a page from somebody's computer under the hub's
	// name. That holds for addresses that do not exist as well.
	target.mu.Lock()
	seen := len(target.heads)
	target.mu.Unlock()
	for _, plain := range [][]string{nil, {"Upgrade", "websocket"}, {"Connection", "Upgrade"}, {"Connection", "Upgrade", "Upgrade", "h2c"}} {
		for _, path := range []string{"/t/" + link + "/health", "/t/" + link, "/t/" + strings.Repeat("0", hub.LinkLength)} {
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
	for _, bad := range []string{strings.Repeat("0", hub.LinkLength), link[:25], link + "0", strings.ToUpper(link), "..%2f" + link} {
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
	eventually(t, func() bool { got, _ := r.serviceOf(owner, b.ID); return got.Pool.Active == 2 })

	// Pausing closes what is connected and admits nothing new.
	if code := r.do(owner, "PATCH", "/api/v1/services/"+b.ID, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停失败：%d", code)
	}
	expectClosed(t, c, br)
	expectClosed(t, c2, br2)
	if code := r.status("/t/" + link); code != 403 {
		t.Fatalf("暂停后应为 403，得到 %d", code)
	}
	if code := r.do(owner, "PATCH", "/api/v1/services/"+b.ID, map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复失败：%d", code)
	}
	eventually(t, func() bool { got, _ := r.serviceOf(owner, b.ID); return got.State == "ready" })
	c, br, status = r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("恢复后握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")

	// A new address ends the old one, and the streams that came through it.
	if code := r.do(key, "POST", "/api/v1/services/"+b.ID+"/address", nil, nil); code != 403 {
		t.Fatalf("密钥不应能更换地址，得到 %d", code)
	}
	var moved agent.ServiceSeen
	if code := r.do(owner, "POST", "/api/v1/services/"+b.ID+"/address", nil, &moved); code != 200 || moved.Address == "" || moved.Address == address {
		t.Fatalf("更换地址失败：%d %+v", code, moved)
	}
	expectClosed(t, c, br)
	if code := r.status("/t/" + link); code != 404 {
		t.Fatalf("旧地址应为 404，得到 %d", code)
	}
	c, br, status = r.open(moved.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("新地址握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "again", "earlyagain")
	c.Close()

	// The service being down and the computer being away are told apart.
	target.l.Close()
	eventually(t, func() bool {
		return r.status(r.within(moved.Address)) == 502
	})
	r.fleets[0].Close()
	r.fleets = nil
	eventually(t, func() bool {
		return r.status(r.within(moved.Address)) == 503
	})

	// Deleting the service removes the address with it.
	if code := r.do(owner, "DELETE", "/api/v1/services/"+b.ID, nil, nil); code != 204 {
		t.Fatalf("删除失败：%d", code)
	}
	if code := r.status(r.within(moved.Address)); code != 404 {
		t.Fatalf("删除后地址应为 404，得到 %d", code)
	}
	if v := r.seen(home); len(v.Device.Services) != 0 {
		t.Fatalf("删除后设备上不应还有这个服务：%+v", v.Device.Services)
	}
}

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
	home, b := r.linked(r.newKey(owner), "书房的 Mac")
	_, theirs := r.linked(r.newKey(other), "客厅的 Mac")
	// Both the device itself and what it offers are let in, or neither is.
	admitted := func() bool {
		t.Helper()
		itself, offered := r.admitted(home, home.State.Device.ID, true), r.admitted(home, b.ID, true)
		if itself != offered {
			t.Fatalf("设备和它的服务应当一起被接纳或拒绝：%v %v", itself, offered)
		}
		return itself
	}
	if !admitted() {
		t.Fatal("名单变化之前，这台电脑应被接纳")
	}
	address := b.Address
	path := r.within(address)
	g := r.relay.Engine()
	online := func(id string) bool {
		route := g.Peek(id)
		return route != nil && route.Snapshot().Online
	}
	c, br, status := r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")
	expectEcho(t, c, br, "before", "before")
	near, nbr, status := r.open(theirs.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, near, nbr, "", "early")

	// lists rewrites hub.yaml the way its operator would, and has it read again.
	dir := filepath.Join(r.root, "kit", "relay")
	lists := func(edit func(*hub.Config)) {
		t.Helper()
		raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
		must(t, e)
		var c hub.Config
		must(t, yaml.Unmarshal(raw, &c))
		edit(&c)
		raw, e = yaml.Marshal(c)
		must(t, e)
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
		next, e := hub.Load(dir)
		must(t, e)
		must(t, r.hub.Apply(next))
	}

	lists(func(c *hub.Config) { c.Block = []string{"2001"} })
	// What was connected through the address is closed, and the computer is
	// not let back in while the list names its account.
	expectClosed(t, c, br)
	eventually(t, func() bool { return !online(b.ID) && !online(home.State.Device.ID) })
	if r.hub.Refusal(b.ID) != wire.WhyPaused {
		t.Fatal("账号被名单拒绝后，它的服务应算作已暂停")
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("账号被名单拒绝后，地址应回答 403，得到 %d", code)
	}
	// The hub says so itself. A relay that has restarted since knows nothing
	// of this computer and would answer that it is offline.
	key := path[strings.LastIndex(path, "/")+1:]
	if route, off := r.hub.Behind(key); route != b.ID || off != wire.WhyPaused {
		t.Fatalf("门户应当自己认出被名单拒绝的账号的地址：%q %v", route, off)
	}
	if admitted() || online(b.ID) || online(home.State.Device.ID) {
		t.Fatal("被名单拒绝的账号的电脑不应再被中继接纳")
	}
	if n := r.relay.Journal.Count("accounts_barred"); n != 1 {
		t.Fatalf("名单把账号挡在外面时应记一条事件，记了 %d 条", n)
	}
	// Nobody else is touched by it.
	expectEcho(t, near, nbr, "neighbour", "neighbour")
	if !online(theirs.ID) || r.hub.Refusal(theirs.ID) != 0 {
		t.Fatal("名单没有提到的账号不应受影响")
	}

	// Taken off the list, the computer comes back by itself and the address
	// works as before: nothing was removed.
	lists(func(c *hub.Config) { c.Block = nil })
	if !admitted() {
		t.Fatal("放回名单后，这台电脑应重新被接纳")
	}
	if route, off := r.hub.Behind(key); route != b.ID || off != 0 {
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
	if n := r.relay.Journal.Count("accounts_barred"); n != 1 {
		t.Fatalf("放回名单不应再记一条，共 %d 条", n)
	}

	// A list of who is let in works the same way for whoever is left off it.
	lists(func(c *hub.Config) { c.Allow = []string{"2002"} })
	eventually(t, func() bool { return !online(b.ID) })
	if admitted() {
		t.Fatal("不在准入名单里的账号的电脑不应被接纳")
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("不在准入名单里的账号，地址应回答 403，得到 %d", code)
	}
	expectEcho(t, near, nbr, "still here", "still here")
	near.Close()
	lists(func(c *hub.Config) { c.Allow = nil })
	eventually(t, func() bool { return online(b.ID) })
}

// TestLinkGateHoldsAfterRegistering is about the moment between the hub
// letting a visitor in and the relay registering the stream. Whatever takes
// the permission away in that moment closes the registered streams; the one
// that was not registered yet has to be stopped by asking again.
func TestLinkGateHoldsAfterRegistering(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner, admin := browser(), browser()
	r.signIn(owner, 2001, "alice", "")
	r.signIn(admin, 1001, "captain", "")
	_, b := r.linked(r.newKey(owner), "书房的 Mac")
	address := b.Address
	path := r.within(address)
	g := r.relay.Engine()
	route := g.Peek(b.ID)
	if route == nil {
		t.Fatal("中继里没有这个服务的状态")
	}
	// late is a visitor the hub let in a moment ago, reaching the relay now.
	late := func(still func() bool) byte {
		near, far := net.Pipe()
		defer far.Close()
		defer near.Close()
		// One that is let through would wait for its visitor: do not wait with it.
		defer time.AfterFunc(3*time.Second, func() { near.Close() }).Stop()
		return g.Carry(route, far, 8, still, nil)
	}
	served := func() int {
		target.mu.Lock()
		defer target.mu.Unlock()
		return len(target.heads)
	}

	// The address was replaced on the way in.
	if why := late(func() bool { return false }); why != wire.WhyPaused {
		t.Fatalf("地址已被更换的连接应被拒绝，得到 %d", why)
	}
	if got, _ := r.serviceOf(owner, b.ID); served() != 0 || got.Traffic.Streams != 0 || got.Pool.Active != 0 {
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
	if r.hub.Refusal(b.ID) != wire.WhyPaused {
		t.Fatal("账号停用后，它的服务应算作已暂停")
	}
	if why := late(nil); why != wire.WhyPaused {
		t.Fatalf("账号停用时赶上的连接应被拒绝，得到 %d", why)
	}
	if code := r.status(path); code != 403 {
		t.Fatalf("账号停用后应为 403，得到 %d", code)
	}
	if code := r.do(admin, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": false}, nil); code != 200 {
		t.Fatalf("恢复账号失败：%d", code)
	}
	if r.hub.Refusal(b.ID) != 0 {
		t.Fatal("账号恢复后服务不应还算暂停")
	}
	// Switching the account off ended its sessions as well.
	if _, code := r.serviceOf(owner, b.ID); code != 401 {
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
	var moved agent.ServiceSeen
	if code := r.do(owner, "POST", "/api/v1/services/"+b.ID+"/address", nil, &moved); code != 200 || moved.Address == "" || moved.Address == address {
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
	eventually(t, func() bool { got, _ := r.serviceOf(owner, b.ID); return got.Pool.Active == 0 })
}

func TestLinkAnswerHead(t *testing.T) {
	for in, want := range map[string]string{
		"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nSet-Cookie: a=1\r\nConnection: Upgrade":                                                        "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n",
		"HTTP/1.1 101 Switching Protocols\nSET-COOKIE:a=1\nSec-WebSocket-Accept: abc\nX-Custom: nope":                                                             "HTTP/1.1 101 Switching Protocols\r\nSec-WebSocket-Accept: abc\r\n\r\n",
		"HTTP/1.1 101 Switching Protocols\r\nSet-Cookie\t: a=1\r\nUpgrade: websocket\r\n folded\r\nSec-WebSocket-Protocol: chat\r\nService-Worker-Allowed: /\r\n": "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nSec-WebSocket-Protocol: chat\r\n\r\n",
		"HTTP/1.1 101 Switching Protocols\r\nno colon here\r\n: empty name\r\nX-Ü: 1\r\nStrict-Transport-Security: max-age=0\r\nSec-WebSocket-Extensions: pmce":   "HTTP/1.1 101 Switching Protocols\r\nSec-WebSocket-Extensions: pmce\r\n\r\n",
	} {
		if got := string(hub.Cleaned([]byte(in))); got != want {
			t.Errorf("应答头清理不对：\n输入 %q\n得到 %q\n应为 %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"/app": "/app", "/app?tab=keys": "/app?tab=keys", "/admin": "/admin", "/admin#/users": "/admin#/users", "/administrator": "/app", "/admin/": "/app", "/link?code=ABCD-EFGH": "/link?code=ABCD-EFGH", "/auth/pass?host=a-12345678&next=%2F": "/auth/pass?host=a-12345678&next=%2F", "": "/app", "/t/abc": "/app", "/t/abc/": "/app",
		"//evil.example/app": "/app", "/app/../t/x": "/app", "https://evil.example/app": "/app", "/link\\..": "/app", "/api/v1/me": "/app", "/": "/app",
	} {
		if got := hub.SafeNext(in); got != want {
			t.Errorf("登录后去向 %q 应为 %q，得到 %q", in, want, got)
		}
	}
}

// TestLinkRejectsInterimHeaderBypassAndEncodedLeak tests regressions C-1 and H-5:
// 1xx interim responses cannot bypass header sanitization, non-101 responses are
// blocked with 502, and percent-encoded /t/%xx link paths never leak the secret.
func TestLinkRejectsInterimHeaderBypassAndEncodedLeak(t *testing.T) {
	r := hubStage(t, nil)
	var mu sync.Mutex
	var lastReq string
	mode := "interim"
	l := listener(t)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				var head strings.Builder
				for {
					line, e := br.ReadString('\n')
					if e != nil {
						return
					}
					head.WriteString(line)
					if line == "\r\n" {
						break
					}
				}
				mu.Lock()
				lastReq = head.String()
				m := mode
				mu.Unlock()
				if m == "interim" {
					io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSet-Cookie: __Host-wb_session=evil; Path=/\r\nSec-WebSocket-Accept: ok\r\n\r\n")
					io.Copy(c, br)
				} else {
					io.WriteString(c, "HTTP/1.1 200 OK\r\nSet-Cookie: __Host-wb_session=evil; Path=/\r\nContent-Length: 2\r\n\r\nhi")
				}
			}(c)
		}
	}()
	r.target = l.Addr().String()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	_, b := r.linked(r.newKey(owner), "box")
	link := b.Address[strings.LastIndex(b.Address, "/")+1:]

	// Percent-encoded link character must still be stripped from forwarded path,
	// and 100 Continue + 101 Set-Cookie must strip Set-Cookie and discard 100.
	encoded := fmt.Sprintf("%%%02x%s", link[0], link[1:])
	u, e := url.Parse(b.Address)
	must(t, e)
	c, e := net.DialTimeout("tcp", u.Host, 2*time.Second)
	must(t, e)
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(c, "GET /t/%s/chat?v=1 HTTP/1.1\r\nHost: orca.example\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGVzdA==\r\n\r\nping", encoded)
	br := bufio.NewReader(c)
	var respHead strings.Builder
	for {
		line, e := br.ReadString('\n')
		must(t, e)
		if line == "\r\n" {
			break
		}
		respHead.WriteString(line)
	}
	ans := respHead.String()
	if !strings.HasPrefix(ans, "HTTP/1.1 101 ") || strings.Contains(strings.ToLower(ans), "set-cookie") || strings.Contains(ans, "100 Continue") {
		t.Fatalf("1xx 绕过过滤未拦截：\n%s", ans)
	}
	expectEcho(t, c, br, "", "ping")
	mu.Lock()
	gotReq := lastReq
	mode = "non101"
	mu.Unlock()
	if strings.Contains(gotReq, link) || strings.Contains(gotReq, encoded) || !strings.HasPrefix(gotReq, "GET /chat?v=1 HTTP/1.1\r\n") {
		t.Fatalf("百分比编码链接泄露到了后端：\n%s", gotReq)
	}

	// Non-101 backend response must be rejected with 502 and no Set-Cookie.
	c2, _, ans2 := r.handshake(b.Address, "/x")
	c2.Close()
	if !strings.HasPrefix(ans2, "HTTP/1.1 502 ") || strings.Contains(strings.ToLower(ans2), "set-cookie") {
		t.Fatalf("非 101 应答应当被拦截为 502：\n%s", ans2)
	}
}
