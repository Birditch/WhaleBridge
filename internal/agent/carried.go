package agent

import (
	"slices"
	"strings"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
)

// Carried counts what the services of this computer moved on direct
// connections since the process started. The relay cannot see that, so the
// hub is told, see hubapi.DirectReport. The engines count, and an engine is
// replaced whenever something about its service changes; what one counted is
// kept here when it ends.
type Carried struct {
	boot string
	past map[string]hubapi.DirectBytes // by engines that have ended
	told map[string]hubapi.DirectBytes // what the hub has last been told
}

func NewCarried() *Carried {
	return &Carried{boot: hubapi.Token(16), past: map[string]hubapi.DirectBytes{}, told: map[string]hubapi.DirectBytes{}}
}

// plus is a count with what an engine has carried directly added to it.
func plus(b hubapi.DirectBytes, id string, g *tunnel.Engine) hubapi.DirectBytes {
	b.ID = id
	for _, t := range g.Tunnels() {
		st := t.Snapshot()
		b.Up, b.Down = b.Up+st.DirectUp, b.Down+st.DirectDown
	}
	return b
}

// ended takes over the count of an engine that has stopped.
func (c *Carried) ended(id string, g *tunnel.Engine) { c.past[id] = plus(c.past[id], id, g) }

// Report is what the hub is told now, nil when no service has carried
// anything directly. f is what is running, which may be nothing.
func (c *Carried) Report(f *Fleet) *hubapi.DirectReport {
	r := &hubapi.DirectReport{Boot: c.boot}
	seen := map[string]bool{}
	add := func(b hubapi.DirectBytes) {
		if seen[b.ID] = true; b.Up+b.Down > 0 && len(r.Services) < hubapi.DirectMost {
			r.Services = append(r.Services, b)
		}
	}
	if f != nil {
		for id, s := range f.Served {
			add(plus(c.past[id], id, s.Engine))
		}
	}
	for id, b := range c.past {
		if !seen[id] {
			add(b)
		}
	}
	if len(r.Services) == 0 {
		return nil
	}
	slices.SortFunc(r.Services, func(a, b hubapi.DirectBytes) int { return strings.Compare(a.ID, b.ID) })
	return r
}

// heard notes that the hub has answered a report.
func (c *Carried) heard(r *hubapi.DirectReport) {
	if r != nil {
		for _, b := range r.Services {
			c.told[b.ID] = b
		}
	}
}

// news reports whether a report says anything the hub has not been told.
func (c *Carried) news(r *hubapi.DirectReport) bool {
	return r != nil && slices.ContainsFunc(r.Services, func(b hubapi.DirectBytes) bool { return c.told[b.ID] != b })
}
