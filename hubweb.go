package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed home.html
var hubHome []byte

//go:embed hub.html
var hubPanel []byte

//go:embed link.html
var hubLink []byte

//go:embed hub.md
var hubGuide string

const hubCSP = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data: https://avatars.githubusercontent.com; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

const (
	sessionLife = 30 * 24 * time.Hour
	flowLife    = 10 * time.Minute

	flowsPerOrigin = 20    // sign-ins one address may have under way
	flowLimit      = 20000 // sign-ins under way altogether
)

// hubFlow is one sign-in in progress.
type hubFlow struct {
	verifier, next string
	from           string
	expires        time.Time
}

// meter counts events per key in fixed windows.
type meter struct {
	mu   sync.Mutex
	hits map[string]*meterWindow
}

type meterWindow struct {
	from time.Time
	per  time.Duration
	n    int
}

// meterKeys is how many keys are counted at once. Past it a key that is not
// being counted yet is refused: what cannot be counted is not let through.
const meterKeys = 100000

func (m *meter) allow(key string, limit int, per time.Duration) bool {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hits == nil {
		m.hits = map[string]*meterWindow{}
	}
	w := m.hits[key]
	switch {
	case w == nil && len(m.hits) >= meterKeys:
		return false
	case w == nil:
		w = &meterWindow{from: now, per: per}
		m.hits[key] = w
	case now.Sub(w.from) >= per:
		*w = meterWindow{from: now, per: per}
	}
	w.n++
	return w.n <= limit
}

// sweep drops the windows that are over, so that the room they took goes to
// whoever comes next.
func (m *meter) sweep(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, w := range m.hits {
		if now.Sub(w.from) >= w.per {
			delete(m.hits, k)
		}
	}
}

