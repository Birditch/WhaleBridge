package hub

import (
	"database/sql"
	"encoding/json"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
)

// What is known of a computer beyond its enrolment, for tracing a problem on
// it: what it said of itself, see hubapi.Facts, and what the hub saw when it
// came, which is the address and the time. The first thing it said is kept
// beside the latest and never changed: what it was when it first signed in is
// often what the problem began with.

// sighting is when and from where a computer was seen, a zero time for never.
type sighting struct {
	at   int64 // Unix seconds
	from string
}

// known is what is written down of one computer.
type known struct {
	first, latest     hubapi.Facts
	firstAt, latestAt int64
	enrolled          sighting // when it took the place it has
	called            sighting // the last time it asked how it stands
	linked            sighting // the last time it connected to the relay
}

// acquaintance is that and what the database holds of it.
type acquaintance struct {
	known
	kept known
}

// told takes in what a computer says of itself. merge lays it over what was
// known, for a computer that is the same as before.
func (k *known) told(f hubapi.Facts, merge bool, now time.Time) {
	f = f.Clean()
	if merge {
		f = f.Over(k.latest)
	}
	k.latest, k.latestAt = f, now.Unix()
	if f == (hubapi.Facts{}) {
		k.latestAt = 0
	} else if k.firstAt == 0 {
		k.first, k.firstAt = k.latest, k.latestAt
	}
}

// acquainted is the record of a device, made when there is none. The caller
// holds mu for writing.
func (h *Hub) acquainted(device string) *acquaintance {
	a := h.known[device]
	if a == nil {
		a = &acquaintance{}
		h.known[device] = a
	}
	return a
}

// A record is always written down whole, see put.
const (
	factsInto = "wb_facts (device, uid, first, first_at, latest, latest_at, enrolled_at, enrolled_from, called_at, called_from, linked_at, linked_from)"
	factsThen = `ON CONFLICT (device) DO UPDATE SET uid = excluded.uid, first = excluded.first, first_at = excluded.first_at, latest = excluded.latest, latest_at = excluded.latest_at,
 enrolled_at = excluded.enrolled_at, enrolled_from = excluded.enrolled_from, called_at = excluded.called_at, called_from = excluded.called_from, linked_at = excluded.linked_at, linked_from = excluded.linked_from`
)

func (k *known) values(device string, uid int64) []any {
	text := func(f hubapi.Facts, at int64) string {
		if at == 0 {
			return ""
		}
		raw, _ := json.Marshal(f) // plain values: there is nothing in it that could fail
		return string(raw)
	}
	return []any{device, uid, text(k.first, k.firstAt), k.firstAt, text(k.latest, k.latestAt), k.latestAt, k.enrolled.at, k.enrolled.from, k.called.at, k.called.from, k.linked.at, k.linked.from}
}

func (h *Hub) restoreKnown() error {
	return h.Store.rows(func(r *sql.Rows) error {
		var device, first, latest string
		var k known
		if e := r.Scan(&device, &first, &k.firstAt, &latest, &k.latestAt, &k.enrolled.at, &k.enrolled.from, &k.called.at, &k.called.from, &k.linked.at, &k.linked.from); e != nil {
			return e
		}
		if h.Devices[device] == nil {
			return nil // removed by a program that did not know of this table
		}
		// What cannot be read says nothing, and is no reason not to start.
		_, _ = json.Unmarshal([]byte(first), &k.first), json.Unmarshal([]byte(latest), &k.latest)
		h.known[device] = &acquaintance{known: k, kept: k}
		return nil
	}, "SELECT device, first, first_at, latest, latest_at, enrolled_at, enrolled_from, called_at, called_from, linked_at, linked_from FROM wb_facts")
}

// keepFacts writes down what changed since the last round. A record that could
// not be written is still different from what is kept, and is written with the
// next. The caller holds booking.
func (h *Hub) keepFacts(r *round) {
	type due struct {
		uid int64
		known
	}
	list := map[string]due{}
	h.Mu.RLock()
	for id, a := range h.known {
		if d := h.Devices[id]; d != nil && a.known != a.kept {
			list[id] = due{d.User, a.known}
		}
	}
	h.Mu.RUnlock()
	keepRows(h, r, factsInto, factsThen, list, func(id string, k due) []any { return k.values(id, k.uid) },
		func(id string, k due) {
			if a := h.known[id]; a != nil {
				a.kept = k.known
			}
		})
}

// heard takes in what a device says of itself with its status call, and notes
// that it called and from where.
func (h *Hub) heard(device string, in hubapi.StatusReport, from string, now time.Time) {
	h.Mu.Lock()
	defer h.Mu.Unlock()
	d := h.Devices[device]
	if d == nil {
		return
	}
	a := h.acquainted(device)
	h.moved(d, a.called.from, a.linked.from, from)
	a.called = sighting{now.Unix(), from}
	if in.Facts != nil {
		a.told(*in.Facts, true, now)
	}
	h.reportDirect(d, in.Direct, now)
}

// factsView is what a computer said of itself, with when; nil when it never
// has.
func factsView(f hubapi.Facts, at int64) any {
	if at == 0 {
		return nil
	}
	return struct {
		hubapi.Facts
		At any `json:"at"`
	}{f, tunnel.Stamp(time.Unix(at, 0))}
}

func (g sighting) view() any {
	if g.at == 0 {
		return nil
	}
	return map[string]any{"at": tunnel.Stamp(time.Unix(g.at, 0)), "origin": g.from}
}

// profile renders a device with what is known of its computer: for its owner,
// and for whoever runs the hub. Other devices of the account are shown view
// and no more.
func (d *deviceCopy) profile(withOwner, withAddresses bool) map[string]any {
	v := d.view(withOwner, withAddresses)
	v["facts"], v["first"] = factsView(d.known.latest, d.known.latestAt), factsView(d.known.first, d.known.firstAt)
	v["enrolled"], v["called"], v["linked"] = d.known.enrolled.view(), d.known.called.view(), d.known.linked.view()
	return v
}
