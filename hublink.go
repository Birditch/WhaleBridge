package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// A bridge has one public address, and the address carries its own secret:
//
//	wss://hub.example/t/<26 characters>
//
// Whoever holds it can open a stream to the one service the bridge's computer
// forwards, and nothing else. The connecting side needs no program and no
// account: it dials the address the way it would dial the service. What
// travels inside is the application's own business. Orca, which this is made
// for, authenticates the client and encrypts end to end on top.
//
// The address is the unit of trust. It can be replaced at any time, which
// closes every stream that came in through the old one.

const linkLength = 26 // 130 bits from a 32-letter alphabet

var validLink = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{26}$`)

// address is the public address of a bridge.
func (s *hubSettings) address(link string) string {
	if link == "" {
		return ""
	}
	if host, ok := strings.CutPrefix(s.origin, "https://"); ok {
		return "wss://" + host + "/t/" + link
	}
	return "ws://" + strings.TrimPrefix(s.origin, "http://") + "/t/" + link
}

// linkConn is the client's connection as the relay reads it: first the
// request as it is passed on, then whatever the client sends.
type linkConn struct {
	*net.TCPConn
	head io.Reader
}

func (c *linkConn) Read(p []byte) (int, error) { return c.head.Read(p) }

// proxyHeaders are what a reverse proxy adds on the way in. They describe the
// path to the hub, not the client's request, and are not passed on.
var proxyHeaders = map[string]bool{"X-Real-Ip": true, "X-Forwarded-For": true, "X-Forwarded-Proto": true, "X-Forwarded-Host": true,
	"X-Forwarded-Port": true, "Forwarded": true, "Via": true, "Connection": true, "Proxy-Connection": true, "Keep-Alive": true}

// forwarded renders the request for the service behind the bridge. The secret
// in the path stays here: the service sees the path below it.
func forwarded(r *http.Request, link, header string) []byte {
	target := strings.TrimPrefix(r.URL.EscapedPath(), "/t/"+link)
	if target == "" {
		target = "/"
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	upgrade := false
	for _, v := range r.Header.Values("Connection") {
		for _, token := range strings.Split(v, ",") {
			upgrade = upgrade || strings.EqualFold(strings.TrimSpace(token), "upgrade")
		}
	}
	var b bytes.Buffer
	b.WriteString(r.Method + " " + target + " HTTP/1.1\r\nHost: " + r.Host + "\r\n")
	for name, values := range r.Header {
		if proxyHeaders[name] || name == http.CanonicalHeaderKey(header) {
			continue
		}
		for _, v := range values {
			b.WriteString(name + ": " + v + "\r\n")
		}
	}
	if len(r.TransferEncoding) > 0 {
		b.WriteString("Transfer-Encoding: " + strings.Join(r.TransferEncoding, ", ") + "\r\n")
	}
	// One request for each connection: only this first one is rewritten.
	if upgrade {
		b.WriteString("Connection: Upgrade\r\n\r\n")
	} else {
		b.WriteString("Connection: close\r\n\r\n")
	}
	return b.Bytes()
}

// declined answers a request that could not be passed on, in plain HTTP.
func declined(why byte) (int, string) {
	switch why {
	case whyOffline:
		return 503, "这台电脑现在不在线。"
	case ctlFailed:
		return 502, "这台电脑在线，但它上面的服务没有运行。"
	case whyPaused:
		return 403, "这个地址已暂停使用。"
	case whyCap:
		return 429, "这个地址上同时进行的连接太多了。"
	}
	return 503, "线路正忙，请稍后重试。"
}

// enter serves the public address of a bridge.
func (h *hub) enter(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg.Load()
	from := cfg.caller(r)
	deny := func(status int, text string) {
		secure(w, cfg)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Connection", "close")
		w.WriteHeader(status)
		io.WriteString(w, text+"\n")
	}
	if !h.meter.allow("ip/"+from, 900, time.Minute) {
		deny(429, "请求过于频繁，请稍后再试。")
		return
	}
	link, route, paused := r.PathValue("link"), "", false
	if validLink.MatchString(link) {
		h.mu.RLock()
		if b := h.bridges[h.links[link]]; b != nil {
			u := h.users[b.User]
			route, paused = b.ID, b.Paused || u == nil || u.Disabled
		}
		h.mu.RUnlock()
	}
	if route == "" {
		// Guessing an address is hopeless, and is slowed down all the same.
		if !h.meter.allow("try/"+from, 60, time.Minute) {
			deny(429, "请求过于频繁，请稍后再试。")
			return
		}
		deny(404, "这个地址无效，或者已经被更换。")
		return
	}
	if paused {
		deny(declined(whyPaused))
		return
	}
	g := h.svc.engine()
	var t *tunnel
	if g != nil {
		t = g.peek(route)
	}
	// State for a route exists once its device has connected. Without it the
	// device has not been seen since the relay started.
	if t == nil {
		deny(declined(whyOffline))
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok || r.ProtoMajor != 1 {
		deny(505, "这个地址只接受 HTTP/1.1 的请求。")
		return
	}
	head := forwarded(r, link, cfg.ProxyHeader)
	raw, rw, e := hijacker.Hijack()
	if e != nil {
		return
	}
	defer raw.Close()
	tcp, ok := raw.(*net.TCPConn)
	if !ok {
		return
	}
	// The client may already have sent more than the request head.
	early, _ := rw.Reader.Peek(rw.Reader.Buffered())
	c := &linkConn{TCPConn: tcp, head: io.MultiReader(bytes.NewReader(head), bytes.NewReader(bytes.Clone(early)), tcp)}
	if why := g.carry(t, c, cfg.Limits.Streams); why != 0 {
		// Nothing has gone either way yet, so the answer is still plain HTTP.
		status, text := declined(why)
		tcp.SetWriteDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(tcp, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nCache-Control: no-store\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s\n",
			status, http.StatusText(status), len(text)+1, text)
	}
}

// readdress gives a bridge a new public address. The old one stops working at
// once, and every stream that came in through it is closed.
func (h *hub) readdress(u *hubUser, id, origin string) *hubError {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	b := h.bridges[id]
	mine := b != nil && b.User == u.ID
	h.mu.RUnlock()
	if !mine {
		return refusal(404, "not_found", "找不到这条隧道。")
	}
	link := randomID("", linkLength)
	if h.store.exec("UPDATE wb_bridges SET link = ? WHERE id = ?", link, id) != nil {
		return errUnavailable
	}
	h.mu.Lock()
	delete(h.links, b.Link)
	b.Link = link
	h.links[link] = id
	h.mu.Unlock()
	h.cut(func(route, identity string) bool { return route == id && identity == linkPeer })
	h.audit(u.ID, "bridge.readdress", id, origin)
	return nil
}

func (c *hubCall) readdress() {
	if e := c.h.readdress(c.user, c.r.PathValue("id"), c.from); e != nil {
		c.fail(e)
		return
	}
	c.one(c.r.PathValue("id"), 200)
}