func token(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// stamp renders a time for the API: RFC 3339 in UTC, or null when unset.
func stamp(t time.Time) any {
	if t.IsZero() || t.Unix() <= 0 {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// --- one request ---------------------------------------------------------------

type hubCall struct {
	h    *hub
	w    http.ResponseWriter
	r    *http.Request
	cfg  *hubSettings
	user *hubUser
	key  *hubKey // set when an API key authenticated the call
	from string  // the caller's address
	// ticket is set when a person approved this enrolment in their browser.
	ticket *hubTicket
	// enrolled is set once the enrolment this call asked for went through.
	enrolled bool
}

const (
	needNone    = iota
	needSession // a browser session, never a key
	needRead    // a session, or a key allowed to read
	needEnroll  // a session, or a key allowed to enrol
	needKey     // a key allowed to enrol, never a session
)

func (c *hubCall) json(status int, v any) {
	c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.w.WriteHeader(status)
	_ = json.NewEncoder(c.w).Encode(v) // the status line has gone out; a caller that left misses the rest
}

func (c *hubCall) fail(e *hubError) {
	c.json(e.status, map[string]any{"error": map[string]string{"code": e.code, "message": e.text}})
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

// caller is the address a request came from. A forwarding header is believed
// only when the connection itself comes from a configured proxy.
func (s *hubSettings) caller(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if s.ProxyHeader == "" || ip == nil || !slices.ContainsFunc(s.proxies, func(n *net.IPNet) bool { return n.Contains(ip) }) {
		return host
	}
	v := r.Header.Get(s.ProxyHeader)
	if i := strings.LastIndexByte(v, ','); i >= 0 {
		v = v[i+1:]
	}
	if fwd := net.ParseIP(strings.TrimSpace(v)); fwd != nil {
		return fwd.String()
	}
	return host
}

func (s *hubSettings) cookie(name string) string {
	if s.secure {
		return "__Host-" + name
	}
	return name
}

func (s *hubSettings) setCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	//nolint:gosec // G124: Secure follows the hub's own address, which has to be https unless it is this machine
	c := &http.Cookie{Name: s.cookie(name), Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: int(life / time.Second)}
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
	if cfg.secure {
		head.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// wrap authenticates a request, applies the limits and hands it on.
func (h *hub) wrap(need int, f func(*hubCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.cfg.Load()
		secure(w, cfg)
		c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: cfg.caller(r)}
		if !h.meter.allow("ip/"+c.from, 900, time.Minute) {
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
			if !h.meter.allow("try/"+c.from, 60, time.Minute) {
				c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
				return
			}
			if bearer = strings.TrimSpace(bearer); need == needKey && strings.HasPrefix(bearer, "wbt_") {
				u, t, e := h.ticketOwner(bearer)
				if e != nil {
					c.fail(e)
					return
				}
				c.user, c.ticket = u, t
				// Held for this request alone, however it ends. Only an
				// enrolment that went through uses it up.
				defer func() { h.spend(t, c.enrolled) }()
				break
			}
			u, k, e := h.keyOwner(bearer)
			if e != nil {
				c.fail(e)
				return
			}
			want := "read"
			if need == needEnroll || need == needKey {
				want = "enroll"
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
				// A cross-site page can neither set this header nor read our answer.
				if r.Header.Get("X-Whale-Hub") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != cfg.origin {
					c.fail(refusal(403, "csrf", "请求缺少 X-Whale-Hub 请求头，或来自别的站点。"))
					return
				}
			}
		}
		if c.user != nil && r.Method != http.MethodGet && !h.meter.allow("write/"+strconv.FormatInt(c.user.ID, 10), 240, time.Minute) {
			c.fail(refusal(429, "rate_limited", "操作过于频繁，请稍后再试。"))
			return
		}
		f(c)
	}
}

// --- sessions and keys -----------------------------------------------------------

var errSignedOut = refusal(401, "unauthenticated", "尚未登录，或登录已过期。")

func (h *hub) sessionUser(r *http.Request, cfg *hubSettings) (*hubUser, *hubError) {
	ck, e := r.Cookie(cfg.cookie("wb_session"))
	if e != nil || len(ck.Value) < 40 || len(ck.Value) > 64 {
		return nil, errSignedOut
	}
	var uid, expires, seen int64
	hash := digest(ck.Value)
	now := time.Now()
	switch e := h.store.row([]any{&uid, &expires, &seen}, "SELECT uid, expires, seen FROM wb_sessions WHERE hash = ?", hash); {
	case errors.Is(e, sql.ErrNoRows):
		return nil, errSignedOut
	case e != nil:
		return nil, errUnavailable
	case now.Unix() >= expires:
		return nil, errSignedOut
	}
	h.mu.RLock()
	u := h.users[uid]
	gone := u == nil || u.Disabled
	h.mu.RUnlock()
	if gone || !cfg.welcome(u.Login, u.ID) {
		return nil, errSignedOut
	}
	if now.Unix()-seen > 300 {
		// When somebody was last seen is for display. Missing a round of it
		// is no reason to turn the request away.
		_ = h.store.exec("UPDATE wb_sessions SET seen = ? WHERE hash = ?", now.Unix(), hash)
		_ = h.store.exec("UPDATE wb_users SET seen = ? WHERE id = ?", now.Unix(), uid)
		h.mu.Lock()
		u.Seen = now.UTC()
		h.mu.Unlock()
	}
	return u, nil
}

type hubKey struct {
	ID, Name               string
	User                   int64
	Scopes                 []string
	Created, Expires, Used time.Time
	UsedCount              int64
}

var validKey = regexp.MustCompile(`^wbk_([0-9a-z]{8})_[A-Za-z0-9_-]{43}$`)

func scanKey(scan func(...any) error) (*hubKey, string, error) {
	k := &hubKey{}
	var hash, scopes string
	var created, expires, used int64
	if e := scan(&k.ID, &k.User, &k.Name, &hash, &scopes, &created, &expires, &used, &k.UsedCount); e != nil {
		return nil, "", e
	}
	k.Scopes, k.Created = strings.Split(scopes, ","), time.Unix(created, 0).UTC()
	if expires > 0 {
		k.Expires = time.Unix(expires, 0).UTC()
	}
	if used > 0 {
		k.Used = time.Unix(used, 0).UTC()
	}
	return k, hash, nil
}

const keyColumns = "id, uid, name, hash, scopes, created, expires, used, used_count"

func (h *hub) keyOwner(secret string) (*hubUser, *hubKey, *hubError) {
	bad := refusal(401, "unauthenticated", "API 密钥无效、已过期或已被吊销。")
	m := validKey.FindStringSubmatch(secret)
	if m == nil {
		return nil, nil, bad
	}
	var k *hubKey
	var hash string
	ctx, cancel := hubDeadline()
	defer cancel()
	row := h.store.db.QueryRowContext(ctx, h.store.q("SELECT "+keyColumns+" FROM wb_keys WHERE id = ?"), m[1])
	k, hash, e := scanKey(row.Scan)
	switch {
	case errors.Is(e, sql.ErrNoRows):
		return nil, nil, bad
	case e != nil:
		return nil, nil, errUnavailable
	case subtle.ConstantTimeCompare([]byte(hash), []byte(digest(secret))) != 1:
		return nil, nil, bad
	case !k.Expires.IsZero() && time.Now().After(k.Expires):
		return nil, nil, bad
	}
	h.mu.RLock()
	u := h.users[k.User]
	gone := u == nil || u.Disabled
	h.mu.RUnlock()
	if gone || !h.cfg.Load().welcome(u.Login, u.ID) {
		return nil, nil, bad
	}
	_ = h.store.exec("UPDATE wb_keys SET used = ?, used_count = used_count + 1 WHERE id = ?", time.Now().Unix(), k.ID) // for display, as above
	return u, k, nil
}

func keyView(k *hubKey) map[string]any {
	return map[string]any{"id": k.ID, "name": k.Name, "prefix": "wbk_" + k.ID, "scopes": k.Scopes,
		"created": stamp(k.Created), "expires": stamp(k.Expires), "used": stamp(k.Used), "usedCount": k.UsedCount}
}

func (h *hub) keysOf(uid int64) ([]*hubKey, error) {
	var out []*hubKey
	e := h.store.rows(func(r *sql.Rows) error {
		k, _, e := scanKey(r.Scan)
		if e == nil {
			out = append(out, k)
		}
		return e
	}, "SELECT "+keyColumns+" FROM wb_keys WHERE uid = ? ORDER BY created DESC, id", uid)
	return out, e
}

func (c *hubCall) listKeys() {
	keys, e := c.h.keysOf(c.user.ID)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	views := []any{}
	for _, k := range keys {
		views = append(views, keyView(k))
	}
	c.json(200, map[string]any{"keys": views})
}

func (c *hubCall) createKey() {
	var in struct {
		Name   string   `json:"name"`
		TTL    int64    `json:"ttl"`
		Scopes []string `json:"scopes"`
	}
	if !c.body(&in) {
		return
	}
	name, ok := cleanName(in.Name, 48)
	if !ok {
		c.fail(refusal(422, "invalid", "密钥名称需要 1–48 个字符。"))
		return
	}
	if !slices.Contains([]int64{0, 3600, 86400, 604800, 2592000}, in.TTL) {
		c.fail(refusal(422, "invalid", "有效期请选择 1 小时、1 天、7 天、30 天或不过期。"))
		return
	}
	if len(in.Scopes) == 0 {
		in.Scopes = []string{"enroll", "read"}
	}
	slices.Sort(in.Scopes)
	in.Scopes = slices.Compact(in.Scopes)
	for _, s := range in.Scopes {
		if s != "enroll" && s != "read" {
			c.fail(refusal(422, "invalid", "权限范围只有 enroll 和 read。"))
			return
		}
	}
	h := c.h
	h.wmu.Lock()
	defer h.wmu.Unlock()
	var n int
	if h.store.row([]any{&n}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", c.user.ID) != nil {
		c.fail(errUnavailable)
		return
	}
	if n >= c.cfg.Limits.Keys {
		c.fail(refusal(409, "quota", "API 密钥数量已到上限，请先吊销不用的。"))
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	k := &hubKey{ID: randomID("", 8), Name: name, User: c.user.ID, Scopes: in.Scopes, Created: now}
	var expires int64
	if in.TTL > 0 {
		k.Expires = now.Add(time.Duration(in.TTL) * time.Second)
		expires = k.Expires.Unix()
	}
	secret := "wbk_" + k.ID + "_" + token(32)
	if h.store.exec("INSERT INTO wb_keys ("+keyColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0)", k.ID, k.User, k.Name, digest(secret), strings.Join(k.Scopes, ","), now.Unix(), expires) != nil {
		c.fail(errUnavailable)
		return
	}
	h.audit(c.user.ID, "key.create", k.ID, c.from)
	c.json(201, map[string]any{"key": keyView(k), "secret": secret})
}

func (c *hubCall) deleteKey() {
	ctx, cancel := hubDeadline()
	defer cancel()
	res, e := c.h.store.db.ExecContext(ctx, c.h.store.q("DELETE FROM wb_keys WHERE id = ? AND uid = ?"), c.r.PathValue("id"), c.user.ID)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		c.fail(refusal(404, "not_found", "找不到这把密钥。"))
		return
	}
	c.h.audit(c.user.ID, "key.delete", c.r.PathValue("id"), c.from)
	c.w.WriteHeader(204)
}

// --- signing in with GitHub ---------------------------------------------------------

// safeNext keeps a post-login destination on the hub's own two pages. Other
// paths of this host are not the hub's to vouch for.
func safeNext(s string) string {
	if len(s) > 200 || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n\t") {
		return "/app"
	}
	if u, e := url.Parse(s); e != nil || u.Scheme != "" || u.Host != "" || u.Path != "/app" && u.Path != "/link" {
		return "/app"
	}
	return s
}

func (h *hub) login(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg.Load()
	secure(w, cfg)
	if cfg.secret == "" {
		http.Redirect(w, r, "/?login=unavailable", http.StatusFound)
		return
	}
	from := cfg.caller(r)
	if !h.meter.allow("login/"+from, 30, time.Minute) {
		http.Error(w, "请求过于频繁，请稍后再试。", http.StatusTooManyRequests)
		return
	}
	state, verifier := token(32), token(32)
	h.fmu.Lock()
	// As with the sign-ins of the command line: one address has a few under
	// way, a newer one takes the place of its oldest, and nobody fills the
	// table for everybody else.
	held, oldest := 0, ""
	for k, f := range h.flows {
		if f.from == from {
			if held++; oldest == "" || f.expires.Before(h.flows[oldest].expires) {
				oldest = k
			}
		}
	}
	if held >= flowsPerOrigin {
		delete(h.flows, oldest)
	}
	if len(h.flows) >= flowLimit {
		h.fmu.Unlock()
		http.Error(w, "登录请求过多，请稍后再试。", http.StatusServiceUnavailable)
		return
	}
	h.flows[state] = hubFlow{verifier: verifier, next: safeNext(r.URL.Query().Get("next")), from: from, expires: time.Now().Add(flowLife)}
	h.fmu.Unlock()
	// The state also travels in a cookie: only the browser that started a
	// sign-in can finish it.
	cfg.setCookie(w, "wb_oauth", state, flowLife)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {cfg.GitHub.ClientID}, "redirect_uri": {cfg.origin + "/auth/github/callback"}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}, "allow_signup": {"true"}}
	http.Redirect(w, r, h.endpoint.authorize+"?"+q.Encode(), http.StatusFound)
}

