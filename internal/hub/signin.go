package hub

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// A machine signs in through the browser of whoever sits in front of it. The
// command line shows a short code; the person confirms that code on the hub
// while signed in; the command line is then handed a ticket that enrols this
// one machine. The ticket lives in memory only, works for a single enrolment
// and carries exactly what the person saw when they agreed.
//
// After that the machine speaks for itself, see deviceapi.go.

const (
	grantLife  = 10 * time.Minute // a code waits this long to be confirmed
	ticketLife = 10 * time.Minute
	clockSkew  = 10 * time.Minute // how far a machine's clock may be off

	GrantsPerOrigin = 12     // sign-ins one address may have waiting
	grantLimit      = 5000   // sign-ins waiting altogether
	ReplayLimit     = 200000 // signed requests remembered so that none counts twice
)

// MinimumClient is the oldest whale that can enrol with this hub. The ones
// before it kept one tunnel per computer and would write down an answer they
// do not understand.
const MinimumClient = "0.4.0"

var (
	validPlatform = regexp.MustCompile(`^[a-z0-9]{1,16}/[a-z0-9]{1,16}$`)
	validCode     = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{8}$`)
	validNonce    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// outdated reports whether a request comes from a whale too old to enrol
// here. A caller that does not say what it is passes: scripts and assistants
// use the same API.
func outdated(r *http.Request) bool {
	v, ok := strings.CutPrefix(r.Header.Get("User-Agent"), "whale/")
	// A candidate for a release speaks what that release speaks.
	return ok && version.Newer(MinimumClient, version.Base(v))
}

var ErrOutdated = refusal(426, "upgrade_required", "这个版本的 whale 太旧，和这台服务器说不到一起。请升级到 "+MinimumClient+" 或更新的版本后重试：whale update，或重新运行安装命令。")

// hubGrant is one machine waiting to be let in.
type hubGrant struct {
	code, poll              string // what the person confirms, and the digest of what the command line asks with
	name, platform, version string
	From                    string // exact IP shown to the user approving the device
	bucket                  string // normalized rate-limit bucket (IPv6 /64)
	resume                  string // the device this machine was before its key was taken away
	replace, named          bool
	Expires                 time.Time
	state                   byte // 0 while waiting, 'y' approved, 'n' refused
	user                    int64
	// What the person agreed to: the device whose place the machine takes,
	// empty for a new one, and whether it pushes out the machine that is there.
	place    string
	takeover bool
}

// Ticket lets one machine enrol on behalf of the account that agreed.
type Ticket struct {
	busy    bool // an enrolment is using it right now
	user    int64
	name    string
	named   bool   // the name was chosen on purpose and is not to be changed
	place   string // the device the person agreed to hand over, empty for a new one
	replace bool   // agreed to push out the machine that is there
	Expires time.Time
}

// Spoken turns a code as a person types it into the stored form. The letters
// that are easily mistaken for a digit are read as that digit.
func Spoken(s string) string {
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
func (h *Hub) expire(now time.Time) {
	for k, g := range h.Grants {
		if now.After(g.Expires) {
			delete(h.Grants, k)
			delete(h.Polls, g.poll)
		}
	}
	for k, t := range h.Tickets {
		if now.After(t.Expires) {
			delete(h.Tickets, k)
		}
	}
	for k, at := range h.Replays {
		if now.After(at) {
			delete(h.Replays, k)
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
		c.fail(ErrOutdated)
		return
	}
	if !tunnel.ValidID.MatchString(in.Resume) {
		in.Resume = ""
	}
	if c.cfg.Secret == "" {
		c.fail(refusal(503, "unavailable", "这个门户还没有配置 GitHub 登录。"))
		return
	}
	if !h.Meter.Allow("cli/"+c.bucket, 20, 10*time.Minute) {
		c.fail(refusal(429, "rate_limited", "登录请求过于频繁，请稍后再试。"))
		return
	}
	name, ok := DeviceName(in.Name)
	if !ok {
		c.fail(refusal(422, "invalid", badDeviceName))
		return
	}
	if !validPlatform.MatchString(in.Platform) {
		in.Platform = ""
	}
	if version.Base(in.Version) == "" {
		in.Version = ""
	}
	secret := "wbd_" + hubapi.Token(32)
	g := &hubGrant{poll: Digest(secret), name: name, platform: in.Platform, version: in.Version, From: c.from, bucket: c.bucket,
		resume: in.Resume, replace: in.Replace, named: in.Named, Expires: time.Now().Add(grantLife)}
	h.Fmu.Lock()
	// One origin holds a few sign-ins at a time. Starting another gives up the
	// oldest, so that somebody trying again is served and nobody can keep the
	// table full from a handful of addresses.
	var oldest *hubGrant
	held := 0
	for _, other := range h.Grants {
		if other.bucket == g.bucket && other.state == 0 {
			if held++; oldest == nil || other.Expires.Before(oldest.Expires) {
				oldest = other
			}
		}
	}
	if held >= GrantsPerOrigin {
		delete(h.Grants, oldest.code)
		delete(h.Polls, oldest.poll)
	}
	if len(h.Grants) >= grantLimit {
		h.Fmu.Unlock()
		c.fail(refusal(503, "unavailable", "登录请求过多，请稍后再试。"))
		return
	}
	for g.code == "" || h.Grants[g.code] != nil {
		g.code = randomID("", 8)
	}
	h.Grants[g.code], h.Polls[g.poll] = g, g
	h.Fmu.Unlock()
	c.json(201, map[string]any{"secret": secret, "code": shown(g.code), "url": c.cfg.spoken(c.r) + "/link?code=" + shown(g.code),
		"interval": 2, "expires": tunnel.Stamp(g.Expires)})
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
	if !hubapi.ValidPoll.MatchString(in.Secret) {
		c.fail(gone)
		return
	}
	// Being asked too often is not the same as having nothing to say: the
	// machine keeps waiting.
	if !h.Meter.Allow("poll/"+c.bucket, 600, time.Minute) {
		c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
		return
	}
	now := time.Now()
	h.Fmu.Lock()
	g := h.Polls[Digest(in.Secret)]
	if g == nil || now.After(g.Expires) {
		h.Fmu.Unlock()
		c.fail(gone)
		return
	}
	state, ticket := g.state, ""
	if state != 0 {
		delete(h.Grants, g.code)
		delete(h.Polls, g.poll)
	}
	if state == 'y' {
		ticket = "wbt_" + hubapi.Token(32)
		h.Tickets[Digest(ticket)] = &Ticket{user: g.user, name: g.name, named: g.named, place: g.place, replace: g.takeover, Expires: now.Add(ticketLife)}
	}
	h.Fmu.Unlock()
	switch state {
	case 'y':
		h.Mu.RLock()
		login := ""
		if u := h.Users[g.user]; u != nil {
			login = u.Login
		}
		h.Mu.RUnlock()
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
	if !h.Meter.Allow("look/"+strconv.FormatInt(c.user.ID, 10), 40, time.Minute) {
		c.fail(refusal(429, "rate_limited", "尝试过于频繁，请稍后再试。"))
		return nil
	}
	code = Spoken(code)
	h.Fmu.Lock()
	g := h.Grants[code]
	if g != nil && (time.Now().After(g.Expires) || g.state != 0) {
		g = nil
	}
	var copy hubGrant
	if g != nil {
		copy = *g
	}
	h.Fmu.Unlock()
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
	view := map[string]any{"code": shown(g.code), "name": g.name, "platform": g.platform, "version": g.version, "from": g.From,
		"replace": g.replace, "expires": tunnel.Stamp(g.Expires), "same_origin": g.From == c.from}
	// What approving would do, or why it cannot be done as things stand. Both
	// are worked out again when the person decides.
	if e := c.h.fits(c.user, g); e != nil {
		view["blocked"] = e.Text
	} else {
		where := c.h.lands(c.user.ID, g)
		view["place"] = map[string]any{"kind": where.kind, "name": where.name, "online": where.online, "services": where.services, "seen": where.mark()}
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

// mark stands for an outcome, so that an answer can say which one it is an
// answer to: the place, the name and what comes with it. Whether a machine is
// connected there at this moment is not part of it; that comes and goes
// without changing what is handed over.
func (l landing) mark() string {
	parts := append([]string{l.kind, l.device, l.name}, slices.Sorted(slices.Values(l.services))...)
	return Digest(strings.Join(parts, "\x00"))[:16]
}

// reachable reports whether a device is connected to the relay: on the route
// that says so, or, for a machine from before there was one, on any of its
// services. The caller holds mu.
func (h *Hub) reachable(g *tunnel.Engine, d *Device) bool {
	if g == nil {
		return false
	}
	if t := g.Peek(d.ID); t != nil && t.Snapshot().Online {
		return true
	}
	for _, s := range d.services {
		if t := g.Peek(s.ID); t != nil && t.Snapshot().Online {
			return true
		}
	}
	return false
}

// lands works out what approving a sign-in would do. Taking a place that
// already exists hands the new machine everything that place offers, with the
// addresses people already hold, so the person is told and has to say yes to
// exactly that.
func (h *Hub) lands(uid int64, g *hubGrant) landing {
	e := h.svc.Engine()
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	d := h.Devices[g.resume]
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
		// The outcome the person was shown, as the request named it. An
		// approval that says which one it is for is good for that one only.
		Seen string `json:"seen"`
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
		where = h.lands(c.user.ID, g)
		if in.Seen != "" && in.Seen != where.mark() {
			c.fail(refusal(409, "changed", "你查看期间，账号里的设备有了变化，现在批准的结果和页面上显示的不一样了。请重新核对后再决定。"))
			return
		}
		if where.kind != "new" && !in.Confirm {
			c.fail(refusal(409, "confirm", "这台机器会接替“"+where.name+"”：它提供的服务和这些服务现有的地址都会转到这台机器上。请在页面上勾选确认后再批准。"))
			return
		}
	}
	h.Fmu.Lock()
	live := h.Grants[g.code]
	ok := live != nil && live.state == 0 && live.poll == g.poll
	if ok {
		live.state, live.user = 'n', c.user.ID
		if in.Allow {
			live.state, live.place, live.takeover = 'y', where.device, where.kind == "takeover"
		}
	}
	h.Fmu.Unlock()
	if !ok {
		c.fail(refusal(409, "conflict", "这个验证码刚刚已经处理过了。"))
		return
	}
	action := "cli.refuse"
	if in.Allow {
		action = "cli.approve"
	}
	h.Audit(c.user.ID, action, g.name, "", c.from)
	c.w.WriteHeader(204)
}

// fits reports what would stop a machine of this name from being enrolled.
func (h *Hub) fits(u *hubUser, g *hubGrant) *hubError {
	h.Mu.RLock()
	back := h.Devices[g.resume]
	returning := g.resume != "" && back != nil && back.User == u.ID && back.Fingerprint == ""
	d, n := h.owned(u.ID, g.name), h.count(u.ID)
	taken := d != nil && d.Fingerprint != ""
	limit := h.effectiveLimits(h.Cfg.Load(), u, time.Now()).Devices
	h.Mu.RUnlock()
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

// TicketOwner authenticates an enrolment by the ticket a person approved.
func (h *Hub) TicketOwner(secret string) (*hubUser, *Ticket, *hubError) {
	bad := refusal(401, "unauthenticated", "登录凭据无效或已经过期，请重新运行 whale login。")
	if !hubapi.ValidTicket.MatchString(secret) {
		return nil, nil, bad
	}
	// A ticket enrols one machine. While one request holds it, no other does.
	h.Fmu.Lock()
	t := h.Tickets[Digest(secret)]
	if t != nil && (time.Now().After(t.Expires) || t.busy) {
		t = nil
	}
	if t != nil {
		t.busy = true
	}
	h.Fmu.Unlock()
	if t == nil {
		return nil, nil, bad
	}
	cfg := h.Cfg.Load()
	h.Mu.RLock()
	orig := h.Users[t.user]
	var snap hubUser
	allowed := false
	if orig != nil && !orig.Disabled && cfg.Welcome(orig.Login, orig.ID) {
		snap, allowed = *orig, true
	}
	h.Mu.RUnlock()
	if !allowed {
		h.Spend(t, false)
		return nil, nil, bad
	}
	return &snap, t, nil
}

// Spend retires a ticket once it has enrolled its machine. When the attempt
// came to nothing the ticket is good for another one.
func (h *Hub) Spend(t *Ticket, used bool) {
	h.Fmu.Lock()
	t.busy = false
	if used {
		for k, v := range h.Tickets {
			if v == t {
				delete(h.Tickets, k)
			}
		}
	}
	h.Fmu.Unlock()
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
		// What the machine says of itself. A whale from before that does not.
		Facts hubapi.Facts `json:"facts"`
	}
	if !c.body(&in) {
		return
	}
	h := c.h
	if outdated(c.r) {
		c.fail(ErrOutdated)
		return
	}
	if !h.Meter.Allow("enrol/"+strconv.FormatInt(c.user.ID, 10), 60, time.Hour) {
		c.fail(refusal(429, "rate_limited", "登记过于频繁，请一小时后再试。"))
		return
	}
	if !tunnel.ValidID.MatchString(in.Resume) {
		in.Resume = ""
	}
	ask := enrolAsk{name: in.Name, csr: in.CSR, platform: in.Platform, version: in.Version, resume: in.Resume, replace: in.Replace, unique: in.Unique}
	if t := c.ticket; t != nil {
		// What the person agreed to in the browser, not what the request says:
		// a new place of its own, or exactly the one they were shown.
		ask = enrolAsk{name: t.name, csr: in.CSR, platform: in.Platform, version: in.Version, approved: true, unique: !t.named, place: t.place, replace: t.replace}
	}
	ask.facts = in.Facts
	d, cert, e := h.enrol(c.user, ask, c.from)
	if e != nil {
		c.fail(e)
		return
	}
	c.enrolled = true
	h.Brief.Store(nil)
	g := h.svc.Engine()
	h.Mu.RLock()
	cp := h.copyDevice(g, d)
	h.Mu.RUnlock()
	c.json(201, map[string]any{"device": cp.view(false, true), "server": c.cfg.Relay, "certificate": string(cert), "ca": string(h.Root), "issuer": string(h.Issuer),
		"expires": tunnel.Stamp(cp.Expires), "pool": h.pool, "account": c.user.Login, "hub": c.cfg.Origin})
}
