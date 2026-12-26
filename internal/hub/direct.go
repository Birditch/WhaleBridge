package hub

import (
	"database/sql"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
)

// Two computers that are connected directly send nothing through the relay,
// and only they know how much it was. The one that offers the service says so
// with its status call: a count since its process started, and what tells
// that process from the next. The hub adds what is new since the last report
// to the hour and the day it is now. It is the device's word, shown apart from
// what the relay counted, and nobody's quota is touched by it.

// directMark is how far the count of one process has been taken over.
type directMark struct {
	boot     string
	up, down int64
	since    int64 // when that process was first heard of, in Unix seconds
}

// reported is what is remembered of a service's reports.
type reported struct {
	marks []directMark // the process heard of last comes last
	kept  []directMark // what the database is known to hold
}

const (
	// directBoots is how many processes are remembered per service. One that
	// is ending may still speak after the next has begun, and is then not
	// taken for a new one whose whole count is to be added again.
	directBoots = 4
	// directHour is the most that is believed of one service in one hour:
	// ten gigabits a second all through it. A device can say what it likes,
	// and sums over all of them have to stay numbers.
	directHour = 4 << 40
)

// reportDirect takes in a device's report. The caller holds mu.
func (h *Hub) reportDirect(d *Device, r *hubapi.DirectReport, now time.Time) {
	if r == nil || !hubapi.ValidBoot.MatchString(r.Boot) || len(r.Services) > hubapi.DirectMost {
		return
	}
	for _, b := range r.Services {
		// Of its own services a device may speak, and of no other's.
		if s := h.Services[b.ID]; s != nil && s.Device == d.ID {
			h.bookDirect(s, r.Boot, b, now)
		}
	}
}

// bookDirect adds what is new in a count to the traffic of the service. The
// caller holds mu.
func (h *Hub) bookDirect(s *Service, boot string, b hubapi.DirectBytes, now time.Time) {
	b.Up, b.Down = max(0, b.Up), max(0, b.Down)
	r := h.reports[s.ID]
	if r == nil {
		r = &reported{}
		h.reports[s.ID] = r
	}
	i := slices.IndexFunc(r.marks, func(m directMark) bool { return m.boot == boot })
	mark := directMark{boot: boot, since: now.Unix()}
	if i >= 0 {
		mark = r.marks[i]
	}
	// A count only grows. One that is smaller is an older report that took
	// longer on its way, and has been counted already.
	gain := moved{directUp: max(0, b.Up-mark.up), directDown: max(0, b.Down-mark.down)}
	if gain == (moved{}) {
		return
	}
	mark.up, mark.down = max(mark.up, b.Up), max(mark.down, b.Down)
	if i >= 0 {
		r.marks[i] = mark
	} else if r.marks = append(r.marks, mark); len(r.marks) > directBoots {
		r.marks = slices.Delete(r.marks, 0, len(r.marks)-directBoots)
	}
	if hour := h.buckets[stretchKey{0, s.ID, spans[0].start(now).Unix()}]; hour != nil {
		gain.directUp, gain.directDown = min(gain.directUp, directHour-hour.directUp), min(gain.directDown, directHour-hour.directDown)
	} else {
		gain.directUp, gain.directDown = min(gain.directUp, directHour), min(gain.directDown, directHour)
	}
	h.book(s.ID, h.holds(s), gain, now)
}

// restoreReports reads back how far each process has been counted.
func (h *Hub) restoreReports() error {
	return h.Store.rows(func(r *sql.Rows) error {
		var service string
		var m directMark
		if e := r.Scan(&service, &m.boot, &m.up, &m.down, &m.since); e != nil {
			return e
		}
		if h.Services[service] == nil {
			return nil
		}
		if h.reports[service] == nil {
			h.reports[service] = &reported{}
		}
		h.reports[service].marks = append(h.reports[service].marks, m)
		h.reports[service].kept = slices.Clone(h.reports[service].marks)
		return nil
	}, "SELECT service, boot, up, down, since FROM wb_direct ORDER BY since, boot")
}

// keepMarks writes down how far the reports of some services have been counted.
func keepMarks(run func(string, ...any) error, marks map[string][]directMark) error {
	if len(marks) == 0 {
		return nil
	}
	services, rows := []any{}, [][]any{}
	for service, list := range marks {
		services = append(services, service)
		for _, m := range list {
			rows = append(rows, []any{service, m.boot, m.up, m.down, m.since})
		}
	}
	if e := run("DELETE FROM wb_direct WHERE service IN (?"+strings.Repeat(", ?", len(services)-1)+")", services...); e != nil {
		return e
	}
	return put(run, "wb_direct (service, boot, up, down, since)", "", rows)
}
