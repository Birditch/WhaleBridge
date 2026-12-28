package hub

import (
	"slices"
	"strings"
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// The API of a browser session or an API key: the account, its devices and
// their services.
//
// What a session or an API key may do to them is what cannot let anybody in
// who was not let in before: look, rename, pause, close further, remove. A
// service is registered, and opened further, by its device alone; see
// deviceapi.go.

func (c *hubCall) me() {
	h := c.h
	h.Mu.RLock()
	u := *c.user
	devices, services := 0, 0
	for _, d := range h.Devices {
		if d.User == u.ID {
			devices++
			services += len(d.services)
		}
	}
	used, period := h.Usage[u.ID], h.Period
	now := time.Now()
	spare := h.spare(u.ID, now)
	extraDevs := h.extraDevices(u.ID, now)
	eff := h.effectiveLimits(c.cfg, &u, now)
	h.Mu.RUnlock()
	var keys int
	if h.Store.Row([]any{&keys}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", u.ID) != nil {
		c.fail(errUnavailable)
		return
	}
	v := map[string]any{"id": u.ID, "login": u.Login, "name": u.Name, "avatar": u.Avatar, "admin": c.cfg.admin(&u),
		"limits": limitsView(eff), "plan": planView(c.cfg, &u, now),
		"usage": map[string]any{"devices": devices, "services": services, "keys": keys, "bytes": used, "period": period, "spare": spare, "extraDevices": extraDevs},
		"hub":   c.cfg.Origin, "relay": c.cfg.Relay, "tunnel": c.cfg.Tunnel.Domain}
	if c.key == nil {
		// What is kept of the person is for the person. An API key is a
		// program's, and has no use for it.
		u.origins(v)
	}
	c.json(200, v)
}

func (c *hubCall) listDevices() {
	h := c.h
	g := h.svc.Engine()
	h.Mu.RLock()
	var list []deviceCopy
	for _, d := range h.Devices {
		if d.User == c.user.ID {
			list = append(list, h.copyDevice(g, d))
		}
	}
	h.Mu.RUnlock()
	sortDevices(list)
	views := []any{}
	for i := range list {
		views = append(views, c.profile(&list[i]))
	}
	c.json(200, map[string]any{"devices": views})
}

// profile renders a device for whoever asks about their own. An API key is
// given to scripts and to other programs: where the person's computers are is
// told in the pages, to somebody who signed in, and not to those.
func (c *hubCall) profile(d *deviceCopy) map[string]any {
	v := d.profile(false, true)
	if c.key != nil {
		for _, seen := range []string{"enrolled", "called", "linked"} {
			if at, ok := v[seen].(map[string]any); ok {
				delete(at, "origin")
			}
		}
	}
	return v
}

// device renders one device of the caller.
func (c *hubCall) device(id string, status int) {
	h, g := c.h, c.h.svc.Engine()
	h.Mu.RLock()
	d := h.Devices[id]
	var cp deviceCopy
	if d != nil && d.User == c.user.ID {
		cp = h.copyDevice(g, d)
	} else {
		d = nil
	}
	h.Mu.RUnlock()
	if d == nil {
		c.fail(refusal(404, "not_found", "找不到这台设备。"))
		return
	}
	c.json(status, c.profile(&cp))
}

func (c *hubCall) getDevice() { c.device(c.r.PathValue("id"), 200) }

func (c *hubCall) editDevice() {
	var in struct {
		Name *string `json:"name"`
	}
	if !c.body(&in) {
		return
	}
	if in.Name == nil {
		c.fail(refusal(422, "invalid", "请给出要修改的 name。"))
		return
	}
	if e := c.h.renameDevice(c.user, c.r.PathValue("id"), *in.Name, c.from); e != nil {
		c.fail(e)
		return
	}
	c.device(c.r.PathValue("id"), 200)
}

func (c *hubCall) deleteDevice() {
	if e := c.h.deleteDevice(c.user, c.r.PathValue("id"), c.means(), c.from); e != nil {
		c.fail(e)
		return
	}
	c.h.Brief.Store(nil)
	c.w.WriteHeader(204)
}

// means says what the caller did something to a device with.
func (c *hubCall) means() means {
	if c.key != nil {
		return byKey
	}
	return byConsole
}

// revokeDevice takes the key of a device away and keeps its place.
func (c *hubCall) revokeDevice() {
	if e := c.h.revokeDevice(c.user, c.r.PathValue("id"), c.means(), c.from); e != nil {
		c.fail(e)
		return
	}
	c.h.Brief.Store(nil)
	c.w.WriteHeader(204)
}

func (c *hubCall) listServices() {
	h, g := c.h, c.h.svc.Engine()
	h.Mu.RLock()
	var list []serviceCopy
	for _, s := range h.Services {
		if s.User == c.user.ID {
			list = append(list, h.copyService(g, s))
		}
	}
	h.Mu.RUnlock()
	slices.SortFunc(list, func(a, b serviceCopy) int {
		if d := a.Created.Compare(b.Created); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	views := []any{}
	for i := range list {
		views = append(views, list[i].view(true))
	}
	c.json(200, map[string]any{"services": views})
}

// service renders one service of the caller.
func (c *hubCall) service(id string, status int) {
	h, g := c.h, c.h.svc.Engine()
	h.Mu.RLock()
	s := h.Services[id]
	var cp serviceCopy
	if s != nil && s.User == c.user.ID {
		cp = h.copyService(g, s)
	} else {
		s = nil
	}
	h.Mu.RUnlock()
	if s == nil {
		c.fail(refusal(404, "not_found", "找不到这个服务。"))
		return
	}
	c.json(status, cp.view(true))
}

func (c *hubCall) getService() { c.service(c.r.PathValue("id"), 200) }

func (c *hubCall) editService() {
	var in struct {
		Name   *string   `json:"name"`
		Paused *bool     `json:"paused"`
		Mode   *string   `json:"mode"`
		Allow  *[]string `json:"allow"`
	}
	if !c.body(&in) {
		return
	}
	if in.Name == nil && in.Paused == nil && in.Mode == nil && in.Allow == nil {
		c.fail(refusal(422, "invalid", "请给出要修改的 name、paused、mode 或 allow。"))
		return
	}
	// No device signed this: whatever it changes, it does not open the service
	// further than it is.
	if e := c.h.editService(c.user, c.r.PathValue("id"), "", serviceEdit{name: in.Name, paused: in.Paused, mode: in.Mode, allow: in.Allow}, c.from); e != nil {
		c.fail(e)
		return
	}
	c.h.Brief.Store(nil)
	c.service(c.r.PathValue("id"), 200)
}

func (c *hubCall) deleteService() {
	if e := c.h.deleteService(c.user, c.r.PathValue("id"), "", c.from); e != nil {
		c.fail(e)
		return
	}
	c.h.Brief.Store(nil)
	c.w.WriteHeader(204)
}

func (c *hubCall) readdress() {
	if e := c.h.readdress(c.user, c.r.PathValue("id"), "", c.from); e != nil {
		c.fail(e)
		return
	}
	c.service(c.r.PathValue("id"), 200)
}

// probe runs one end-to-end check of a service: the relay asks the device,
// over a real slot, to connect to where the service leads. No business data
// is sent.
func (h *Hub) probe(uid int64, id string) (tunnel.Probe, *hubError) {
	h.Mu.Lock()
	s := h.Services[id]
	mine := s != nil && s.User == uid
	busy := h.probing[id]
	var why byte
	if mine && !busy {
		h.probing[id] = true
	}
	h.Mu.Unlock()
	switch {
	case !mine:
		return tunnel.Probe{}, refusal(404, "not_found", "找不到这个服务。")
	case busy:
		return tunnel.Probe{}, refusal(409, "conflict", "正在检查，请稍候。")
	}
	defer func() {
		h.Mu.Lock()
		delete(h.probing, id)
		h.Mu.Unlock()
	}()
	why = h.Refusal(id)
	p := tunnel.Probe{State: "fail", At: time.Now().UTC()}
	g := h.svc.Engine()
	var t *tunnel.Tunnel
	if g != nil {
		t = g.Peek(id)
	}
	switch {
	case why == wire.WhyQuota:
		p.Error = "本月的流量额度已经用完"
	case why != 0:
		p.Error = "已暂停"
	case t == nil || !t.Snapshot().Online:
		p.Error = "提供这个服务的设备不在线，或者没有在提供它"
	default:
		p = g.RunSelfTest(t)
	}
	return p, nil
}

func (c *hubCall) probe() {
	p, e := c.h.probe(c.user.ID, c.r.PathValue("id"))
	if e != nil {
		c.fail(e)
		return
	}
	c.json(200, probeView(p))
}

func (c *hubCall) relays() { c.json(200, map[string]any{"relays": c.h.nodes(c.cfg)}) }
