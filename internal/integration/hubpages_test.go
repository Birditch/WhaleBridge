package integration

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"whalebridge/internal/hub"
	"whalebridge/internal/webui"
)

// raw makes one request the way it is written, without the conveniences of a
// client: nothing is followed and nothing is unpacked.
func (r *hubRig) raw(method, path string, header ...string) (*http.Response, []byte) {
	r.t.Helper()
	req, e := http.NewRequest(method, r.base+path, nil)
	must(r.t, e)
	req.Header.Set("Accept-Encoding", "identity")
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
			continue
		}
		req.Header.Set(header[i], header[i+1])
	}
	res, e := browser().Do(req)
	must(r.t, e)
	defer res.Body.Close()
	body, e := io.ReadAll(res.Body)
	must(r.t, e)
	return res, body
}

// The hub serves the pages it was compiled with: each at its address, with
// the policy that lets its own scripts run and no others, and every other
// file of theirs where the pages ask for it.
func TestHubServesPages(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Tunnel.Domain = "tunnel.example" })
	policy := stagePolicy()

	for at, title := range map[string]string{"/": "首页", "/guide": "使用方法", "/app": "控制台", "/link?code=ABCD-EFGH": "批准设备登录"} {
		res, body := r.raw("GET", at)
		h := res.Header
		if res.StatusCode != 200 || !strings.Contains(string(body), "<title>"+title+"</title>") {
			t.Fatalf("%s 没有给出页面：%d", at, res.StatusCode)
		}
		if h.Get("Content-Security-Policy") != policy {
			t.Fatalf("%s 的安全策略不对：%s", at, h.Get("Content-Security-Policy"))
		}
		if h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cross-Origin-Opener-Policy") != "same-origin" || h.Get("Cache-Control") != "no-cache" || h.Get("ETag") == "" {
			t.Fatalf("%s 的响应头不对：%v", at, h)
		}
	}

	// /admin and /admin.txt are strictly gated on server-side admin auth.
	if res, body := r.raw("GET", "/admin", "Accept", "text/html"); res.StatusCode != 302 || res.Header.Get("Location") != "/auth/github?next=/admin" || strings.Contains(string(body), "中继管理") {
		t.Fatalf("匿名浏览器访问 /admin 应当重定向登录且不暴露页面：%d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := r.raw("GET", "/admin"); res.StatusCode != 401 {
		t.Fatalf("匿名非浏览器访问 /admin 应为 401，得到 %d", res.StatusCode)
	}
	if res, _ := r.raw("GET", "/admin.txt"); res.StatusCode != 401 {
		t.Fatalf("匿名访问 /admin.txt 应为 401，得到 %d", res.StatusCode)
	}
	regular, captain := browser(), browser()
	r.signIn(regular, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	for _, tc := range []struct {
		who    *http.Client
		path   string
		accept string
		want   int
	}{
		{regular, "/admin", "text/html", 403},
		{regular, "/admin", "", 403},
		{regular, "/admin.txt", "", 403},
		{captain, "/admin", "text/html", 200},
		{captain, "/admin.txt", "", 200},
	} {
		req, e := http.NewRequest("GET", r.base+tc.path, nil)
		must(t, e)
		if tc.accept != "" {
			req.Header.Set("Accept", tc.accept)
		}
		res, e := tc.who.Do(req)
		must(t, e)
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatalf("%s 返回 %d，应为 %d", tc.path, res.StatusCode, tc.want)
		}
		if tc.want == 403 && strings.Contains(string(body), "中继管理") {
			t.Fatalf("普通用户不应收到管理员页面内容")
		}
		if tc.want == 200 && tc.path == "/admin" {
			if !strings.Contains(string(body), "<title>中继管理</title>") || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("X-Robots-Tag") != "noindex, nofollow" || res.Header.Get("Content-Security-Policy") != policy {
				t.Fatalf("管理员打开 /admin 响应不对：%v", res.Header)
			}
		}
	}

	// Unchanged pages are not sent again, and HEAD sends none.
	res, _ := r.raw("GET", "/app")
	if again, body := r.raw("GET", "/app", "If-None-Match", res.Header.Get("ETag")); again.StatusCode != 304 || len(body) != 0 {
		t.Fatalf("没有变化的页面应当回 304，得到 %d", again.StatusCode)
	}
	if res, body := r.raw("HEAD", "/app"); res.StatusCode != 200 || len(body) != 0 || res.Header.Get("Content-Security-Policy") != policy {
		t.Fatalf("HEAD /app 不对：%d，%d 字节", res.StatusCode, len(body))
	}

	// The files a page asks for. One named by its content may be kept for good.
	res, body := r.raw("GET", "/_next/static/chunks/stage.js")
	if h := res.Header; res.StatusCode != 200 || !bytes.Equal(body, stageChunk) || h.Get("Content-Type") != "text/javascript; charset=utf-8" ||
		h.Get("Cache-Control") != "public, max-age=31536000, immutable" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "" {
		t.Fatalf("页面的脚本没有按原样给出：%d %v", res.StatusCode, h)
	}
	res, body = r.raw("GET", "/_next/static/chunks/stage.js", "Accept-Encoding", "gzip")
	if res.Header.Get("Content-Encoding") != "gzip" || len(body) >= len(stageChunk) {
		t.Fatalf("浏览器接受 gzip 时脚本应当压缩：%v，%d 字节", res.Header, len(body))
	}
	z, e := gzip.NewReader(bytes.NewReader(body))
	must(t, e)
	if plain, _ := io.ReadAll(z); !bytes.Equal(plain, stageChunk) {
		t.Fatal("解压出来的脚本和原文不一样")
	}
	if res, _ := r.raw("GET", "/app.txt"); res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("/app.txt：%d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	// An address where nothing is: a browser gets a page that says so, a
	// program the API's own answer. Neither is a page of the site.
	res, body = r.raw("GET", "/nothing/here", "Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	if res.StatusCode != 404 || !strings.Contains(string(body), "<title>找不到这个页面</title>") || res.Header.Get("Content-Security-Policy") != policy || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("浏览器打开不存在的地址：%d %v", res.StatusCode, res.Header)
	}
	for _, at := range []string{"/index.html", "/app.html", "/404.html", "/404", "/app/", "/_next/static/chunks/", "/_next/static/chunks/other.js"} {
		if res, body := r.raw("GET", at, "Accept", "text/html"); res.StatusCode != 404 || !strings.Contains(string(body), "找不到这个页面") {
			t.Fatalf("%s 应当是 404 页面，得到 %d", at, res.StatusCode)
		}
	}
	for _, c := range [][]string{
		{"GET", "/nothing/here"},                          // a program: it did not ask for a page
		{"GET", "/api/v1/nothing", "Accept", "text/html"}, // below the API, whoever asks
		{"GET", "/auth/nothing", "Accept", "text/html"},
		{"POST", "/app", "Accept", "text/html"}, // a page is only ever read
		{"DELETE", "/_next/static/chunks/stage.js", "Accept", "text/html"},
	} {
		res, body := r.raw(c[0], c[1], c[2:]...)
		if res.StatusCode != 404 || !strings.Contains(string(body), `"code":"not_found"`) || res.Header.Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatalf("%s %s 应当按 API 的格式回 404，得到 %d %s %s", c[0], c[1], res.StatusCode, res.Header.Get("Content-Type"), body)
		}
	}

	// What the hub writes itself is only ever read: nothing in it may run,
	// and unauthenticated /setup.md must not leak relay addresses or versions.
	res, body = r.raw("GET", "/setup.md")
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") != hub.PlainPolicy || res.Header.Get("Content-Type") != "text/markdown; charset=utf-8" ||
		!strings.Contains(string(body), r.base) || strings.Contains(string(body), "{{") || strings.Contains(string(body), r.hub.Cfg.Load().Relay) {
		t.Fatalf("/setup.md 不对：%d %v", res.StatusCode, res.Header)
	}
	if _, body := r.raw("GET", "/robots.txt"); !strings.Contains(string(body), "Disallow: /app\n") || strings.Contains(string(body), "Disallow: /admin\n") {
		t.Fatalf("robots.txt 应排除控制台且不对外暴露管理路径：%s", body)
	}

	// A name under the tunnel domain is a service's. The hub's pages and their
	// files are never served there, whatever path is asked for.
	for _, at := range []string{"/", "/guide", "/app", "/admin", "/_next/static/chunks/stage.js"} {
		res, body := r.raw("GET", at, "Host", "abc-12345678.tunnel.example", "Accept", "text/html")
		if res.StatusCode == 200 || strings.Contains(string(body), "<title>") || bytes.Contains(body, []byte("whale stage")) || res.Header.Get("Content-Security-Policy") == policy {
			t.Fatalf("服务的域名上不应当出现门户的页面：%s 得到 %d", at, res.StatusCode)
		}
	}
}

