package hub

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

const badDeviceName = "设备的名字需要 1–48 个字符，不能包含 /、换行、不可见或改变文字方向的字符。"

// DeviceName validates what a device is called. A slash is kept out because
// the command line writes a service of another device as device/service.
func DeviceName(s string) (string, bool) {
	s, ok := hubapi.CleanName(s, 48)
	return s, ok && !strings.Contains(s, "/")
}

// owned returns one of the account's devices, by id or by its name. The
// caller holds mu.
func (h *Hub) owned(uid int64, ref string) *Device {
	if d := h.Devices[ref]; d != nil && d.User == uid {
		return d
	}
	for _, d := range h.Devices {
		if d.User == uid && d.Name == ref {
			return d
		}
	}
	return nil
}

// count is how many devices an account has. The caller holds mu.
func (h *Hub) count(uid int64) (n int) {
	for _, d := range h.Devices {
		if d.User == uid {
			n++
		}
	}
	return n
}

// room is how many services the relay can still hold. Out of the relay's
// connection limit every service needs its base pool of idle slots, and as
// much again for the slots that are carrying a stream while the device tops
// the pool up.
func (h *Hub) room() int {
	g := h.svc.Engine()
	if g == nil {
		return 0
	}
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	return g.Limit/(2*max(g.Pool, 1)) - len(g.ByRoute) - len(h.Services)
}

// enrolAsk is what a machine asks for when it enrols.
type enrolAsk struct {
	name, csr         string
	platform, version string
	facts             hubapi.Facts // what it says of itself
	resume            string       // the device this machine was before its key was taken away
	replace           bool         // take the place of the device that has the name
	unique            bool         // take a free name when this one belongs to another device
	// Set for a sign-in somebody approved in the browser, which is for one
	// outcome only: place is the device they agreed to hand over, and without
	// one the machine never takes a place that exists.
	approved bool
	place    string
}

// enrol registers one machine as a device of the account and signs its key.
func (h *Hub) enrol(u *hubUser, ask enrolAsk, origin string) (*Device, []byte, *hubError) {
	name, ok := DeviceName(ask.name)
	if !ok {
		return nil, nil, refusal(422, "invalid", badDeviceName)
	}
	// Before anything is created: a request that cannot be signed must not
	// leave a device behind.
	pub, bad := requested(ask.csr)
	if bad != nil {
		return nil, nil, refusal(422, "invalid", bad.Error())
	}
	if !validPlatform.MatchString(ask.platform) {
		ask.platform = ""
	}
	if version.Base(ask.version) == "" {
		ask.version = ""
	}
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	// Which place the machine takes: one that exists, or a new one.
	h.Mu.RLock()
	var d *Device
	switch {
	case ask.place != "":
		if d = h.Devices[ask.place]; d != nil && d.User != u.ID {
			d = nil
		}
	case ask.approved:
		if ask.unique {
			name = h.numbered(name, func(n string) bool { return h.owned(u.ID, n) == nil })
		}
	default:
		if back := h.Devices[ask.resume]; ask.resume != "" && back != nil && back.User == u.ID && back.Fingerprint == "" {
			d = back
		} else if d = h.owned(u.ID, name); d != nil && d.Fingerprint != "" && !ask.replace && ask.unique {
			name = h.numbered(name, func(n string) bool { o := h.owned(u.ID, n); return o == nil || o.Fingerprint == "" })
			d = h.owned(u.ID, name)
		}
	}
	taken := d == nil && h.owned(u.ID, name) != nil
	held := d != nil && d.Fingerprint != ""
	n := h.count(u.ID)
	limit := h.effectiveLimits(h.Cfg.Load(), u, time.Now()).Devices
	h.Mu.RUnlock()
	switch {
	case ask.place != "" && d == nil:
		return nil, nil, refusal(404, "not_found", "你批准时的那台设备刚刚被移除了。请重新运行 whale login。")
	case ask.place != "" && held && !ask.replace:
		// It was empty when the person agreed to fill it. Pushing out the
		// machine that has since taken it is not what they agreed to.
		return nil, nil, refusal(409, "conflict", "这个位置刚刚被另一台设备占用了。请重新运行 whale login。")
	case taken:
		// It appeared after the person agreed to a new place. What it offers
		// is not part of what they agreed to.
		return nil, nil, refusal(409, "conflict", "这个名字刚刚被你账号里的另一台设备占用了。请重新运行 whale login。")
	case held && !ask.replace:
		return nil, nil, refusal(409, "conflict", "这个名字已经登记了一台设备。如果就是这一台（重装或恢复），请加 --replace，原来的登记立即失效；如果是另一台，请换个名字。")
	case d == nil && n >= limit:
		return nil, nil, refusal(409, "quota", fmt.Sprintf("每个账号最多 %d 台设备，请先移除不用的。", limit))
	}
	now := time.Now().UTC().Truncate(time.Second)
	fresh := d == nil
	id := randomID("d-", 12)
	if !fresh {
		id = d.ID
	}
	cert, fingerprint, expires, e := h.Certify(pub, id)
	if e != nil {
		return nil, nil, errUnavailable
	}
	expires = expires.Truncate(time.Second)
	if fresh {
		d = &Device{ID: id, User: u.ID, Name: name, Created: now}
	}
	// What it says of itself is what this machine is, even where another one
	// had the place: nothing of that one is mixed in. The first word stays.
	var k known
	h.Mu.RLock()
	if a := h.known[id]; a != nil {
		k = a.known
	}
	h.Mu.RUnlock()
	k.enrolled = sighting{now.Unix(), origin}
	k.told(ask.facts, false, now)
	if h.Store.tx(func(run func(string, ...any) error) error {
		var e error
		if fresh {
			e = run("INSERT INTO wb_devices (id, uid, name, fingerprint, created, expires, seen, platform, version) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)",
				d.ID, d.User, d.Name, fingerprint, now.Unix(), expires.Unix(), ask.platform, ask.version)
		} else {
			e = run("UPDATE wb_devices SET fingerprint = ?, expires = ?, platform = ?, version = ? WHERE id = ?", fingerprint, expires.Unix(), ask.platform, ask.version, d.ID)
		}
		if e != nil {
			return e
		}
		return put(run, factsInto, factsThen, [][]any{k.values(d.ID, d.User)})
	}) != nil {
		return nil, nil, errUnavailable
	}
	h.Mu.Lock()
	ran := d.Version
	d.Fingerprint, d.Expires, d.Platform, d.Version = fingerprint, expires, ask.platform, ask.version
	h.Devices[d.ID] = d
	h.known[d.ID] = &acquaintance{known: k, kept: k}
	h.Mu.Unlock()
	switch {
	case held:
		h.happened(d, saidReplaced, origin)
	case fresh:
		h.happened(d, saidNew, origin)
	default:
		h.happened(d, saidBack, origin)
	}
	if held {
		// The machine that had the place is out: its key is no longer the
		// device's, and what it has connected is closed now. That it goes
		// offline comes of what was noted above, and is noted after it.
		h.cut(func(_, identity string) bool { return identity == d.ID })
		h.Audit(u.ID, "device.replace", d.ID, d.Name, origin)
	}
	if ran != "" && ask.version != "" && ran != ask.version {
		h.happened(d, saidVersion(ran, ask.version), origin)
	}
	h.Audit(u.ID, "device.enrol", d.ID, d.Name, origin)
	return d, cert, nil
}

