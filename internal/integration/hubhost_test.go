package integration

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/platform"
)

// webRig is a hub that gives web services names of their own, with one device
// of one account behind it. What the device offers is a small site that says
// what it was asked.
type webRig struct {
	*hubRig
	site  *httptest.Server
	owner *http.Client // the browser the account was made in
	key   string
	home  *agent.Machine

	mu      sync.Mutex
	asked   []string      // the paths that reached the site
	release chan struct{} // lets /stream go on
}

// siteSaw is what the site tells about one request.
type siteSaw struct {
	Method string
	Host   string
	Path   string
	Cookie []string
	Header http.Header
	Bytes  int
	Sum    string
}

func webStage(t *testing.T, tune func(*hub.Config)) *webRig {
	t.Helper()
	w := &webRig{release: make(chan struct{})}
	w.site = httptest.NewServer(http.HandlerFunc(w.answer))
	t.Cleanup(w.site.Close)
	w.hubRig = hubStage(t, func(c *hub.Config) {
		c.Tunnel.Domain = "tunnel.test"
		if tune != nil {
			tune(c)
		}
	})
	w.target = strings.TrimPrefix(w.site.URL, "http://")
	w.owner = browser()
	w.signIn(w.owner, 3001, "alice", "")
	w.key = w.newKey(w.owner, "enroll")
	var e error
	w.home, e = w.device(w.key, "home", false)
	must(t, e)
	return w
}

func (w *webRig) answer(rw http.ResponseWriter, q *http.Request) {
	w.mu.Lock()
	w.asked = append(w.asked, q.Method+" "+q.URL.Path)
	w.mu.Unlock()
	switch q.URL.Path {
	case "/stream":
		rw.Header().Set("Content-Type", "text/plain")
		io.WriteString(rw, "one\n")
		rw.(http.Flusher).Flush()
		select {
		case <-w.release:
		case <-q.Context().Done():
			return
		}
		io.WriteString(rw, "two\n")
		return
	case "/big":
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Write(bulk(3 << 20))
		return
	case "/socket":
		c, buf, e := rw.(http.Hijacker).Hijack()
		if e != nil {
			return
		}
		defer c.Close()
		io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		io.Copy(c, buf)
		return
	}
	raw, _ := io.ReadAll(q.Body)
	sum := sha256.Sum256(raw)
	rw.Header().Set("Alt-Svc", `h3=":443"`)
	rw.Header().Set("Cache-Control", "max-age=60")
	rw.Header().Add("Set-Cookie", "app=1; Path=/")
	rw.Header().Add("Set-Cookie", "wb_pass=forged; Path=/")
	rw.Header().Add("Set-Cookie", "__Host-wb_pass=forged; Path=/; Secure")
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(siteSaw{Method: q.Method, Host: q.Host, Path: q.URL.RequestURI(), Cookie: q.Header.Values("Cookie"), Header: q.Header, Bytes: len(raw), Sum: hex.EncodeToString(sum[:])})
}

// bulk is n bytes that do not repeat soon.
func bulk(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31 + i>>8)
	}
	return b
}

// reached says how many requests the site has had.
func (w *webRig) reached() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.asked)
}

// visitor is a browser whose every request arrives at the hub whatever the
// name in it, the way DNS and the server in front see to in a deployment. It
// keeps cookies by host, as browsers do, and follows nothing by itself.
func (w *webRig) visitor() *http.Client {
	jar, _ := cookiejar.New(nil)
	at := strings.TrimPrefix(w.base, "http://")
	carrier := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, at)
	}}
	w.t.Cleanup(carrier.CloseIdleConnections)
	return &http.Client{Jar: jar, Transport: carrier, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// ask sends one request and reads the whole answer. Header pairs follow the
// body.
func (w *webRig) ask(b *http.Client, method, address string, body []byte, header ...string) (*http.Response, string) {
	w.t.Helper()
	var payload io.Reader
	if body != nil {
		payload = bytes.NewReader(body)
	}
	req, e := http.NewRequest(method, address, payload)
	must(w.t, e)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Add(header[i], header[i+1])
	}
	res, e := b.Do(req)
	must(w.t, e)
	defer res.Body.Close()
	raw, e := io.ReadAll(res.Body)
	must(w.t, e)
	return res, string(raw)
}

