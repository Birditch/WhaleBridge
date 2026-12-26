package hub

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// A WebSocket service that is reached by link has one address, and the
// address carries its own secret:
//
//	wss://hub.example/t/<26 characters>
//
// Whoever holds it can open a stream to the one service behind it, and
// nothing else. The connecting side needs no program and no account: it dials
// the address the way it would dial the service. What travels inside is the
// application's own business, and so is telling its peers apart: this way of
// reaching a service is meant for applications that authenticate whoever
// connects by themselves.
//
// The address is the unit of trust. It can be replaced at any time, which
// closes every stream that came in through the old one.
//
// The address lives on the hub's own host name, so a browser counts whatever
// answers there as the hub itself. What answers is the service on somebody's
// machine. The address therefore carries WebSocket handshakes and nothing
// else: a browser cannot be sent there to load a page, the hub's cookies are
// not passed on, and the answer cannot set any. A service that serves pages
// gets a host name of its own instead, see hosts.go.

const LinkLength = 26 // 130 bits from a 32-letter alphabet

// Address is where a service that is reached by link is dialled.
func (s *hubSettings) Address(link string) string {
	return linkAt(s.Origin, link)
}

// linkAt is the address of a link under one of the addresses the hub answers
// at: its own, or one it had before.
func linkAt(origin, link string) string {
	if link == "" {
		return ""
	}
	if host, ok := strings.CutPrefix(origin, "https://"); ok {
		return "wss://" + host + "/t/" + link
	}
	return "ws://" + strings.TrimPrefix(origin, "http://") + "/t/" + link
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

// statusCode parses the 3-digit HTTP response code from a status line.
func statusCode(line string) int {
	proto, rest, ok := strings.Cut(line, " ")
	if !ok || !strings.HasPrefix(proto, "HTTP/1.") {
		return 0
	}
	rest = strings.TrimLeft(rest, " ")
	if len(rest) < 3 || rest[0] < '0' || rest[0] > '9' || rest[1] < '0' || rest[1] > '9' || rest[2] < '0' || rest[2] > '9' {
		return 0
	}
	if len(rest) > 3 && rest[3] != ' ' && rest[3] != '\t' {
		return 0
	}
	return int(rest[0]-'0')*100 + int(rest[1]-'0')*10 + int(rest[2]-'0')
}

func (c *linkConn) Write(p []byte) (int, error) {
	if c.passed {
		return c.TCPConn.Write(p)
	}
	c.answer = append(c.answer, p...)
	for {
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
		head, rest := c.answer[:end], c.answer[end+skip:]
		first, _, _ := strings.Cut(string(head), "\n")
		code := statusCode(strings.TrimRight(first, "\r"))
		if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
			// Discard non-101 interim responses (e.g. 100 Continue, 103 Early Hints)
			// so they can never terminate response-header sanitization early.
			c.answer = rest
			continue
		}
		if code != http.StatusSwitchingProtocols {
			// A /t/{link} endpoint lives on the hub's own origin and carries
			// upgraded WebSockets only. Non-101 backend responses are refused.
			const body = "设备上的这个服务没有接受 WebSocket 握手。\n"
			c.answer = nil
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = fmt.Fprintf(c.TCPConn, "HTTP/1.1 502 Bad Gateway\r\nContent-Type: text/plain; charset=utf-8\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
			return 0, errAnswer
		}
		out := append(Cleaned(head), rest...)
		c.passed, c.answer = true, nil
		if _, e := c.TCPConn.Write(out); e != nil {
			return 0, e
		}
		return len(p), nil
	}
}

// A head that never completed is not passed on.
func (c *linkConn) CloseWrite() error {
	c.answer = nil
	return c.TCPConn.CloseWrite()
}

// kept reports whether a response header of a WebSocket 101 handshake reaches
// the client. Because /t/{link} shares the hub's origin, only headers defined
// for the WebSocket upgrade handshake are forwarded (strict allowlist).
func kept(name string) bool {
	switch strings.ToLower(name) {
	case "upgrade", "connection", "sec-websocket-accept", "sec-websocket-protocol", "sec-websocket-extensions":
		return true
	}
	return false
}

// Cleaned renders the head of a WebSocket handshake response keeping only
// allowlisted upgrade headers. Obsolete folded lines and malformed headers are
// dropped.
func Cleaned(head []byte) []byte {
	var b bytes.Buffer
	for i, line := range strings.Split(string(head), "\n") {
		line = strings.TrimRight(line, "\r")
		if i == 0 {
			b.WriteString(line + "\r\n")
			continue
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		name, _, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) == "" || strings.ContainsFunc(name, func(r rune) bool { return r < '!' && r != ' ' && r != '\t' || r > '~' }) {
			continue
		}
		if kept(strings.TrimSpace(name)) {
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

// forwarded renders the request for the service behind the address. The
// secret segment after /t/ is always stripped structurally so percent-encoded
// link tokens can never leak to the backend service.
func forwarded(r *http.Request, _ string, header string) []byte {
	target := "/"
	if rest, ok := strings.CutPrefix(r.URL.EscapedPath(), "/t/"); ok {
		if i := strings.IndexByte(rest, '/'); i >= 0 && i < len(rest) {
			target = rest[i:]
		}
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
	case wire.WhyOffline:
		return 503, "提供这个服务的设备现在不在线。"
	case wire.CtlFailed:
		return 502, "设备在线，但它上面的这个服务没有运行。"
	case wire.WhyPaused:
		return 403, "这个地址已暂停使用。"
	case wire.WhyQuota:
		return 403, "这个地址所属的账号本月的流量额度已经用完。"
	case wire.WhyCap:
		return 429, "这个地址上同时进行的连接太多了。"
	}
	return 503, "线路正忙，请稍后重试。"
}

// enter serves the address of a service that is reached by link.
func (h *Hub) enter(w http.ResponseWriter, r *http.Request) {
	cfg := h.Cfg.Load()
	from := bucket(cfg.Caller(r))
	deny := func(status int, text string) {
		secure(w, cfg)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Connection", "close")
		w.WriteHeader(status)
		w.Write([]byte(text + "\n"))
	}
	if !h.Meter.Allow("ip/"+from, 900, time.Minute) {
		deny(429, "请求过于频繁，请稍后再试。")
		return
	}
	if !upgrading(r) {
		w.Header().Set("Upgrade", "websocket")
		deny(http.StatusUpgradeRequired, "这个地址只接受 WebSocket 连接，不能在浏览器里直接打开。请把它填进要连接这个服务的应用里。")
		return
	}
	link := r.PathValue("link")
	route, why := h.Behind(link)
	if route == "" {
		// Guessing an address is hopeless, and is slowed down all the same.
		if !h.Meter.Allow("try/"+from, 60, time.Minute) {
			deny(429, "请求过于频繁，请稍后再试。")
			return
		}
		deny(404, "这个地址无效，或者已经被更换。")
		return
	}
	if why != 0 {
		deny(declined(why))
		return
	}
	g := h.svc.Engine()
	var t *tunnel.Tunnel
	if g != nil {
		t = g.Peek(route)
	}
	// State for a route exists once its device has connected. Without it the
	// device has not been seen since the relay started. A relay that has only
	// just started gives it the same moment to return that an access side
	// gets, so a restart of the relay is over for the visitor as soon as the
	// device is back.
	if t == nil && g != nil && time.Since(g.Epoch) <= tunnel.AwayGrace {
		t = g.Adopt(route, false)
	}
	if t == nil {
		deny(declined(wire.WhyOffline))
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
		h.Mu.RLock()
		defer h.Mu.RUnlock()
		return h.links[link] == route
	}
	if why := g.Carry(t, c, h.Streams(route), current, nil); why != 0 {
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

// Behind finds the service an address leads to, and says why it carries
// nothing for the time being: paused itself, its account switched off or shut
// out, or out of what it may move this month. That is answered here and not
// left to the relay, which knows nothing of a device that has not connected
// since it started and would call it offline.
func (h *Hub) Behind(link string) (route string, why byte) {
	if !hubapi.ValidLink.MatchString(link) {
		return "", 0
	}
	h.Mu.RLock()
	s := h.Services[h.links[link]]
	// The secret opens the service only in the way it was given out for.
	if s == nil || s.Mode != "link" || s.Proto != "ws" {
		h.Mu.RUnlock()
		return "", 0
	}
	id := s.ID
	h.Mu.RUnlock()
	return id, h.Refusal(id)
}
