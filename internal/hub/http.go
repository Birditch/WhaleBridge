package hub

import (
	"crypto/sha256"
	"database/sql"

	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func Digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type hubCall struct {
	h      *Hub
	w      http.ResponseWriter
	r      *http.Request
	cfg    *hubSettings
	user   *hubUser
	key    *hubKey // set when an API key authenticated the call
	from   string  // the caller's exact address (for audit and same-origin display)
	bucket string  // rate-limit bucket (IPv6 normalized to /64)
	// ticket is set when a person approved this enrolment in their browser.
	ticket *Ticket
	// enrolled is set once the enrolment this call asked for went through.
	enrolled bool
}

const (
	needNone    = iota
	needSession // a browser session, never a key
	needRead    // a session, or a key allowed to read
	needEnroll  // a session, or a key allowed to enrol
	needKey     // a key allowed to enrol, never a session
	needManage  // a session, or a key allowed to manage
)

func (c *hubCall) json(status int, v any) {
	c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.w.WriteHeader(status)
	_ = json.NewEncoder(c.w).Encode(v) // the status line has gone out; a caller that left misses the rest
}

// limited reads how many entries somebody asks for.
func (c *hubCall) limited() int {
	limit, _ := strconv.Atoi(c.r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	return limit
}

func (c *hubCall) fail(e *hubError) {
	c.json(e.Status, map[string]any{"error": map[string]string{"code": e.Code, "message": e.Text}})
}

// body decodes a JSON request of modest size.
func (c *hubCall) body(v any) bool {
	if !strings.HasPrefix(c.r.Header.Get("Content-Type"), "application/json") {
		c.fail(refusal(422, "invalid", "请求体需要是 JSON（Content-Type: application/json）。"))
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.w, c.r.Body, 64<<10))
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		c.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return false
	}
	return true
}

// Caller is the address a request came from. A forwarding header is believed
// only when the connection itself comes from a configured proxy.
func (s *hubSettings) Caller(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if s.ProxyHeader == "" || ip == nil || !slices.ContainsFunc(s.proxies, func(n *net.IPNet) bool { return n.Contains(ip) }) {
		return host
	}
	vals := r.Header.Values(s.ProxyHeader)
	for i := len(vals) - 1; i >= 0; i-- {
		v := strings.TrimSpace(vals[i])
		if v == "" {
			continue
		}
		if j := strings.LastIndexByte(v, ','); j >= 0 {
			v = v[j+1:]
		}
		if fwd := net.ParseIP(strings.TrimSpace(v)); fwd != nil {
			return fwd.String()
		}
		break
	}
	return host
}