// told reads what the site said about the request it was sent.
func (w *webRig) told(body string) (s siteSaw) {
	w.t.Helper()
	if e := json.Unmarshal([]byte(body), &s); e != nil {
		w.t.Fatalf("这不是站点的回答：%.200s", body)
	}
	return s
}

// walk opens an address the way a browser does, following where it is sent.
func (w *webRig) walk(b *http.Client, address string) (res *http.Response, body string, way []string) {
	w.t.Helper()
	for range 8 {
		way = append(way, address)
		res, body = w.ask(b, "GET", address, nil)
		to := res.Header.Get("Location")
		if res.StatusCode/100 != 3 || to == "" {
			return res, body, way
		}
		next, e := res.Request.URL.Parse(to)
		must(w.t, e)
		address = next.String()
	}
	w.t.Fatalf("转来转去没有结果：%v", way)
	return nil, "", way
}

// web offers the site as a web service in the given way and waits until it
// can be reached. It returns the address and the label in it.
func (w *webRig) web(m *agent.Machine, name, mode string) (address, label string) {
	w.t.Helper()
	a, e := w.offer(m, "web", name, mode)
	must(w.t, e)
	address = a.Seen.Address
	u, e := url.Parse(address)
	if e != nil || !strings.HasSuffix(u.Hostname(), ".tunnel.test") || u.Port() == "" {
		w.t.Fatalf("%s 方式的网页服务没有得到自己的域名：%q", mode, address)
	}
	return address, strings.TrimSuffix(u.Hostname(), ".tunnel.test")
}

// pass is the cookie that lets a browser in to a service's name.
func pass(b *http.Client, address string) string {
	u, _ := url.Parse(address)
	for _, c := range b.Jar.Cookies(u) {
		if c.Name == "wb_pass" {
			return c.Value
		}
	}
	return ""
}

// socket opens a WebSocket handshake by hand and returns the status with the
// connection, which echoes when the site took it.
func (w *webRig) socket(address string, header ...string) (int, net.Conn, *bufio.Reader) {
	w.t.Helper()
	u, e := url.Parse(address)
	must(w.t, e)
	c, e := net.DialTimeout("tcp", strings.TrimPrefix(w.base, "http://"), 2*time.Second)
	must(w.t, e)
	w.t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	head := "GET /socket HTTP/1.1\r\nHost: " + u.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"
	for i := 0; i+1 < len(header); i += 2 {
		head += header[i] + ": " + header[i+1] + "\r\n"
	}
	_, e = io.WriteString(c, head+"\r\n")
	must(w.t, e)
	br := bufio.NewReader(c)
	res, e := http.ReadResponse(br, nil)
	must(w.t, e)
	if res.StatusCode != 101 {
		res.Body.Close()
	}
	return res.StatusCode, c, br
}