func (h *hub) callback(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg.Load()
	secure(w, cfg)
	back := func(why string) {
		cfg.setCookie(w, "wb_oauth", "", 0)
		http.Redirect(w, r, "/?login="+why, http.StatusFound)
	}
	from := cfg.caller(r)
	if !h.meter.allow("login/"+from, 30, time.Minute) {
		back("failed")
		return
	}
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	ck, e := r.Cookie(cfg.cookie("wb_oauth"))
	if e != nil || state == "" || subtle.ConstantTimeCompare([]byte(ck.Value), []byte(state)) != 1 {
		back("failed")
		return
	}
	h.fmu.Lock()
	flow, ok := h.flows[state]
	delete(h.flows, state)
	h.fmu.Unlock()
	if !ok || time.Now().After(flow.expires) || code == "" || len(code) > 256 || cfg.secret == "" {
		back("failed")
		return
	}
	account, e := h.identify(cfg, code, flow.verifier)
	if e != nil {
		log.Print("门户：GitHub 登录未完成：", e)
		back("failed")
		return
	}
	if !cfg.welcome(account.Login, account.ID) {
		h.audit(account.ID, "login.denied", account.Login, from)
		back("denied")
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	h.wmu.Lock()
	h.mu.RLock()
	known := h.users[account.ID]
	off := known != nil && known.Disabled
	h.mu.RUnlock()
	if off {
		h.wmu.Unlock()
		h.audit(account.ID, "login.denied", account.Login, from)
		back("denied")
		return
	}
	created := now
	if known != nil {
		created = known.Created
	}
	secret := token(32)
	e = h.store.tx(func(run func(string, ...any) error) error {
		if e := run(`INSERT INTO wb_users (id, login, name, avatar, created, seen, disabled) VALUES (?, ?, ?, ?, ?, ?, 0)
 ON CONFLICT (id) DO UPDATE SET login = excluded.login, name = excluded.name, avatar = excluded.avatar, seen = excluded.seen`,
			account.ID, account.Login, account.Name, account.Avatar, created.Unix(), now.Unix()); e != nil {
			return e
		}
		return run("INSERT INTO wb_sessions (hash, uid, created, expires, seen) VALUES (?, ?, ?, ?, ?)", digest(secret), account.ID, now.Unix(), now.Add(sessionLife).Unix(), now.Unix())
	})
	if e == nil {
		h.mu.Lock()
		if known == nil {
			known = &hubUser{ID: account.ID, Created: created}
			h.users[account.ID] = known
		}
		known.Login, known.Name, known.Avatar, known.Seen = account.Login, account.Name, account.Avatar, now
		h.mu.Unlock()
	}
	h.wmu.Unlock()
	if e != nil {
		back("failed")
		return
	}
	h.brief.Store(nil)
	h.audit(account.ID, "login", account.Login, from)
	cfg.setCookie(w, "wb_oauth", "", 0)
	cfg.setCookie(w, "wb_session", secret, sessionLife)
	http.Redirect(w, r, flow.next, http.StatusFound)
}

var validLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// identify trades the code GitHub sent back for the account it belongs to.
// The access token is used for that one question and then forgotten.
func (h *hub) identify(cfg *hubSettings, code, verifier string) (*hubUser, error) {
	form := url.Values{"client_id": {cfg.GitHub.ClientID}, "client_secret": {cfg.secret}, "code": {code},
		"redirect_uri": {cfg.origin + "/auth/github/callback"}, "code_verifier": {verifier}}
	req, e := http.NewRequest("POST", h.endpoint.token, strings.NewReader(form.Encode()))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "WhaleBridge-Hub")
	var grant struct {
		Token string `json:"access_token"`
		Error string `json:"error"`
	}
	if e = h.ask(req, &grant); e != nil {
		return nil, e
	}
	if grant.Token == "" {
		return nil, errors.New("GitHub 没有签发令牌：" + printable(grant.Error))
	}
	if req, e = http.NewRequest("GET", h.endpoint.user, nil); e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+grant.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "WhaleBridge-Hub")
	var who struct {
		ID     int64  `json:"id"`
		Login  string `json:"login"`
		Name   string `json:"name"`
		Avatar string `json:"avatar_url"`
	}
	if e = h.ask(req, &who); e != nil {
		return nil, e
	}
	if who.ID <= 0 || !validLogin.MatchString(who.Login) {
		return nil, errors.New("GitHub 返回的账号信息不完整")
	}
	name, ok := cleanName(who.Name, 64)
	if !ok {
		name = who.Login
	}
	if !strings.HasPrefix(who.Avatar, "https://avatars.githubusercontent.com/") || len(who.Avatar) > 200 {
		who.Avatar = ""
	}
	return &hubUser{ID: who.ID, Login: who.Login, Name: name, Avatar: who.Avatar}, nil
}

