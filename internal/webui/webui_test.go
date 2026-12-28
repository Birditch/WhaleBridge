package webui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	inlineOne = `try{const t=localStorage.getItem('wb-theme');if(t)document.documentElement.dataset.theme=t}catch{}`
	inlineTwo = `self.__next_f.push([1,"1:\"$Sreact.fragment\"\n"])`
)

// small is an export in the shape `next build` leaves it, cut down.
func small() fstest.MapFS {
	page := func(title string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(`<!DOCTYPE html><html lang="zh-CN"><head><script>` + inlineOne + `</script>` +
			`<link rel="stylesheet" href="/_next/static/chunks/site.css"/><script src="/_next/static/chunks/main.js" async=""></script>` +
			`<title>` + title + `</title></head><body><main>` + title + `</main><script>` + inlineTwo + `</script><script>` + inlineOne + `</script></body></html>`)}
	}
	return fstest.MapFS{
		".keep":                           {Data: nil},
		"index.html":                      page("首页"),
		"app.html":                        page("控制台"),
		"404.html":                        page("找不到这个页面"),
		"_not-found.html":                 page("找不到这个页面"),
		"app.txt":                         {Data: []byte("1:\"$Sreact.fragment\"\n")},
		"app/__next._tree.txt":            {Data: []byte("0:{}\n")},
		"_next/static/chunks/main.js":     {Data: []byte(strings.Repeat("console.log('whale');\n", 200))},
		"_next/static/chunks/site.css":    {Data: []byte("body{margin:0}")},
		"_next/static/b1/_ssgManifest.js": {Data: []byte("self.__SSG_MANIFEST=new Set;")},
	}
}

