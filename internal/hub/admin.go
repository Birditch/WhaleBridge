package hub

import (
	"cmp"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/tunnel"
)

func (c *hubCall) admin() bool {
	if c.cfg.admin(c.user) {
		return true
	}
	c.fail(refusal(403, "forbidden", "需要管理员权限。"))
	return false
}

// tally is what an account holds and has used, for whoever runs the hub.
type tally struct {
	devices, services int
	bytes             int64
}

// tallies counts for every account. The caller holds mu.
func (h *Hub) tallies() map[int64]tally {
	out := map[int64]tally{}
	for _, d := range h.Devices {
		t := out[d.User]
		t.devices++
		t.services += len(d.services)
		out[d.User] = t
	}
	for uid, n := range h.Usage {
		t := out[uid]
		t.bytes = n
		out[uid] = t
	}
	return out
}

// userView is an account as whoever runs the hub sees it: what it holds and
// has used, what it may, and why it may: the plan it has, active annual
// device packs, and what was set for it alone.
func userView(cfg *hubSettings, u hubUser, t tally, keys int, held holding, now time.Time) map[string]any {
	eff := cfg.allowance(&u, now)
	eff.Devices += held.extraDevices
	v := map[string]any{"id": u.ID, "login": u.Login, "name": u.Name, "avatar": u.Avatar, "created": tunnel.Stamp(u.Created), "seen": tunnel.Stamp(u.Seen),
		"disabled": u.Disabled, "admin": cfg.admin(&u), "devices": t.devices, "services": t.services, "keys": keys, "bytes": t.bytes, "spare": held.spare,
		"extraDevices": held.extraDevices, "limits": limitsView(eff), "plan": planView(cfg, &u, now), "note": u.Note, "packs": held.packs, "devicePacks": held.devicePacks}
	if held.packs == nil {
		v["packs"] = []any{}
	}
	if held.devicePacks == nil {
		v["devicePacks"] = []any{}
	}
	if !u.Own.empty() {
		v["own"] = u.Own
	}
	// A plan that has run out, or that hub.yaml no longer lists, is still
	// written on the account. It gives nothing, and is shown so that it can
	// be seen why.
	if u.Plan != "" && cfg.planOf(&u, now) == nil {
		v["lapsed"] = u.Plan
	}
	return u.origins(v)
}

// holding is the traffic and annual device slots an account holds beyond its
// base/plan allowance.
type holding struct {
	spare        int64
	packs        []any
	extraDevices int
	devicePacks  []any
}

