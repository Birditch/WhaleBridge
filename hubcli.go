package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A computer signs in through the browser of whoever sits in front of it. The
// command line shows a short code; the person confirms that code on the hub
// while signed in; the command line is then handed a ticket that enrols this
// one computer. The ticket lives in memory only, works for a single enrolment
// and carries exactly what the person saw when they agreed.
//
// After that the computer speaks for itself. It proves who it is with the key
// it was enrolled with, so no account credential is ever kept on its disk.

const (
	grantLife  = 10 * time.Minute // a code waits this long to be confirmed
	ticketLife = 10 * time.Minute
	clockSkew  = 10 * time.Minute // how far a machine's clock may be off

	grantsPerOrigin = 12     // sign-ins one address may have waiting
	grantLimit      = 5000   // sign-ins waiting altogether
	replayLimit     = 200000 // signed requests remembered so that none counts twice
)

var (
	validPoll     = regexp.MustCompile(`^wbd_[A-Za-z0-9_-]{43}$`)
	validTicket   = regexp.MustCompile(`^wbt_[A-Za-z0-9_-]{43}$`)
	validPlatform = regexp.MustCompile(`^[a-z0-9]{1,16}/[a-z0-9]{1,16}$`)
	validCode     = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{8}$`)
	validNonce    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// hubGrant is one computer waiting to be let in.
type hubGrant struct {
	code, poll              string // what the person confirms, and the digest of what the command line asks with
	name, platform, version string
	from                    string
	resume                  string // the bridge this computer had before the hub forgot it
	replace, named          bool
	expires                 time.Time
	state                   byte // 0 while waiting, 'y' approved, 'n' refused
	user                    int64
	// What the person agreed to: the bridge the computer joins, empty for a
	// new one, and whether it pushes out the computer that is there.
	place    string
	takeover bool
}

// hubTicket lets one computer enrol on behalf of the account that agreed.
type hubTicket struct {
	busy    bool // an enrolment is using it right now
	user    int64
	name    string
	named   bool   // the name was chosen on purpose and is not to be changed
	place   string // the bridge the person agreed to, empty for a new one
	replace bool   // agreed to push out the computer that is there
	expires time.Time
}

// spoken turns a code as a person types it into the stored form. The letters
// that are easily mistaken for a digit are read as that digit.
func spoken(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '-' || r == ' ':
			return -1
		case r >= 'A' && r <= 'Z':
			r += 'a' - 'A'
		}
		switch r {
		case 'o':
			return '0'
		case 'i', 'l':
			return '1'
		}
		return r
	}, s)
	if !validCode.MatchString(s) {
		return ""
	}
	return s
}

func shown(code string) string { return strings.ToUpper(code[:4] + "-" + code[4:]) }

// expire drops what was never used. The caller holds fmu.
func (h *hub) expire(now time.Time) {
	for k, g := range h.grants {
		if now.After(g.expires) {
			delete(h.grants, k)
			delete(h.polls, g.poll)
		}
	}
	for k, t := range h.tickets {
		if now.After(t.expires) {
			delete(h.tickets, k)
		}
	}
	for k, at := range h.replays {
		if now.After(at) {
			delete(h.replays, k)
		}
	}
}

func (c *hubCall) cliStart() {
	var in struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
		Version  string `json:"version"`
		Replace  bool   `json:"replace"`
		Named    bool   `json:"named"`
		Resume   string `json:"resume"`
	}
	if !c.body(&in) {
		return
	}
	h := c.h
	if !validID.MatchString(in.Resume) {
		in.Resume = ""
	}
	if c.cfg.secret == "" {
		c.fail(refusal(503, "unavailable", "这个门户还没有配置 GitHub 登录。"))
		return
	}
	if !h.meter.allow("cli/"+c.from, 20, 10*time.Minute) {
		c.fail(refusal(429, "rate_limited", "登录请求过于频繁，请稍后再试。"))
		return
	}
	name, ok := cleanName(in.Name, 48)
	if !ok {
		c.fail(refusal(422, "invalid", "电脑的名字需要 1–48 个字符，不能包含换行、不可见或改变文字方向的字符。"))
		return
	}
	if !validPlatform.MatchString(in.Platform) {
		in.Platform = ""
	}
	if !validVersion.MatchString(in.Version) {
		in.Version = ""
	}
	secret := "wbd_" + token(32)
	g := &hubGrant{poll: digest(secret), name: name, platform: in.Platform, version: in.Version, from: c.from,
		resume: in.Resume, replace: in.Replace, named: in.Named, expires: time.Now().Add(grantLife)}
	h.fmu.Lock()
	// One origin holds a few sign-ins at a time. Starting another gives up the
	// oldest, so that somebody trying again is served and nobody can keep the
	// table full from a handful of addresses.
	var oldest *hubGrant
	held := 0
	for _, other := range h.grants {
		if other.from == g.from && other.state == 0 {
			if held++; oldest == nil || other.expires.Before(oldest.expires) {
				oldest = other
			}
		}
	}
	if held >= grantsPerOrigin {
		delete(h.grants, oldest.code)
		delete(h.polls, oldest.poll)
	}
	if len(h.grants) >= grantLimit {
		h.fmu.Unlock()
		c.fail(refusal(503, "unavailable", "登录请求过多，请稍后再试。"))
		return
	}
	for g.code == "" || h.grants[g.code] != nil {
		g.code = randomID("", 8)
	}
	h.grants[g.code], h.polls[g.poll] = g, g
	h.fmu.Unlock()
	c.json(201, map[string]any{"secret": secret, "code": shown(g.code), "url": c.cfg.origin + "/link?code=" + shown(g.code),
		"interval": 2, "expires": stamp(g.expires)})
}

func (c *hubCall) cliPoll() {
	var in struct {
		Secret string `json:"secret"`
	}
	if !c.body(&in) {
		return
	}
	h := c.h
	gone := refusal(404, "not_found", "这次登录已经过期，请重新运行 whale up。")
	if !validPoll.MatchString(in.Secret) {
		c.fail(gone)
		return
	}
	// Being asked too often is not the same as having nothing to say: the
	// computer keeps waiting.
	if !h.meter.allow("poll/"+c.from, 600, time.Minute) {
		c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
		return
	}
	now := time.Now()
	h.fmu.Lock()
	g := h.polls[digest(in.Secret)]
	if g == nil || now.After(g.expires) {
		h.fmu.Unlock()
		c.fail(gone)
		return
	}
	state, ticket := g.state, ""
	if state != 0 {
		delete(h.grants, g.code)
		delete(h.polls, g.poll)
	}
	if state == 'y' {
		ticket = "wbt_" + token(32)
		h.tickets[digest(ticket)] = &hubTicket{user: g.user, name: g.name, named: g.named, place: g.place, replace: g.takeover, expires: now.Add(ticketLife)}
	}
	h.fmu.Unlock()
	switch state {
	case 'y':
		h.mu.RLock()
		login := ""
		if u := h.users[g.user]; u != nil {
			login = u.Login
		}
		h.mu.RUnlock()
		c.json(200, map[string]any{"state": "approved", "ticket": ticket, "login": login})
	case 'n':
		c.json(200, map[string]any{"state": "refused"})
	default:
		c.json(200, map[string]any{"state": "waiting"})
	}
}

// pending finds the request a person is looking at. Codes are short, so the
// number of looks an account gets is small.
func (c *hubCall) pending(code string) *hubGrant {
	h := c.h
	if !h.meter.allow("look/"+strconv.FormatInt(c.user.ID, 10), 40, time.Minute) {
		c.fail(refusal(429, "rate_limited", "尝试过于频繁，请稍后再试。"))
		return nil
	}
	code = spoken(code)
	h.fmu.Lock()
	g := h.grants[code]
	if g != nil && (time.Now().After(g.expires) || g.state != 0) {
		g = nil
	}
	var copy hubGrant
	if g != nil {
		copy = *g
	}
	h.fmu.Unlock()
	if g == nil {
		c.fail(refusal(404, "not_found", "这个验证码无效或已经过期，请回到终端重新运行 whale up。"))
		return nil
	}
	return &copy
}

func (c *hubCall) cliRequest() {
	g := c.pending(c.r.URL.Query().Get("code"))
	if g == nil {
		return
	}
	view := map[string]any{"code": shown(g.code), "name": g.name, "platform": g.platform, "version": g.version, "from": g.from,
		"replace": g.replace, "expires": stamp(g.expires), "same_origin": g.from == c.from}
	// What approving would do, or why it cannot be done as things stand. Both
	// are worked out again when the person decides.
	if e := c.h.fits(c.user, g); e != nil {
		view["blocked"] = e.text
	} else {
		where := c.h.lands(c.user.ID, g)
		view["place"] = map[string]any{"kind": where.kind, "name": where.name, "online": where.online}
	}
	c.json(200, view)
}

// landing is where a computer would end up if its sign-in were approved now.
type landing struct {
	kind   string // new, fill (an existing place without a computer) or takeover
	bridge string // the bridge it would join, empty for a new one
	name   string // the name it would be listed under
	online bool   // a computer is connected there at this moment
}

// lands works out what approving a sign-in would do. Joining a bridge that
// already exists hands its address to the new computer, with everything that
// was ever paired through it, so the person is told and has to say yes to
// exactly that.
func (h *hub) lands(uid int64, g *hubGrant) landing {
	h.mu.RLock()
	b := h.bridges[g.resume]
	if b == nil || b.User != uid || b.device != nil {
		b = h.owned(uid, g.name)
	}
	var where landing
	switch {
	case b == nil:
		where = landing{kind: "new", name: g.name}
	case b.device == nil:
		where = landing{kind: "fill", bridge: b.ID, name: b.Name}
	case g.replace:
		where = landing{kind: "takeover", bridge: b.ID, name: b.Name}
	default:
		// Another computer has the name and keeps it. Whether this one may
		// take a different name is for fits to say.
		where = landing{kind: "new"}
	}
	h.mu.RUnlock()
	switch {
	case where.kind == "takeover":
		if e := h.svc.engine(); e != nil {
			if t := e.peek(where.bridge); t != nil {
				where.online = t.snapshot().Online
			}
		}
	case where.name == "":
		where.name = h.unused(uid, g.name)
	}
	return where
}

func (c *hubCall) cliApprove() {
	var in struct {
		Code    string `json:"code"`
		Allow   bool   `json:"allow"`
		Confirm bool   `json:"confirm"`
	}
	if !c.body(&in) {
		return
	}
	g := c.pending(in.Code)
	if g == nil {
		return
	}
	h := c.h
	var where landing
	if in.Allow {
		// What would stop the enrolment is said here, where the person can
		// still do something about it.
		if e := h.fits(c.user, g); e != nil {
			c.fail(e)
			return
		}
		if where = h.lands(c.user.ID, g); where.kind != "new" && !in.Confirm {
			c.fail(refusal(409, "confirm", "这台电脑会沿用“"+where.name+"”现有的地址。请在页面上勾选确认后再批准。"))
			return
		}
	}
	h.fmu.Lock()
	live := h.grants[g.code]
	ok := live != nil && live.state == 0 && live.poll == g.poll
	if ok {
		live.state, live.user = 'n', c.user.ID
		if in.Allow {
			live.state, live.place, live.takeover = 'y', where.bridge, where.kind == "takeover"
		}
	}
	h.fmu.Unlock()
	if !ok {
		c.fail(refusal(409, "conflict", "这个验证码刚刚已经处理过了。"))
		return
	}
	action := "cli.refuse"
	if in.Allow {
		action = "cli.approve"
	}
	h.audit(c.user.ID, action, g.name, c.from)
	c.w.WriteHeader(204)
}

// fits reports what would stop a computer of this name from being enrolled.
func (h *hub) fits(u *hubUser, g *hubGrant) *hubError {
	name, replace, named := g.name, g.replace, g.named
	if h.vacant(u.ID, g.resume) != "" {
		return nil
	}
	h.mu.RLock()
	b, n := h.owned(u.ID, name), h.count(u.ID)
	taken := b != nil && b.device != nil
	h.mu.RUnlock()
	limit := h.cfg.Load().Limits.Bridges
	switch {
	case taken && replace:
		return nil
	case replace:
		return refusal(409, "conflict", "你的账号里没有叫“"+name+"”的电脑可以接管。请回到终端，去掉 --replace 重新运行 whale up。")
	case taken && named:
		return refusal(409, "conflict", "你已经有一台叫“"+name+"”的电脑。如果就是这一台，请在终端里运行 whale up --replace；如果是另一台，请用 --name 换个名字。")
	case b == nil && n >= limit, taken && n >= limit:
		return refusal(409, "quota", fmt.Sprintf("每个账号最多 %d 台电脑，请先在面板里移除不用的，再回到这里批准。", limit))
	case (b == nil || taken) && h.room() <= 0:
		return refusal(409, "quota", "服务器的容量已满，暂时不能增加新的电脑。")
	}
	return nil
}

// ticketOwner authenticates an enrolment by the ticket a person approved.
func (h *hub) ticketOwner(secret string) (*hubUser, *hubTicket, *hubError) {
	bad := refusal(401, "unauthenticated", "登录凭据无效或已经过期，请重新运行 whale up。")
	if !validTicket.MatchString(secret) {
		return nil, nil, bad
	}
	// A ticket enrols one computer. While one request holds it, no other does.
	h.fmu.Lock()
	t := h.tickets[digest(secret)]
	if t != nil && (time.Now().After(t.expires) || t.busy) {
		t = nil
	}
	if t != nil {
		t.busy = true
	}
	h.fmu.Unlock()
	if t == nil {
		return nil, nil, bad
	}
	h.mu.RLock()
	u := h.users[t.user]
	gone := u == nil || u.Disabled
	h.mu.RUnlock()
	if gone || !h.cfg.Load().welcome(u.Login, u.ID) {
		h.spend(t, false)
		return nil, nil, bad
	}
	return u, t, nil
}

// spend retires a ticket once it has enrolled its computer. When the attempt
// came to nothing the ticket is good for another one.
func (h *hub) spend(t *hubTicket, used bool) {
	h.fmu.Lock()
	t.busy = false
	if used {
		for k, v := range h.tickets {
			if v == t {
				delete(h.tickets, k)
			}
		}
	}
	h.fmu.Unlock()
}

// vacant returns the id when it names a bridge of this account that has no
// computer at present: the place a returning computer takes again.
func (h *hub) vacant(uid int64, id string) string {
	if id == "" {
		return ""
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if b := h.bridges[id]; b != nil && b.User == uid && b.device == nil {
		return id
	}
	return ""
}

// unused picks a name none of the account's bridges has, with or without a
// computer: the name itself, or with a number behind it.
func (h *hub) unused(uid int64, name string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.numbered(name, func(n string) bool { return h.owned(uid, n) == nil })
}

// spare picks the name a computer is enrolled under when its own is taken by
// another one: the name with a number behind it.
func (h *hub) spare(uid int64, name string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.numbered(name, func(n string) bool { b := h.owned(uid, n); return b == nil || b.device == nil })
}

// numbered returns the name, or the first of name-2, name-3 and so on that is
// free. The caller holds mu.
func (h *hub) numbered(name string, free func(string) bool) string {
	if free(name) {
		return name
	}
	base := name
	if r := []rune(base); len(r) > 44 {
		base = strings.TrimSpace(string(r[:44]))
	}
	for i := 2; i < 1000; i++ {
		if next := base + "-" + strconv.Itoa(i); free(next) {
			return next
		}
	}
	return name
}

// --- a computer speaking for itself -----------------------------------------------

// machineMessage is what an enrolled computer signs to prove a request is its
// own. Client and hub build it the same way.
func machineMessage(origin, method, path, at, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte("whale-machine-v1\n" + origin + "\n" + method + "\n" + path + "\n" + at + "\n" + nonce + "\n" + hex.EncodeToString(sum[:]))
}

type machineCall struct {
	*hubCall
	bridge   string
	identity string
	owner    *hubUser
	body     []byte
	cert     *x509.Certificate
}

// What a computer is told when the hub does not do as it asks. The three are
// kept apart because the computer acts on them: only the first one makes it
// give up its enrolment.
var (
	// The hub once enrolled this key and has no record of it any more.
	errMachineGone = refusal(410, "machine_removed", "这台电脑的登记已被移除。需要时重新运行 whale up。")
	// The owner's account may not use the hub right now. That can be undone.
	errMachineBarred = refusal(403, "account_disabled", "这个账号现在不能使用门户，这台电脑的登记仍然保留。")
	// The request does not prove anything: wrong key, damaged, or sent twice.
	errMachineUnproven = refusal(401, "unverified", "请求没有通过验证。请确认这台电脑的时钟正确，并且 whale 是最新版本。")
)

// machine admits a request signed with the key of an enrolled computer. The
// certificate comes with the request and shows which key that is: it has to
// be one this hub issued, for the key the identity was enrolled with.
func (h *hub) machine(f func(*machineCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.cfg.Load()
		secure(w, cfg)
		c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: cfg.caller(r)}
		// Counted apart from the guesses at keys and addresses: a computer
		// asking after itself does not use up what those are allowed.
		if !h.meter.allow("ip/"+c.from, 900, time.Minute) || !h.meter.allow("sig/"+c.from, 120, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if e != nil {
			c.fail(refusal(413, "invalid", "请求体过大。"))
			return
		}
		name, at, nonce := r.Header.Get("X-Whale-Machine"), r.Header.Get("X-Whale-Time"), r.Header.Get("X-Whale-Nonce")
		der, e1 := base64.StdEncoding.DecodeString(r.Header.Get("X-Whale-Certificate"))
		sig, e2 := base64.StdEncoding.DecodeString(r.Header.Get("X-Whale-Signature"))
		sec, e3 := strconv.ParseInt(at, 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || !validID.MatchString(name) || !validNonce.MatchString(nonce) || len(sig) != ed25519.SignatureSize || len(der) > 4096 {
			c.fail(errMachineUnproven)
			return
		}
		now := time.Now()
		if d := now.Sub(time.Unix(sec, 0)); d > clockSkew || d < -clockSkew {
			c.fail(refusal(401, "clock", "这台电脑的时钟和服务器相差太多，请校准系统时间后重试。"))
			return
		}
		// First that the request is what it claims to be: signed by the key of
		// a certificate this hub issued under that name. The certificate may
		// have expired; a computer that was away for long renews it this way.
		cert, e := x509.ParseCertificate(der)
		if e != nil || cert.Subject.CommonName != name || cert.CheckSignatureFrom(h.ca.cert) != nil {
			c.fail(errMachineUnproven)
			return
		}
		pub, ok := cert.PublicKey.(ed25519.PublicKey)
		if !ok || !ed25519.Verify(pub, machineMessage(cfg.origin, r.Method, r.URL.Path, at, nonce, body), sig) {
			c.fail(errMachineUnproven)
			return
		}
		// Then what the hub knows about it today.
		h.mu.RLock()
		id := h.ids[name]
		var b *hubBridge
		var owner *hubUser
		held := false
		if id != nil && id.Role == "device" {
			b, held = h.bridges[id.Bridge], id.holds(pin(cert), keyPin(cert))
		}
		route := ""
		if b != nil {
			owner, route = h.users[b.User], b.ID
		}
		h.mu.RUnlock()
		switch {
		case id == nil || b == nil || owner == nil:
			c.fail(errMachineGone)
			return
		case !held:
			c.fail(errMachineUnproven)
			return
		case owner.Disabled || !cfg.welcome(owner.Login, owner.ID):
			c.fail(errMachineBarred)
			return
		}
		// A request is good once. Whoever recorded it cannot send it again.
		// When no more can be remembered, none is let through.
		mark := hex.EncodeToString(sig)
		h.fmu.Lock()
		_, again := h.replays[mark]
		full := !again && len(h.replays) >= replayLimit
		if !again && !full {
			h.replays[mark] = time.Unix(sec, 0).Add(clockSkew + time.Minute)
		}
		h.fmu.Unlock()
		if full {
			c.fail(refusal(503, "busy", "门户暂时繁忙，请稍后再试。"))
			return
		}
		if again {
			c.fail(errMachineUnproven)
			return
		}
		if !h.meter.allow("machine/"+name, 240, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		c.user = owner
		f(&machineCall{hubCall: c, bridge: route, identity: name, owner: owner, body: body, cert: cert})
	}
}

// machineStatus tells a computer what the hub knows about it.
func (m *machineCall) status() {
	h, g := m.h, m.h.svc.engine()
	h.mu.RLock()
	b := h.bridges[m.bridge]
	var cp bridgeCopy
	if b != nil {
		cp = h.copyBridge(g, b)
	}
	h.mu.RUnlock()
	if b == nil {
		m.fail(errMachineGone)
		return
	}
	view := cp.view(nil, false)
	view["account"] = m.owner.Login
	view["hub"] = m.cfg.origin
	view["offered"] = h.shelf.offered()
	m.json(200, view)
}

// machineRenew signs a fresh certificate for the key the computer already
// has. Nothing is taken away by it: the certificate in use stays good until
// its own date, so an answer that gets lost costs nothing and is asked for
// again.
func (m *machineCall) renew() {
	var in struct {
		CSR string `json:"csr"`
	}
	h := m.h
	if !strings.HasPrefix(m.r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(m.body, &in) != nil {
		m.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return
	}
	if !h.meter.allow("renew/"+m.identity, 6, time.Hour) {
		m.fail(refusal(429, "rate_limited", "续期过于频繁，请稍后再试。"))
		return
	}
	pub, e := requested(in.CSR)
	if e != nil {
		m.fail(refusal(422, "invalid", e.Error()))
		return
	}
	if !pub.Equal(m.cert.PublicKey) {
		m.fail(refusal(422, "invalid", "续期只能用这台电脑登记时的密钥。要换密钥，请重新运行 whale up。"))
		return
	}
	cert, key, expires, e := h.certify(pub, m.identity)
	if e != nil {
		m.fail(errUnavailable)
		return
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	id := h.ids[m.identity]
	h.mu.RUnlock()
	if id == nil {
		m.fail(errMachineGone)
		return
	}
	if expires = expires.Truncate(time.Second); expires.Before(id.Expires) {
		expires = id.Expires
	}
	if h.store.exec("UPDATE wb_identities SET fingerprint = ?, expires = ? WHERE id = ?", key, expires.Unix(), id.ID) != nil {
		m.fail(errUnavailable)
		return
	}
	h.mu.Lock()
	id.Fingerprint, id.Expires = key, expires
	h.mu.Unlock()
	h.audit(m.owner.ID, "identity.renew", id.ID, m.from)
	m.json(200, map[string]any{"certificate": string(cert), "expires": stamp(expires)})
}

// machineLeave removes the computer from its owner's account for good: the
// bridge, its address and its certificate.
func (m *machineCall) leave() {
	if e := m.h.deleteBridge(m.owner, m.bridge, m.from); e != nil && e.status != 404 {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.h.audit(m.owner.ID, "machine.leave", m.bridge, m.from)
	m.w.WriteHeader(204)
}
