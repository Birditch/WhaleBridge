package hub

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/tunnel"
)

// What the API shows of the traffic over time: an account its own, whoever
// runs the hub everybody's.

const (
	// TrafficPoints is how many stretches one answer holds at most: every hour
	// that is kept, with room to spare.
	TrafficPoints = 900
	trafficRows   = 100 // how many accounts, devices or services one answer lists at most
	trafficTop    = 20  // and how many of the whole hub's when nobody says
)

// trafficAsk is what somebody wants to see.
type trafficAsk struct {
	*span
	from, to time.Time // whole stretches, to not included
	everyone bool      // the whole hub instead of one account
	uid      int64
	device   string
	service  string
	limit    int
}

// trafficAsk reads the question from the address, for the given account or for
// the whole hub. What it cannot make sense of it refuses, and says so.
func (c *hubCall) trafficAsk(uid int64, everyone bool) (trafficAsk, bool) {
	q := c.r.URL.Query()
	a := trafficAsk{span: &spans[0], everyone: everyone, uid: uid, device: q.Get("device"), service: q.Get("service"), limit: trafficRows}
	if everyone {
		a.limit = trafficTop
	}
	if name := q.Get("span"); name != "" {
		i := slices.IndexFunc(spans, func(s span) bool { return s.name == name })
		if i < 0 {
			c.fail(refusal(422, "invalid", "span 请填 hour（按小时）或 day（按天）。"))
			return a, false
		}
		a.span = &spans[i]
	}
	if s := q.Get("limit"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 || n > trafficRows {
			c.fail(refusal(422, "invalid", fmt.Sprintf("limit 请填 1 到 %d。", trafficRows)))
			return a, false
		}
		a.limit = n
	}
	// Nothing has moved yet in the time to come, so a range ends with the
	// stretch it is now at the latest.
	now := time.Now()
	last := a.start(now).Add(a.long)
	a.to = last
	for name, at := range map[string]*time.Time{"from": &a.from, "to": &a.to} {
		s := q.Get(name)
		if s == "" {
			continue
		}
		// A + that was not escaped arrives as a space.
		t, e := time.Parse(time.RFC3339, strings.ReplaceAll(s, " ", "+"))
		if e != nil {
			c.fail(refusal(422, "invalid", name+" 请写成 RFC 3339 的时间，例如 2026-12-26T00:00:00Z。"))
			return a, false
		}
		*at = t
	}
	if end := a.start(a.to); end.Before(a.to) {
		a.to = end.Add(a.long)
	} else {
		a.to = end
	}
	if a.to.After(last) {
		a.to = last
	}
	if q.Get("from") == "" {
		a.from = a.to.Add(-a.usual)
	}
	a.from = a.start(a.from)
	switch n := a.to.Sub(a.from) / a.long; {
	case n < 1:
		c.fail(refusal(422, "invalid", "from 要早于 to，也不能在将来。"))
		return a, false
	case n > TrafficPoints:
		c.fail(refusal(422, "invalid", fmt.Sprintf("一次最多查 %d 段，这个范围有 %d 段。请缩短范围，或改用 span=day。", TrafficPoints, n)))
		return a, false
	}
	return a, true
}

// where is the condition that picks the rows asked for.
func (a *trafficAsk) where() (string, []any) {
	cond, args := "at >= ? AND at < ?", []any{a.from.Unix(), a.to.Unix()}
	if !a.everyone {
		cond, args = cond+" AND uid = ?", append(args, a.uid)
	}
	if a.device != "" {
		cond, args = cond+" AND device = ?", append(args, a.device)
	}
	if a.service != "" {
		cond, args = cond+" AND service = ?", append(args, a.service)
	}
	return cond, args
}

// PostgreSQL adds BIGINTs up to a NUMERIC, which is cast back.
const trafficSums = `CAST(SUM(up) AS BIGINT) AS up, CAST(SUM(down) AS BIGINT) AS down, CAST(SUM(streams) AS BIGINT) AS streams,
 CAST(SUM(direct_up) AS BIGINT) AS direct_up, CAST(SUM(direct_down) AS BIGINT) AS direct_down`