// TestWebServiceTakesItsOwnerOnly: a web service offered to signed-in browsers
// is opened by a browser signed in to the hub as the account that owns it, and
// by nothing else. Nothing reaches the device before that is settled.
func TestWebServiceTakesItsOwnerOnly(t *testing.T) {
	w := webStage(t, nil)
	at, label := w.web(w.home, "site", "login")
	other, _ := w.web(w.home, "second", "login")
	w.run(w.home)
	w.ready(w.home, "site")
	w.ready(w.home, "second")
	deep := "/deep/page?q=1&r=%2Fx"
	hop := "/auth/pass?host=" + label + "&next=" + url.QueryEscape(deep)

	// Nobody yet. A browser opening a page is sent to the hub.
	b := w.visitor()
	res, _ := w.ask(b, "GET", at+deep, nil)
	if res.StatusCode != 302 || res.Header.Get("Location") != w.base+hop {
		t.Fatalf("没登录的浏览器应当被送去门户：%d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// Whatever could not follow is told, and is not passed on either.
	if res, _ := w.ask(b, "POST", at+"/form", []byte("a=1")); res.StatusCode != 401 {
		t.Fatalf("没登录的 POST 返回 %d", res.StatusCode)
	}
	if res, _ := w.ask(b, "GET", at+"/data", nil, "Sec-Fetch-Dest", "empty"); res.StatusCode != 401 {
		t.Fatalf("没登录的脚本请求返回 %d", res.StatusCode)
	}
	if code, _, _ := w.socket(at); code != 401 {
		t.Fatalf("没登录的 WebSocket 返回 %d", code)
	}
	if res, body := w.ask(b, "GET", at+"/_whale/pass?code="+strings.Repeat("a", 43)+"&next=/", nil); res.StatusCode != 403 || pass(b, at) != "" {
		t.Fatalf("编出来的回执换到了通行证：%d %s", res.StatusCode, body)
	}
	if n := w.reached(); n != 0 {
		t.Fatalf("没登录的请求到了设备上的服务：%v", w.asked)
	}

	// The hub sends a browser that is not signed in to sign in, and knows the
	// way back afterwards.
	res, _ = w.ask(b, "GET", w.base+hop, nil)
	if res.StatusCode != 302 || res.Header.Get("Location") != "/auth/github?next="+url.QueryEscape(hop) {
		t.Fatalf("门户应当先让浏览器登录：%d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if to := w.signIn(b, 3001, "alice", hop); to != hop {
		t.Fatalf("登录之后没有回到原来的路上：%q", to)
	}
	res, _ = w.ask(b, "GET", w.base+hop, nil)
	back, e := url.Parse(res.Header.Get("Location"))
	must(t, e)
	code := back.Query().Get("code")
	if res.StatusCode != 302 || back.Scheme+"://"+back.Host != at || back.Path != "/_whale/pass" || len(code) < 40 || back.Query().Get("next") != deep {
		t.Fatalf("门户的回执不对：%d %q", res.StatusCode, back)
	}
	res, _ = w.ask(b, "GET", back.String(), nil)
	if res.StatusCode != 302 || res.Header.Get("Location") != deep {
		t.Fatalf("回执没有换来通行证：%d %q", res.StatusCode, res.Header.Get("Location"))
	}
	var given *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "wb_pass" {
			given = c
		}
	}
	if given == nil || !given.HttpOnly || given.Domain != "" || given.Path != "/" || given.SameSite != http.SameSiteLaxMode || given.MaxAge <= 0 || len(given.Value) < 40 {
		t.Fatalf("通行证的 Cookie 不对：%+v", given)
	}
	res, body := w.ask(b, "GET", at+deep, nil, "Cookie", `mine={"a":1}`)
	saw := w.told(body)
	if res.StatusCode != 200 || saw.Path != deep || saw.Host != strings.TrimPrefix(at, "http://") {
		t.Fatalf("登录之后应当打开服务：%d %+v", res.StatusCode, saw)
	}
	if got := strings.Join(saw.Cookie, "; "); strings.Contains(got, "wb_pass") || strings.Contains(got, given.Value) || !strings.Contains(got, `mine={"a":1}`) {
		t.Fatalf("服务应当收到它自己的 Cookie 而不是通行证：%q", got)
	}

	// The answer was good once, and on that one name.
	fresh := w.visitor()
	if res, _ := w.ask(fresh, "GET", back.String(), nil); res.StatusCode != 403 || pass(fresh, at) != "" {
		t.Fatalf("回执被用了第二次：%d", res.StatusCode)
	}
	res, _ = w.ask(b, "GET", w.base+"/auth/pass?host="+label, nil)
	again, e := url.Parse(res.Header.Get("Location"))
	must(t, e)
	elsewhere := other + "/_whale/pass?" + again.RawQuery
	if res, _ := w.ask(fresh, "GET", elsewhere, nil); res.StatusCode != 403 || pass(fresh, other) != "" {
		t.Fatalf("给一个服务的回执在另一个服务上换到了通行证：%d", res.StatusCode)
	}
	if res, _ := w.ask(fresh, "GET", again.String(), nil); res.StatusCode != 403 {
		t.Fatalf("在别处试过的回执应当作废：%d", res.StatusCode)
	}
	// The pass is for one name. Carried to another by hand it opens nothing.
	before := w.reached()
	if res, _ := w.ask(w.visitor(), "GET", other+"/", nil, "Cookie", "wb_pass="+given.Value); res.StatusCode != 302 {
		t.Fatalf("一个服务的通行证打开了另一个服务：%d", res.StatusCode)
	}

	// Another account is told the same about this name as about one that does
	// not exist, and its own pass opens only what is its own.
	bob := w.visitor()
	w.signIn(bob, 3002, "bob", "")
	res, said := w.ask(bob, "GET", w.base+"/auth/pass?host="+label, nil)
	none, saidOfNone := w.ask(bob, "GET", w.base+"/auth/pass?host=nothing-here", nil)
	if res.StatusCode != 403 || none.StatusCode != 403 || said != saidOfNone || res.Header.Get("Location") != "" {
		t.Fatalf("别的账号问到的回答应当和不存在的名字一样：%d %q / %d %q", res.StatusCode, said, none.StatusCode, saidOfNone)
	}
	bobKey := w.newKey(bob, "enroll")
	den, e := w.device(bobKey, "den", false)
	must(t, e)
	theirs, _ := w.web(den, "site", "login")
	w.run(den)
	w.ready(den, "site")
	if res, _, _ := w.walk(bob, theirs+"/"); res.StatusCode != 200 || pass(bob, theirs) == "" {
		t.Fatalf("bob 打不开自己的服务：%d", res.StatusCode)
	}
	if res, _ := w.ask(w.visitor(), "GET", at+"/", nil, "Cookie", "wb_pass="+pass(bob, theirs)); res.StatusCode != 302 {
		t.Fatalf("别的账号的通行证打开了这个服务：%d", res.StatusCode)
	}
	if n := w.reached(); n != before+1 {
		t.Fatalf("应当只有 bob 自己的那一次到了服务：%v", w.asked[before:])
	}

	// Signing out of the hub ends what that sign-in let in.
	if res, _ := w.ask(b, "POST", w.base+"/auth/logout", nil, "X-Whale-Hub", "1"); res.StatusCode/100 != 2 && res.StatusCode != 302 {
		t.Fatalf("退出登录返回 %d", res.StatusCode)
	}
	if res, _ := w.ask(b, "GET", at+"/", nil); res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), w.base+"/auth/pass?") {
		t.Fatalf("门户退出登录之后，服务还开着：%d", res.StatusCode)
	}
	// Disabling an account invalidates its wb_pass cookies even if re-enabled.
	captain := browser()
	w.signIn(captain, 1001, "captain", "")
	if code := w.do(captain, "PATCH", "/api/v1/admin/users/3002", map[string]any{"disabled": true}, nil); code != 200 {
		t.Fatalf("停用 bob 失败：%d", code)
	}
	if code := w.do(captain, "PATCH", "/api/v1/admin/users/3002", map[string]any{"disabled": false}, nil); code != 200 {
		t.Fatalf("恢复 bob 失败：%d", code)
	}
	if res, _ := w.ask(bob, "GET", theirs+"/", nil); res.StatusCode != 302 {
		t.Fatalf("停用并恢复账号后旧的 wb_pass 不应继续有效：%d", res.StatusCode)
	}
}