// mine finds a device of the account for a change. The caller holds wmu.
func (h *Hub) mine(u *hubUser, id string) (*Device, *hubError) {
	h.Mu.RLock()
	d := h.Devices[id]
	h.Mu.RUnlock()
	if d == nil || d.User != u.ID {
		return nil, refusal(404, "not_found", "找不到这台设备。")
	}
	return d, nil
}

func (h *Hub) renameDevice(u *hubUser, id, name, origin string) *hubError {
	clean, ok := DeviceName(name)
	if !ok {
		return refusal(422, "invalid", badDeviceName)
	}
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	d, e := h.mine(u, id)
	if e != nil {
		return e
	}
	h.Mu.RLock()
	other := h.owned(u.ID, clean)
	h.Mu.RUnlock()
	if other != nil && other != d && other.Name == clean {
		return refusal(409, "conflict", "你已经有一台同名的设备。")
	}
	if h.Store.Exec("UPDATE wb_devices SET name = ? WHERE id = ?", clean, id) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	d.Name = clean
	h.Mu.Unlock()
	h.Audit(u.ID, "device.rename", id, clean, origin)
	return nil
}

// revokeDevice takes a device's key away. The machine that held it is out at
// once. The place stays, with the services and their addresses, for the
// machine that is enrolled in its stead. how is for the events of the device.
func (h *Hub) revokeDevice(u *hubUser, id string, how means, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	d, e := h.mine(u, id)
	if e != nil {
		return e
	}
	if h.Store.Exec("UPDATE wb_devices SET fingerprint = '' WHERE id = ?", id) != nil {
		return errUnavailable
	}
	h.happened(d, saidRevoked(how), origin)
	h.Mu.Lock()
	d.Fingerprint = ""
	h.Mu.Unlock()
	h.cut(func(_, identity string) bool { return identity == id })
	h.Audit(u.ID, "device.revoke", id, d.Name, origin)
	return nil
}

