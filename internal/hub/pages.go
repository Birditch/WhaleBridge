package hub

import (
	_ "embed"
	"net/http"
	"strings"

	"whalebridge/internal/webui"
)

// The pages are a Next.js application, built to plain files and carried in
// the program; see package webui. The hub adds nothing to them and reads
// nothing from them: what they show, they ask the API for.

//go:embed hub.md
var hubGuide string

// Pages is where a hub takes its pages from. Tests put a site of their own
// here.
var Pages = webui.Embedded

// PlainPolicy is the content security policy of what the hub writes itself
// and is only ever read: the guide for assistants, and the note that stands
// where the pages would be. Nothing in such an answer runs and nothing is
// loaded for it.
const PlainPolicy = "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"

// unbuilt is what stands at the address of a page in a program that was
// compiled without the pages. The API, the command line and the relay work
// as they always do; only a browser has nothing to show.
const unbuilt = `<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>鲸桥 WhaleBridge</title>
<h1>这个程序里没有网页</h1>
<p>门户在运行，命令行和 API 照常可用。只是编译这个程序的时候没有先构建网页，所以这里没有首页、控制台和批准设备登录的页面。</p>
<p>请改用发布页上的程序；从源码构建的话，先在 <code>web/</code> 里运行 <code>npm ci &amp;&amp; npm run build</code>，再编译。</p>
<p>命令与 API 说明：<a href="/setup.md">/setup.md</a></p>
`

// document serves the page at an address of the site.
func (h *Hub) document(at string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secure(w, h.Cfg.Load())
		if a := h.site.Find(at); a != nil {
			a.Serve(w, r, http.StatusOK)
			return
		}
		w.Header().Set("Content-Security-Policy", PlainPolicy)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(unbuilt))
	}
}

// asset serves a file of the site that is not a page with an address of its
// own: scripts, styles, and what Next.js fetches when it moves between pages.
// It reports whether there was one.
func (h *Hub) asset(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	a := h.site.Find(r.URL.Path)
	if a == nil {
		return false
	}
	secure(w, h.Cfg.Load())
	a.Serve(w, r, http.StatusOK)
	return true
}

// lost answers a browser that went to an address where nothing is with a page
// that says so. It reports whether it did: a program is told in the API's own
// shape instead, and so is anybody asking below /api/.
func (h *Hub) lost(w http.ResponseWriter, r *http.Request) bool {
	page := h.site.Missing()
	if page == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	for _, api := range []string{"/api/", "/auth/", "/dl/", "/t/"} {
		if strings.HasPrefix(r.URL.Path, api) {
			return false
		}
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	secure(w, h.Cfg.Load())
	page.Serve(w, r, http.StatusNotFound)
	return true
}
