package hub

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// One account in one file, for looking into a problem away from the hub, or
// for answering somebody who asks what is kept of them. It is made of the
// same views the API of an administrator shows, so what those leave out is
// not in it either: the addresses of services, which let in whoever has them,
// and anything a key or a session could be made of.

const (
	exportEvents = 100 // of each device, the latest
	exportRows   = 500 // of the audit records, and of the orders
	exportDays   = 35
)

// eventsByDevice reads the latest events of every device an account has or
// had, newest first. Those of the whole account are under "".
func (h *Hub) eventsByDevice(uid int64) (map[string][]any, error) {
	h.keepEvents(h.Store.round())
	out := map[string][]any{}
	return out, h.Store.rows(func(r *sql.Rows) error {
		e, err := scanEvent(r)
		out[e.device] = append(out[e.device], e.view())
		return err
	}, `SELECT `+eventColumns+` FROM (SELECT `+eventColumns+`, ROW_NUMBER() OVER (PARTITION BY device ORDER BY at DESC) AS nth FROM wb_events WHERE uid = ?) t
 WHERE nth <= ? ORDER BY at DESC`, uid, exportEvents)
}

// usageByMonth is what an account used of its allowance in each month that is
// kept, the latest first.
func (h *Hub) usageByMonth(uid int64) ([]any, error) {
	list := []any{}
	return list, h.Store.rows(func(r *sql.Rows) error {
		var period string
		var n int64
		e := r.Scan(&period, &n)
		list = append(list, map[string]any{"period": period, "bytes": n})
		return e
	}, "SELECT period, bytes FROM wb_usage WHERE uid = ? ORDER BY period DESC", uid)
}

// exported gathers all there is about an account, nil when there is no such
// account.
func (h *Hub) exported(cfg *hubSettings, uid int64) (map[string]any, error) {
	var keys int
	if e := h.Store.Row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", uid); e != nil {
		return nil, e
	}
	events, e := h.eventsByDevice(uid)
	if e != nil {
		return nil, e
	}
	g, now := h.svc.Engine(), time.Now()
	h.Mu.RLock()
	u := h.Users[uid]
	if u == nil {
		h.Mu.RUnlock()
		return nil, nil
	}
	account := userView(cfg, *u, h.tallies()[uid], keys, holding{h.spare(uid, now), h.packViews(uid, now)}, now)
	var list []deviceCopy
	for _, d := range h.Devices {
		if d.User == uid {
			list = append(list, h.copyDevice(g, d))
		}
	}
	h.Mu.RUnlock()
	sortDevices(list)
	devices := []any{}
	for i := range list {
		v := list[i].profile(false, false)
		v["events"] = append([]any{}, events[list[i].ID]...) // a list, also when it is empty
		delete(events, list[i].ID)
		devices = append(devices, v)
	}
	// What is left concerns the whole account, or devices it no longer has.
	others := []any{}
	for _, l := range events {
		others = append(others, l...)
	}
	orders := []any{}
	if e := h.Store.rows(func(r *sql.Rows) error {
		o, e := scanOrder(r.Scan)
		if e == nil {
			v := o.view()
			v["trade"] = o.Trade
			orders = append(orders, v)
		}
		return e
	}, "SELECT "+orderColumns+" FROM wb_orders WHERE uid = ? ORDER BY created DESC, id DESC LIMIT "+strconv.Itoa(exportRows), uid); e != nil {
		return nil, e
	}
	months, e := h.usageByMonth(uid)
	if e != nil {
		return nil, e
	}
	days := &spans[1]
	ask := trafficAsk{span: days, uid: uid, to: days.start(now).Add(days.long)}
	ask.from = ask.to.Add(-exportDays * days.long)
	points, e := h.series(ask)
	if e != nil {
		return nil, e
	}
	records, e := h.recordsAbout(uid, exportRows)
	if e != nil {
		return nil, e
	}
	audit := make([]any, len(records))
	for i := range records {
		audit[i] = records[i].view()
	}
	return map[string]any{"exported": tunnel.Stamp(now), "hub": cfg.Origin, "version": version.Current, "account": account, "orders": orders, "devices": devices, "events": others,
		"traffic": map[string]any{"months": months, "since": tunnel.Stamp(h.recorded(days, now)), "days": ask.points(points)}, "audit": audit}, nil
}

// export hands an administrator everything about an account as a file.
func (c *hubCall) export() {
	if !c.admin() {
		return
	}
	uid, ok := c.about()
	if !ok {
		return
	}
	if !c.h.Meter.Allow("export/"+strconv.FormatInt(c.user.ID, 10), 20, time.Minute) {
		c.fail(refusal(429, "rate_limited", "导出过于频繁，请稍后再试。"))
		return
	}
	all, e := c.h.exported(c.cfg, uid)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	if all == nil {
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	raw, e := json.MarshalIndent(all, "", "  ") // somebody will read it
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	c.h.Audit(c.user.ID, "user.export", strconv.FormatInt(uid, 10), c.h.loginOf(uid), c.from)
	c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="whale-account-%d-%s.json"`, uid, time.Now().UTC().Format("20060102")))
	_, _ = c.w.Write(append(raw, '\n'))
}
