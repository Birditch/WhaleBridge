package hub

import (
	"crypto/sha256"
	"crypto/subtle"

	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/wire"
)

const (
	sessionLife = 30 * 24 * time.Hour
	flowLife    = 10 * time.Minute

	FlowsPerOrigin = 20    // sign-ins one address may have under way
	flowLimit      = 20000 // sign-ins under way altogether
)

// hubFlow is one sign-in in progress.
type hubFlow struct {
	verifier, next string
	from           string
	back           string // the address GitHub was asked to send the person back to, "" when left to the App
	expires        time.Time
}

// afterLogin are the pages somebody may be sent back to once signed in: the
// two consoles, the page that approves a device, and the way on to a service
// that asks for a sign-in.
var afterLogin = []string{"/app", "/admin", "/link", "/auth/pass"}

// SafeNext keeps a post-login destination on the hub's own pages. Other paths
// of this host are not the hub's to vouch for.
func SafeNext(s string) string {
	if len(s) > 200 || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n\t") {
		return "/app"
	}
	if u, e := url.Parse(s); e != nil || u.Scheme != "" || u.Host != "" || !slices.Contains(afterLogin, u.Path) {
		return "/app"
	}
	return s
}

func (h *Hub) login(w http.ResponseWriter, r *http.Request) {
	cfg := h.Cfg.Load()
	secure(w, cfg)
	if cfg.Secret == "" {
		http.Redirect(w, r, "/?login=unavailable", http.StatusFound)
		return
	}
	from := cfg.Caller(r)
	key := bucket(from)
	if !h.Meter.Allow("login/"+key, 30, time.Minute) {
		http.Error(w, "请求过于频繁，请稍后再试。", http.StatusTooManyRequests)
		return
	}
	state, verifier := hubapi.Token(32), hubapi.Token(32)
	h.Fmu.Lock()
	// As with the sign-ins of the command line: one address has a few under
	// way, a newer one takes the place of its oldest, and nobody fills the
	// table for everybody else.
	held, oldest := 0, ""
	for k, f := range h.Flows {
		if f.from == key {
			if held++; oldest == "" || f.expires.Before(h.Flows[oldest].expires) {
				oldest = k
			}
		}
	}
	if held >= FlowsPerOrigin {
		delete(h.Flows, oldest)
	}
	if len(h.Flows) >= flowLimit {
		h.Fmu.Unlock()
		http.Error(w, "登录请求过多，请稍后再试。", http.StatusServiceUnavailable)
		return
	}
	at := cfg.callback()
	h.Flows[state] = hubFlow{verifier: verifier, next: SafeNext(r.URL.Query().Get("next")), from: key, back: at, expires: time.Now().Add(flowLife)}
	h.Fmu.Unlock()
	// The state also travels in a cookie: only the browser that started a
	// sign-in can finish it.
	cfg.setCookie(w, "wb_oauth", state, flowLife)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {cfg.GitHub.ClientID}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}, "allow_signup": {"true"}}
	if at != "" {
		q.Set("redirect_uri", at)
	}
	http.Redirect(w, r, h.Endpoint.Authorize+"?"+q.Encode(), http.StatusFound)
}

