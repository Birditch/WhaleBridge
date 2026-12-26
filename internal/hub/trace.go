package hub

import (
	"cmp"
	"database/sql"
	"slices"
	"strconv"
	"time"

	"whalebridge/internal/tunnel"
)

// Following a problem back, for whoever runs the hub: one account with all
// that is known of it, and what happened around it in the order it happened.

// about reads which account is asked about.
func (c *hubCall) about() (int64, bool) {
	uid, e := strconv.ParseInt(c.r.PathValue("id"), 10, 64)
	if e != nil {
		c.fail(refusal(422, "invalid", "请给出账号的数字 ID。"))
	}
	return uid, e == nil
}

// owner names an account in what an administrator is shown, also one that is
// not there any more. The caller holds mu.
func (h *Hub) owner(uid int64) map[string]any {
	v := map[string]any{"id": uid, "login": ""}
	if u := h.Users[uid]; u != nil {
		v["login"] = u.Login
	}
	return v
}

func (h *Hub) loginOf(uid int64) string {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	if u := h.Users[uid]; u != nil {
		return u.Login
	}
	return ""
}

// getUser shows one account the way the list of them does.
func (c *hubCall) getUser() {
	if !c.admin() {
		return
	}
	if uid, ok := c.about(); ok {
		c.showUser(uid)
	}
}

// record is one entry of the audit records.
type record struct {
	at, uid                       int64
	action, subject, name, origin string
}

func (r *record) view() map[string]any {
	return map[string]any{"at": tunnel.Stamp(time.UnixMilli(r.at)), "user": r.uid, "action": r.action, "subject": r.subject, "name": r.name, "origin": r.origin}
}

func (h *Hub) records(limit int, cond string, args ...any) ([]record, error) {
	return h.selectRecords(cond+" ORDER BY at DESC LIMIT "+strconv.Itoa(limit), args...)
}

func (h *Hub) selectRecords(which string, args ...any) ([]record, error) {
	list := []record{}
	e := h.Store.rows(func(r *sql.Rows) error {
		var a record
		e := r.Scan(&a.at, &a.uid, &a.action, &a.subject, &a.name, &a.origin)
		list = append(list, a)
		return e
	}, "SELECT at, uid, action, subject, name, origin FROM wb_audit WHERE "+which, args...)
	return list, e
}

// recordsAbout reads the latest records about an account: what it did, and
// what an administrator did to it, whose records begin with its number.
func (h *Hub) recordsAbout(uid int64, limit int) ([]record, error) {
	id := strconv.FormatInt(uid, 10)
	return h.records(limit, "(uid = ? OR action LIKE 'user.%' AND (subject = ? OR subject LIKE ?))", uid, id, id+" %")
}

// timeline answers with what happened around an account, newest first: the
// records of what people did, and the events of its devices.
func (c *hubCall) timeline() {
	if !c.admin() {
		return
	}
	uid, ok := c.about()
	if !ok {
		return
	}
	h, limit := c.h, c.limited()
	records, e := h.recordsAbout(uid, limit)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	events, e := h.events(limit, "uid = ?", uid)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	type entry struct {
		at   int64
		view map[string]any
	}
	list := make([]entry, 0, len(records)+len(events))
	h.Mu.RLock()
	known := h.Users[uid] != nil
	for _, r := range records {
		list = append(list, entry{r.at, map[string]any{"source": "audit", "at": tunnel.Stamp(time.UnixMilli(r.at)), "kind": r.action, "code": "", "args": map[string]any{},
			"detail": r.subject, "name": r.name, "origin": r.origin, "by": h.owner(r.uid), "device": nil}})
	}
	h.Mu.RUnlock()
	for _, e := range events {
		v := e.view()
		delete(v, "id")
		v["source"], v["name"], v["by"] = "event", "", nil
		list = append(list, entry{e.at, v})
	}
	if !known && len(list) == 0 {
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Compare(b.at, a.at) })
	views := make([]any, 0, limit)
	for _, e := range list[:min(len(list), limit)] {
		views = append(views, e.view)
	}
	c.json(200, map[string]any{"entries": views})
}
