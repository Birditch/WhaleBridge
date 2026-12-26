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
<h1>网页控制台暂不可用</h1>
<p>服务正在运行，命令行和 API 照常可用。当前实例未启用内置网页资源。</p>
<p>命令与 API 说明：<a href="/setup.md">/setup.md</a></p>
`

const adminForbidden = `<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>无权访问 · 鲸桥</title>
<h1>无权访问</h1>
<p>当前账号没有管理权限。</p>
<p><a href="/app">返回控制台</a></p>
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

// adminDocument serves the administrator console only after verifying a valid
// administrator session on the server. Unauthenticated browsers are redirected
// to sign in; non-administrators receive 403 without ever receiving admin HTML.
func (h *Hub) adminDocument(at string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.Cfg.Load()
		secure(w, cfg)
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		c := &hubCall{h: h, w: w, r: r, cfg: cfg}
		u, fail := h.sessionUser(r, cfg)
		wantsHTML := strings.Contains(r.Header.Get("Accept"), "text/html")
		switch {
		case fail == errUnavailable:
			c.fail(errUnavailable)
			return
		case fail != nil:
			if wantsHTML && cfg.Secret != "" {
				http.Redirect(w, r, "/auth/github?next="+at, http.StatusFound)
				return
			}
			c.fail(errSignedOut)
			return
		case !cfg.admin(u):
			if wantsHTML {
				w.Header().Set("Content-Security-Policy", PlainPolicy)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(adminForbidden))
				return
			}
			c.fail(refusal(403, "forbidden", "需要管理员权限。"))
			return
		}
		if a := h.site.Find(at); a != nil {
			a.ServePrivate(w, r, http.StatusOK)
			return
		}
		w.Header().Set("Content-Security-Policy", PlainPolicy)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(unbuilt))
	}
}

func isAdminAsset(path string) bool {
	return path == "/admin.txt" || strings.HasPrefix(path, "/admin/")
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
	cfg := h.Cfg.Load()
	secure(w, cfg)
	if isAdminAsset(r.URL.Path) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		c := &hubCall{h: h, w: w, r: r, cfg: cfg}
		u, fail := h.sessionUser(r, cfg)
		switch {
		case fail == errUnavailable:
			c.fail(errUnavailable)
		case fail != nil:
			c.fail(errSignedOut)
		case !cfg.admin(u):
			c.fail(refusal(403, "forbidden", "需要管理员权限。"))
		default:
			a.ServePrivate(w, r, http.StatusOK)
		}
		return true
	}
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
