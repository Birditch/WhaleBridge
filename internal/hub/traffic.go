package hub

import (
	"database/sql"
	"slices"
	"time"

	"whalebridge/internal/tunnel"
)

// Traffic over time: what every service moved, added up by the hour and by
// the day. The totals of a service and what an account used in a month say
// how much; these say when, and go on saying it after the service or its
// device is gone.
//
// A stretch that is not over yet is held in memory and written down whole,
// never as an increase: a write that failed, or whose answer was lost, is
// simply made again with the next round and can neither lose nor double
// anything.

// span is one of the lengths of time traffic is added up over.
type span struct {
	name, table string
	long        time.Duration
	keep        time.Duration // how long the rows are kept
	usual       time.Duration // what a look that names no range covers
}

const (
	// TrafficHoursKeep is how long traffic is kept by the hour.
	TrafficHoursKeep = 35 * 24 * time.Hour
	// TrafficDaysKeep is how long traffic is kept by the day: longer than
	// the thirteen months of wb_usage, so that each of them can be looked into.
	TrafficDaysKeep = 400 * 24 * time.Hour
)

var spans = []span{
	{"hour", "wb_traffic_hours", time.Hour, TrafficHoursKeep, 24 * time.Hour},
	{"day", "wb_traffic_days", 24 * time.Hour, TrafficDaysKeep, 30 * 24 * time.Hour},
}

// start is when the stretch began that a moment is in. Days are those of UTC,
// as the months of wb_usage are.
func (s *span) start(t time.Time) time.Time { return t.UTC().Truncate(s.long) }

// kept is when the oldest stretch began that is not deleted yet.
func (s *span) kept(now time.Time) time.Time { return s.start(now.Add(-s.keep)).Add(s.long) }

// recorded is since when there are records at all: nothing is written down of
// the time before this hub kept any, however long they would be kept.
func (h *Hub) recorded(s *span, now time.Time) time.Time {
	if kept := s.kept(now); kept.After(h.recording) {
		return kept
	}
	return h.recording
}

// moved is what a service carried: through the relay, which counted it, and
// on direct connections between two computers, which only the device can count
// and which is its word alone. The two are never added up.
type moved struct {
	hubCount
	directUp, directDown int64
}

func (m moved) plus(o moved) moved {
	return moved{m.hubCount.plus(o.hubCount), m.directUp + o.directUp, m.directDown + o.directDown}
}

// holder says whose a service is and what it was called, so that a row can
// still be read once neither the service nor its device is there to ask.
type holder struct {
	uid                 int64
	device              string
	deviceName, service string
}

type stretchKey struct {
	span    int // which of spans
	service string
	at      int64 // when the stretch began, in Unix seconds
}

// entry is what is written down of one hour or one day of one service.
type entry struct {
	holder
	moved
}

// stretch is an hour or a day that is not over, or not written down yet.
type stretch struct {
	entry
	kept entry // what the database is known to hold of it
}

// holds describes a service the hub knows. The caller holds mu.
func (h *Hub) holds(s *Service) holder {
	who := holder{uid: s.User, device: s.Device, service: s.Name}
	if d := h.Devices[s.Device]; d != nil {
		who.deviceName = d.Name
	}
	return who
}

// title is what a service is called where it stands beside those of other
// devices, the way whale connect takes it.
func (w holder) title() string { return w.deviceName + "/" + w.service }

func (h *Hub) titled(s *Service) string {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	return h.holds(s).title()
}

// book adds what a service moved to the hour and the day it is now. The caller
// holds mu.
func (h *Hub) book(service string, who holder, gain moved, now time.Time) {
	if gain == (moved{}) {
		return
	}
	for i := range spans {
		k := stretchKey{i, service, spans[i].start(now).Unix()}
		b := h.buckets[k]
		if b == nil {
			b = &stretch{}
			h.buckets[k] = b
		}
		b.holder, b.moved = who, b.plus(gain)
	}
}

// restoreTraffic reads back the stretches that are not over: what comes next
// is added to what they already hold.
func (h *Hub) restoreTraffic(now time.Time) error {
	for i := range spans {
		if e := h.Store.rows(func(r *sql.Rows) error {
			b, k := &stretch{}, stretchKey{span: i}
			if e := r.Scan(&k.service, &k.at, &b.uid, &b.device, &b.deviceName, &b.service,
				&b.up, &b.down, &b.streams, &b.directUp, &b.directDown); e != nil {
				return e
			}
			b.kept = b.entry
			h.buckets[k] = b
			return nil
		}, "SELECT service, at, uid, device, device_name, service_name, up, down, streams, direct_up, direct_down FROM "+spans[i].table+" WHERE at >= ?",
			spans[i].start(now).Unix()); e != nil {
			return e
		}
	}
	return h.restoreReports()
}

// trafficLot is about how many rows are written down in one change. Hours that
// could not be written wait and pile up, so it is the rows that count and not
// the services they belong to: a change that is too large for its time would
// be tried again and again, and never succeed.
const trafficLot = 300

// owing is what is to be written down of one service.
type owing struct {
	entries map[stretchKey]entry
	marks   []directMark // nil when they have not changed
}

