package hub

import (
	"database/sql"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"whalebridge/internal/tunnel"
)

// What happened to a device, kept so that a problem can be followed back:
// when it came and went and why, from where, what version it changed to, who
// took its key. The audit records say what people did; these say what became
// of the machines.
//
// Most of it is seen by the relay, on the goroutine of a connection that is
// being served. So an event is only put in a queue, in memory, and written
// down beside that. What could not be written stays in the queue.

// The kinds of events.
const (
	eventEnrolled = "enrolled"       // a machine took a place that was free
	eventReplaced = "replaced"       // a machine took the place of another
	eventOnline   = "online"         // its presence connection was made
	eventOffline  = "offline"        // and lost
	eventVersion  = "version"        // it runs another version of whale
	eventRenewed  = "renewed"        // its certificate was renewed
	eventAddress  = "address"        // it comes from another address
	eventRevoked  = "revoked"        // its key was taken away
	eventRemoved  = "removed"        // it was taken out of the account
	eventDropped  = "dropped"        // how much was not written down, see eventsPerHour
	eventUsedUp   = "quota_used"     // the account used up its month; belongs to no one device
	eventRestored = "quota_restored" // and may move data again
)

const (
	// EventsKeep is how long events are kept.
	EventsKeep = 90 * 24 * time.Hour
	// EventsPerHour is how many events one device may add in an hour. One
	// whose connection comes and goes all day says nothing new with each, and
	// must not fill the table. What goes beyond is counted, in one row.
	EventsPerHour = 60
	// eventQueue is how many events wait for a database that cannot be
	// written.
	eventQueue = 10000
	eventBatch = 200
)

type event struct {
	id           string
	at           int64 // Unix milliseconds, later than those of every event before it
	uid          int64
	device, name string // empty for what concerns the whole account
	kind, detail string
	origin       string
}

// diary is the events on their way to the database.
type diary struct {
	mu      sync.Mutex // guards the queue; never held while the database is asked
	queue   []event
	last    int64
	hours   map[string]*eventHour
	lost    int
	wake    chan struct{}
	writing sync.Mutex // held while the queue is written down
}

// eventHour is what one device added in the hour it is.
type eventHour struct {
	from       time.Time
	n, dropped int
	id         string // of the row that says how many were dropped
}

// often reports whether a device can bring about an event of a kind by
// itself, as often as it likes. The others take a person, or happen once.
func often(kind string) bool {
	return slices.Contains([]string{eventOnline, eventOffline, eventAddress, eventVersion, eventRenewed}, kind)
}