func (h *hub) ask(req *http.Request, out any) error {
	res, e := h.github.Do(req)
	if e != nil {
		return errors.New("连不上 GitHub")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("GitHub 返回 HTTP " + strconv.Itoa(res.StatusCode))
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil {
		return errors.New("GitHub 的回答无法解析")
	}
	return nil
}

func (c *hubCall) logout() {
	// Signing out has to end the session at the hub, not only in this browser:
	// when that fails the cookie is kept and the caller is told.
	if ck, e := c.r.Cookie(c.cfg.cookie("wb_session")); e == nil && c.h.store.exec("DELETE FROM wb_sessions WHERE hash = ?", digest(ck.Value)) != nil {
		c.fail(errUnavailable)
		return
	}
	c.cfg.setCookie(c.w, "wb_session", "", 0)
	c.h.audit(c.user.ID, "logout", c.user.Login, c.from)
	c.w.WriteHeader(204)
}

func (c *hubCall) me() {
	h := c.h
	h.mu.RLock()
	u, bridges := *c.user, h.count(c.user.ID)
	h.mu.RUnlock()
	var keys int
	if h.store.row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", u.ID) != nil {
		c.fail(errUnavailable)
		return
	}
	l := c.cfg.Limits
	c.json(200, map[string]any{"id": u.ID, "login": u.Login, "name": u.Name, "avatar": u.Avatar, "admin": c.cfg.admin(&u),
		"limits": map[string]int{"bridges": l.Bridges, "access": l.Access, "keys": l.Keys, "streams": l.Streams},
		"usage":  map[string]int{"bridges": bridges, "keys": keys},
		"hub":    c.cfg.origin, "relay": c.cfg.Relay})
}