// series is what moved in every stretch of the range, with zeros where
// nothing did.
func (h *Hub) series(a trafficAsk) ([]moved, error) {
	out := make([]moved, a.to.Sub(a.from)/a.long)
	cond, args := a.where()
	e := h.Store.rows(func(r *sql.Rows) error {
		var at int64
		var m moved
		if e := r.Scan(&at, &m.up, &m.down, &m.streams, &m.directUp, &m.directDown); e != nil {
			return e
		}
		if i := time.Unix(at, 0).Sub(a.from) / a.long; i >= 0 && int(i) < len(out) {
			out[i] = out[i].plus(m)
		}
		return nil
	}, "SELECT at, "+trafficSums+" FROM "+a.table+" WHERE "+cond+" GROUP BY at", args...)
	return out, e
}

// share is what one service, one device or one account moved in the range.
type share struct {
	holder
	id   string
	last int64 // the latest stretch it is in, which has its latest name
	moved
}

// shares is what each service moved in the range, with whose it was and what
// it was last called.
func (h *Hub) shares(a trafficAsk) ([]share, error) {
	var out []share
	cond, args := a.where()
	e := h.Store.rows(func(r *sql.Rows) error {
		var s share
		e := r.Scan(&s.id, &s.last, &s.uid, &s.device, &s.deviceName, &s.service, &s.up, &s.down, &s.streams, &s.directUp, &s.directDown)
		out = append(out, s)
		return e
	}, `SELECT s.service, s.latest, t.uid, t.device, t.device_name, t.service_name, s.up, s.down, s.streams, s.direct_up, s.direct_down
 FROM (SELECT service, MAX(at) AS latest, `+trafficSums+` FROM `+a.table+` WHERE `+cond+` GROUP BY service) s
 JOIN `+a.table+` t ON t.service = s.service AND t.at = s.latest`, args...)
	return out, e
}

// gathered adds the shares up under what key makes of them, leaving out those
// it gives no name, and puts the largest first. What went through the relay
// decides; what a device says it moved directly only breaks a tie.
func gathered(list []share, limit int, key func(*share) string) []share {
	at := map[string]int{}
	var out []share
	for _, s := range list {
		id := key(&s)
		if id == "" {
			continue
		}
		i, ok := at[id]
		if !ok {
			i = len(out)
			at[id] = i
			out = append(out, share{id: id, holder: s.holder, last: s.last})
		}
		if out[i].moved = out[i].plus(s.moved); s.last > out[i].last {
			out[i].holder, out[i].last = s.holder, s.last
		}
	}
	slices.SortFunc(out, func(a, b share) int {
		return cmp.Or(cmp.Compare(b.up+b.down, a.up+a.down), cmp.Compare(b.directUp+b.directDown, a.directUp+a.directDown), cmp.Compare(a.id, b.id))
	})
	return out[:min(len(out), limit)]
}

// view adds the numbers to what a line of the answer says. The direct ones
// have names of their own: they are the device's word, and count towards no
// quota.
func (m moved) view(v map[string]any) map[string]any {
	v["up"], v["down"], v["streams"], v["directUp"], v["directDown"] = m.up, m.down, m.streams, m.directUp, m.directDown
	return v
}

// points is the series with when each stretch of it began.
func (a *trafficAsk) points(list []moved) []any {
	out := make([]any, len(list))
	for i, m := range list {
		out[i] = m.view(map[string]any{"at": tunnel.Stamp(a.from.Add(time.Duration(i) * a.long))})
	}
	return out
}

