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
	"slices"
	"strconv"
	"strings"
	"time"
)

// A machine signs in through the browser of whoever sits in front of it. The
// command line shows a short code; the person confirms that code on the hub
// while signed in; the command line is then handed a ticket that enrols this
// one machine. The ticket lives in memory only, works for a single enrolment
// and carries exactly what the person saw when they agreed.
//
// After that the machine speaks for itself. It proves who it is with the key
// it was enrolled with, so no account credential is ever kept on its disk.
// What it may ask for is what concerns it: its own services, and the names of
// what the other devices of its account offer. Taking another device's key
// away is not among it: that takes the account, in the browser or as an API
// key.

const (
	grantLife  = 10 * time.Minute // a code waits this long to be confirmed
	ticketLife = 10 * time.Minute
	clockSkew  = 10 * time.Minute // how far a machine's clock may be off

	grantsPerOrigin = 12     // sign-ins one address may have waiting
	grantLimit      = 5000   // sign-ins waiting altogether
	replayLimit     = 200000 // signed requests remembered so that none counts twice
)

// minimumClient is the oldest whale that can enrol with this hub. The ones
// before it kept one tunnel per computer and would write down an answer they
// do not understand.
const minimumClient = "0.4.0"

var (
	validPoll     = regexp.MustCompile(`^wbd_[A-Za-z0-9_-]{43}$`)
	validTicket   = regexp.MustCompile(`^wbt_[A-Za-z0-9_-]{43}$`)
	validPlatform = regexp.MustCompile(`^[a-z0-9]{1,16}/[a-z0-9]{1,16}$`)
	validCode     = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{8}$`)
	validNonce    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// outdated reports whether a request comes from a whale too old to enrol
// here. A caller that does not say what it is passes: scripts and assistants
// use the same API.
func outdated(r *http.Request) bool {
	v, ok := strings.CutPrefix(r.Header.Get("User-Agent"), "whale/")
	return ok && newer(minimumClient, v)
}

var errOutdated = refusal(426, "upgrade_required", "这个版本的 whale 太旧，和这台服务器说不到一起。请升级到 "+minimumClient+" 或更新的版本后重试：whale update，或重新运行安装命令。")

// hubGrant is one machine waiting to be let in.
type hubGrant struct {
	code, poll              string // what the person confirms, and the digest of what the command line asks with
	name, platform, version string
	from                    string
	resume                  string // the device this machine was before its key was taken away
	replace, named          bool
	expires                 time.Time
	state                   byte // 0 while waiting, 'y' approved, 'n' refused
	user                    int64
	// What the person agreed to: the device whose place the machine takes,
	// empty for a new one, and whether it pushes out the machine that is there.
	place    string
	takeover bool
}

// hubTicket lets one machine enrol on behalf of the account that agreed.
type hubTicket struct {
	busy    bool // an enrolment is using it right now
	user    int64
	name    string
	named   bool   // the name was chosen on purpose and is not to be changed
	place   string // the device the person agreed to hand over, empty for a new one
	replace bool   // agreed to push out the machine that is there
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
	for k, p := range h.passes {
		if now.After(p.expires) {
			delete(h.passes, k)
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
	if outdated(c.r) {
		c.fail(errOutdated)
		return
	}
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
	name, ok := deviceName(in.Name)
	if !ok {
		c.fail(refusal(422, "invalid", badDeviceName))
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
	gone := refusal(404, "not_found", "这次登录已经过期，请重新运行 whale login。")
	if !validPoll.MatchString(in.Secret) {
		c.fail(gone)
		return
	}
	// Being asked too often is not the same as having nothing to say: the
	// machine keeps waiting.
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
		c.fail(refusal(404, "not_found", "这个验证码无效或已经过期，请回到终端重新运行 whale login。"))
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
		view["place"] = map[string]any{"kind": where.kind, "name": where.name, "online": where.online, "services": where.services}
	}
	c.json(200, view)
}

// landing is where a machine would end up if its sign-in were approved now.
type landing struct {
	kind     string   // new, fill (an existing place without a machine) or takeover
	device   string   // the device whose place it would take, empty for a new one
	name     string   // the name it would be listed under
	online   bool     // a machine is connected there at this moment
	services []string // what the place offers, by name
}

// reachable reports whether a device is connected to the relay: on the route
// that says so, or, for a machine from before there was one, on any of its
// services. The caller holds mu.
func (h *hub) reachable(g *engine, d *hubDevice) bool {
	if g == nil {
		return false
	}
	if t := g.peek(d.ID); t != nil && t.snapshot().Online {
		return true
	}
	for _, s := range d.services {
		if t := g.peek(s.ID); t != nil && t.snapshot().Online {
			return true
		}
	}
	return false
}

// lands works out what approving a sign-in would do. Taking a place that
// already exists hands the new machine everything that place offers, with the
// addresses people already hold, so the person is told and has to say yes to
// exactly that.
func (h *hub) lands(uid int64, g *hubGrant) landing {
	e := h.svc.engine()
	h.mu.RLock()
	defer h.mu.RUnlock()
	d := h.devices[g.resume]
	if g.resume == "" || d == nil || d.User != uid || d.Fingerprint != "" {
		d = h.owned(uid, g.name)
	}
	offers := func() (names []string) {
		for _, s := range d.services {
			names = append(names, s.Name)
		}
		return names
	}
	switch {
	case d == nil:
		return landing{kind: "new", name: g.name}
	case d.Fingerprint == "":
		return landing{kind: "fill", device: d.ID, name: d.Name, services: offers()}
	case g.replace:
		return landing{kind: "takeover", device: d.ID, name: d.Name, services: offers(), online: h.reachable(e, d)}
	}
	// Another machine has the name and keeps it. Whether this one may take a
	// different name is for fits to say.
	return landing{kind: "new", name: h.numbered(g.name, func(n string) bool { return h.owned(uid, n) == nil })}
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
			c.fail(refusal(409, "confirm", "这台机器会接替“"+where.name+"”：它提供的服务和这些服务现有的地址都会转到这台机器上。请在页面上勾选确认后再批准。"))
			return
		}
	}
	h.fmu.Lock()
	live := h.grants[g.code]
	ok := live != nil && live.state == 0 && live.poll == g.poll
	if ok {
		live.state, live.user = 'n', c.user.ID
		if in.Allow {
			live.state, live.place, live.takeover = 'y', where.device, where.kind == "takeover"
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

// fits reports what would stop a machine of this name from being enrolled.
func (h *hub) fits(u *hubUser, g *hubGrant) *hubError {
	h.mu.RLock()
	back := h.devices[g.resume]
	returning := g.resume != "" && back != nil && back.User == u.ID && back.Fingerprint == ""
	d, n := h.owned(u.ID, g.name), h.count(u.ID)
	taken := d != nil && d.Fingerprint != ""
	h.mu.RUnlock()
	limit := h.cfg.Load().Limits.Devices
	switch {
	case returning, taken && g.replace:
		return nil
	case g.replace:
		return refusal(409, "conflict", "你的账号里没有叫“"+g.name+"”的设备可以接替。请回到终端，去掉 --replace 重新运行 whale login。")
	case taken && g.named:
		return refusal(409, "conflict", "你已经有一台叫“"+g.name+"”的设备。如果就是这一台，请在终端里运行 whale login --replace；如果是另一台，请用 --name 换个名字。")
	case (d == nil || taken) && n >= limit:
		return refusal(409, "quota", fmt.Sprintf("每个账号最多 %d 台设备，请先在控制台里移除不用的，再回到这里批准。", limit))
	}
	return nil
}

// ticketOwner authenticates an enrolment by the ticket a person approved.
func (h *hub) ticketOwner(secret string) (*hubUser, *hubTicket, *hubError) {
	bad := refusal(401, "unauthenticated", "登录凭据无效或已经过期，请重新运行 whale login。")
	if !validTicket.MatchString(secret) {
		return nil, nil, bad
	}
	// A ticket enrols one machine. While one request holds it, no other does.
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

// spend retires a ticket once it has enrolled its machine. When the attempt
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

// enroll makes the calling machine a device of the account: with the ticket
// of a sign-in somebody approved, or with an API key that may enrol.
func (c *hubCall) enroll() {
	var in struct {
		Name     string `json:"name"`
		CSR      string `json:"csr"`
		Platform string `json:"platform"`
		Version  string `json:"version"`
		Replace  bool   `json:"replace"`
		Unique   bool   `json:"unique"`
		Resume   string `json:"resume"`
	}
	if !c.body(&in) {
		return
	}
	h := c.h
	if outdated(c.r) {
		c.fail(errOutdated)
		return
	}
	if !h.meter.allow("enrol/"+strconv.FormatInt(c.user.ID, 10), 60, time.Hour) {
		c.fail(refusal(429, "rate_limited", "登记过于频繁，请一小时后再试。"))
		return
	}
	if !validID.MatchString(in.Resume) {
		in.Resume = ""
	}
	ask := enrolAsk{name: in.Name, csr: in.CSR, platform: in.Platform, version: in.Version, resume: in.Resume, replace: in.Replace, unique: in.Unique}
	if t := c.ticket; t != nil {
		// What the person agreed to in the browser, not what the request says:
		// a new place of its own, or exactly the one they were shown.
		ask = enrolAsk{name: t.name, csr: in.CSR, platform: in.Platform, version: in.Version, approved: true, unique: !t.named, place: t.place, replace: t.replace}
	}
	d, cert, e := h.enrol(c.user, ask, c.from)
	if e != nil {
		c.fail(e)
		return
	}
	c.enrolled = true
	h.brief.Store(nil)
	g := h.svc.engine()
	h.mu.RLock()
	cp := h.copyDevice(g, d)
	h.mu.RUnlock()
	c.json(201, map[string]any{"device": cp.view(false, true), "server": c.cfg.Relay, "certificate": string(cert), "ca": string(h.root), "issuer": string(h.issuer),
		"expires": stamp(cp.Expires), "pool": h.pool, "account": c.user.Login, "hub": c.cfg.origin})
}

// --- a device speaking for itself -------------------------------------------------

// machineMessage is what an enrolled machine signs to prove a request is its
// own. Client and hub build it the same way.
func machineMessage(origin, method, path, at, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte("whale-machine-v1\n" + origin + "\n" + method + "\n" + path + "\n" + at + "\n" + nonce + "\n" + hex.EncodeToString(sum[:]))
}

type deviceCall struct {
	*hubCall
	device string // the id of the device that signed the request
	owner  *hubUser
	body   []byte
	cert   *x509.Certificate
}

// What a machine is told when the hub does not do as it asks. They are kept
// apart because the machine acts on them: the first two end its enrolment,
// and only the first for good.
var (
	// The device is gone from its account, with everything it offered.
	errDeviceGone = refusal(410, "device_removed", "这台设备已经从账号里移除。需要时重新运行 whale login。")
	// The device is still there, and this machine's key is no longer its key:
	// taken away, or another machine took its place.
	errDeviceRevoked = refusal(410, "device_revoked", "这台机器的凭证已被吊销，或者另一台机器接替了它。重新运行 whale login 可以重新登记，原来的服务会接着用。")
	// The owner's account may not use the hub right now. That can be undone.
	errDeviceBarred = refusal(403, "account_disabled", "这个账号现在不能使用门户，这台设备的登记仍然保留。")
	// The request does not prove anything: damaged, sent twice, or not signed
	// with a key this hub ever certified.
	errUnproven = refusal(401, "unverified", "请求没有通过验证。请确认这台机器的时钟正确，并且 whale 是最新版本。")
	// The two above, as the whale of 0.3 knows them.
	errMachineGone = refusal(410, "machine_removed", "这台电脑的登记已被移除。需要时重新运行 whale up。")
)

// signed admits a request signed with the key of an enrolled device. The
// certificate comes with the request and shows which key that is: it has to
// be one this hub issued, for the key the device holds today.
func (h *hub) signed(f func(*deviceCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.cfg.Load()
		secure(w, cfg)
		c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: cfg.caller(r)}
		// Counted apart from the guesses at keys and addresses: a machine
		// asking after itself does not use up what those are allowed.
		if !h.meter.allow("ip/"+c.from, 900, time.Minute) || !h.meter.allow("sig/"+c.from, 240, time.Minute) {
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
			c.fail(errUnproven)
			return
		}
		now := time.Now()
		if d := now.Sub(time.Unix(sec, 0)); d > clockSkew || d < -clockSkew {
			c.fail(refusal(401, "clock", "这台机器的时钟和服务器相差太多，请校准系统时间后重试。"))
			return
		}
		// First that the request is what it claims to be: signed by the key of
		// a certificate this hub issued under that name. The certificate may
		// have expired; a machine that was away for long renews it this way.
		cert, e := x509.ParseCertificate(der)
		if e != nil || cert.Subject.CommonName != name || cert.CheckSignatureFrom(h.ca.cert) != nil {
			c.fail(errUnproven)
			return
		}
		pub, ok := cert.PublicKey.(ed25519.PublicKey)
		if !ok || !ed25519.Verify(pub, machineMessage(cfg.origin, r.Method, r.URL.Path, at, nonce, body), sig) {
			c.fail(errUnproven)
			return
		}
		// Then what the hub knows about it today.
		h.mu.RLock()
		d := h.devices[name]
		var owner *hubUser
		held := false
		if d != nil {
			owner, held = h.users[d.User], d.holds(pin(cert), keyPin(cert))
		}
		h.mu.RUnlock()
		old := strings.HasPrefix(r.URL.Path, "/api/v1/machine/")
		switch {
		case (d == nil || owner == nil || !held) && old:
			c.fail(errMachineGone)
			return
		case d == nil || owner == nil:
			c.fail(errDeviceGone)
			return
		case !held:
			// The key was certified for this device once and is not the
			// device's key now. Whoever holds it learns that much and no more.
			c.fail(errDeviceRevoked)
			return
		case owner.Disabled || !cfg.welcome(owner.Login, owner.ID):
			c.fail(errDeviceBarred)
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
			c.fail(errUnproven)
			return
		}
		if !h.meter.allow("machine/"+name, 240, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		c.user = owner
		f(&deviceCall{hubCall: c, device: name, owner: owner, body: body, cert: cert})
	}
}

// decode reads the JSON a device sent. The bytes were signed, so they are
// read from where the signature was checked.
func (m *deviceCall) decode(v any) bool {
	if len(m.body) == 0 {
		return true
	}
	if !strings.HasPrefix(m.r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(m.body, v) != nil {
		m.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return false
	}
	return true
}

// snapshot copies the calling device as it stands now.
func (m *deviceCall) snapshot() (deviceCopy, bool) {
	h, g := m.h, m.h.svc.engine()
	h.mu.RLock()
	defer h.mu.RUnlock()
	d := h.devices[m.device]
	if d == nil {
		return deviceCopy{}, false
	}
	return h.copyDevice(g, d), true
}

// status tells a device what the hub knows about it and about what it offers.
func (m *deviceCall) status() {
	h := m.h
	cp, ok := m.snapshot()
	if !ok {
		m.fail(errDeviceGone)
		return
	}
	h.mu.RLock()
	used, period := h.usage[m.owner.ID], h.period
	h.mu.RUnlock()
	l := m.cfg.Limits
	m.json(200, map[string]any{"device": cp.view(false, true), "account": m.owner.Login, "hub": m.cfg.origin, "relay": m.cfg.Relay, "pool": h.pool,
		"offered": h.shelf.offered(), "tunnel": m.cfg.Tunnel.Domain,
		"limits": map[string]any{"devices": l.Devices, "services": l.Services, "streams": l.Streams, "quota": l.Quota, "rate": l.Rate},
		"usage":  map[string]any{"period": period, "bytes": used}})
}

// legacyStatus answers a whale of 0.3, which knows one tunnel per computer:
// it is told about the service its tunnel became. That is enough for it to
// keep working, and to find the release that replaces it.
func (m *deviceCall) legacyStatus() {
	cp, ok := m.snapshot()
	if !ok {
		m.fail(errMachineGone)
		return
	}
	view := map[string]any{"id": cp.ID, "name": cp.Name, "state": "new", "address": "", "paused": false, "device": nil,
		"traffic": map[string]int64{"up": 0, "down": 0, "streams": 0},
		"account": m.owner.Login, "hub": m.cfg.origin, "offered": m.h.shelf.offered()}
	if len(cp.services) > 0 {
		s := cp.services[0].view(true)
		view["id"], view["state"], view["address"], view["paused"], view["traffic"] = s["id"], s["state"], s["address"], s["paused"], s["traffic"]
		view["device"] = map[string]any{"online": s["online"], "target": s["target"], "since": s["since"]}
	}
	m.json(200, view)
}

// renew signs a fresh certificate for the key the device already has. Nothing
// is taken away by it: the certificate in use stays good until its own date,
// so an answer that gets lost costs nothing and is asked for again.
func (m *deviceCall) renew() {
	var in struct {
		CSR string `json:"csr"`
	}
	h := m.h
	if !strings.HasPrefix(m.r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(m.body, &in) != nil {
		m.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return
	}
	if !h.meter.allow("renew/"+m.device, 6, time.Hour) {
		m.fail(refusal(429, "rate_limited", "续期过于频繁，请稍后再试。"))
		return
	}
	pub, e := requested(in.CSR)
	if e != nil {
		m.fail(refusal(422, "invalid", e.Error()))
		return
	}
	if !pub.Equal(m.cert.PublicKey) {
		m.fail(refusal(422, "invalid", "续期只能用这台设备登记时的密钥。要换密钥，请重新运行 whale login。"))
		return
	}
	cert, key, expires, e := h.certify(pub, m.device)
	if e != nil {
		m.fail(errUnavailable)
		return
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	// Asked again now that nothing else can change it: a key taken away while
	// this request was on its way is not handed back by renewing.
	h.mu.RLock()
	d := h.devices[m.device]
	held := d != nil && d.holds(pin(m.cert), keyPin(m.cert))
	h.mu.RUnlock()
	if !held {
		m.fail(errDeviceRevoked)
		return
	}
	if expires = expires.Truncate(time.Second); expires.Before(d.Expires) {
		expires = d.Expires
	}
	if h.store.exec("UPDATE wb_devices SET fingerprint = ?, expires = ? WHERE id = ?", key, expires.Unix(), d.ID) != nil {
		m.fail(errUnavailable)
		return
	}
	h.mu.Lock()
	d.Fingerprint, d.Expires = key, expires
	h.mu.Unlock()
	h.audit(m.owner.ID, "device.renew", d.ID, m.from)
	m.json(200, map[string]any{"certificate": string(cert), "expires": stamp(expires)})
}

// leave removes the device from its owner's account for good, with what it
// offers and the addresses of that.
func (m *deviceCall) leave() {
	if e := m.h.deleteDevice(m.owner, m.device, m.from); e != nil && e.status != 404 {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.h.audit(m.owner.ID, "device.leave", m.device, m.from)
	m.w.WriteHeader(204)
}

// signOut gives up the key of the calling machine. The device stays in the
// account with what it offers, and waits for a machine to sign in as it.
func (m *deviceCall) signOut() {
	if e := m.h.revokeDevice(m.owner, m.device, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.w.WriteHeader(204)
}

func (m *deviceCall) rename() {
	var in struct {
		Name string `json:"name"`
	}
	if !m.decode(&in) {
		return
	}
	if e := m.h.renameDevice(m.owner, m.device, in.Name, m.from); e != nil {
		m.fail(e)
		return
	}
	cp, _ := m.snapshot()
	m.json(200, cp.view(false, true))
}

// devices lists the account's devices and what they offer. The addresses of
// what another device offers are not among it: they are that device's to give
// out.
func (m *deviceCall) devices() {
	h, g := m.h, m.h.svc.engine()
	h.mu.RLock()
	var list []deviceCopy
	for _, d := range h.devices {
		if d.User == m.owner.ID {
			list = append(list, h.copyDevice(g, d))
		}
	}
	h.mu.RUnlock()
	sortDevices(list)
	views := []any{}
	for i := range list {
		v := list[i].view(false, list[i].ID == m.device)
		v["self"] = list[i].ID == m.device
		views = append(views, v)
	}
	m.json(200, map[string]any{"devices": views})
}

// own finds a service the calling device offers, by its id or its name.
func (m *deviceCall) own(ref string) (string, bool) {
	h := m.h
	h.mu.RLock()
	s, e := h.find(m.owner.ID, m.device, ref)
	id, mine := "", false
	if s != nil {
		id, mine = s.ID, s.Device == m.device
	}
	h.mu.RUnlock()
	switch {
	case e != nil:
		m.fail(e)
		return "", false
	case !mine:
		m.fail(refusal(403, "forbidden", "这个服务是另一台设备提供的，只有那台设备自己能改动它。暂停、改名和移除也可以在控制台里做。"))
		return "", false
	}
	return id, true
}

// service renders one service of the account as the calling device may see it.
func (m *deviceCall) service(id string, status int) {
	h, g := m.h, m.h.svc.engine()
	h.mu.RLock()
	s := h.services[id]
	var cp serviceCopy
	if s != nil {
		cp = h.copyService(g, s)
	}
	h.mu.RUnlock()
	if s == nil {
		m.fail(refusal(404, "not_found", "找不到这个服务。"))
		return
	}
	m.json(status, cp.view(cp.Device == m.device))
}

func (m *deviceCall) serviceAdd() {
	var in struct {
		Name  string `json:"name"`
		Proto string `json:"proto"`
		Mode  string `json:"mode"`
	}
	if !m.decode(&in) {
		return
	}
	if in.Proto == "" {
		in.Proto = "tcp"
	}
	if in.Mode == "" {
		in.Mode = "private"
	}
	s, e := m.h.addService(m.owner, m.device, serviceAsk{name: in.Name, proto: in.Proto, mode: in.Mode}, m.from)
	if e != nil {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.service(s.ID, 201)
}

func (m *deviceCall) serviceEdit() {
	var in struct {
		Service string    `json:"service"`
		Name    *string   `json:"name"`
		Paused  *bool     `json:"paused"`
		Mode    *string   `json:"mode"`
		Allow   *[]string `json:"allow"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if in.Name == nil && in.Paused == nil && in.Mode == nil && in.Allow == nil {
		m.fail(refusal(422, "invalid", "请给出要修改的 name、paused、mode 或 allow。"))
		return
	}
	if e := m.h.editService(m.owner, id, m.device, serviceEdit{name: in.Name, paused: in.Paused, mode: in.Mode, allow: in.Allow}, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.service(id, 200)
}

func (m *deviceCall) serviceRemove() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if e := m.h.deleteService(m.owner, id, m.device, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.brief.Store(nil)
	m.w.WriteHeader(204)
}

func (m *deviceCall) serviceAddress() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if e := m.h.readdress(m.owner, id, m.device, m.from); e != nil {
		m.fail(e)
		return
	}
	m.service(id, 200)
}

