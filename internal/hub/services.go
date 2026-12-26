package hub

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/tunnel"
)

// A service is one thing a device offers: a name, what travels inside, and
// who may reach it. The device says where it leads, and keeps that to itself.
//
// Who may reach it is one of four things.
//
//	private  devices of the same account, with their own certificates, through
//	         "whale connect". Nothing of it has an address on the internet.
//	login    a browser signed in to the hub as the owner. For web services.
//	link     whoever holds its address, which carries its own secret. For
//	         WebSocket applications that authenticate their peer themselves.
//	public   anyone. For web services. The address is a name, not a secret.
//
// A service starts private. Only the device that offers it can open it
// further: the hub takes that from a request the device signed and from
// nowhere else, not from the web console and not from an API key.

var validService = regexp.MustCompile(`^[a-z](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

const badServiceName = "服务的名字需要 1–32 个字符：小写字母开头，只用小写字母、数字和连字符，不以连字符结尾。"

// protocols are what a service may carry, as far as the hub needs to tell
// them apart: it passes tcp and udp on untouched, and can give http and ws an
// address.
var protocols = []string{"tcp", "udp", "http", "ws"}

// exposure orders the ways a service can be reached from closed to open.
func exposure(mode string) int {
	return slices.Index([]string{"private", "login", "link", "public"}, mode)
}

// offers reports whether this hub can give a service of that kind that way of
// being reached, and says what stands in the way.
func (s *hubSettings) offers(proto, mode string) *hubError {
	switch {
	case !slices.Contains(protocols, proto):
		return refusal(422, "invalid", "proto 请填 tcp、udp、http 或 ws。")
	case exposure(mode) < 0:
		return refusal(422, "invalid", "mode 请填 private、login、link 或 public。")
	case mode == "private":
		return nil
	case proto == "tcp":
		return refusal(422, "unsupported", "TCP 服务目前只能用 private 方式访问：同一账号的其他设备用 whale connect 连接。对外的 TCP 地址还没有实现。")
	case proto == "udp":
		return refusal(422, "unsupported", "UDP 服务只能用 private 方式访问：同一账号的其他设备用 whale connect 连接。")
	case proto == "ws" && mode == "link":
		return nil
	case proto == "ws":
		return refusal(422, "unsupported", "WebSocket 服务可以用 private 或 link 方式访问。要给它一个能在浏览器里打开的域名地址，请把它登记成 http 服务。")
	case mode == "link":
		return refusal(422, "unsupported", "网页服务没有 link 方式：用 login（只有你自己能打开，要先登录）或 public（任何人都能打开）。")
	case s.Tunnel.Domain == "":
		return refusal(422, "unsupported", "当前门户暂未启用网页访问域名，这个服务只能用 private 方式访问。")
	}
	return nil
}

// address is where a service is reached from outside, empty for a private
// one.
func (s *hubSettings) addressOf(v *Service) string {
	return s.addressAt(s.Origin, v)
}

// addressAt is addressOf as somebody is told it who knows the hub by this
// one of its addresses. A link is reached under every address the hub
// answers at; a host name of the service's own is the same for everybody.
func (s *hubSettings) addressAt(origin string, v *Service) string {
	switch {
	case v.Mode == "link" && v.Proto == "ws" && v.Link != "":
		return linkAt(origin, v.Link)
	case (v.Mode == "login" || v.Mode == "public") && v.Proto == "http" && v.Host != "" && s.Tunnel.Domain != "":
		return s.hostOrigin(v.Host)
	}
	return ""
}

// ServiceAsk is what a device asks for when it registers a service.
type ServiceAsk struct {
	Name, Proto, Mode string
}

// AddService registers a service for a device. Only the device itself asks
// for this: see (*machineCall).serviceAdd.
func (h *Hub) AddService(u *hubUser, device string, ask ServiceAsk, origin string) (*Service, *hubError) {
	if !validService.MatchString(ask.Name) {
		return nil, refusal(422, "invalid", badServiceName)
	}
	cfg := h.Cfg.Load()
	if e := cfg.offers(ask.Proto, ask.Mode); e != nil {
		return nil, e
	}
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	d, e := h.mine(u, device)
	if e != nil {
		return nil, e
	}
	h.Mu.RLock()
	taken := slices.ContainsFunc(d.services, func(s *Service) bool { return s.Name == ask.Name })
	n := len(d.services)
	most := cfg.Limits.Services
	if u := h.Users[d.User]; u != nil {
		most = cfg.allowance(u, time.Now()).Services
	}
	h.Mu.RUnlock()
	switch {
	case taken:
		return nil, refusal(409, "conflict", "这台设备已经有一个叫 "+ask.Name+" 的服务。")
	case n >= most:
		return nil, refusal(409, "quota", fmt.Sprintf("每台设备最多 %d 个服务，请先移除不用的。", most))
	case h.room() <= 0:
		return nil, refusal(409, "quota", "服务器的容量已满，暂时不能增加新的服务。")
	}
	s := &Service{ID: randomID("s-", 12), User: u.ID, Device: d.ID, Name: ask.Name, Proto: ask.Proto, Mode: ask.Mode,
		Created: time.Now().UTC().Truncate(time.Second)}
	h.readdressed(s)
	if h.Store.Exec("INSERT INTO wb_services (id, uid, device, name, proto, mode, paused, link, host, allow, created) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, '', ?)",
		s.ID, s.User, s.Device, s.Name, s.Proto, s.Mode, s.Link, s.Host, s.Created.Unix()) != nil {
		return nil, errUnavailable
	}
	h.Mu.Lock()
	h.Services[s.ID] = s
	d.services = append(d.services, s)
	if s.Link != "" {
		h.links[s.Link] = s.ID
	}
	if s.Host != "" {
		h.hosts[s.Host] = s.ID
	}
	h.Mu.Unlock()
	h.Audit(u.ID, "service.add", s.ID, h.titled(s), origin)
	if s.Mode == "public" {
		h.Audit(u.ID, "service.public", s.ID, h.titled(s), origin)
	}
	return s, nil
}

// readdressed gives a service the secret or the name its mode calls for, and
// takes away the one it does not. A secret or name it has is kept. The caller
// holds Wmu.
func (h *Hub) readdressed(s *Service) {
	switch s.Mode {
	case "link":
		s.Host = ""
		if s.Link == "" {
			h.Mu.RLock()
			for s.Link == "" || h.links[s.Link] != "" {
				s.Link = randomID("", LinkLength)
			}
			h.Mu.RUnlock()
		}
	case "login", "public":
		s.Link = ""
		if s.Host == "" {
			h.Mu.RLock()
			for s.Host == "" || h.hosts[s.Host] != "" {
				s.Host = s.Name + "-" + randomID("", 8)
			}
			h.Mu.RUnlock()
		}
	default:
		s.Link, s.Host = "", ""
	}
}

// serviceEdit is a change to a service. Fields left nil stay as they are.
type serviceEdit struct {
	name   *string
	paused *bool
	mode   *string
	allow  *[]string // devices by id or name; an empty list lets every device of the account in
}

// editService changes a service of the account. device names the device that
// signed the request, empty when the request came from the web console or an
// API key: those can close a service further but never open it.
func (h *Hub) editService(u *hubUser, id, device string, edit serviceEdit, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	h.Mu.RLock()
	s := h.Services[id]
	var d *Device
	if s != nil {
		d = h.Devices[s.Device]
	}
	mine := s != nil && d != nil && s.User == u.ID && (device == "" || s.Device == device)
	h.Mu.RUnlock()
	if !mine {
		return refusal(404, "not_found", "找不到这个服务。")
	}
	cfg := h.Cfg.Load()
	next := *s
	next.Allow = slices.Clone(s.Allow)
	const onDevice = "只有提供这个服务的设备自己能放宽它的访问范围。请在那台设备上运行 whale service update。"
	if edit.name != nil {
		if !validService.MatchString(*edit.name) {
			return refusal(422, "invalid", badServiceName)
		}
		h.Mu.RLock()
		taken := slices.ContainsFunc(d.services, func(o *Service) bool { return o != s && o.Name == *edit.name })
		h.Mu.RUnlock()
		if taken {
			return refusal(409, "conflict", "这台设备已经有一个叫 "+*edit.name+" 的服务。")
		}
		next.Name = *edit.name
	}
	if edit.mode != nil && *edit.mode != s.Mode {
		if e := cfg.offers(s.Proto, *edit.mode); e != nil {
			return e
		}
		if device == "" && exposure(*edit.mode) > exposure(s.Mode) {
			return refusal(403, "forbidden", onDevice)
		}
		// Narrowing from public to login rotates the hostname so any Service
		// Worker or cache planted while the origin was public cannot linger.
		if s.Mode == "public" && *edit.mode == "login" {
			next.Host = ""
		}
		next.Mode = *edit.mode
		h.readdressed(&next)
	}
	if edit.allow != nil {
		var list []string
		h.Mu.RLock()
		for _, ref := range *edit.allow {
			o := h.owned(u.ID, strings.TrimSpace(ref))
			if o == nil {
				h.Mu.RUnlock()
				return refusal(422, "invalid", "名单里的“"+ref+"”不是你账号里的设备。")
			}
			if o.ID != s.Device && !slices.Contains(list, o.ID) {
				list = append(list, o.ID)
			}
		}
		h.Mu.RUnlock()
		slices.Sort(list)
		if len(list) > 64 {
			return refusal(422, "invalid", "名单最多 64 台设备。")
		}
		// A list that only its own device is on is still a list: nobody else.
		if len(*edit.allow) > 0 && len(list) == 0 {
			list = []string{s.Device}
		}
		wider := len(list) == 0 && len(s.Allow) > 0
		for _, id := range list {
			wider = wider || len(s.Allow) > 0 && !s.allows(id)
		}
		if device == "" && wider {
			return refusal(403, "forbidden", onDevice)
		}
		next.Allow = list
	}
	if edit.paused != nil {
		next.Paused = *edit.paused
	}
	flag := 0
	if next.Paused {
		flag = 1
	}
	if h.Store.Exec("UPDATE wb_services SET name = ?, mode = ?, paused = ?, link = ?, host = ?, allow = ? WHERE id = ?",
		next.Name, next.Mode, flag, next.Link, next.Host, strings.Join(next.Allow, ","), id) != nil {
		return errUnavailable
	}
	old := *s
	h.Mu.Lock()
	if old.Link != next.Link {
		delete(h.links, old.Link)
	}
	if old.Host != next.Host {
		delete(h.hosts, old.Host)
	}
	*s = next
	if s.Link != "" {
		h.links[s.Link] = s.ID
	}
	if s.Host != "" {
		h.hosts[s.Host] = s.ID
	}
	h.Mu.Unlock()
	// Whatever a change shut out is closed now, not when it next connects.
	switch {
	case next.Paused && !old.Paused:
		h.cut(func(route, _ string) bool { return route == id })
	default:
		if old.Link != next.Link || old.Host != next.Host || exposure(next.Mode) < exposure(old.Mode) {
			h.cut(func(route, identity string) bool { return route == id && identity == tunnel.LinkPeer })
		}
		if edit.allow != nil {
			h.cut(func(route, identity string) bool {
				return route == id && identity != tunnel.LinkPeer && identity != next.Device && !next.allows(identity)
			})
		}
	}
	for _, change := range []struct {
		did    bool
		action string
	}{{old.Name != next.Name, "service.rename"}, {old.Mode != next.Mode, "service.mode." + next.Mode}, {edit.allow != nil, "service.allow"},
		{next.Paused && !old.Paused, "service.pause"}, {!next.Paused && old.Paused, "service.resume"}} {
		if change.did {
			h.Audit(u.ID, change.action, id, h.titled(s), origin)
		}
	}
	return nil
}

// deleteService removes a service. device is as for editService.
func (h *Hub) deleteService(u *hubUser, id, device, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	h.Mu.RLock()
	s := h.Services[id]
	mine := s != nil && s.User == u.ID && (device == "" || s.Device == device)
	var who holder
	if mine {
		who = h.holds(s)
	}
	h.Mu.RUnlock()
	if !mine {
		return refusal(404, "not_found", "找不到这个服务。")
	}
	if h.Store.tx(func(run func(string, ...any) error) error {
		if e := lastNames(run, id, who); e != nil {
			return e
		}
		return run("DELETE FROM wb_services WHERE id = ?", id)
	}) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	h.unlist(s)
	if d := h.Devices[s.Device]; d != nil {
		d.services = slices.DeleteFunc(d.services, func(o *Service) bool { return o == s })
	}
	h.Mu.Unlock()
	// The register no longer knows the route, so nothing new gets in. What is
	// connected is closed now.
	h.cut(func(route, _ string) bool { return route == id })
	var t *tunnel.Tunnel
	if g := h.svc.Engine(); g != nil {
		t = g.Forget(id)
	}
	h.retire(who, id, t)
	h.Audit(u.ID, "service.delete", id, who.title(), origin)
	return nil
}

// readdress gives a service a new address. The old one stops working at once,
// and every stream that came in through it is closed.
func (h *Hub) readdress(u *hubUser, id, device, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	h.Mu.RLock()
	s := h.Services[id]
	mine := s != nil && s.User == u.ID && (device == "" || s.Device == device)
	h.Mu.RUnlock()
	switch {
	case !mine:
		return refusal(404, "not_found", "找不到这个服务。")
	case s.Mode == "private":
		return refusal(409, "conflict", "这个服务是 private 的，没有对外的地址可以更换。")
	}
	next := *s
	next.Link, next.Host = "", ""
	h.readdressed(&next)
	if h.Store.Exec("UPDATE wb_services SET link = ?, host = ? WHERE id = ?", next.Link, next.Host, id) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	delete(h.links, s.Link)
	delete(h.hosts, s.Host)
	s.Link, s.Host = next.Link, next.Host
	if s.Link != "" {
		h.links[s.Link] = id
	}
	if s.Host != "" {
		h.hosts[s.Host] = id
	}
	h.Mu.Unlock()
	h.cut(func(route, identity string) bool { return route == id && identity == tunnel.LinkPeer })
	h.Audit(u.ID, "service.readdress", id, h.titled(s), origin)
	return nil
}

// find resolves what a device calls a service: its id, device/name, or just
// the name where that is enough. A name alone means the caller's own service
// of that name first, and otherwise the one service of the account that has
// it. The caller holds mu.
func (h *Hub) find(uid int64, self, ref string) (*Service, *hubError) {
	ref = strings.TrimSpace(ref)
	if s := h.Services[ref]; s != nil && s.User == uid {
		return s, nil
	}
	missing := refusal(404, "not_found", "找不到服务“"+ref+"”。")
	if i := strings.LastIndexByte(ref, '/'); i >= 0 {
		d := h.owned(uid, ref[:i])
		if d == nil {
			return nil, refusal(404, "not_found", "你的账号里没有叫“"+ref[:i]+"”的设备。")
		}
		for _, s := range d.services {
			if s.Name == ref[i+1:] {
				return s, nil
			}
		}
		return nil, missing
	}
	var found []*Service
	for _, s := range h.Services {
		switch {
		case s.User != uid || s.Name != ref:
		case s.Device == self:
			return s, nil
		default:
			found = append(found, s)
		}
	}
	switch len(found) {
	case 0:
		return nil, missing
	case 1:
		return found[0], nil
	}
	var where []string
	for _, s := range found {
		if d := h.Devices[s.Device]; d != nil {
			where = append(where, d.Name+"/"+s.Name)
		}
	}
	slices.Sort(where)
	return nil, refusal(409, "ambiguous", "有不止一台设备提供叫 "+ref+" 的服务，请写明是哪一台："+strings.Join(where, "、"))
}

// --- what the API shows ---------------------------------------------------------

// serviceCopy is a service as it stood under the lock, safe to render
// afterwards.
type serviceCopy struct {
	Service
	device  string // the name of its device
	vacant  bool   // no machine holds its device
	off     bool   // its account is switched off or shut out
	spent   bool   // its account has used up its month
	reached bool   // its device is connected to the relay
	tunnel  *tunnel.Tunnel
	traffic hubCount
	address string
}

// deviceCopy is a device as it stood under the lock.
type deviceCopy struct {
	Device
	owner    hubUser
	tunnel   *tunnel.Tunnel
	reached  bool // connected to the relay, on its own route or on one of its services
	services []serviceCopy
	known    known
}

// copyDevice is called with mu held.
func (h *Hub) copyDevice(g *tunnel.Engine, d *Device) deviceCopy {
	c := deviceCopy{Device: *d}
	c.Device.services = nil
	if u := h.Users[d.User]; u != nil {
		c.owner = *u
	}
	if g != nil {
		c.tunnel = g.Peek(d.ID)
	}
	c.reached = h.reachable(g, d)
	if a := h.known[d.ID]; a != nil {
		c.known = a.known
	}
	for _, s := range d.services {
		c.services = append(c.services, h.copyService(g, s))
	}
	return c
}

// copyService is called with mu held.
func (h *Hub) copyService(g *tunnel.Engine, s *Service) serviceCopy {
	c := serviceCopy{Service: *s, off: h.barred(h.Users[s.User]), spent: h.over(s.User)}
	c.Allow = slices.Clone(s.Allow)
	if d := h.Devices[s.Device]; d != nil {
		c.device, c.vacant = d.Name, d.Fingerprint == ""
	}
	if g != nil {
		c.tunnel = g.Peek(s.ID)
		if p := g.Peek(s.Device); p != nil {
			c.reached = p.Snapshot().Online
		}
	}
	c.traffic = h.traffic(s.ID, c.tunnel)
	c.address = h.Cfg.Load().addressOf(s)
	return c
}

// serviceState says in one word whether a service can be reached, and if not,
// what is in the way.
func serviceState(s *serviceCopy, st *tunnel.Status) string {
	switch {
	case s.Paused || s.off:
		return "paused"
	case s.spent:
		return "quota"
	case s.vacant:
		return "new"
	case !st.Online && s.reached:
		// The device is there and does not serve this one: switched off on
		// the device, or enrolled anew and not yet told where it leads.
		return "not_served"
	case !st.Online:
		return "device_offline"
	case st.Target == "不可达":
		return "target_down"
	case st.Spare == 0 || st.Target != "可达":
		return "no_slots"
	}
	return "ready"
}

func rtt(ms float64, online bool) any {
	if !online || ms <= 0 {
		return nil
	}
	return ms
}

func probeView(p tunnel.Probe) map[string]any {
	return map[string]any{"state": p.State, "at": tunnel.Stamp(p.At), "ms": p.Ms, "error": p.Error}
}

// view renders a service. Its address is the key to it: only its owner is
// shown it.
func (s *serviceCopy) view(withAddress bool) map[string]any {
	st := tunnel.Status{Target: "未知"}
	if s.tunnel != nil {
		st = s.tunnel.Snapshot()
	}
	target := map[string]string{"可达": "reachable", "不可达": "unreachable"}[st.Target]
	if target == "" || !st.Online {
		target = "unknown"
	}
	allow := s.Allow
	if allow == nil {
		allow = []string{}
	}
	out := map[string]any{"id": s.ID, "name": s.Name, "proto": s.Proto, "mode": s.Mode, "created": tunnel.Stamp(s.Created), "paused": s.Paused,
		"state": serviceState(s, &st), "device": map[string]any{"id": s.Device, "name": s.device},
		"online": st.Online, "since": tunnel.Stamp(st.Since), "target": target, "allow": allow,
		"pool":    map[string]int{"idle": st.Spare, "unverified": st.Unverified, "active": st.Active, "waiting": st.Waiting},
		"traffic": map[string]int64{"up": s.traffic.up, "down": s.traffic.down, "streams": s.traffic.streams},
		// Connections between two computers that the relay arranged and
		// keeps: what they carry does not pass through it and is not in
		// the traffic above.
		"direct": st.Direct,
		"probe":  probeView(st.Probe), "lastError": nil}
	if !st.ErrorAt.IsZero() {
		out["lastError"] = map[string]any{"code": st.ErrorCode, "text": st.LastError, "at": tunnel.Stamp(st.ErrorAt)}
	}
	if withAddress {
		out["address"] = nil
		if s.address != "" {
			out["address"] = s.address
		}
	}
	return out
}

// view renders a device with what it offers: with its owner for whoever runs
// the hub, with the addresses of its services for whoever owns it.
func (d *deviceCopy) view(withOwner, withAddresses bool) map[string]any {
	st := tunnel.Status{}
	if d.tunnel != nil {
		st = d.tunnel.Snapshot()
	}
	version, platform := d.Version, d.Platform
	if st.Online && st.Version != "" {
		version, platform = st.Version, st.Platform
	}
	seen := d.Seen
	if d.reached {
		seen = time.Now().UTC()
	}
	services := []any{}
	for i := range d.services {
		services = append(services, d.services[i].view(withAddresses))
	}
	out := map[string]any{"id": d.ID, "name": d.Name, "created": tunnel.Stamp(d.Created), "vacant": d.Fingerprint == "",
		"online": d.reached, "since": tunnel.Stamp(st.Since), "seen": tunnel.Stamp(seen), "rttMs": rtt(st.RTTms, st.Online),
		"version": version, "platform": platform, "expires": tunnel.Stamp(d.Expires), "services": services}
	if withOwner {
		out["owner"] = map[string]any{"id": d.owner.ID, "login": d.owner.Login}
	}
	return out
}
