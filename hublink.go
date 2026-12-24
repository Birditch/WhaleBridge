package main

import (
	"bytes"
	"errors"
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
//
// The address lives on the hub's own host name, so a browser counts whatever
// answers there as the hub itself. What answers is the service on somebody's
// computer. The address therefore carries WebSocket handshakes and nothing
// else: a browser cannot be sent there to load a page, the hub's cookies are
// not passed on, and the answer cannot set any.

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

// linkConn is the client's connection as the relay uses it. Reading yields
// the request as it is passed on, then whatever the client sends. Writing
// passes the service's answer through once its head has been cleaned.
type linkConn struct {
	*net.TCPConn
	head   io.Reader
	answer []byte // the head of the service's answer while it is incomplete
	passed bool   // the head has gone out: the rest is the application's own
}

func (c *linkConn) Read(p []byte) (int, error) { return c.head.Read(p) }

// answerLimit bounds the head of the service's answer.
const answerLimit = 16 << 10

var errAnswer = errors.New("the service's answer is not HTTP")

func (c *linkConn) Write(p []byte) (int, error) {
	if c.passed {
		return c.TCPConn.Write(p)
	}
	c.answer = append(c.answer, p...)
	end, skip := bytes.Index(c.answer, []byte("\r\n\r\n")), 4
	if bare := bytes.Index(c.answer, []byte("\n\n")); bare >= 0 && (end < 0 || bare < end) {
		end, skip = bare, 2
	}
	if end < 0 {
		if len(c.answer) > answerLimit {
			return 0, errAnswer
		}
		return len(p), nil
	}
	out := append(cleaned(c.answer[:end]), c.answer[end+skip:]...)
	c.passed, c.answer = true, nil
	if _, e := c.TCPConn.Write(out); e != nil {
		return 0, e
	}
	return len(p), nil
}

// A head that never completed is not passed on.
func (c *linkConn) CloseWrite() error {
	c.answer = nil
	return c.TCPConn.CloseWrite()
}

// kept reports whether a header of the service's answer reaches the client.
// The ones held back act on the host they arrive from, and that host is the
// hub's: a cookie set here would be sent to the hub with the next request.
func kept(name string) bool {
	switch strings.ToLower(name) {
	case "set-cookie", "set-cookie2", "clear-site-data", "service-worker-allowed", "strict-transport-security", "public-key-pins", "alt-svc", "nel", "report-to", "reporting-endpoints":
		return false
	}
	return true
}

// cleaned renders the head of the service's answer without the headers that
// are not kept. Lines that are no header at all go with them.
func cleaned(head []byte) []byte {
	var b bytes.Buffer
	keep := false
	for i, line := range strings.Split(string(head), "\n") {
		line = strings.TrimRight(line, "\r")
		switch name, _, found := strings.Cut(line, ":"); {
		case i == 0:
			keep = true
		case line == "":
			continue
		case line[0] == ' ' || line[0] == '\t':
			// A folded line belongs to the header before it.
		case !found || strings.TrimSpace(name) == "" || strings.ContainsFunc(name, func(r rune) bool { return r < '!' && r != ' ' && r != '\t' || r > '~' }):
			keep = false
		default:
			keep = kept(strings.TrimSpace(name))
		}
		if keep {
			b.WriteString(line + "\r\n")
		}
	}
	b.WriteString("\r\n")
	return b.Bytes()
}

// proxyHeaders are what a reverse proxy adds on the way in. They describe the
// path to the hub, not the client's request, and are not passed on. Cookies
// are the hub's own and stay here as well.
var proxyHeaders = map[string]bool{"X-Real-Ip": true, "X-Forwarded-For": true, "X-Forwarded-Proto": true, "X-Forwarded-Host": true,
	"X-Forwarded-Port": true, "Forwarded": true, "Via": true, "Connection": true, "Proxy-Connection": true, "Keep-Alive": true,
	"Cookie": true, "Cookie2": true}

// upgrading reports whether a request is the opening handshake of a WebSocket.
// A browser sends one only from script that opens a socket: no link, form,
// frame or fetch can produce it.
func upgrading(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, v := range r.Header.Values("Connection") {
		for _, token := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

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
	// Every request that gets here is a handshake, see upgrading.
	b.WriteString("Connection: Upgrade\r\n\r\n")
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
		w.Write([]byte(text + "\n"))
	}
	if !h.meter.allow("ip/"+from, 900, time.Minute) {
		deny(429, "请求过于频繁，请稍后再试。")
		return
	}
	if !upgrading(r) {
		w.Header().Set("Upgrade", "websocket")
		deny(http.StatusUpgradeRequired, "这个地址只接受 WebSocket 连接，不能在浏览器里直接打开。请把它填进 Orca：在被连接的电脑上运行 whale pair。")
		return
	}
	link := r.PathValue("link")
	route, paused := h.behind(link)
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
	// device has not been seen since the relay started. A relay that has only
	// just started gives it the same moment to return that an access side
	// gets, so a restart of the relay is over for the visitor as soon as the
	// computer is back.
	if t == nil && g != nil && time.Since(g.epoch) <= awayGrace {
		t = g.adopt(route, false)
	}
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
	early, _ := rw.Peek(rw.Reader.Buffered())
	c := &linkConn{TCPConn: tcp, head: io.MultiReader(bytes.NewReader(head), bytes.NewReader(bytes.Clone(early)), tcp)}
	// The address may be replaced while this request is on its way in.
	current := func() bool {
		h.mu.RLock()
		defer h.mu.RUnlock()
		return h.links[link] == route
	}
	if why := g.carry(t, c, cfg.Limits.Streams, current, nil); why != 0 {
		// Nothing has gone either way yet, so the answer is still plain HTTP.
		status, text := declined(why)
		if !current() {
			status, text = 404, "这个地址无效，或者已经被更换。"
		}
		// The connection is closed either way; a caller that is gone misses the answer.
		_ = tcp.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, _ = fmt.Fprintf(tcp, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nCache-Control: no-store\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s\n",
			status, http.StatusText(status), len(text)+1, text)
	}
}

// behind finds the bridge a public address leads to, and says whether it is
// switched off: paused itself, or its account switched off or shut out. That
// is answered here and not left to the relay, which knows nothing of a
// computer that has not connected since it started and would call it offline.
func (h *hub) behind(link string) (route string, off bool) {
	if !validLink.MatchString(link) {
		return "", false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	b := h.bridges[h.links[link]]
	if b == nil {
		return "", false
	}
	return b.ID, b.Paused || h.barred(h.users[b.User])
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
		return refusal(404, "not_found", "找不到这台电脑。")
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