// resolve tells a device where a service of its account is reached: the route
// to ask the relay for. Whether the relay lets it in is decided there, by the
// same list this answer is drawn from.
func (m *deviceCall) resolve() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	h, g := m.h, m.h.svc.engine()
	h.mu.RLock()
	s, e := h.find(m.owner.ID, m.device, in.Service)
	var cp serviceCopy
	allowed := false
	if s != nil {
		cp, allowed = h.copyService(g, s), s.allows(m.device)
	}
	h.mu.RUnlock()
	switch {
	case e != nil:
		m.fail(e)
		return
	case !allowed:
		m.fail(refusal(403, "forbidden", "“"+cp.device+"/"+cp.Name+"”没有把这台设备列进允许访问的名单。在提供它的设备上运行 whale service update "+cp.Name+" --allow 可以修改。"))
		return
	}
	view := cp.view(cp.Device == m.device)
	view["route"], view["server"] = cp.ID, m.cfg.Relay
	m.json(200, view)
}

// probe runs the end-to-end check of a service the calling device offers.
func (m *deviceCall) probe() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	p, e := m.h.probe(m.owner.ID, id)
	if e != nil {
		m.fail(e)
		return
	}
	m.json(200, probeView(p))
}

func (m *deviceCall) relays() { m.json(200, map[string]any{"relays": m.h.nodes(m.cfg)}) }

// nodes lists the relays this hub hands its devices to. There is one: the
// relay the hub runs in. The list is the shape more of them would be told in.
func (h *hub) nodes(cfg *hubSettings) []any {
	node := map[string]any{"id": "default", "address": cfg.Relay, "region": nil, "version": version, "since": stamp(h.since), "default": true}
	if cfg.Region != "" {
		node["region"] = cfg.Region
	}
	return []any{node}
}

func sortDevices(list []deviceCopy) {
	slices.SortFunc(list, func(a, b deviceCopy) int {
		if d := a.Created.Compare(b.Created); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
}