func (c *hubCall) listUsers() {
	if !c.admin() {
		return
	}
	h, keys := c.h, map[int64]int{}
	if h.Store.rows(func(r *sql.Rows) error {
		var uid int64
		var n int
		e := r.Scan(&uid, &n)
		keys[uid] = n
		return e
	}, "SELECT uid, COUNT(*) FROM wb_keys GROUP BY uid") != nil {
		c.fail(errUnavailable)
		return
	}
	h.Mu.RLock()
	users := make([]hubUser, 0, len(h.Users))
	for _, u := range h.Users {
		users = append(users, *u)
	}
	owns, period := h.tallies(), h.Period
	now, held := time.Now(), map[int64]holding{}
	for _, u := range users {
		held[u.ID] = holding{h.spare(u.ID, now), h.packViews(u.ID, now), h.extraDevices(u.ID, now), h.devicePackViews(u.ID, now)}
	}
	h.Mu.RUnlock()
	// By when they came, and by number among those of the same second, so
	// that the list keeps its order from one look to the next.
	slices.SortFunc(users, func(a, b hubUser) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	views := []any{}
	for _, u := range users {
		views = append(views, userView(c.cfg, u, owns[u.ID], keys[u.ID], held[u.ID], now))
	}
	plans := []any{}
	for _, p := range c.cfg.Billing.Plans {
		plans = append(plans, map[string]any{"id": p.ID, "name": p.Name})
	}
	c.json(200, map[string]any{"users": views, "period": period, "quota": c.cfg.Limits.Quota, "base": limitsView(c.cfg.Limits), "plans": plans})
}

func (c *hubCall) editUser() {
	if !c.admin() {
		return
	}
	var in struct {
		Disabled *bool `json:"disabled"`
		accountEdit
	}
	if !c.body(&in) {
		return
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if e != nil || in.Disabled == nil && in.nothing() {
		c.fail(refusal(422, "invalid", "请给出用户 ID，以及要改的 disabled、limits、plan 或 note。"))
		return
	}
	// What an account may use is changed first: switching it off is the
	// change that closes its connections, and comes last.
	if !in.nothing() {
		if fail := c.h.adjust(c.user, uid, in.accountEdit, c.from); fail != nil {
			c.fail(fail)
			return
		}
	}
	if in.Disabled != nil {
		if _, fail := c.h.disable(c.user, uid, *in.Disabled, c.from); fail != nil {
			c.fail(fail)
			return
		}
	}
	c.showUser(uid)
}

// showUser answers with one account as the list of them shows it.
func (c *hubCall) showUser(uid int64) {
	h := c.h
	var keys int
	if h.Store.Row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", uid) != nil {
		c.fail(errUnavailable)
		return
	}
	now := time.Now()
	h.Mu.RLock()
	u := h.Users[uid]
	var view map[string]any
	if u != nil {
		view = userView(c.cfg, *u, h.tallies()[uid], keys, holding{h.spare(uid, now), h.packViews(uid, now), h.extraDevices(uid, now), h.devicePackViews(uid, now)}, now)
	}
	h.Mu.RUnlock()
	if view == nil {
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	c.json(200, view)
}

// accountEdit is what an administrator changes about one account. A field
// that is left out stays as it is.
type accountEdit struct {
	// Limits takes the place of everything set for this account alone. An
	// empty one sets nothing: the account is back to what its plan and
	// hub.yaml give it.
	Limits *Grant `json:"limits"`
	// Plan gives the account a plan from hub.yaml until a day, or with no
	// end when none is named. An empty id takes its plan away.
	Plan *struct {
		ID    string `json:"id"`
		Until string `json:"until"`
	} `json:"plan"`
	Note *string `json:"note"`
}

func (e accountEdit) nothing() bool { return e.Limits == nil && e.Plan == nil && e.Note == nil }

// adjust changes what one account may hold and use.
func (h *Hub) adjust(admin *hubUser, uid int64, in accountEdit, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	cfg, now := h.Cfg.Load(), time.Now()
	h.Mu.RLock()
	u := h.Users[uid]
	var was hubUser
	if u != nil {
		was = *u
	}
	h.Mu.RUnlock()
	if u == nil {
		return refusal(404, "not_found", "找不到这个用户。")
	}
	plan, until, own, note := was.Plan, was.PlanUntil, was.Own, was.Note
	var did []string
	if in.Limits != nil {
		if !in.Limits.valid() {
			return refusal(422, "invalid", "额度不在允许的范围里：设备 1 到 1000，每台设备的服务 1 到 64，API 密钥 1 到 100，同时连接 1 到 4096；流量填字节数，0 表示不限；限速至少 4096 字节每秒，0 表示不单独限速。")
		}
		if own = in.Limits; own.empty() {
			own = nil
		}
		did = append(did, "user.limits")
	}
	if in.Plan != nil {
		plan, until = in.Plan.ID, time.Time{}
		if plan != "" {
			if cfg.plan(plan) == nil {
				return refusal(404, "not_found", "hub.yaml 里没有这个套餐。")
			}
			if in.Plan.Until != "" {
				t, e := time.Parse(time.RFC3339, in.Plan.Until)
				if e != nil || !t.After(now) {
					return refusal(422, "invalid", "套餐的到期时间要在今天之后；不填表示长期有效。")
				}
				until = t.UTC().Truncate(time.Second)
			}
		}
		did = append(did, "user.plan")
	}
	if in.Note != nil {
		if note = strings.TrimSpace(*in.Note); !label(note, 200) {
			return refusal(422, "invalid", "备注最多 200 个字。")
		}
		did = append(did, "user.note")
	}
	if h.Store.tx(func(run func(string, ...any) error) error { return h.saveAccount(run, uid, plan, until, own, note) }) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	u.Plan, u.PlanUntil, u.Own, u.Note = plan, until, own, note
	// An account that was held back for the month is looked at again with
	// what it may use now.
	delete(h.capped, uid)
	h.Mu.Unlock()
	for _, action := range did {
		h.Audit(admin.ID, action, strconv.FormatInt(uid, 10), was.Login, origin)
	}
	return nil
}

// grantPack gives an account traffic beyond its month's allowance, without
// an order: to make up for something, or for an account that pays elsewhere.
func (c *hubCall) grantPack() {
	if !c.admin() {
		return
	}
	var in struct {
		Bytes int64 `json:"bytes"`
		Days  int   `json:"days"`
	}
	if !c.body(&in) {
		return
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if e != nil || in.Bytes < 1<<20 || in.Bytes > 1<<50 || in.Days < 1 || in.Days > 3650 {
		c.fail(refusal(422, "invalid", "请给出流量（字节数，至少 1 MiB）和有效天数（1 到 3650）。"))
		return
	}
	h := c.h
	h.Wmu.Lock()
	h.Mu.RLock()
	known := h.Users[uid] != nil
	h.Mu.RUnlock()
	if !known {
		h.Wmu.Unlock()
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	p := &trafficPack{ID: "pk" + serial(8), User: uid, Bytes: in.Bytes, Created: now, Expires: now.AddDate(0, 0, in.Days), Source: "admin"}
	if h.Store.Exec("INSERT INTO wb_packs (id, uid, bytes, used, created, expires, source) VALUES (?, ?, ?, 0, ?, ?, ?)",
		p.ID, p.User, p.Bytes, p.Created.Unix(), p.Expires.Unix(), p.Source) != nil {
		h.Wmu.Unlock()
		c.fail(errUnavailable)
		return
	}
	h.Mu.Lock()
	h.keep(p)
	delete(h.capped, uid)
	h.Mu.Unlock()
	h.Wmu.Unlock()
	h.Audit(c.user.ID, "user.pack", strconv.FormatInt(uid, 10)+" "+strconv.FormatInt(in.Bytes, 10), h.loginOf(uid), c.from)
	c.showUser(uid)
}

// takePack takes a pack away from an account: after a refund, or one given
// by mistake. What was already used of it stays used.
func (c *hubCall) takePack() {
	if !c.admin() {
		return
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	id := c.r.PathValue("pack")
	if e != nil || id == "" {
		c.fail(refusal(422, "invalid", "请给出用户 ID 和流量包的 ID。"))
		return
	}
	h := c.h
	h.Wmu.Lock()
	h.Mu.RLock()
	at := slices.IndexFunc(h.packs[uid], func(p *trafficPack) bool { return p.ID == id })
	h.Mu.RUnlock()
	if at < 0 {
		h.Wmu.Unlock()
		c.fail(refusal(404, "not_found", "这个账号没有这个流量包，可能已经过期或被收回。"))
		return
	}
	if h.Store.Exec("DELETE FROM wb_packs WHERE id = ? AND uid = ?", id, uid) != nil {
		h.Wmu.Unlock()
		c.fail(errUnavailable)
		return
	}
	h.Mu.Lock()
	h.packs[uid] = slices.DeleteFunc(h.packs[uid], func(p *trafficPack) bool { return p.ID == id })
	h.Mu.Unlock()
	h.Wmu.Unlock()
	h.Audit(c.user.ID, "user.pack.delete", strconv.FormatInt(uid, 10)+" "+id, h.loginOf(uid), c.from)
	c.showUser(uid)
}

// grantDevicePack gives an account extra device slots for a number of days
// (default 365 = 1 year), stacked on top of its base/plan device limit.
func (c *hubCall) grantDevicePack() {
	if !c.admin() {
		return
	}
	var in struct {
		Count int `json:"count"`
		Days  int `json:"days"`
	}
	if !c.body(&in) {
		return
	}
	if in.Days == 0 {
		in.Days = 365
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if e != nil || in.Count < 1 || in.Count > 500 || in.Days < 1 || in.Days > 3650 {
		c.fail(refusal(422, "invalid", "请给出设备数（1 到 500 台）和有效天数（1 到 3650 天）。"))
		return
	}
	h := c.h
	h.Wmu.Lock()
	h.Mu.RLock()
	known := h.Users[uid] != nil
	h.Mu.RUnlock()
	if !known {
		h.Wmu.Unlock()
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	p := &devicePack{ID: "dp" + serial(8), User: uid, Count: in.Count, Created: now, Expires: now.AddDate(0, 0, in.Days), Source: "admin"}
	if h.Store.Exec("INSERT INTO wb_device_packs (id, uid, count, created, expires, source) VALUES (?, ?, ?, ?, ?, ?)",
		p.ID, p.User, p.Count, p.Created.Unix(), p.Expires.Unix(), p.Source) != nil {
		h.Wmu.Unlock()
		c.fail(errUnavailable)
		return
	}
	h.Mu.Lock()
	h.keepDevicePack(p)
	h.Mu.Unlock()
	h.Wmu.Unlock()
	h.Audit(c.user.ID, "user.device_pack", strconv.FormatInt(uid, 10)+" "+strconv.Itoa(in.Count), h.loginOf(uid), c.from)
	c.showUser(uid)
}

// takeDevicePack removes an annual device slot pack from an account.
func (c *hubCall) takeDevicePack() {
	if !c.admin() {
		return
	}
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	id := c.r.PathValue("pack")
	if e != nil || id == "" {
		c.fail(refusal(422, "invalid", "请给出用户 ID 和设备扩容包的 ID。"))
		return
	}
	h := c.h
	h.Wmu.Lock()
	h.Mu.RLock()
	at := slices.IndexFunc(h.devicePacks[uid], func(p *devicePack) bool { return p.ID == id })
	h.Mu.RUnlock()
	if at < 0 {
		h.Wmu.Unlock()
		c.fail(refusal(404, "not_found", "这个账号没有这个设备扩容包，可能已经过期或被收回。"))
		return
	}
	if h.Store.Exec("DELETE FROM wb_device_packs WHERE id = ? AND uid = ?", id, uid) != nil {
		h.Wmu.Unlock()
		c.fail(errUnavailable)
		return
	}
	h.Mu.Lock()
	h.devicePacks[uid] = slices.DeleteFunc(h.devicePacks[uid], func(p *devicePack) bool { return p.ID == id })
	h.Mu.Unlock()
	h.Wmu.Unlock()
	h.Audit(c.user.ID, "user.device_pack.delete", strconv.FormatInt(uid, 10)+" "+id, h.loginOf(uid), c.from)
	c.showUser(uid)
}

// listOrders shows whoever runs the hub what was ordered and what was paid.
func (c *hubCall) listOrders() {
	if !c.admin() {
		return
	}
	list := []any{}
	if c.h.Store.rows(func(r *sql.Rows) error {
		o, e := scanOrder(r.Scan)
		if e == nil {
			v := o.view()
			v["user"], v["trade"] = o.User, o.Trade
			list = append(list, v)
		}
		return e
	}, "SELECT "+orderColumns+" FROM wb_orders ORDER BY created DESC, id DESC LIMIT "+strconv.Itoa(c.limited())) != nil {
		c.fail(errUnavailable)
		return
	}
	c.json(200, map[string]any{"orders": list})
}

func (c *hubCall) listAudit() {
	if !c.admin() {
		return
	}
	list, e := c.h.records(c.limited(), "1 = 1")
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	entries := make([]any, len(list))
	for i := range list {
		entries[i] = list[i].view()
	}
	c.json(200, map[string]any{"entries": entries})
}

// listAllDevices returns every enrolled device, or those of one account, with
// its owner for the administrator console, omitting service addresses (which
// belong only to owners).
func (c *hubCall) listAllDevices() {
	if !c.admin() {
		return
	}
	owner, every := int64(0), true
	if s := c.r.URL.Query().Get("account"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil {
			c.fail(refusal(422, "invalid", "account 请填账号的数字 ID。"))
			return
		}
		owner, every = n, false
	}
	h := c.h
	g := h.svc.Engine()
	h.Mu.RLock()
	list := make([]deviceCopy, 0, len(h.Devices))
	for _, d := range h.Devices {
		if every || d.User == owner {
			list = append(list, h.copyDevice(g, d))
		}
	}
	h.Mu.RUnlock()
	sortDevices(list)
	views := make([]any, 0, len(list))
	for i := range list {
		views = append(views, list[i].profile(true, false))
	}
	c.json(200, map[string]any{"devices": views})
}

// showAnyDevice shows whoever runs the hub one device, as listAllDevices does.
func (c *hubCall) showAnyDevice() {
	if !c.admin() {
		return
	}
	h, g := c.h, c.h.svc.Engine()
	h.Mu.RLock()
	d := h.Devices[c.r.PathValue("id")]
	var cp deviceCopy
	if d != nil {
		cp = h.copyDevice(g, d)
	}
	h.Mu.RUnlock()
	if d == nil {
		c.fail(refusal(404, "not_found", "找不到这台设备。"))
		return
	}
	c.json(200, cp.profile(true, false))
}

// overview tells whoever runs the hub how the relay is performing operationally,
// without exposing host OS, Go runtime, memory, CPU, or file-descriptor internals.
func (c *hubCall) overview() {
	if !c.admin() {
		return
	}
	c.json(200, c.h.svc.Vitals().Operational())
}
