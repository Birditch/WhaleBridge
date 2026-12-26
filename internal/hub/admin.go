package hub

import (
	"cmp"
	"database/sql"
	"slices"
	"strconv"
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

func userView(u hubUser, t tally, keys int) map[string]any {
	return map[string]any{"id": u.ID, "login": u.Login, "name": u.Name, "avatar": u.Avatar, "created": tunnel.Stamp(u.Created), "seen": tunnel.Stamp(u.Seen),
		"disabled": u.Disabled, "devices": t.devices, "services": t.services, "keys": keys, "bytes": t.bytes}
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
	h.Mu.RUnlock()
	// By when they came, and by number among those of the same second, so
	// that the list keeps its order from one look to the next.
	slices.SortFunc(users, func(a, b hubUser) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	views := []any{}
	for _, u := range users {
		views = append(views, userView(u, owns[u.ID], keys[u.ID]))
	}
	c.json(200, map[string]any{"users": views, "period": period, "quota": c.cfg.Limits.Quota})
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
	if h.Store.Row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", uid) != nil {
		c.fail(errUnavailable)
		return
	}
	h.Mu.RLock()
	view := userView(*u, h.tallies()[uid], keys)
	h.Mu.RUnlock()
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
	if c.h.Store.rows(func(r *sql.Rows) error {
		var at, uid int64
		var action, subject, origin string
		e := r.Scan(&at, &uid, &action, &subject, &origin)
		entries = append(entries, map[string]any{"at": tunnel.Stamp(time.UnixMilli(at)), "user": uid, "action": action, "subject": subject, "origin": origin})
		return e
	}, "SELECT at, uid, action, subject, origin FROM wb_audit ORDER BY at DESC LIMIT "+strconv.Itoa(limit)) != nil {
		c.fail(errUnavailable)
		return
	}
	c.json(200, map[string]any{"entries": entries})
}

// listAllDevices returns every enrolled device with its owner for the
// administrator console, omitting service addresses (which belong only to owners).
func (c *hubCall) listAllDevices() {
	if !c.admin() {
		return
	}
	h := c.h
	g := h.svc.Engine()
	h.Mu.RLock()
	list := make([]deviceCopy, 0, len(h.Devices))
	for _, d := range h.Devices {
		list = append(list, h.copyDevice(g, d))
	}
	h.Mu.RUnlock()
	sortDevices(list)
	views := make([]any, 0, len(list))
	for i := range list {
		views = append(views, list[i].view(true, false))
	}
	c.json(200, map[string]any{"devices": views})
}

// overview tells whoever runs the hub how the relay is performing operationally,
// without exposing host OS, Go runtime, memory, CPU, or file-descriptor internals.
func (c *hubCall) overview() {
	if !c.admin() {
		return
	}
	c.json(200, c.h.svc.Vitals().Operational())
}