// A program compiled without the pages says so where they would be, tells
// whoever runs it, and does everything else as before.
func TestHubWithoutPages(t *testing.T) {
	built := hub.Pages
	hub.Pages = func() (*webui.Site, error) { return webui.Open(fstest.MapFS{".keep": {Data: nil}}) }
	t.Cleanup(func() { hub.Pages = built })
	r := hubStage(t, nil)

	for _, at := range []string{"/", "/guide", "/app", "/link"} {
		res, body := r.raw("GET", at)
		if res.StatusCode != 503 || !strings.Contains(string(body), "网页控制台暂不可用") || res.Header.Get("Content-Security-Policy") != hub.PlainPolicy ||
			res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s 应当说明网页暂不可用：%d %v", at, res.StatusCode, res.Header)
		}
	}
	// Authenticated admin also sees 503 unbuilt; unauthenticated is rejected before revealing build state.
	if res, _ := r.raw("GET", "/admin"); res.StatusCode != 401 {
		t.Fatalf("未构建网页时匿名访问 /admin 仍应为 401，得到 %d", res.StatusCode)
	}
	captain := browser()
	r.signIn(captain, 1001, "captain", "")
	if res, e := captain.Get(r.base + "/admin"); e != nil || res.StatusCode != 503 {
		t.Fatalf("管理员访问未构建网页的 /admin 应为 503：%v", e)
	} else {
		res.Body.Close()
	}
	if n := r.relay.Journal.Count("no_pages"); n != 1 {
		t.Fatalf("没有网页这件事应当在日志里说一次，说了 %d 次", n)
	}
	// With no page to say so, a browser is answered like a program.
	if res, body := r.raw("GET", "/nothing/here", "Accept", "text/html"); res.StatusCode != 404 || !strings.Contains(string(body), `"code":"not_found"`) {
		t.Fatalf("不存在的地址：%d %s", res.StatusCode, body)
	}
	// The API and the guide do not depend on the pages.
	b := browser()
	r.signIn(b, 9101, "nopages", "")
	var me struct{ Login string }
	if code := r.do(b, "GET", "/api/v1/me", nil, &me); code != 200 || me.Login != "nopages" {
		t.Fatalf("没有网页时 API 应当照常工作：%d %+v", code, me)
	}
	if res, _ := r.raw("GET", "/setup.md"); res.StatusCode != 200 {
		t.Fatalf("/setup.md：%d", res.StatusCode)
	}
}

// Pages that cannot be served safely stop the hub from starting, instead of
// being served with a policy that breaks them.
func TestHubRefusesBrokenPages(t *testing.T) {
	broken := stagePages()
	broken["app.html"] = &fstest.MapFile{Data: []byte(`<html><script>let never = "closed`)}
	if _, e := webui.Open(broken); e == nil || !strings.Contains(e.Error(), "app.html") {
		t.Fatalf("坏的页面应当在读取时就被拒绝，得到 %v", e)
	}
}
