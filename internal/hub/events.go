package hub

import (
	"database/sql"
	"encoding/json"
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
	// eventsAhead is how far ahead of the clock the newest event may be for
	// a hub that starts to go on from it, see restoreEvents.
	eventsAhead = time.Minute
)

type event struct {
	id           string
	at           int64  // Unix milliseconds, later than those of every event before it
	uid          int64  // whose it is, also once the device is gone
	device, name string // empty for what concerns the whole account
	said
	origin string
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
			e = event{id: hour.id, uid: e.uid, device: e.device, name: e.name, said: saidDropped(hour.dropped)}
		}
	}
	if e.id == "" {
		e.id = randomID("e-", 16)
	}
	// The clock may stand still between two events, or be set back.
	d.last = max(now.UnixMilli(), d.last+1)
	e.at = d.last
	waiting := -1
	if e.kind == eventDropped {
		waiting = slices.IndexFunc(d.queue, func(q event) bool { return q.id == e.id })
	}
	switch {
	case waiting >= 0:
		d.queue[waiting] = e
	case len(d.queue) >= eventQueue:
		d.lost++
	default:
		d.queue = append(d.queue, e)
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// keepEvents writes down what is in the queue. What fails stays there.
func (h *Hub) keepEvents(r *round) {
	// A round that is over writes nothing, and does not wait its turn for
	// that either: whoever is writing the queue down right now may be held
	// up by the same database that ended this round.
	if r.spent() {
		return
	}
	d := &h.diary
	d.writing.Lock()
	defer d.writing.Unlock()
	for {
		d.mu.Lock()
		batch := slices.Clone(d.queue[:min(len(d.queue), rowsAtOnce)])
		d.mu.Unlock()
		if len(batch) == 0 {
			return
		}
		rows := make([][]any, len(batch))
		for i, e := range batch {
			rows[i] = []any{e.id, e.at, e.uid, e.device, e.name, e.kind, e.code, e.detail, e.args, e.origin}
		}
		// Written again when it is not known whether it was, and for the row
		// that counts what was dropped.
		if put(r.Exec, "wb_events ("+eventColumns+")", "ON CONFLICT (id) DO UPDATE SET at = excluded.at, detail = excluded.detail, args = excluded.args", rows) != nil {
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
func (h *Hub) happened(d *Device, what said, origin string) {
	h.note(event{uid: d.User, device: d.ID, name: d.Name, said: what, origin: origin})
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
		h.happened(d, saidAddress(was, now), now)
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
	origin, what := plainAddress(remote), saidOnline
	if again {
		what = saidOnlineOver
	}
	h.happened(d, what, origin)
	a := h.acquainted(route)
	h.moved(d, a.linked.from, a.called.from, origin)
	a.linked = sighting{time.Now().Unix(), origin}
}

// Went is told by the relay that a device is gone, and what it knows of why.
func (h *Hub) Went(route string, why tunnel.Cause) {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	// One that was removed is gone for that reason, which has been noted.
	if d := h.Devices[route]; d != nil {
		h.happened(d, saidOffline(why), "")
	}
}

// noteQuotas notes which accounts have used up their month since the last
// look, and which may move data again: because a new month began, or because
// they were given more. The caller holds mu for writing.
func (h *Hub) noteQuotas() {
	say := func(uid int64, kind string) { h.note(event{uid: uid, said: saidQuota(kind, h.Period)}) }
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
// their month, and the time of the newest event.
//
// Events that come faster than one a millisecond are each given the
// millisecond after the one before, so the newest may be dated a little ahead
// of the clock. A hub that starts again goes on from there: going by the clock
// alone it would date what happens next before what happened last, and the
// list that says in what order things happened would have them the wrong way
// round. A date that is far ahead is not followed. That is a clock that was
// wrong once, and everything after it would be dated by it for as long as the
// difference lasts.
func (h *Hub) restoreEvents() error {
	var newest int64
	if e := h.Store.Row([]any{&newest}, "SELECT COALESCE(MAX(at), 0) FROM wb_events"); e != nil {
		return e
	}
	if ahead := newest - time.Now().UnixMilli(); ahead >= 0 && ahead <= eventsAhead.Milliseconds() {
		h.diary.mu.Lock()
		h.diary.last = max(h.diary.last, newest)
		h.diary.mu.Unlock()
	}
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
	args := json.RawMessage("{}")
	if e.args != "" {
		args = json.RawMessage(e.args)
	}
	v := map[string]any{"id": e.id, "at": tunnel.Stamp(time.UnixMilli(e.at)), "kind": e.kind, "code": e.code, "args": args, "detail": e.detail, "origin": e.origin, "device": nil}
	if e.device != "" {
		v["device"] = map[string]any{"id": e.device, "name": e.name}
	}
	return v
}

// unplaced takes the addresses out of the view of an event, see
// hubCall.profile: that a device moved is still told, and not from where to
// where.
func (e *event) unplaced(v map[string]any) {
	delete(v, "origin")
	if e.kind == eventAddress {
		v["args"], v["detail"] = map[string]any{}, ""
	}
}

const eventColumns = "id, at, uid, device, name, kind, code, detail, args, origin"

func scanEvent(r *sql.Rows) (e event, err error) {
	err = r.Scan(&e.id, &e.at, &e.uid, &e.device, &e.name, &e.kind, &e.code, &e.detail, &e.args, &e.origin)
	return e, err
}

// events reads the latest events that match, newest first.
func (h *Hub) events(limit int, cond string, args ...any) ([]event, error) {
	h.keepEvents(h.Store.round()) // what has just happened is there as well
	return h.selectEvents(cond+" ORDER BY at DESC LIMIT "+strconv.Itoa(limit), args...)
}

func (h *Hub) selectEvents(which string, args ...any) ([]event, error) {
	list := []event{}
	e := h.Store.rows(func(r *sql.Rows) error {
		e, err := scanEvent(r)
		list = append(list, e)
		return err
	}, "SELECT "+eventColumns+" FROM wb_events WHERE "+which, args...)
	return list, e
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
	c.showEvents(list, everyone)
}

// showEvents answers with events, for whoever runs the hub with whose each is:
// a device that was removed is not there to ask.
func (c *hubCall) showEvents(list []event, owned bool) {
	h, views := c.h, make([]any, len(list))
	h.Mu.RLock()
	for i := range list {
		v := list[i].view()
		if owned {
			v["owner"] = h.owner(list[i].uid)
		}
		if c.key != nil {
			list[i].unplaced(v)
		}
		views[i] = v
	}
	h.Mu.RUnlock()
	c.json(200, map[string]any{"events": views})
}

func (c *hubCall) listEvents() { c.deviceEvents(false) }

// accountEvents shows an account all that is kept of it here: what happened to
// the devices it has, to those it had, and to itself. The last can be asked
// for alone, as a device that comes and goes all day leaves little room for it.
func (c *hubCall) accountEvents() {
	cond := "uid = ?"
	switch c.r.URL.Query().Get("scope") {
	case "":
	case "account":
		cond += " AND device = ''"
	default:
		c.fail(refusal(422, "invalid", "scope 只能是 account（只看整个账号的事件），或者不填。"))
		return
	}
	list, e := c.h.events(c.limited(), cond, c.user.ID)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	c.showEvents(list, false)
}

func (c *hubCall) listAnyEvents() {
	if c.admin() {
		c.deviceEvents(true)
	}
}