// bucket normalizes an IPv6 address to its /64 prefix for rate limiting and
// per-origin table caps so a single /64 allocation cannot bypass quotas.
func bucket(from string) string {
	ip := net.ParseIP(from)
	if ip == nil {
		return from
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func (s *hubSettings) cookie(name string) string {
	if s.Secure {
		return "__Host-" + name
	}
	return name
}

func (s *hubSettings) setCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	//nolint:gosec // G124: Secure follows the hub's own address, which has to be https unless it is this machine
	c := &http.Cookie{Name: s.cookie(name), Value: value, Path: "/", HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode, MaxAge: int(life / time.Second)}
	if life <= 0 {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func secure(w http.ResponseWriter, cfg *hubSettings) {
	head := w.Header()
	head.Set("Cache-Control", "no-store")
	head.Set("X-Content-Type-Options", "nosniff")
	head.Set("X-Frame-Options", "DENY")
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("Cross-Origin-Opener-Policy", "same-origin")
	head.Set("Cross-Origin-Resource-Policy", "same-origin")
	head.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=()")
	if cfg.Secure {
		head.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// wrap authenticates a request, applies the limits and hands it on.
func (h *Hub) wrap(need int, f func(*hubCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.Cfg.Load()
		secure(w, cfg)
		from := cfg.Caller(r)
		c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: from, bucket: bucket(from)}
		if !h.Meter.Allow("ip/"+c.bucket, 900, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		bearer, hasKey := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case hasKey:
			if need == needSession || need == needNone {
				if need == needSession {
					c.fail(refusal(403, "forbidden", "这个操作只能在登录后的网页里进行，API 密钥不能使用。"))
					return
				}
				break
			}
			if !h.Meter.Allow("try/"+c.bucket, 60, time.Minute) {
				c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
				return
			}
			if bearer = strings.TrimSpace(bearer); need == needKey && strings.HasPrefix(bearer, "wbt_") {
				u, t, e := h.TicketOwner(bearer)
				if e != nil {
					c.fail(e)
					return
				}
				c.user, c.ticket = u, t
				// Held for this request alone, however it ends. Only an
				// enrolment that went through uses it up.
				defer func() { h.Spend(t, c.enrolled) }()
				break
			}
			u, k, e := h.keyOwner(bearer)
			if e != nil {
				c.fail(e)
				return
			}
			want := "read"
			switch need {
			case needEnroll, needKey:
				want = "enroll"
			case needManage:
				want = "manage"
			}
			if !slices.Contains(k.Scopes, want) {
				c.fail(refusal(403, "forbidden", "这把 API 密钥没有 "+want+" 权限。"))
				return
			}
			c.user, c.key = u, k
		case need == needKey:
			c.fail(refusal(401, "unauthenticated", "需要 API 密钥：请在请求头里带上 Authorization: Bearer wbk_…。"))
			return
		default:
			u, e := h.sessionUser(r, cfg)
			if e != nil && need != needNone {
				c.fail(e)
				return
			}
			c.user = u
			if u != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
				// A cross-site or same-site page can neither set this header nor read our answer.
				sfs := r.Header.Get("Sec-Fetch-Site")
				if r.Header.Get("X-Whale-Hub") != "1" || (sfs != "" && sfs != "same-origin" && sfs != "none") || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != cfg.Origin {
					c.fail(refusal(403, "csrf", "请求缺少 X-Whale-Hub 请求头，或来自别的站点。"))
					return
				}
			}
		}
		if c.user != nil && r.Method != http.MethodGet && !h.Meter.Allow("write/"+strconv.FormatInt(c.user.ID, 10), 240, time.Minute) {
			c.fail(refusal(429, "rate_limited", "操作过于频繁，请稍后再试。"))
			return
		}
		f(c)
	}
}

var errSignedOut = refusal(401, "unauthenticated", "尚未登录，或登录已过期。")

func (h *Hub) sessionUser(r *http.Request, cfg *hubSettings) (*hubUser, *hubError) {
	ck, e := r.Cookie(cfg.cookie("wb_session"))
	if e != nil || len(ck.Value) < 40 || len(ck.Value) > 64 {
		return nil, errSignedOut
	}
	var uid, expires, seen int64
	hash := Digest(ck.Value)
	now := time.Now()
	switch e := h.Store.Row([]any{&uid, &expires, &seen}, "SELECT uid, expires, seen FROM wb_sessions WHERE hash = ?", hash); {
	case errors.Is(e, sql.ErrNoRows):
		return nil, errSignedOut
	case e != nil:
		return nil, errUnavailable
	case now.Unix() >= expires:
		return nil, errSignedOut
	}
	h.Mu.RLock()
	orig := h.Users[uid]
	var snap hubUser
	allowed := false
	if orig != nil && !orig.Disabled && cfg.Welcome(orig.Login, orig.ID) {
		snap, allowed = *orig, true
	}
	h.Mu.RUnlock()
	if !allowed {
		return nil, errSignedOut
	}
	if now.Unix()-seen > 300 {
		// When somebody was last seen is for display. Missing a round of it
		// is no reason to turn the request away.
		_ = h.Store.Exec("UPDATE wb_sessions SET seen = ? WHERE hash = ?", now.Unix(), hash)
		_ = h.Store.Exec("UPDATE wb_users SET seen = ? WHERE id = ?", now.Unix(), uid)
		h.Mu.Lock()
		if cur := h.Users[uid]; cur != nil {
			cur.Seen = now.UTC()
		}
		h.Mu.Unlock()
	}
	return &snap, nil
}