// --- bridges ---------------------------------------------------------------------

// bridgeCopy is a bridge as it stood under the lock, safe to render afterwards.
type bridgeCopy struct {
	hubBridge
	dev     *hubIdentity
	acc     []hubIdentity
	owner   hubUser
	tunnel  *tunnel
	traffic hubCount
	address string
}

// copyBridge is called with mu held.
func (h *hub) copyBridge(g *engine, b *hubBridge) bridgeCopy {
	c := bridgeCopy{hubBridge: *b}
	if b.device != nil {
		d := *b.device
		c.dev = &d
	}
	for _, a := range b.access {
		c.acc = append(c.acc, *a)
	}
	if u := h.users[b.User]; u != nil {
		c.owner = *u
	}
	if g != nil {
		c.tunnel = g.peek(b.ID)
	}
	c.traffic = h.traffic(b.ID, c.tunnel)
	c.address = h.cfg.Load().address(b.Link)
	return c
}

func bridgeState(b *bridgeCopy, st *Status) string {
	switch {
	case b.Paused || b.owner.Disabled:
		return "paused"
	case b.dev == nil:
		return "new"
	case !st.Online:
		return "device_offline"
	case st.Target == "不可达":
		return "target_down"
	case st.Spare == 0 || st.Target != "可达":
		return "no_slots"
	}
	return "ready"
}

func rtt(ms float64, online bool) any {
	if !online || ms <= 0 {
		return nil
	}
	return ms
}

func probeView(p Probe) map[string]any {
	return map[string]any{"state": p.State, "at": stamp(p.At), "ms": p.Ms, "error": p.Error}
}

func (b *bridgeCopy) view(peers map[string]PeerState, withOwner bool) map[string]any {
	st := Status{Target: "未知"}
	if b.tunnel != nil {
		st = b.tunnel.snapshot()
	}
	out := map[string]any{"id": b.ID, "name": b.Name, "created": stamp(b.Created), "paused": b.Paused, "state": bridgeState(b, &st),
		"pool":    map[string]int{"idle": st.Spare, "unverified": st.Unverified, "active": st.Active, "waiting": st.Waiting},
		"traffic": map[string]int64{"up": b.traffic.up, "down": b.traffic.down, "streams": b.traffic.streams},
		"probe":   probeView(st.Probe), "device": nil, "lastError": nil}
	if d := b.dev; d != nil {
		target := map[string]string{"可达": "reachable", "不可达": "unreachable"}[st.Target]
		if target == "" || !st.Online {
			target = "unknown"
		}
		out["device"] = map[string]any{"id": d.ID, "label": d.Label, "online": st.Online, "since": stamp(st.Since), "rttMs": rtt(st.RTTms, st.Online),
			"version": st.Version, "platform": st.Platform, "expires": stamp(d.Expires), "target": target}
	}
	access := []any{}
	for _, a := range b.acc {
		p := peers[a.ID]
		access = append(access, map[string]any{"id": a.ID, "label": a.Label, "online": p.Online, "since": stamp(p.Since), "rttMs": rtt(p.RTTms, p.Online),
			"conns": p.Conns, "version": p.Version, "platform": p.Platform, "expires": stamp(a.Expires)})
	}
	out["access"] = access
	if !st.ErrorAt.IsZero() {
		out["lastError"] = map[string]any{"code": st.ErrorCode, "text": st.LastError, "at": stamp(st.ErrorAt)}
	}
	if withOwner {
		out["owner"] = map[string]any{"id": b.owner.ID, "login": b.owner.Login}
	} else {
		// The address is the key to the bridge: only its owner is shown it.
		out["address"] = b.address
	}
	return out
}

