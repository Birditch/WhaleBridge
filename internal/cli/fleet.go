package cli

import (
	"crypto/tls"
	"slices"
	"sync"

	"whalebridge/internal/tunnel"

	"whalebridge/internal/platform"
)

// A fleet is everything a signed-in computer keeps connected to the relay:
// one engine on the route that says the device is there, and one for every
// service it offers. Each service has an engine of its own so that adding,
// changing, pausing or removing one leaves the connections of the others
// alone. All of them use the same certificate and resume each other's TLS
// sessions.

type serving struct {
	g    *tunnel.Engine
	spec localService // what the engine was started with
	pool int
}

type fleet struct {
	m       *machine
	secure  *tls.Config
	relay   string // the relay address the engines were started with
	journal *tunnel.Journal
	beacon  *tunnel.Engine
	served  map[string]*serving
	failed  map[string]string // why a service could not be started, as last said
}

// newFleet connects the device itself. What it offers follows with apply.
func newFleet(m *machine, j *tunnel.Journal) (*fleet, error) {
	secure, e := m.secure()
	if e != nil {
		return nil, e
	}
	cfg, e := m.settingsFor(secure, "device", tunnel.Route{Name: m.state.Device.ID}, 1)
	if e != nil {
		return nil, e
	}
	f := &fleet{m: m, secure: secure, relay: m.state.Relay, journal: j, served: map[string]*serving{}, failed: map[string]string{}}
	f.beacon = f.launch(cfg)
	return f, nil
}

func (f *fleet) launch(cfg *tunnel.Settings) *tunnel.Engine {
	g := tunnel.NewEngine(cfg)
	g.Log = f.journal
	g.Start()
	return g
}

func label(v localService) string {
	if v.Name != "" {
		return platform.Plain(v.Name)
	}
	return v.ID
}

// apply makes the engines match what the computer is to offer now: a service
// with a target that the hub has not halted is served, and nothing else is.
// It returns a line for the log about each thing it did.
func (f *fleet) apply(want []localService, halted map[string]bool) (notes []string) {
	keep := map[string]bool{}
	for _, v := range want {
		if v.Target == "" || halted[v.ID] {
			continue
		}
		keep[v.ID] = true
		pool := f.m.poolFor(v)
		if now := f.served[v.ID]; now != nil {
			if now.spec.Target == v.Target && now.spec.LAN == v.LAN && now.pool == pool {
				now.spec = v
				continue
			}
			now.g.Stop(false)
			delete(f.served, v.ID)
		}
		cfg, e := f.m.settingsFor(f.secure, "device", tunnel.Route{Name: v.ID, Target: v.Target, Scope: v.scope()}, pool)
		if e != nil {
			if said := e.Error(); f.failed[v.ID] != said {
				f.failed[v.ID] = said
				notes = append(notes, "服务 "+label(v)+" 没能接出："+said)
			}
			continue
		}
		delete(f.failed, v.ID)
		f.served[v.ID] = &serving{g: f.launch(cfg), spec: v, pool: pool}
		notes = append(notes, "接出服务 "+label(v)+" → "+v.Target)
	}
	for _, id := range slices.Sorted(func(yield func(string) bool) {
		for id := range f.served {
			if !keep[id] && !yield(id) {
				return
			}
		}
	}) {
		s := f.served[id]
		s.g.Stop(false)
		delete(f.served, id)
		notes = append(notes, "不再接出服务 "+label(s.spec))
	}
	for id := range f.failed {
		if !keep[id] {
			delete(f.failed, id)
		}
	}
	return notes
}

// active counts the streams under way through this computer.
func (f *fleet) active() (n int) {
	if f == nil {
		return 0
	}
	for _, s := range f.served {
		n += s.g.Active()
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

// online reports whether the relay has this device.
func (f *fleet) online() bool { return f != nil && registered(f.beacon) }

// lagging names the services whose engine the relay does not have.
func (f *fleet) lagging() (ids []string) {
	if f == nil {
		return nil
	}
	for id, s := range f.served {
		if !registered(s.g) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// close ends every engine. Streams under way get a moment to finish.
func (f *fleet) close() {
	if f == nil {
		return
	}
	var wg sync.WaitGroup
	for _, s := range f.served {
		wg.Go(func() { s.g.Stop(true) })
	}
	wg.Go(func() { f.beacon.Stop(true) })
	wg.Wait()
	f.served = map[string]*serving{}
}