// deleteDevice removes a device for good, with everything it offers. how is as
// for revokeDevice.
func (h *Hub) deleteDevice(u *hubUser, id string, how means, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	d, e := h.mine(u, id)
	if e != nil {
		return e
	}
	// It leaves every list it is in, stored and in memory alike. A list that
	// runs empty would let every device of the account in, so it keeps the
	// service's own device instead: nobody else.
	lists := map[*Service][]string{}
	h.Mu.RLock()
	for _, s := range h.Services {
		if s.Device == id || !slices.Contains(s.Allow, id) {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(s.Allow), func(a string) bool { return a == id })
		if len(left) == 0 {
			left = []string{s.Device}
		}
		lists[s] = left
	}
	gone := map[string]holder{}
	for _, s := range d.services {
		gone[s.ID] = h.holds(s)
	}
	h.Mu.RUnlock()
	if h.Store.tx(func(run func(string, ...any) error) error {
		for s, left := range lists {
			if e := run("UPDATE wb_services SET allow = ? WHERE id = ?", strings.Join(left, ","), s.ID); e != nil {
				return e
			}
		}
		for service, who := range gone {
			if e := lastNames(run, service, who); e != nil {
				return e
			}
		}
		if e := lastDeviceName(run, d); e != nil {
			return e
		}
		if e := run("DELETE FROM wb_services WHERE device = ?", id); e != nil {
			return e
		}
		if e := run("DELETE FROM wb_facts WHERE device = ?", id); e != nil {
			return e
		}
		return run("DELETE FROM wb_devices WHERE id = ?", id)
	}) != nil {
		return errUnavailable
	}
	h.happened(d, saidRemoved(how), origin)
	h.Mu.Lock()
	gone[id] = holder{uid: u.ID, device: id, deviceName: d.Name}
	delete(h.Devices, id)
	delete(h.known, id)
	for _, s := range d.services {
		h.unlist(s)
	}
	for s, left := range lists {
		s.Allow = left
	}
	h.Mu.Unlock()
	// The register no longer knows the device, so nothing new gets in. What
	// is connected is closed now.
	h.cut(func(route, identity string) bool { _, ok := gone[route]; return ok || identity == id })
	for route, who := range gone {
		var t *tunnel.Tunnel
		if g := h.svc.Engine(); g != nil {
			t = g.Forget(route)
		}
		h.retire(who, route, t)
	}
	h.Audit(u.ID, "device.delete", id, d.Name, origin)
	return nil
}

// unlist takes a service out of the maps. The caller holds mu.
func (h *Hub) unlist(s *Service) {
	delete(h.Services, s.ID)
	if s.Link != "" {
		delete(h.links, s.Link)
	}
	if s.Host != "" {
		delete(h.hosts, s.Host)
	}
}

// disable switches an account off or on again. Off takes its sessions away
// and closes everything it has connected.
func (h *Hub) disable(admin *hubUser, uid int64, off bool, origin string) (*hubUser, *hubError) {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	h.Mu.RLock()
	u := h.Users[uid]
	h.Mu.RUnlock()
	if u == nil {
		return nil, refusal(404, "not_found", "找不到这个用户。")
	}
	if off && uid == admin.ID {
		return nil, refusal(409, "conflict", "不能停用自己的账号。")
	}
	if off && h.Cfg.Load().admin(u) {
		return nil, refusal(409, "conflict", "不能停用管理员账号。")
	}
	flag := 0
	if off {
		flag = 1
	}
	if h.Store.tx(func(run func(string, ...any) error) error {
		if e := run("UPDATE wb_users SET disabled = ? WHERE id = ?", flag, uid); e != nil {
			return e
		}
		if off {
			return run("DELETE FROM wb_sessions WHERE uid = ?", uid)
		}
		return nil
	}) != nil {
		return nil, errUnavailable
	}
	h.Mu.Lock()
	u.Disabled = off
	routes := map[string]bool{}
	for _, d := range h.Devices {
		if d.User == uid {
			routes[d.ID] = true
			for _, s := range d.services {
				routes[s.ID] = true
			}
		}
	}
	h.Mu.Unlock()
	if off {
		h.unpassUser(uid)
		h.cut(func(route, _ string) bool { return routes[route] })
		h.Audit(admin.ID, "user.disable", strconv.FormatInt(uid, 10), u.Login, origin)
	} else {
		h.Audit(admin.ID, "user.enable", strconv.FormatInt(uid, 10), u.Login, origin)
	}
	return u, nil
}

// numbered returns the name, or the first of name-2, name-3 and so on that is
// free. The caller holds mu.
func (h *Hub) numbered(name string, free func(string) bool) string {
	if free(name) {
		return name
	}
	base := name
	if r := []rune(base); len(r) > 44 {
		base = strings.TrimSpace(string(r[:44]))
	}
	for i := 2; i < 1000; i++ {
		if next := base + "-" + strconv.Itoa(i); free(next) {
			return next
		}
	}
	return name
}
