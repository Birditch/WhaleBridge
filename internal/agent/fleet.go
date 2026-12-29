package agent

import (
	"crypto/tls"
	"slices"
	"sync"

	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
)

// A fleet is everything a signed-in computer keeps connected to the relay:
// one engine on the route that says the device is there, and one for every
// service it offers. Each service has an engine of its own so that adding,
// changing, pausing or removing one leaves the connections of the others
// alone. All of them use the same certificate and resume each other's TLS
// sessions.

type Serving struct {
	Engine *tunnel.Engine
	spec   LocalService // what the engine was started with
	pool   int
}

type Fleet struct {
	Machine *Machine
	Secure  *tls.Config
	Relay   string // the relay address the engines were started with
	Journal *logs.Journal
	Beacon  *tunnel.Engine
	Served  map[string]*Serving
	Failed  map[string]string // why a service could not be started, as last said
	Carried *Carried          // what went over direct connections; the service's own, which outlives a fleet
}

// NewFleet connects the device itself. What it offers follows with apply.
func NewFleet(m *Machine, j *logs.Journal) (*Fleet, error) {
	secure, e := m.Secure()
	if e != nil {
		return nil, e
	}
	cfg, e := m.SettingsFor(secure, "device", tunnel.Route{Name: m.State.Device.ID}, 1)
	if e != nil {
		return nil, e
	}
	f := &Fleet{Machine: m, Secure: secure, Relay: m.State.Relay, Journal: j, Served: map[string]*Serving{}, Failed: map[string]string{}, Carried: NewCarried()}
	f.Beacon = f.launch(cfg)
	return f, nil
}

func (f *Fleet) launch(cfg *tunnel.Settings) *tunnel.Engine {
	g := tunnel.NewEngine(cfg)
	g.Log = f.Journal
	g.Start()
	return g
}

func label(v LocalService) string {
	if v.Name != "" {
		return platform.Plain(v.Name)
	}
	return v.ID
}

// Apply makes the engines match what the computer is to offer now: a service
// with a target that the hub has not halted is served, and nothing else is.
// It returns a line for the log about each thing it did.
func (f *Fleet) Apply(want []LocalService, halted map[string]bool) (notes []string) {
	keep := map[string]bool{}
	for _, v := range want {
		if v.Target == "" || halted[v.ID] {
			continue
		}
		keep[v.ID] = true
		pool := f.Machine.poolFor(v)
		if now := f.Served[v.ID]; now != nil {
			if now.spec.Target == v.Target && now.spec.LAN == v.LAN && now.pool == pool && now.spec.Carries() == v.Carries() {
				now.spec = v
				continue
			}
			now.Engine.Stop(false)
			f.Carried.ended(v.ID, now.Engine)
			delete(f.Served, v.ID)
		}
		cfg, e := f.Machine.SettingsFor(f.Secure, "device", tunnel.Route{Name: v.ID, Target: v.Target, Scope: v.Scope(), Proto: v.Carries()}, pool)
		if e != nil {
			if said := e.Error(); f.Failed[v.ID] != said {
				f.Failed[v.ID] = said
				notes = append(notes, "服务 "+label(v)+" 没能接出："+said)
			}
			continue
		}
		delete(f.Failed, v.ID)
		f.Served[v.ID] = &Serving{Engine: f.launch(cfg), spec: v, pool: pool}
		notes = append(notes, "接出服务 "+label(v)+" → "+v.Target)
	}
	for _, id := range slices.Sorted(func(yield func(string) bool) {
		for id := range f.Served {
			if !keep[id] && !yield(id) {
				return
			}
		}
	}) {
		s := f.Served[id]
		s.Engine.Stop(false)
		f.Carried.ended(id, s.Engine)
		delete(f.Served, id)
		notes = append(notes, "不再接出服务 "+label(s.spec))
	}
	for id := range f.Failed {
		if !keep[id] {
			delete(f.Failed, id)
		}
	}
	return notes
}

// active counts the streams under way through this computer.
func (f *Fleet) active() (n int) {
	if f == nil {
		return 0
	}
	for _, s := range f.Served {
		n += s.Engine.Active()
	}
	return n
}

func registered(g *tunnel.Engine) bool {
	for _, t := range g.Tunnels() {
		if t.Snapshot().Online {
			return true
		}
	}
	return false
}

// Online reports whether the relay has this device.
func (f *Fleet) Online() bool { return f != nil && registered(f.Beacon) }

// Lagging names the services whose engine the relay does not have.
func (f *Fleet) Lagging() (ids []string) {
	if f == nil {
		return nil
	}
	for id, s := range f.Served {
		if !registered(s.Engine) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Dry reports whether a service the relay has is left without a single
// connection ready there. A busy one may be for a moment; one that stays so
// cannot make new connections.
func (f *Fleet) Dry() bool {
	if f == nil {
		return false
	}
	for _, s := range f.Served {
		for _, t := range s.Engine.Tunnels() {
			if st := t.Snapshot(); st.Online && st.Spare == 0 {
				return true
			}
		}
	}
	return false
}

// Close ends every engine. Streams under way get a moment to finish.
func (f *Fleet) Close() {
	if f == nil {
		return
	}
	var wg sync.WaitGroup
	for _, s := range f.Served {
		wg.Go(func() { s.Engine.Stop(true) })
	}
	wg.Go(func() { f.Beacon.Stop(true) })
	wg.Wait()
	for id, s := range f.Served {
		f.Carried.ended(id, s.Engine)
	}
	f.Served = map[string]*Serving{}
}