func (c *hubCall) listBridges() {
	h, all := c.h, c.r.URL.Query().Get("all") == "1"
	if all && (c.key != nil || !c.cfg.admin(c.user)) {
		c.fail(refusal(403, "forbidden", "只有管理员可以查看全部电脑。"))
		return
	}
	g := h.svc.engine()
	h.mu.RLock()
	var list []bridgeCopy
	for _, b := range h.bridges {
		if all || b.User == c.user.ID {
			list = append(list, h.copyBridge(g, b))
		}
	}
	h.mu.RUnlock()
	slices.SortFunc(list, func(a, b bridgeCopy) int {
		if d := a.Created.Compare(b.Created); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	var peers map[string]PeerState
	if g != nil {
		peers = g.peerStates()
	}
	views := []any{}
	for i := range list {
		views = append(views, list[i].view(peers, all))
	}
	c.json(200, map[string]any{"bridges": views})
}

// one renders a single bridge of the caller.
func (c *hubCall) one(id string, status int) {
	h, g := c.h, c.h.svc.engine()
	h.mu.RLock()
	b := h.bridges[id]
	var cp bridgeCopy
	if b != nil && b.User == c.user.ID {
		cp = h.copyBridge(g, b)
	} else {
		b = nil
	}
	h.mu.RUnlock()
	if b == nil {
		c.fail(refusal(404, "not_found", "找不到这台电脑。"))
		return
	}
	var peers map[string]PeerState
	if g != nil {
		peers = g.peerStates()
	}
	c.json(status, cp.view(peers, false))
}

func (c *hubCall) getBridge() { c.one(c.r.PathValue("id"), 200) }

func (c *hubCall) createBridge() {
	var in struct {
		Name string `json:"name"`
	}
	if !c.body(&in) {
		return
	}
	b, e := c.h.createBridge(c.user, in.Name, c.from)
	if e != nil {
		c.fail(e)
		return
	}
	c.h.brief.Store(nil)
	c.one(b.ID, 201)
}

func (c *hubCall) editBridge() {
	var in struct {
		Name   *string `json:"name"`
		Paused *bool   `json:"paused"`
	}
	if !c.body(&in) {
		return
	}
	if in.Name == nil && in.Paused == nil {
		c.fail(refusal(422, "invalid", "请给出要修改的 name 或 paused。"))
		return
	}
	if e := c.h.editBridge(c.user, c.r.PathValue("id"), in.Name, in.Paused, c.from); e != nil {
		c.fail(e)
		return
	}
	c.one(c.r.PathValue("id"), 200)
}

func (c *hubCall) deleteBridge() {
	if e := c.h.deleteBridge(c.user, c.r.PathValue("id"), c.from); e != nil {
		c.fail(e)
		return
	}
	c.h.brief.Store(nil)
	c.w.WriteHeader(204)
}

func (c *hubCall) revoke() {
	if e := c.h.revoke(c.user, c.r.PathValue("id"), c.r.PathValue("identity"), c.from); e != nil {
		c.fail(e)
		return
	}
	c.w.WriteHeader(204)
}

// probe runs one end-to-end check: the relay asks the device, over a real
// slot, to connect to its own target. No business data is sent.
func (c *hubCall) probe() {
	h, id := c.h, c.r.PathValue("id")
	h.mu.Lock()
	b := h.bridges[id]
	mine := b != nil && b.User == c.user.ID
	busy := h.probing[id]
	paused := mine && b.Paused
	if mine && !busy {
		h.probing[id] = true
	}
	h.mu.Unlock()
	switch {
	case !mine:
		c.fail(refusal(404, "not_found", "找不到这台电脑。"))
		return
	case busy:
		c.fail(refusal(409, "conflict", "正在检查，请稍候。"))
		return
	}
	defer func() {
		h.mu.Lock()
		delete(h.probing, id)
		h.mu.Unlock()
	}()
	p := Probe{State: "fail", At: time.Now().UTC()}
	g := h.svc.engine()
	var t *tunnel
	if g != nil {
		t = g.peek(id)
	}
	switch {
	case paused:
		p.Error = "已暂停"
	case t == nil || !t.snapshot().Online:
		p.Error = "这台电脑不在线"
	default:
		p = g.selfTest(t)
	}
	c.json(200, probeView(p))
}

func (c *hubCall) enroll() {
	var in struct {
		Bridge  string `json:"bridge"`
		Role    string `json:"role"`
		CSR     string `json:"csr"`
		Label   string `json:"label"`
		Create  bool   `json:"create"`
		Replace bool   `json:"replace"`
		Unique  bool   `json:"unique"`
		Resume  string `json:"resume"`
	}
	if !c.body(&in) {
		return
	}
	h := c.h
	if !h.meter.allow("enrol/"+strconv.FormatInt(c.user.ID, 10), 60, time.Hour) {
		c.fail(refusal(429, "rate_limited", "登记过于频繁，请一小时后再试。"))
		return
	}
	ask := enrolAsk{ref: in.Bridge, role: in.Role, csr: in.CSR, label: in.Label, resume: in.Resume, create: in.Create, replace: in.Replace, unique: in.Unique}
	if t := c.ticket; t != nil {
		// What the person agreed to in the browser, not what the request
		// says: a new place of its own, or exactly the one they were shown.
		ask = enrolAsk{ref: t.name, role: "device", csr: in.CSR, label: t.name, create: true, unique: !t.named, fresh: true}
		if t.place != "" {
			ask.ref, ask.create, ask.unique, ask.fresh, ask.exact, ask.replace = t.place, false, false, false, true, t.replace
		}
	}
	if ask.role == "" {
		ask.role = "device"
	}
	done, e := h.enrol(c.user, ask, c.from)
	if e != nil {
		c.fail(e)
		return
	}
	c.enrolled = true
	h.brief.Store(nil)
	h.mu.RLock()
	name, link := done.bridge.Name, done.bridge.Link
	h.mu.RUnlock()
	c.json(201, map[string]any{"bridge": map[string]string{"id": done.bridge.ID, "name": name}, "identity": done.identity.ID, "route": done.bridge.ID,
		"server": c.cfg.Relay, "certificate": string(done.certificate), "ca": string(h.root), "issuer": string(h.issuer),
		"expires": stamp(done.identity.Expires), "pool": h.pool, "address": c.cfg.address(link), "account": c.user.Login})
}

// --- administrators ----------------------------------------------------------------

func (c *hubCall) admin() bool {
	if c.cfg.admin(c.user) {
		return true
	}
	c.fail(refusal(403, "forbidden", "需要管理员权限。"))
	return false
}

func userView(u hubUser, bridges, keys int) map[string]any {
	return map[string]any{"id": u.ID, "login": u.Login, "name": u.Name, "avatar": u.Avatar, "created": stamp(u.Created), "seen": stamp(u.Seen),
		"disabled": u.Disabled, "bridges": bridges, "keys": keys}
}

func (c *hubCall) listUsers() {
	if !c.admin() {
		return
	}
	h, keys := c.h, map[int64]int{}
	if h.store.rows(func(r *sql.Rows) error {
		var uid int64
		var n int
		e := r.Scan(&uid, &n)
		keys[uid] = n
		return e
	}, "SELECT uid, COUNT(*) FROM wb_keys GROUP BY uid") != nil {
		c.fail(errUnavailable)
		return
	}
	h.mu.RLock()
	users := make([]hubUser, 0, len(h.users))
	owns := map[int64]int{}
	for _, u := range h.users {
		users = append(users, *u)
	}
	for _, b := range h.bridges {
		owns[b.User]++
	}
	h.mu.RUnlock()
	slices.SortFunc(users, func(a, b hubUser) int { return a.Created.Compare(b.Created) })
	views := []any{}
	for _, u := range users {
		views = append(views, userView(u, owns[u.ID], keys[u.ID]))
	}
	c.json(200, map[string]any{"users": views})
}

func (c *hubCall) editUser() {
	if !c.admin() {
		return
	}
	var in struct {
		Disabled *bool `json:"disabled"`
	}
	if !c.body(&in) {
		return
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if e != nil || in.Disabled == nil {
		c.fail(refusal(422, "invalid", "请给出用户 ID 和 disabled。"))
		return
	}
	u, fail := c.h.disable(c.user, uid, *in.Disabled, c.from)
	if fail != nil {
		c.fail(fail)
		return
	}
	h := c.h
	var keys int
	if h.store.row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", uid) != nil {
		c.fail(errUnavailable)
		return
	}
	h.mu.RLock()
	view := userView(*u, h.count(uid), keys)
	h.mu.RUnlock()
	c.json(200, view)
}

func (c *hubCall) listAudit() {
	if !c.admin() {
		return
	}
	limit, _ := strconv.Atoi(c.r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	entries := []any{}
	if c.h.store.rows(func(r *sql.Rows) error {
		var at, uid int64
		var action, subject, origin string
		e := r.Scan(&at, &uid, &action, &subject, &origin)
		entries = append(entries, map[string]any{"at": stamp(time.UnixMilli(at)), "user": uid, "action": action, "subject": subject, "origin": origin})
		return e
	}, "SELECT at, uid, action, subject, origin FROM wb_audit ORDER BY at DESC LIMIT "+strconv.Itoa(limit)) != nil {
		c.fail(errUnavailable)
		return
	}
	c.json(200, map[string]any{"entries": entries})
}

// --- the public front ---------------------------------------------------------------

// hubBrief is the site-wide summary anyone may see: sums only, nothing that
// belongs to one account or one bridge.
type hubBrief struct {
	at      time.Time
	Version string `json:"version"`
	Since   any    `json:"since"`
	Signup  string `json:"signup"`
	Login   bool   `json:"login"` // sign-in is set up
	Signed  bool   `json:"signedIn"`
	Bridges int    `json:"bridges"`
	Ready   int    `json:"ready"`
	Devices int    `json:"devicesOnline"`
	Access  int    `json:"accessOnline"`
	Active  int    `json:"streamsActive"`
	Streams int64  `json:"streamsTotal"`
	Bytes   int64  `json:"bytesTotal"`
	Region  any    `json:"region"`
	Repo    string `json:"repo"`
}

func (h *hub) summarize(cfg *hubSettings) *hubBrief {
	if b := h.brief.Load(); b != nil && time.Since(b.at) < 2*time.Second {
		return b
	}
	b := &hubBrief{at: time.Now(), Version: version, Since: stamp(h.born), Signup: "open", Login: cfg.secret != "", Repo: cfg.Repo}
	if len(cfg.Allow) > 0 {
		b.Signup = "invite"
	}
	if cfg.Region != "" {
		b.Region = cfg.Region
	}
	g := h.svc.engine()
	var peers map[string]PeerState
	if g != nil {
		peers = g.peerStates()
	}
	h.mu.RLock()
	list := make([]bridgeCopy, 0, len(h.bridges))
	for _, hb := range h.bridges {
		list = append(list, h.copyBridge(g, hb))
	}
	total := hubCount{}
	for _, c := range h.totals {
		total = total.plus(c)
	}
	if g != nil {
		for _, t := range g.tunnels() {
			now, mark := counters(t), h.marks[t]
			total = total.plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
		}
	}
	h.mu.RUnlock()
	b.Streams, b.Bytes = total.streams, total.up+total.down
	for i := range list {
		c := &list[i]
		st := Status{Target: "未知"}
		if c.tunnel != nil {
			st = c.tunnel.snapshot()
		}
		b.Bridges++
		b.Active += st.Active
		if st.Online {
			b.Devices++
		}
		if bridgeState(c, &st) == "ready" {
			b.Ready++
		}
		for _, a := range c.acc {
			if peers[a.ID].Online {
				b.Access++
			}
		}
	}
	// Routes written into the relay's own configuration count as well.
	if g != nil {
		for _, r := range g.Routes {
			st := g.routes[r.Name].snapshot()
			b.Bridges++
			b.Active += st.Active
			if st.Online {
				b.Devices++
			}
			if st.Ready {
				b.Ready++
			}
			for _, a := range r.Access {
				if peers[a].Online {
					b.Access++
				}
			}
		}
	}
	h.brief.Store(b)
	return b
}

func (c *hubCall) summary() {
	b := *c.h.summarize(c.cfg)
	b.Signed = c.user != nil
	c.json(200, b)
}

func (h *hub) handler() http.Handler {
	mux := http.NewServeMux()
	page := func(body []byte, kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cfg := h.cfg.Load()
			secure(w, cfg)
			w.Header().Set("Content-Security-Policy", hubCSP)
			w.Header().Set("Content-Type", kind)
			w.Write(body)
		}
	}
	mux.HandleFunc("GET /{$}", page(hubHome, "text/html; charset=utf-8"))
	mux.HandleFunc("GET /app", page(hubPanel, "text/html; charset=utf-8"))
	mux.HandleFunc("GET /link", page(hubLink, "text/html; charset=utf-8"))
	mux.HandleFunc("GET /setup.md", func(w http.ResponseWriter, r *http.Request) {
		cfg := h.cfg.Load()
		text := strings.NewReplacer("{{HUB}}", cfg.origin, "{{RELAY}}", cfg.Relay, "{{REPO}}", cfg.Repo, "{{VERSION}}", version).Replace(hubGuide)
		page([]byte(text), "text/markdown; charset=utf-8")(w, r)
	})
	mux.HandleFunc("GET /install.sh", h.installer)
	mux.HandleFunc("GET /dl/{name}", h.download)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		secure(w, h.cfg.Load())
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		secure(w, h.cfg.Load())
		w.Write([]byte("User-agent: *\nDisallow: /app\nDisallow: /api/\nDisallow: /auth/\n"))
	})
	mux.HandleFunc("GET /auth/github", h.login)
	mux.HandleFunc("GET /auth/github/callback", h.callback)
	mux.HandleFunc("POST /auth/logout", h.wrap(needSession, (*hubCall).logout))
	mux.HandleFunc("GET /api/v1/public/summary", h.wrap(needNone, (*hubCall).summary))
	mux.HandleFunc("GET /api/v1/me", h.wrap(needRead, (*hubCall).me))
	mux.HandleFunc("GET /api/v1/keys", h.wrap(needSession, (*hubCall).listKeys))
	mux.HandleFunc("POST /api/v1/keys", h.wrap(needSession, (*hubCall).createKey))
	mux.HandleFunc("DELETE /api/v1/keys/{id}", h.wrap(needSession, (*hubCall).deleteKey))
	mux.HandleFunc("GET /api/v1/bridges", h.wrap(needRead, (*hubCall).listBridges))
	mux.HandleFunc("POST /api/v1/bridges", h.wrap(needEnroll, (*hubCall).createBridge))
	mux.HandleFunc("GET /api/v1/bridges/{id}", h.wrap(needRead, (*hubCall).getBridge))
	mux.HandleFunc("PATCH /api/v1/bridges/{id}", h.wrap(needSession, (*hubCall).editBridge))
	mux.HandleFunc("DELETE /api/v1/bridges/{id}", h.wrap(needSession, (*hubCall).deleteBridge))
	mux.HandleFunc("DELETE /api/v1/bridges/{id}/identities/{identity}", h.wrap(needSession, (*hubCall).revoke))
	mux.HandleFunc("POST /api/v1/bridges/{id}/probe", h.wrap(needRead, (*hubCall).probe))
	mux.HandleFunc("POST /api/v1/bridges/{id}/address", h.wrap(needSession, (*hubCall).readdress))
	mux.HandleFunc("/t/{link}", h.enter)
	mux.HandleFunc("/t/{link}/{rest...}", h.enter)
	mux.HandleFunc("POST /api/v1/enroll", h.wrap(needKey, (*hubCall).enroll))
	mux.HandleFunc("POST /api/v1/cli/start", h.wrap(needNone, (*hubCall).cliStart))
	mux.HandleFunc("POST /api/v1/cli/poll", h.wrap(needNone, (*hubCall).cliPoll))
	mux.HandleFunc("GET /api/v1/cli/request", h.wrap(needSession, (*hubCall).cliRequest))
	mux.HandleFunc("POST /api/v1/cli/approve", h.wrap(needSession, (*hubCall).cliApprove))
	mux.HandleFunc("POST /api/v1/machine/status", h.machine((*machineCall).status))
	mux.HandleFunc("POST /api/v1/machine/renew", h.machine((*machineCall).renew))
	mux.HandleFunc("POST /api/v1/machine/leave", h.machine((*machineCall).leave))
	mux.HandleFunc("GET /api/v1/admin/users", h.wrap(needSession, (*hubCall).listUsers))
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", h.wrap(needSession, (*hubCall).editUser))
	mux.HandleFunc("GET /api/v1/admin/audit", h.wrap(needSession, (*hubCall).listAudit))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			cfg := h.cfg.Load()
			secure(w, cfg)
			c := &hubCall{h: h, w: w, r: r, cfg: cfg}
			c.fail(refusal(404, "not_found", "没有这个地址。"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// listen starts the hub's web server on its loopback address.
func (h *hub) listen(container bool) error {
	address := h.cfg.Load().Listen
	if container {
		_, port, _ := net.SplitHostPort(address)
		address = net.JoinHostPort("0.0.0.0", port)
	}
	l, e := net.Listen("tcp", address)
	if e != nil {
		return errors.New("hub.yaml listen 监听失败，请检查端口")
	}
	h.web = &http.Server{Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 45 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		if e := h.web.Serve(l); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print("门户：网页服务停止应答：", e)
		}
	}()
	return nil
}