func (h *Hub) callback(w http.ResponseWriter, r *http.Request) {
	cfg := h.Cfg.Load()
	secure(w, cfg)
	back := func(why string) {
		cfg.setCookie(w, "wb_oauth", "", 0)
		http.Redirect(w, r, "/?login="+why, http.StatusFound)
	}
	from := cfg.Caller(r)
	if !h.Meter.Allow("login/"+bucket(from), 30, time.Minute) {
		back("failed")
		return
	}
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	ck, e := r.Cookie(cfg.cookie("wb_oauth"))
	if e != nil || state == "" || subtle.ConstantTimeCompare([]byte(ck.Value), []byte(state)) != 1 {
		back("failed")
		return
	}
	h.Fmu.Lock()
	flow, ok := h.Flows[state]
	delete(h.Flows, state)
	h.Fmu.Unlock()
	if !ok || time.Now().After(flow.expires) || code == "" || len(code) > 256 || cfg.Secret == "" {
		back("failed")
		return
	}
	account, e := h.identify(cfg, code, flow.verifier, flow.back)
	if e != nil {
		log.Print("门户：GitHub 登录未完成：", e)
		back("failed")
		return
	}
	if !cfg.Welcome(account.Login, account.ID) {
		h.Audit(account.ID, "login.denied", account.Login, "", from)
		back("denied")
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	h.Wmu.Lock()
	h.Mu.RLock()
	known := h.Users[account.ID]
	off := known != nil && known.Disabled
	h.Mu.RUnlock()
	if off {
		h.Wmu.Unlock()
		h.Audit(account.ID, "login.denied", account.Login, "", from)
		back("denied")
		return
	}
	created, trail := now, logins{}
	if known != nil {
		created, trail = known.Created, known.logins
	}
	trail = trail.next(entrance{sighting{now.Unix(), from}, agentOf(r)})
	var priorSession string
	if prev, e := r.Cookie(cfg.cookie("wb_session")); e == nil && len(prev.Value) >= 40 && len(prev.Value) <= 64 {
		priorSession = Digest(prev.Value)
	}
	secret := hubapi.Token(32)
	e = h.Store.tx(func(run func(string, ...any) error) error {
		if e := run(`INSERT INTO wb_users (id, login, name, avatar, created, seen, disabled) VALUES (?, ?, ?, ?, ?, ?, 0)
 ON CONFLICT (id) DO UPDATE SET login = excluded.login, name = excluded.name, avatar = excluded.avatar, seen = excluded.seen`,
			account.ID, account.Login, account.Name, account.Avatar, created.Unix(), now.Unix()); e != nil {
			return e
		}
		if e := run(keepLogins, trail.values(account.ID, account.github)...); e != nil {
			return e
		}
		if priorSession != "" {
			if e := run("DELETE FROM wb_sessions WHERE hash = ?", priorSession); e != nil {
				return e
			}
		}
		return run("INSERT INTO wb_sessions (hash, uid, created, expires, seen) VALUES (?, ?, ?, ?, ?)", Digest(secret), account.ID, now.Unix(), now.Add(sessionLife).Unix(), now.Unix())
	})
	if e == nil {
		if priorSession != "" {
			h.unpass(priorSession)
		}
		h.Mu.Lock()
		if known == nil {
			known = &hubUser{ID: account.ID, Created: created}
			h.Users[account.ID] = known
		}
		known.Login, known.Name, known.Avatar, known.Seen = account.Login, account.Name, account.Avatar, now
		known.logins, known.github = trail, account.github
		h.Mu.Unlock()
	}
	h.Wmu.Unlock()
	if e != nil {
		back("failed")
		return
	}
	h.Brief.Store(nil)
	h.Audit(account.ID, "login", account.Login, "", from)
	cfg.setCookie(w, "wb_oauth", "", 0)
	cfg.setCookie(w, "wb_session", secret, sessionLife)
	http.Redirect(w, r, flow.next, http.StatusFound)
}

var validLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// identify trades the code GitHub sent back for the account it belongs to.
// The access token is used for that one question and then forgotten.
// back is what the request for the code named as the way back: GitHub wants
// the same here, also when hub.yaml has changed in between.
func (h *Hub) identify(cfg *hubSettings, code, verifier, back string) (*hubUser, error) {
	form := url.Values{"client_id": {cfg.GitHub.ClientID}, "client_secret": {cfg.Secret}, "code": {code}, "code_verifier": {verifier}}
	if back != "" {
		form.Set("redirect_uri", back)
	}
	req, e := http.NewRequest("POST", h.Endpoint.Token, strings.NewReader(form.Encode()))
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
		return nil, errors.New("GitHub 没有签发令牌：" + wire.Printable(grant.Error))
	}
	if req, e = http.NewRequest("GET", h.Endpoint.User, nil); e != nil {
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
		// Of the rest of what it says only these are kept.
		Created string `json:"created_at"`
		Email   string `json:"email"`
		Page    string `json:"html_url"`
	}
	if e = h.ask(req, &who); e != nil {
		return nil, e
	}
	if who.ID <= 0 || !validLogin.MatchString(who.Login) {
		return nil, errors.New("GitHub 返回的账号信息不完整")
	}
	name, ok := hubapi.CleanName(who.Name, 64)
	if !ok {
		name = who.Login
	}
	if !strings.HasPrefix(who.Avatar, "https://avatars.githubusercontent.com/") || len(who.Avatar) > 200 {
		who.Avatar = ""
	}
	return &hubUser{ID: who.ID, Login: who.Login, Name: name, Avatar: who.Avatar, github: githubFactsOf(who.Created, who.Email, who.Page)}, nil
}

func (h *Hub) ask(req *http.Request, out any) error {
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
	if ck, e := c.r.Cookie(c.cfg.cookie("wb_session")); e == nil {
		if c.h.Store.Exec("DELETE FROM wb_sessions WHERE hash = ?", Digest(ck.Value)) != nil {
			c.fail(errUnavailable)
			return
		}
		// What the session let into the services that ask for a sign-in ends
		// with it.
		c.h.unpass(Digest(ck.Value))
	}
	c.cfg.setCookie(c.w, "wb_session", "", 0)
	c.h.Audit(c.user.ID, "logout", c.user.Login, "", c.from)
	c.w.WriteHeader(204)
}
