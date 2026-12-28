package hub

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// One account in one file, for looking into a problem away from the hub, or
// for answering somebody who asks what is kept of them. It is made of the
// same views the API of an administrator shows, so what those leave out is
// not in it either: the addresses of services, which let in whoever has them,
// and anything a key or a session could be made of.
//
// All that is kept is in it, which may be a lot: a device that comes and goes
// can add over a thousand events in a day. So the lists are read and sent a
// page at a time, and are never in memory whole.

const (
	exportPage = 500 // rows of one list that are read at once
	exportDays = 35
)

// dossier is what is in the file beside the lists.
type dossier struct {
	uid     int64
	at      time.Time
	account map[string]any
	devices []deviceCopy
	traffic map[string]any
}

// dossier gathers it, nil when there is no such account.
func (h *Hub) dossier(cfg *hubSettings, uid int64) (*dossier, error) {
	x := &dossier{uid: uid, at: time.Now()}
	var keys int
	if e := h.Store.Row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", uid); e != nil {
		return nil, e
	}
	months, e := h.usageByMonth(uid)
	if e != nil {
		return nil, e
	}
	days := &spans[1]
	ask := trafficAsk{span: days, uid: uid, to: days.start(x.at).Add(days.long)}
	ask.from = ask.to.Add(-exportDays * days.long)
	points, e := h.series(ask)
	if e != nil {
		return nil, e
	}
	x.traffic = map[string]any{"months": months, "since": tunnel.Stamp(h.recorded(days, x.at)), "days": ask.points(points)}
	g := h.svc.Engine()
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	u := h.Users[uid]
	if u == nil {
		return nil, nil
	}
	x.account = userView(cfg, *u, h.tallies()[uid], keys, holding{h.spare(uid, x.at), h.packViews(uid, x.at), h.extraDevices(uid, x.at), h.devicePackViews(uid, x.at)}, x.at)
	for _, d := range h.Devices {
		if d.User == uid {
			x.devices = append(x.devices, h.copyDevice(g, d))
		}
	}
	sortDevices(x.devices)
	return x, nil
}

// usageByMonth is what an account used of its allowance in each month that is
// kept, the latest first.
func (h *Hub) usageByMonth(uid int64) ([]any, error) {
	list := []any{}
	e := h.Store.rows(func(r *sql.Rows) error {
		var period string
		var n int64
		e := r.Scan(&period, &n)
		list = append(list, map[string]any{"period": period, "bytes": n})
		return e
	}, "SELECT period, bytes FROM wb_usage WHERE uid = ? ORDER BY period DESC", uid)
	return list, e
}

// walk reads a list from its latest row to its first, a page at a time, and
// hands on each page. Nothing is held open in between: whoever takes the file
// may be slow, and there is one connection to a SQLite file. A page begins at
// the time the last one ended with, leaving out as many rows of that time as
// have been read. read is given both, and has to put rows of the same time in
// an order that is always the same.
func walk[T any](read func(until int64, skip int) ([]T, error), at func(T) int64, use func([]T) error) error {
	until, skip := int64(math.MaxInt64), 0
	for {
		page, e := read(until, skip)
		if e != nil {
			return e
		}
		if e = use(page); e != nil || len(page) < exportPage {
			return e
		}
		for _, v := range page {
			if t := at(v); t == until {
				skip++
			} else {
				until, skip = t, 1
			}
		}
	}
}

// sheet is a JSON document that is written piece by piece, laid out for a
// person to read.
type sheet struct {
	bytes.Buffer
	send func([]byte) error
	deep int
	next bool // something stands before this in the same list or object
}

func (s *sheet) line(name string) {
	if s.next {
		s.WriteByte(',')
	}
	s.next = true
	if s.deep > 0 {
		s.WriteString("\n" + strings.Repeat("  ", s.deep))
	}
	if name != "" {
		s.WriteString(`"` + name + `": `) // the names are this program's own
	}
}

func (s *sheet) open(name, bracket string) {
	s.line(name)
	s.WriteString(bracket)
	s.deep, s.next = s.deep+1, false
}

func (s *sheet) close(bracket string) {
	s.deep--
	if s.next {
		s.WriteString("\n" + strings.Repeat("  ", s.deep))
	}
	s.WriteString(bracket)
	s.next = true
}

func (s *sheet) put(name string, v any) error {
	raw, e := json.MarshalIndent(v, strings.Repeat("  ", s.deep), "  ")
	if e == nil {
		s.line(name)
		s.Write(raw)
	}
	return e
}

// putAll writes the fields of an object, in an order that is always the same.
func (s *sheet) putAll(fields map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if e := s.put(name, fields[name]); e != nil {
			return e
		}
	}
	return nil
}