func hashOf(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// Every file has the address it was exported for, a page the address without
// ".html", and what is no address of its own has none.
func TestAddresses(t *testing.T) {
	s, e := Open(small())
	if e != nil {
		t.Fatal(e)
	}
	if !s.Built() || s.Missing() == nil {
		t.Fatal("导出的页面齐全，却被当成没有构建")
	}
	for _, at := range []string{"/", "/app", "/app.txt", "/app/__next._tree.txt", "/_next/static/chunks/main.js", "/_next/static/chunks/site.css", "/_next/static/b1/_ssgManifest.js"} {
		if s.Find(at) == nil {
			t.Errorf("%s 应当有内容", at)
		}
	}
	for _, at := range []string{"/index.html", "/app.html", "/404", "/404.html", "/_not-found", "/_not-found.html", "/.keep", "/app/", "", "/_next/static/chunks/", "/../webui.go"} {
		if s.Find(at) != nil {
			t.Errorf("%s 不应当有内容", at)
		}
	}
	if got := s.Pages(); len(got) != 2 || got[0] != "/" || got[1] != "/app" {
		t.Errorf("页面应当是 / 和 /app，得到 %v", got)
	}
}

// A document may run the scripts of its origin and the inline scripts it was
// built with, and nothing else inline.
func TestPolicy(t *testing.T) {
	s, e := Open(small())
	if e != nil {
		t.Fatal(e)
	}
	want := "default-src 'none'; script-src 'self' " + hashOf(inlineOne) + " " + hashOf(inlineTwo) +
		"; style-src 'self'; img-src 'self' data: https://avatars.githubusercontent.com; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
	for _, a := range []*Asset{s.Find("/"), s.Find("/app"), s.Missing()} {
		if a.Policy != want {
			t.Fatalf("页面的安全策略不对：\n%s\n应当是\n%s", a.Policy, want)
		}
	}
	if strings.Contains(want, "unsafe") {
		t.Fatal("安全策略里不应当出现 unsafe-inline 或 unsafe-eval")
	}
	for _, at := range []string{"/app.txt", "/_next/static/chunks/main.js"} {
		if s.Find(at).Policy != "" {
			t.Errorf("%s 不是页面，不应当带页面的安全策略", at)
		}
	}
}

// What cannot be served safely is refused when the site is read.
func TestRefusedExports(t *testing.T) {
	open := small()
	open["broken.html"] = &fstest.MapFile{Data: []byte(`<html><script>let a = 1</script><script>let b = "`)}
	if _, e := Open(open); e == nil || !strings.Contains(e.Error(), "broken.html") {
		t.Fatalf("有一段脚本没有结束的页面应当被拒绝，得到 %v", e)
	}
	lone := small()
	delete(lone, "404.html")
	if _, e := Open(lone); e == nil {
		t.Fatal("没有 404.html 的导出应当被拒绝")
	}
}

// A program compiled without the pages says so and serves none.
func TestNotBuilt(t *testing.T) {
	s, e := Open(fstest.MapFS{".keep": {Data: nil}})
	if e != nil {
		t.Fatal(e)
	}
	if s.Built() || s.Missing() != nil || s.Find("/") != nil || len(s.Pages()) != 0 {
		t.Fatal("只有 .keep 的目录应当是“没有构建”")
	}
}

func get(a *Asset, status int, method string, head map[string]string) *http.Response {
	r := httptest.NewRequest(method, "/", nil)
	for k, v := range head {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	a.Serve(w, r, status)
	return w.Result()
}

func TestServe(t *testing.T) {
	s, e := Open(small())
	if e != nil {
		t.Fatal(e)
	}
	page, script, manifest, style := s.Find("/app"), s.Find("/_next/static/chunks/main.js"), s.Find("/_next/static/b1/_ssgManifest.js"), s.Find("/_next/static/chunks/site.css")

	res := get(page, 200, "GET", nil)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/html; charset=utf-8" || res.Header.Get("Content-Security-Policy") != page.Policy ||
		res.Header.Get("Cache-Control") != "no-cache" || res.Header.Get("ETag") == "" || res.Header.Get("Content-Encoding") != "" || !bytes.Equal(body, page.Body) {
		t.Fatalf("页面的响应不对：%d %v", res.StatusCode, res.Header)
	}

	// A file named by its content is kept for good; one named by the build is asked about every time.
	if got := get(script, 200, "GET", nil).Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("按内容命名的文件应当长期缓存，得到 %q", got)
	}
	if got := get(manifest, 200, "GET", nil).Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("按构建命名的文件每次都要核对，得到 %q", got)
	}
	if res := get(script, 200, "GET", nil); res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || res.Header.Get("Content-Security-Policy") != "" {
		t.Errorf("脚本的响应头不对：%v", res.Header)
	}
	if got := get(style, 200, "GET", nil).Header.Get("Content-Type"); got != "text/css; charset=utf-8" {
		t.Errorf("样式的类型不对：%q", got)
	}

	// Compressed for a browser that takes it, and only then.
	res = get(script, 200, "GET", map[string]string{"Accept-Encoding": "br, gzip"})
	if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Vary") != "Accept-Encoding" {
		t.Fatalf("浏览器接受 gzip 时应当压缩：%v", res.Header)
	}
	z, e := gzip.NewReader(res.Body)
	if e != nil {
		t.Fatal(e)
	}
	if plain, _ := io.ReadAll(z); !bytes.Equal(plain, script.Body) {
		t.Fatal("解压出来的内容和原文不一样")
	}
	if int(res.ContentLength) >= len(script.Body) {
		t.Fatalf("压缩后应当更小：%d 对 %d", res.ContentLength, len(script.Body))
	}
	for _, refuses := range []string{"", "identity", "gzip;q=0", "gzip; q=0.0, identity"} {
		if res := get(script, 200, "GET", map[string]string{"Accept-Encoding": refuses}); res.Header.Get("Content-Encoding") != "" {
			t.Errorf("Accept-Encoding %q 不接受 gzip，却收到了压缩的内容", refuses)
		}
	}
	// Too small to be worth it.
	if res := get(style, 200, "GET", map[string]string{"Accept-Encoding": "gzip"}); res.Header.Get("Content-Encoding") != "" {
		t.Error("十几个字节的文件不应当压缩")
	}

	// Unchanged is not sent again.
	res = get(page, 200, "GET", map[string]string{"If-None-Match": page.Tag})
	if body, _ := io.ReadAll(res.Body); res.StatusCode != 304 || len(body) != 0 || res.Header.Get("ETag") != page.Tag {
		t.Fatalf("内容没有变时应当回 304：%d", res.StatusCode)
	}
	if res := get(page, 200, "GET", map[string]string{"If-None-Match": `"somethingelse"`}); res.StatusCode != 200 {
		t.Fatalf("内容变了应当重新发送：%d", res.StatusCode)
	}

	// HEAD says what GET would send, without sending it.
	res = get(page, 200, "HEAD", nil)
	if body, _ := io.ReadAll(res.Body); len(body) != 0 || int(res.ContentLength) != len(page.Body) {
		t.Fatalf("HEAD 不应当带内容：%d 字节，Content-Length %d", len(body), res.ContentLength)
	}

	// The page for an address where nothing is: never kept, never "not modified".
	res = get(s.Missing(), 404, "GET", map[string]string{"If-None-Match": s.Missing().Tag})
	if body, _ := io.ReadAll(res.Body); res.StatusCode != 404 || res.Header.Get("Cache-Control") != "no-store" || !bytes.Contains(body, []byte("找不到这个页面")) {
		t.Fatalf("找不到页面的响应不对：%d %v", res.StatusCode, res.Header)
	}
}

var referenced = regexp.MustCompile(`(?:src|href)="(/_next/[^"?#]+)`)

// The pages that are in this program, when it was compiled with them: the
// four the hub has addresses for, the one for an address where nothing is,
// and every file they ask this origin for.
func TestEmbeddedSite(t *testing.T) {
	s, e := Embedded()
	if e != nil {
		t.Fatal(e)
	}
	if !s.Built() {
		// Where the pages were just built on purpose, their absence is a failure.
		if os.Getenv("WHALE_WEB_REQUIRED") != "" {
			t.Fatal("WHALE_WEB_REQUIRED 已设置，而这次编译里没有网页：internal/webui/dist 是空的")
		}
		t.Skip("网页没有构建（web/ 里运行 npm ci && npm run build），这里没有可核对的页面")
	}
	if s.Missing() == nil {
		t.Fatal("没有“找不到这个页面”的页面")
	}
	for _, at := range []string{"/", "/guide", "/app", "/link", "/admin"} {
		page := s.Find(at)
		if page == nil || page.Policy == "" {
			t.Fatalf("程序里没有页面 %s", at)
		}
		if strings.Contains(page.Policy, "unsafe") || !strings.Contains(page.Policy, "'sha256-") {
			t.Errorf("%s 的安全策略不对：%s", at, page.Policy)
		}
		for _, m := range referenced.FindAllSubmatch(page.Body, -1) {
			if s.Find(string(m[1])) == nil {
				t.Errorf("%s 引用的 %s 不在程序里", at, m[1])
			}
		}
	}
}