// showTraffic answers a question about traffic.
func (c *hubCall) showTraffic(a trafficAsk) {
	h, g := c.h, c.h.svc.Engine()
	points, e := h.series(a)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	list, e := h.shares(a)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	var total moved
	for _, m := range points {
		total = total.plus(m)
	}
	// There may be a row for every service of every account. They are added up
	// and put in order before anything is locked: the relay asks under the
	// same lock whether a stream may pass. What is left to look up is names.
	byDevice := gathered(list, a.limit, func(s *share) string { return s.device })
	byService := gathered(list, a.limit, func(s *share) string { return s.id })
	var byAccount []share
	if a.everyone {
		byAccount = gathered(list, a.limit, func(s *share) string {
			if s.uid == 0 {
				return ""
			}
			return strconv.FormatInt(s.uid, 10)
		})
	}
	accounts, devices, services := []any{}, []any{}, []any{}
	h.Mu.RLock()
	owner := func(v map[string]any, uid int64) map[string]any {
		if !a.everyone {
			return v
		}
		v["owner"] = nil // a route of the relay's own configuration
		if uid != 0 {
			v["owner"] = h.owner(uid)
		}
		return v
	}
	device := func(s *share) map[string]any {
		name, removed := s.deviceName, true
		if d := h.Devices[s.device]; d != nil {
			name, removed = d.Name, false
		}
		return map[string]any{"id": s.device, "name": name, "removed": removed}
	}
	for _, s := range byDevice {
		devices = append(devices, s.view(owner(device(&s), s.uid)))
	}
	for _, s := range byService {
		v := map[string]any{"id": s.id, "name": s.service, "removed": true, "device": nil}
		if s.device != "" {
			v["device"] = device(&s)
		}
		if live := h.Services[s.id]; live != nil {
			v["name"], v["removed"] = live.Name, false
		} else if s.uid == 0 {
			v["removed"] = g == nil || g.ByRoute[s.id] == nil
		}
		services = append(services, s.view(owner(v, s.uid)))
	}
	for _, s := range byAccount {
		v := map[string]any{"id": s.uid, "login": "", "name": ""}
		if u := h.Users[s.uid]; u != nil {
			v["login"], v["name"] = u.Login, u.Name
		}
		accounts = append(accounts, s.view(v))
	}
	h.Mu.RUnlock()
	now := time.Now()
	out := map[string]any{"span": a.name, "from": tunnel.Stamp(a.from), "to": tunnel.Stamp(a.to),
		// How far back rows are kept, and since when there are any: a zero of
		// a stretch that was over by then says nothing.
		"kept": tunnel.Stamp(a.kept(now)), "since": tunnel.Stamp(h.recorded(a.span, now)),
		"totals": total.view(map[string]any{}), "series": a.points(points), "devices": devices, "services": services}
	if a.everyone {
		out["accounts"] = accounts
	}
	c.json(200, out)
}

// trafficBusy counts looks at the traffic: each reads many rows, and with
// SQLite everybody else waits for them.
func (c *hubCall) trafficBusy() bool {
	if c.h.Meter.Allow("traffic/"+strconv.FormatInt(c.user.ID, 10), 120, time.Minute) {
		return false
	}
	c.fail(refusal(429, "rate_limited", "查看流量过于频繁，请稍后再试。"))
	return true
}

// traffic shows an account what it moved, and nothing of anybody else's.
func (c *hubCall) traffic() {
	if c.trafficBusy() {
		return
	}
	if a, ok := c.trafficAsk(c.user.ID, false); ok {
		c.showTraffic(a)
	}
}

// allTraffic shows whoever runs the hub what one account moved, or everybody.
func (c *hubCall) allTraffic() {
	if !c.admin() || c.trafficBusy() {
		return
	}
	uid, everyone := int64(0), true
	if s := c.r.URL.Query().Get("user"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil {
			c.fail(refusal(422, "invalid", "user 请填账号的数字 ID。"))
			return
		}
		uid, everyone = n, false
	}
	if a, ok := c.trafficAsk(uid, everyone); ok {
		c.showTraffic(a)
	}
}