// keepTraffic writes down every stretch that has gained something, and lets go
// of those that are over and written. The caller holds booking.
func (h *Hub) keepTraffic(r *round, now time.Time) {
	due := map[string]*owing{}
	of := func(service string) *owing {
		if due[service] == nil {
			due[service] = &owing{entries: map[stretchKey]entry{}}
		}
		return due[service]
	}
	h.Mu.RLock()
	for k, b := range h.buckets {
		if b.entry != b.kept {
			of(k.service).entries[k] = b.entry
		}
	}
	for service, told := range h.reports {
		if !slices.Equal(told.marks, told.kept) {
			of(service).marks = slices.Clone(told.marks)
		}
	}
	h.Mu.RUnlock()
	// In no particular order, so that it is not always the same ones that
	// are left when a round ends early.
	lot, rows := map[string]*owing{}, 0
	for service, o := range due {
		lot[service] = o
		if rows += len(o.entries) + len(o.marks); rows >= trafficLot {
			h.keepLot(r, lot)
			lot, rows = map[string]*owing{}, 0
		}
	}
	h.keepLot(r, lot)
	h.Mu.Lock()
	defer h.Mu.Unlock()
	for k, b := range h.buckets {
		// An hour longer than it lasts, for a clock that is set back a little.
		if b.entry == b.kept && time.Unix(k.at, 0).Add(spans[k.span].long+time.Hour).Before(now) {
			delete(h.buckets, k)
		}
	}
}

// keepLot writes down some services, each of them whole. What a device's
// report was counted up to goes with the bytes it brought, in one change: with
// only one of the two written, the next report would be counted twice or not
// at all.
func (h *Hub) keepLot(r *round, lot map[string]*owing) {
	rows, marks := make([][][]any, len(spans)), map[string][]directMark{}
	for service, o := range lot {
		for k, b := range o.entries {
			rows[k.span] = append(rows[k.span], []any{k.service, k.at, b.uid, b.device, b.deviceName, b.service, b.up, b.down, b.streams, b.directUp, b.directDown})
		}
		if o.marks != nil {
			marks[service] = o.marks
		}
	}
	if len(lot) == 0 || r.tx(func(run func(string, ...any) error) error {
		for i := range spans {
			if e := put(run, spans[i].table+" (service, at, uid, device, device_name, service_name, up, down, streams, direct_up, direct_down)",
				`ON CONFLICT (service, at) DO UPDATE SET device_name = excluded.device_name, service_name = excluded.service_name, up = excluded.up, down = excluded.down,
 streams = excluded.streams, direct_up = excluded.direct_up, direct_down = excluded.direct_down`, rows[i]); e != nil {
				return e
			}
		}
		return keepMarks(run, marks)
	}) != nil {
		return // still owed, and written with the next round
	}
	h.Mu.Lock()
	defer h.Mu.Unlock()
	for service, o := range lot {
		for k, b := range o.entries {
			if cur := h.buckets[k]; cur != nil {
				cur.kept = b
			}
		}
		if cur := h.reports[service]; cur != nil && o.marks != nil {
			cur.kept = o.marks
		}
	}
}

// lastNames puts what a service and its device are called when they go on
// everything written down of them. No later row would carry a name that was
// changed since. The caller runs it with the removal, as one change.
func lastNames(run func(string, ...any) error, id string, who holder) error {
	for i := range spans {
		if e := run("UPDATE "+spans[i].table+" SET device_name = ?, service_name = ? WHERE service = ?", who.deviceName, who.service, id); e != nil {
			return e
		}
	}
	return nil
}

// lastDeviceName is lastNames for the services a device had before.
func lastDeviceName(run func(string, ...any) error, d *Device) error {
	for i := range spans {
		if e := run("UPDATE "+spans[i].table+" SET device_name = ? WHERE uid = ? AND device = ?", d.Name, d.User, d.ID); e != nil {
			return e
		}
	}
	return nil
}

// renamed does the same for what is not written down yet. The route is a
// service's, or the one a device had for itself. The caller holds mu.
func (h *Hub) renamed(route string, who holder) {
	for k, b := range h.buckets {
		switch route {
		case k.service:
			b.holder = who
		case b.device:
			b.deviceName = who.deviceName
		}
	}
}

// pruneTraffic removes the rows that are past their time.
func (h *Hub) pruneTraffic(r *round, now time.Time) {
	for i := range spans {
		_ = r.Exec("DELETE FROM "+spans[i].table+" WHERE at < ?", now.Add(-spans[i].keep).Unix())
	}
	_ = r.Exec("DELETE FROM wb_direct WHERE service NOT IN (SELECT id FROM wb_services)")
}

// booked is the holder of a route that carries streams, and whether it is to
// be written down over time: a service, or a route written into the relay's
// own configuration, which belongs to no account and has the number 0. The
// caller holds mu.
func (h *Hub) booked(g *tunnel.Engine, route string) (holder, bool) {
	if s := h.Services[route]; s != nil {
		return h.holds(s), true
	}
	return holder{service: route}, g.ByRoute[route] != nil
}