// writeList writes a list that is walked through, and sends what is there after
// each page.
func writeList[T any](s *sheet, name string, read func(until int64, skip int) ([]T, error), at func(T) int64, view func(T) any) error {
	s.open(name, "[")
	if e := walk(read, at, func(page []T) error {
		for _, v := range page {
			if e := s.put("", view(v)); e != nil {
				return e
			}
		}
		e := s.send(s.Bytes())
		s.Reset()
		return e
	}); e != nil {
		return e
	}
	s.close("]")
	return nil
}

// writeDossier puts the whole file on a sheet.
func (h *Hub) writeDossier(s *sheet, cfg *hubSettings, x *dossier) error {
	page := " LIMIT " + strconv.Itoa(exportPage) + " OFFSET ?"
	events := func(name, cond string, args ...any) error {
		return writeList(s, name, func(until int64, skip int) ([]event, error) {
			return h.selectEvents(cond+" AND at <= ? ORDER BY at DESC, id DESC"+page, append(slices.Clone(args), until, skip)...)
		}, func(e event) int64 { return e.at }, func(e event) any { return e.view() })
	}
	h.keepEvents(h.Store.round())
	s.open("", "{")
	if e := s.putAll(map[string]any{"exported": tunnel.Stamp(x.at), "hub": cfg.Origin, "version": version.Current, "account": x.account, "traffic": x.traffic}); e != nil {
		return e
	}
	if e := writeList(s, "orders", func(until int64, skip int) ([]*order, error) {
		return h.selectOrders("uid = ? AND created <= ? ORDER BY created DESC, id DESC"+page, x.uid, until, skip)
	}, func(o *order) int64 { return o.Created.Unix() }, func(o *order) any {
		v := o.view()
		v["trade"] = o.Trade
		return v
	}); e != nil {
		return e
	}
	rest, args := "uid = ?", []any{x.uid}
	s.open("devices", "[")
	for i := range x.devices {
		d := &x.devices[i]
		rest, args = rest+" AND device <> ?", append(args, d.ID)
		s.open("", "{")
		if e := s.putAll(d.profile(false, false)); e != nil {
			return e
		}
		if e := events("events", "uid = ? AND device = ?", x.uid, d.ID); e != nil {
			return e
		}
		s.close("}")
	}
	s.close("]")
	// What is left concerns the whole account, or devices it no longer has.
	if e := events("events", rest, args...); e != nil {
		return e
	}
	cond, args := aboutItself(x.uid)
	if e := writeList(s, "audit", func(until int64, skip int) ([]record, error) {
		return h.selectRecords(cond+" AND at <= ? ORDER BY at DESC, uid, action, subject, name, origin"+page, append(slices.Clone(args), until, skip)...)
	}, func(r record) int64 { return r.at }, func(r record) any {
		v := r.view()
		if r.uid != x.uid {
			v["user"], v["origin"] = nil, ""
		}
		return v
	}); e != nil {
		return e
	}
	s.close("}")
	s.WriteByte('\n')
	return s.send(s.Bytes())
}

// aboutItself is what is in the file of the audit records: what the account
// did, and what an administrator did to it. The file is made to be handed to
// the person, so it says nothing of anybody else. Which administrator it was
// and from where is blanked, and what an administrator whose own file this is
// did to other accounts is left out.
func aboutItself(uid int64) (cond string, args []any) {
	id := strconv.FormatInt(uid, 10)
	return `(uid = ? AND action NOT LIKE 'user.%' AND action NOT LIKE 'admin.%'
 OR (action LIKE 'user.%' OR uid = ? AND action LIKE 'admin.%') AND (subject = ? OR subject LIKE ?))`, []any{uid, uid, id, id + " %"}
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
	x, e := c.h.dossier(c.cfg, uid)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	if x == nil {
		c.fail(refusal(404, "not_found", "找不到这个用户。"))
		return
	}
	c.h.Audit(c.user.ID, "user.export", strconv.FormatInt(uid, 10), c.h.loginOf(uid), c.from)
	c.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="whale-account-%d-%s.json"`, uid, x.at.UTC().Format("20060102")))
	rc := http.NewResponseController(c.w)
	if c.h.writeDossier(&sheet{send: func(piece []byte) error {
		// Each piece has its own time: a large file may take longer than an
		// answer is given.
		_ = rc.SetWriteDeadline(time.Now().Add(stallLimit)) // without it, the time of an ordinary answer holds
		_, e := c.w.Write(piece)
		return e
	}}, c.cfg, x) != nil {
		// It has been sent in part. Breaking off is the only way left to say
		// that this is not all of it.
		panic(http.ErrAbortHandler)
	}
}