// note puts an event in the queue. It waits for nothing and may be called with
// or without mu.
func (h *Hub) note(e event) {
	d := &h.diary
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if e.device != "" && often(e.kind) {
		hour := d.hours[e.device]
		if hour == nil || now.Sub(hour.from) >= time.Hour {
			hour = &eventHour{from: now, id: randomID("e-", 16)}
			d.hours[e.device] = hour
		}
		if hour.n++; hour.n > EventsPerHour {
			hour.dropped++
			e = event{id: hour.id, uid: e.uid, device: e.device, name: e.name, kind: eventDropped,
				detail: fmt.Sprintf("变化太频繁，这一小时里另有 %d 条没有逐条记下", hour.dropped)}
		}
	}
	if e.id == "" {
		e.id = randomID("e-", 16)
	}
	// The clock may stand still between two events, or be set back.
	d.last = max(now.UnixMilli(), d.last+1)
	e.at = d.last
	if i := slices.IndexFunc(d.queue, func(q event) bool { return q.id == e.id }); e.kind == eventDropped && i >= 0 {
		d.queue[i] = e
	} else if len(d.queue) >= eventQueue {
		d.lost++
	} else {
		d.queue = append(d.queue, e)
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// keepEvents writes down what is in the queue. What fails stays there.
func (h *Hub) keepEvents() {
	d := &h.diary
	d.writing.Lock()
	defer d.writing.Unlock()
	for {
		d.mu.Lock()
		batch := slices.Clone(d.queue[:min(len(d.queue), eventBatch)])
		d.mu.Unlock()
		if len(batch) == 0 {
			return
		}
		if h.Store.tx(func(run func(string, ...any) error) error {
			for _, e := range batch {
				// Written again when it is not known whether it was, and for
				// the row that counts what was dropped.
				if e := run(`INSERT INTO wb_events (id, at, uid, device, name, kind, detail, origin) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT (id) DO UPDATE SET at = excluded.at, detail = excluded.detail`, e.id, e.at, e.uid, e.device, e.name, e.kind, e.detail, e.origin); e != nil {
					return e
				}
			}
			return nil
		}) != nil {
			return
		}
		d.mu.Lock()
		// Only this takes events out. One that was changed meanwhile stays.
		var left []event
		for i, e := range d.queue[:len(batch)] {
			if e != batch[i] {
				left = append(left, e)
			}
		}
		d.queue = append(left, d.queue[len(batch):]...)
		lost := d.lost
		d.lost = 0
		d.mu.Unlock()
		if lost > 0 && h.svc != nil {
			h.svc.Journal.Add("warn", "", "", "events_lost", fmt.Sprintf("数据库写不进去的时间太长，有 %d 条设备事件没有记下", lost))
		}
	}
}

// sweepEvents forgets the counts of hours that are over.
func (h *Hub) sweepEvents(now time.Time) {
	h.diary.mu.Lock()
	defer h.diary.mu.Unlock()
	for id, hour := range h.diary.hours {
		if now.Sub(hour.from) >= time.Hour {
			delete(h.diary.hours, id)
		}
	}
}

// happened notes an event of a device. It is called with mu held, or with
// Wmu, which keeps a device's name as it is.
func (h *Hub) happened(d *Device, kind, detail, origin string) {
	h.note(event{uid: d.User, device: d.ID, name: d.Name, kind: kind, detail: detail, origin: origin})
}

// plainAddress is an address without its port, the way Caller writes one.
func plainAddress(remote string) string {
	host, _, e := net.SplitHostPort(remote)
	if e != nil {
		host = remote
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

// moved notes that a device comes from another address than before. It is
// seen at two doors, the relay and the API, and a computer with IPv4 and IPv6
// may use one at each: only an address that is new at both is news. was is
// what this door saw last. The caller holds mu.
func (h *Hub) moved(d *Device, was, other, now string) {
	if was != "" && now != "" && now != was && now != other {
		h.happened(d, eventAddress, was+" → "+now, now)
	}
}

// Came is told by the relay that a device is there.
func (h *Hub) Came(route, remote string, again bool) {
	h.Mu.Lock()
	defer h.Mu.Unlock()
	d := h.Devices[route]
	if d == nil {
		return
	}
	origin, detail := plainAddress(remote), ""
	if again {
		detail = "接替了还没断开的旧连接"
	}
	h.happened(d, eventOnline, detail, origin)
	a := h.acquainted(route)
	h.moved(d, a.linked, a.called.from, origin)
	a.linked = origin
}

// Went is told by the relay that a device is gone, and what it knows of why.
func (h *Hub) Went(route, why string) {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	// One that was removed is gone for that reason, which has been noted.
	if d := h.Devices[route]; d != nil {
		h.happened(d, eventOffline, why, "")
	}
}

// noteQuotas notes which accounts have used up their month since the last
// look, and which may move data again: because a new month began, or because
// they were given more. The caller holds mu for writing.
func (h *Hub) noteQuotas() {
	say := func(uid int64, kind string) { h.note(event{uid: uid, kind: kind, detail: h.Period}) }
	for uid := range h.Usage {
		if !h.exhausted[uid] && h.over(uid) {
			h.exhausted[uid] = true
			say(uid, eventUsedUp)
		}
	}
	for uid := range h.exhausted {
		if !h.over(uid) {
			delete(h.exhausted, uid)
			say(uid, eventRestored)
		}
	}
}

// restoreEvents reads back which accounts were last said to have used up
// their month.
func (h *Hub) restoreEvents() error {
	return h.Store.rows(func(r *sql.Rows) error {
		var uid int64
		var kind string
		if e := r.Scan(&uid, &kind); e != nil {
			return e
		}
		if kind == eventUsedUp {
			h.exhausted[uid] = true
		} else {
			delete(h.exhausted, uid)
		}
		return nil
	}, "SELECT uid, kind FROM wb_events WHERE device = '' AND kind IN (?, ?) ORDER BY at", eventUsedUp, eventRestored)
}

// --- what the API shows ---------------------------------------------------------

func (e *event) view() map[string]any {
	v := map[string]any{"id": e.id, "at": tunnel.Stamp(time.UnixMilli(e.at)), "kind": e.kind, "detail": e.detail, "origin": e.origin, "device": nil}
	if e.device != "" {
		v["device"] = map[string]any{"id": e.device, "name": e.name}
	}
	return v
}

// events reads the latest events that match, newest first.
func (h *Hub) events(limit int, cond string, args ...any) ([]event, error) {
	h.keepEvents() // what has just happened is there as well
	list := []event{}
	return list, h.Store.rows(func(r *sql.Rows) error {
		var e event
		err := r.Scan(&e.id, &e.at, &e.uid, &e.device, &e.name, &e.kind, &e.detail, &e.origin)
		list = append(list, e)
		return err
	}, "SELECT id, at, uid, device, name, kind, detail, origin FROM wb_events WHERE "+cond+" ORDER BY at DESC LIMIT "+strconv.Itoa(limit), args...)
}

// limited reads how many entries somebody asks for.
func (c *hubCall) limited() int {
	limit, _ := strconv.Atoi(c.r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	return limit
}

// deviceEvents answers with what happened to one device: of the caller's
// account, or of any for whoever runs the hub. One that was removed is still
// asked about, by its id. What concerned the whole account is in the list of
// every device it had at the time.
func (c *hubCall) deviceEvents(everyone bool) {
	h, id := c.h, c.r.PathValue("id")
	h.Mu.RLock()
	d := h.Devices[id]
	there := d != nil && (everyone || d.User == c.user.ID)
	var uid, since int64
	if there {
		uid, since = d.User, d.Created.UnixMilli()
	}
	h.Mu.RUnlock()
	cond, args := "device = ?", []any{id}
	switch {
	case there:
		cond, args = "uid = ? AND (device = ? OR device = '' AND at >= ?)", []any{uid, id, since}
	case !everyone:
		cond, args = "uid = ? AND device = ?", []any{c.user.ID, id}
	}
	list, e := h.events(c.limited(), cond, args...)
	switch {
	case e != nil:
		c.fail(errUnavailable)
		return
	case !there && len(list) == 0 || id == "":
		c.fail(refusal(404, "not_found", "找不到这台设备。"))
		return
	}
	views := make([]any, len(list))
	for i := range list {
		views[i] = list[i].view()
	}
	c.json(200, map[string]any{"events": views})
}

func (c *hubCall) listEvents() { c.deviceEvents(false) }

func (c *hubCall) listAnyEvents() {
	if c.admin() {
		c.deviceEvents(true)
	}
}