// TestWebServiceKeepsOtherPagesOut: the names of other services are the same
// site to a browser, so the pass travels with what their pages send here. The
// hub does not pass that on.
func TestWebServiceKeepsOtherPagesOut(t *testing.T) {
	w := webStage(t, nil)
	at, _ := w.web(w.home, "site", "login")
	open, _ := w.web(w.home, "open", "public")
	w.run(w.home)
	w.ready(w.home, "site")
	w.ready(w.home, "open")
	b := w.visitor()
	w.signIn(b, 3001, "alice", "")
	if res, _, way := w.walk(b, at+"/"); res.StatusCode != 200 {
		t.Fatalf("主人打不开服务：%d %v", res.StatusCode, way)
	}
	sibling := strings.Replace(at, "site-", "evil-", 1)
	cookie := "wb_pass=" + pass(b, at)
	for _, c := range []struct {
		name, method string
		header       []string
		want         int
	}{
		{"自己的页面提交", "POST", []string{"Sec-Fetch-Site", "same-origin", "Origin", at}, 200},
		{"地址栏打开", "GET", []string{"Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}, 200},
		{"不是浏览器的客户端", "POST", nil, 200},
		{"老浏览器里自己的页面提交", "POST", []string{"Origin", at}, 200},
		{"从别处点链接过来", "GET", []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}, 200},
		{"兄弟域名的页面提交", "POST", []string{"Sec-Fetch-Site", "same-site", "Origin", sibling}, 403},
		{"别的网站的页面提交", "POST", []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://elsewhere.example"}, 403},
		{"兄弟域名的页面表单跳转", "POST", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}, 403},
		{"兄弟域名的脚本读取", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty"}, 403},
		{"兄弟域名的图片请求", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "image"}, 403},
		{"兄弟域名把它嵌进框架", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe"}, 403},
		{"老浏览器里兄弟域名的页面提交", "POST", []string{"Origin", sibling}, 403},
		{"老浏览器里没有来源的页面提交", "POST", []string{"Origin", "null"}, 403},
		{"兄弟域名的页面删除", "DELETE", []string{"Sec-Fetch-Site", "same-site"}, 403},
	} {
		before := w.reached()
		res, body := w.ask(w.visitor(), c.method, at+"/act", nil, append([]string{"Cookie", cookie}, c.header...)...)
		if res.StatusCode != c.want {
			t.Fatalf("%s：返回 %d，应当是 %d（%s）", c.name, res.StatusCode, c.want, body)
		}
		if got := w.reached() - before; got != map[int]int{200: 1, 403: 0}[c.want] {
			t.Fatalf("%s：到了服务 %d 次", c.name, got)
		}
	}
	// A socket opened by another page would hand it everything the service
	// says to its owner.
	if code, _, _ := w.socket(at, "Cookie", cookie, "Origin", sibling); code != 403 {
		t.Fatalf("兄弟域名的页面连上了 WebSocket：%d", code)
	}
	code, c, br := w.socket(at, "Cookie", cookie, "Origin", at)
	if code != 101 {
		t.Fatalf("自己的页面连不上 WebSocket：%d", code)
	}
	io.WriteString(c, "ping")
	got := make([]byte, 4)
	if _, e := io.ReadFull(br, got); e != nil || string(got) != "ping" {
		t.Fatalf("WebSocket 没有通：%q %v", got, e)
	}
	// A service that is open to everybody keeps nobody out: there is no pass
	// the hub would be lending.
	if res, _ := w.ask(w.visitor(), "POST", open+"/act", nil, "Sec-Fetch-Site", "cross-site", "Origin", "https://elsewhere.example"); res.StatusCode != 200 {
		t.Fatalf("公开的服务不应当挑来源：%d", res.StatusCode)
	}
}

// TestWebServiceCarriesHTTP: what a browser and a service say to each other
// goes through as it is, whatever its size and however slowly it comes, and
// only the hub says where a request came from.
func TestWebServiceCarriesHTTP(t *testing.T) {
	w := webStage(t, nil)
	at, label := w.web(w.home, "open", "public")
	b := w.visitor()

	// Nobody is serving yet.
	if res, body := w.ask(b, "GET", at+"/", nil); res.StatusCode != 503 || !strings.Contains(body, "不在线") {
		t.Fatalf("设备不在线时应当说明：%d %s", res.StatusCode, body)
	}
	w.run(w.home)
	w.ready(w.home, "open")

	res, body := w.ask(b, "POST", at+"/a/b?c=d", []byte("hello"),
		"Cookie", `a={"x":1}; wb_pass=`+strings.Repeat("p", 43)+`; b=c d`, "Cookie", "é=ü",
		"X-Whale-User", "1", "X-Real-Ip", "9.9.9.9", "X-Forwarded-For", "8.8.8.8", "X-Forwarded-Host", "evil.example", "X-Forwarded-Proto", "gopher", "Via", "1.1 x", "X-Mine", "kept")
	saw := w.told(body)
	if res.StatusCode != 200 || saw.Method != "POST" || saw.Path != "/a/b?c=d" || saw.Bytes != 5 || saw.Host != strings.TrimPrefix(at, "http://") {
		t.Fatalf("请求没有原样送到：%d %+v", res.StatusCode, saw)
	}
	if got := strings.Join(saw.Cookie, "; "); got != `a={"x":1}; b=c d; é=ü` {
		t.Fatalf("服务自己的 Cookie 应当原样送到，通行证不送：%q", got)
	}
	// The rig's hub believes X-Real-IP from this machine, as it would from the
	// server in front of it, and nothing else that names a caller.
	h := saw.Header
	if h.Get("X-Forwarded-For") != "9.9.9.9" || h.Get("X-Forwarded-Proto") != "http" || h.Get("X-Forwarded-Host") != saw.Host || h.Get("X-Mine") != "kept" {
		t.Fatalf("来源信息应当由门户填写：%v", h)
	}
	for _, name := range []string{"X-Whale-User", "X-Real-Ip", "Via"} {
		if h.Get(name) != "" {
			t.Fatalf("请求里自称的 %s 被转给了服务：%q", name, h.Get(name))
		}
	}
	if res.Header.Get("Alt-Svc") != "" || res.Header.Get("Cache-Control") != "max-age=60" || strings.Join(res.Header.Values("Set-Cookie"), "; ") != "app=1; Path=/" || res.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("应答头不对：%v", res.Header)
	}

	// Large, in both directions.
	load := bulk(3 << 20)
	sum := sha256.Sum256(load)
	res, body = w.ask(b, "PUT", at+"/upload", load)
	if saw := w.told(body); res.StatusCode != 200 || saw.Bytes != len(load) || saw.Sum != hex.EncodeToString(sum[:]) {
		t.Fatalf("上传没有完整送到：%d %d", res.StatusCode, saw.Bytes)
	}
	res, body = w.ask(b, "GET", at+"/big", nil)
	if got := sha256.Sum256([]byte(body)); res.StatusCode != 200 || got != sum {
		t.Fatalf("下载不完整：%d，%d 字节", res.StatusCode, len(body))
	}
	if res, body := w.ask(b, "HEAD", at+"/", nil); res.StatusCode != 200 || body != "" {
		t.Fatalf("HEAD 返回 %d", res.StatusCode)
	}

	// An answer that trickles arrives as it comes.
	req, e := http.NewRequest("GET", at+"/stream", nil)
	must(t, e)
	slow, e := b.Do(req)
	must(t, e)
	defer slow.Body.Close()
	br := bufio.NewReader(slow.Body)
	first := make(chan string, 1)
	go func() { line, _ := br.ReadString('\n'); first <- line }()
	select {
	case line := <-first:
		if line != "one\n" {
			t.Fatalf("流式应答的第一段是 %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("流式应答被攒着，没有先送出第一段")
	}
	close(w.release)
	if line, e := br.ReadString('\n'); e != nil || line != "two\n" {
		t.Fatalf("流式应答的第二段是 %q %v", line, e)
	}

	// A socket.
	code, c, sr := w.socket(at)
	if code != 101 {
		t.Fatalf("WebSocket 握手返回 %d", code)
	}
	io.WriteString(c, "ping")
	got := make([]byte, 4)
	if _, e := io.ReadFull(sr, got); e != nil || string(got) != "ping" {
		t.Fatalf("WebSocket 没有通：%q %v", got, e)
	}
	c.Close()

	// What belongs to the hub on this name is not the service's, and what
	// belongs to the hub elsewhere is the service's here.
	before := w.reached()
	if res, _ := w.ask(b, "GET", at+"/_whale/anything", nil); res.StatusCode != 404 || w.reached() != before {
		t.Fatalf("/_whale/ 下的地址不应当转给服务：%d", res.StatusCode)
	}
	if res, body := w.ask(b, "GET", at+"/api/v1/public/summary", nil); res.StatusCode != 200 || w.told(body).Path != "/api/v1/public/summary" {
		t.Fatalf("服务的域名上出现了门户自己的接口：%d", res.StatusCode)
	}

	// Names: however written, and none that was not given out.
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(at, "http://"))
	for name, want := range map[string]int{
		strings.ToUpper(label) + ".Tunnel.Test.:" + port: 200,
		"nothing-here.tunnel.test:" + port:               404,
		"a." + label + ".tunnel.test:" + port:            404,
		"tunnel.test:" + port:                            404,
	} {
		req, e := http.NewRequest("GET", at+"/", nil)
		must(t, e)
		req.Host = name
		res, e := b.Do(req)
		must(t, e)
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s 返回 %d，应当是 %d", name, res.StatusCode, want)
		}
	}

	// Paused by its owner, and back.
	id := w.ready(w.home, "open").ID
	if code := w.do(w.owner, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停返回 %d", code)
	}
	if res, body := w.ask(b, "GET", at+"/", nil); res.StatusCode != 403 || !strings.Contains(body, "暂停") {
		t.Fatalf("暂停之后应当拒绝并说明：%d %s", res.StatusCode, body)
	}
	if code := w.do(w.owner, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复返回 %d", code)
	}
	eventually(t, func() bool { res, _ := w.ask(b, "GET", at+"/", nil); return res.StatusCode == 200 })

	// The device is there and what it offers is not.
	w.site.CloseClientConnections()
	w.site.Listener.Close()
	eventually(t, func() bool {
		res, body := w.ask(b, "GET", at+"/", nil)
		return res.StatusCode == 502 && strings.Contains(body, "没有运行")
	})

	// Taken back from the web by the device: the name leads nowhere.
	must(t, w.home.Call(context.Background(), "/api/v1/device/service/edit", map[string]any{"service": id, "mode": "private"}, nil))
	if res, _ := w.ask(b, "GET", at+"/", nil); res.StatusCode != 404 {
		t.Fatalf("改回私有之后，原来的域名还能打开：%d", res.StatusCode)
	}
}

// TestWebNamesNeedADomain: without a tunnel domain no web service is given a
// name, and a service that is not a web service never gets one.
func TestWebNamesNeedADomain(t *testing.T) {
	r := hubStage(t, nil)
	b := browser()
	r.signIn(b, 3001, "alice", "")
	home, e := r.device(r.newKey(b, "enroll"), "home", false)
	must(t, e)
	for _, mode := range []string{"login", "public"} {
		if a, e := r.offer(home, "web", "site-"+mode, mode); e == nil {
			t.Fatalf("没有配置 tunnel.domain 时，%s 方式的网页服务被接受了：%+v", mode, a.Seen)
		}
	}
	a, e := r.offer(home, "web", "site", "private")
	must(t, e)
	if a.Seen.Address != "" && strings.Contains(a.Seen.Address, "://") {
		t.Fatalf("私有的网页服务不应当有公网地址：%q", a.Seen.Address)
	}
	w := webStage(t, nil)
	for _, c := range []struct{ template, mode string }{{"tcp", "public"}, {"tcp", "login"}, {"ssh", "public"}, {"ws", "public"}, {"ws", "login"}} {
		if a, e := w.offer(w.home, c.template, fmt.Sprintf("%s-%s", c.template, c.mode), c.mode); e == nil {
			t.Fatalf("%s 模板以 %s 方式接出被接受了：%+v", c.template, c.mode, a.Seen)
		}
	}
}

// TestWebDomainTurnedOnLater: a web service made while the hub had no domain
// for web services was made private, and said so. Once the operator turns the
// domain on, its owner makes it what it was meant to be with one command on
// the computer that offers it. Neither the hub nor that computer is started
// again for it, and from then on its owner opens it in a browser.
func TestWebDomainTurnedOnLater(t *testing.T) {
	w := webStage(t, func(c *hub.Config) { c.Tunnel.Domain = "" })
	d := sit(t, "dev04")
	t.Setenv("WHALE_KEY", w.key)
	_, e := agent.Login(context.Background(), agent.LoginOptions{Hub: w.base, Foreground: true, Say: d.say})
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	dir, _ := platform.StateDir()
	_, port, _ := net.SplitHostPort(w.target)

	code, out, said := typed(t, "service", "add", "web", port, "--name", "admin")
	if code != 0 || said != "" || !strings.Contains(out, "已接出服务 admin（http，私有") || !strings.Contains(out, "这台中继没有给网页服务配置域名，所以先按私有方式接出") {
		t.Fatalf("没有域名时网页服务应当按私有接出并说明：%d %q %q", code, out, said)
	}
	// Asked for outright it is refused, and the service stays as it is.
	if code, out, said = typed(t, "service", "update", "admin", "--mode", "login"); code == 0 || !strings.Contains(said, "暂未启用网页访问域名") {
		t.Fatalf("没有域名时改成登录后访问应当被拒绝并说明：%d %q %q", code, out, said)
	}
	if _, at, _ := typed(t, "service", "address", "admin"); strings.Contains(at, "://") {
		t.Fatalf("私有的网页服务不应当有地址：%q", at)
	}

	// The computer goes on offering it the private way all the while.
	m := mustOpen(t, dir)
	w.run(m)
	w.ready(m, "admin")

	// The operator turns the domain on. Nothing is started again.
	w.reconfigure(func(c *hub.Config) { c.Tunnel.Domain = "tunnel.test" })
	code, out, said = typed(t, "service", "update", "admin", "--mode", "login")
	_, at, _ := typed(t, "service", "address", "admin")
	at = strings.TrimSpace(at)
	u, e := url.Parse(at)
	if code != 0 || said != "" || e != nil || !strings.HasPrefix(u.Hostname(), "admin-") || !strings.HasSuffix(u.Hostname(), ".tunnel.test") || !strings.Contains(out, at) {
		t.Fatalf("域名开了之后应当改得成，并得到自己的地址：%d %q %q 地址 %q", code, out, said, at)
	}

	// Its owner, signed in, gets through to the site at once. Somebody else, signed in
	// as themselves, does not, and nothing of theirs reaches the site.
	b := w.visitor()
	w.signIn(b, 3001, "alice", "")
	res, body, way := w.walk(b, at+"/hello?x=1")
	if res.StatusCode != 200 || w.told(body).Path != "/hello?x=1" {
		t.Fatalf("主人登录后应当打得开：%d %.200s 经过 %v", res.StatusCode, body, way)
	}
	before := w.reached()
	other := w.visitor()
	w.signIn(other, 3002, "mallory", "")
	if res, body, way = w.walk(other, at+"/hello"); res.StatusCode == 200 || w.reached() != before {
		t.Fatalf("别人用自己的账号登录不应当打得开：%d %.200s 经过 %v", res.StatusCode, body, way)
	}
}
