package hub

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
)

// An enrolled machine speaks for itself. It proves who it is with the key it
// was enrolled with, so no account credential is ever kept on its disk. What
// it may ask for is what concerns it: its own services, and the names of what
// the other devices of its account offer. Taking another device's key away is
// not among it: that takes the account, in the browser or as an API key.

// deviceCall is one request a device signed.
type deviceCall struct {
	*hubCall
	device string // the id of the device that signed the request
	asked  string // the address of the hub the request was signed for: its own, or one it had before
	owner  *hubUser
	body   []byte
	cert   *x509.Certificate
}

// What a machine is told when the hub does not do as it asks. They are kept
// apart because the machine acts on them: the first two end its enrolment,
// and only the first for good.
var (
	// The device is gone from its account, with everything it offered.
	errDeviceGone = refusal(410, "device_removed", "这台设备已经从账号里移除。需要时重新运行 whale login。")
	// The device is still there, and this machine's key is no longer its key:
	// taken away, or another machine took its place.
	errDeviceRevoked = refusal(410, "device_revoked", "这台机器的凭证已被吊销，或者另一台机器接替了它。重新运行 whale login 可以重新登记，原来的服务会接着用。")
	// The owner's account may not use the hub right now. That can be undone.
	errDeviceBarred = refusal(403, "account_disabled", "这个账号现在不能使用门户，这台设备的登记仍然保留。")
	// The request does not prove anything: damaged, sent twice, or not signed
	// with a key this hub ever certified.
	errUnproven = refusal(401, "unverified", "请求没有通过验证。请确认这台机器的时钟正确，并且 whale 是最新版本。")
	// The two above, as the whale of 0.3 knows them.
	errMachineGone = refusal(410, "machine_removed", "这台电脑的登记已被移除。需要时重新运行 whale up。")
)

// SignedPerMinute is how many signed requests the hub answers in a minute:
// those of one address, and those of one machine. A service asks every few
// minutes and a person's commands a few times, so this is for what runs wild.
// Tests raise it: they wait for something to happen by asking, from one
// address, as fast as they can.
var SignedPerMinute = 240

// signed admits a request signed with the key of an enrolled device. The
// certificate comes with the request and shows which key that is: it has to
// be one this hub issued, for the key the device holds today.
func (h *Hub) signed(f func(*deviceCall)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := h.Cfg.Load()
		secure(w, cfg)
		from := cfg.Caller(r)
		c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: from, bucket: bucket(from)}
		// Counted apart from the guesses at keys and addresses: a machine
		// asking after itself does not use up what those are allowed.
		if !h.Meter.Allow("ip/"+c.bucket, 900, time.Minute) || !h.Meter.Allow("sig/"+c.bucket, SignedPerMinute, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if e != nil {
			c.fail(refusal(413, "invalid", "请求体过大。"))
			return
		}
		name, at, nonce := r.Header.Get("X-Whale-Machine"), r.Header.Get("X-Whale-Time"), r.Header.Get("X-Whale-Nonce")
		der, e1 := base64.StdEncoding.DecodeString(r.Header.Get("X-Whale-Certificate"))
		sig, e2 := base64.StdEncoding.DecodeString(r.Header.Get("X-Whale-Signature"))
		sec, e3 := strconv.ParseInt(at, 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || !tunnel.ValidID.MatchString(name) || !validNonce.MatchString(nonce) || len(sig) != ed25519.SignatureSize || len(der) > 4096 {
			c.fail(errUnproven)
			return
		}
		now := time.Now()
		if d := now.Sub(time.Unix(sec, 0)); d > clockSkew || d < -clockSkew {
			c.fail(refusal(401, "clock", "这台机器的时钟和服务器相差太多，请校准系统时间后重试。"))
			return
		}
		// First that the request is what it claims to be: signed by the key of
		// a certificate this hub issued under that name. A certificate that
		// ran out is admitted only for what a computer that was away for long
		// has to be able to do: renew it, ask how it stands, and give its key
		// up or leave, which take from it and give it nothing.
		cert, e := x509.ParseCertificate(der)
		if e != nil || cert.Subject.CommonName != name || cert.CheckSignatureFrom(h.CA.Cert) != nil {
			c.fail(errUnproven)
			return
		}
		allowsExpired := false
		switch r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:] {
		case "renew", "status", "logout", "leave":
			allowsExpired = true
		}
		if !allowsExpired && now.After(cert.NotAfter) {
			c.fail(refusal(401, "expired", "这台设备的证书已过期，请先续期或重新运行 whale login。"))
			return
		}
		// The request names the hub it was made for, so that one made for
		// another hub is of no use here. A computer that logged in before
		// this hub moved still names the address it had then.
		pub, ok := cert.PublicKey.(ed25519.PublicKey)
		asked := ""
		for _, origin := range cfg.origins() {
			if ok && ed25519.Verify(pub, hubapi.MachineMessage(origin, r.Method, r.URL.Path, at, nonce, body), sig) {
				asked = origin
				break
			}
		}
		if asked == "" {
			c.fail(errUnproven)
			return
		}
		// Then what the hub knows about it today. Snapshot the owner inside
		// the lock so concurrent profile/status edits cannot race.
		h.Mu.RLock()
		d := h.Devices[name]
		var owner hubUser
		hasOwner, held, barred := false, false, false
		if d != nil {
			if orig := h.Users[d.User]; orig != nil {
				owner, hasOwner = *orig, true
				held = d.Holds(tunnel.Pin(cert), tunnel.KeyPin(cert))
				barred = orig.Disabled || !cfg.Welcome(orig.Login, orig.ID)
			}
		}
		h.Mu.RUnlock()
		old := strings.HasPrefix(r.URL.Path, "/api/v1/machine/")
		switch {
		case (d == nil || !hasOwner || !held) && old:
			c.fail(errMachineGone)
			return
		case d == nil || !hasOwner:
			c.fail(errDeviceGone)
			return
		case !held:
			// The key was certified for this device once and is not the
			// device's key now. Whoever holds it learns that much and no more.
			c.fail(errDeviceRevoked)
			return
		case barred:
			c.fail(errDeviceBarred)
			return
		}
		// Enforce per-device rate limit BEFORE inserting into h.Replays so one
		// device cannot flood the global replay table.
		if !h.Meter.Allow("machine/"+name, SignedPerMinute, time.Minute) {
			c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
			return
		}
		// A request is good once. Whoever recorded it cannot send it again.
		// When no more can be remembered, none is let through.
		// It is remembered for as long as its own time would still be taken:
		// one from a clock that runs ahead stays good for longer than one
		// stamped now, and is remembered for that much longer.
		mark := Digest(string(sig))
		h.Fmu.Lock()
		_, again := h.Replays[mark]
		full := !again && len(h.Replays) >= ReplayLimit
		if !again && !full {
			h.Replays[mark] = time.Unix(sec, 0).Add(clockSkew + time.Minute)
		}
		h.Fmu.Unlock()
		if full {
			c.fail(refusal(503, "busy", "门户暂时繁忙，请稍后再试。"))
			return
		}
		if again {
			c.fail(errUnproven)
			return
		}
		c.user = &owner
		f(&deviceCall{hubCall: c, device: name, asked: asked, owner: &owner, body: body, cert: cert})
	}
}

// decode reads the JSON a device sent. The bytes were signed, so they are
// read from where the signature was checked.
func (m *deviceCall) decode(v any) bool {
	if len(m.body) == 0 {
		return true
	}
	if !strings.HasPrefix(m.r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(m.body, v) != nil {
		m.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return false
	}
	return true
}

// homed gives a service the address the calling computer knows it by. One
// that logged in before the hub moved asks at the address the hub had then,
// and takes an address for the hub's only when it is under that one: it is
// answered with those, which lead to the same services for as long as the
// hub lists that address. Once it has gone after the hub it asks at the new
// address and is given the new ones.
func (m *deviceCall) homed(v *serviceCopy) {
	if m.asked == m.cfg.Origin {
		return
	}
	v.address = m.cfg.addressAt(m.asked, &v.Service)
}

// snapshot copies the calling device as it stands now.
func (m *deviceCall) snapshot() (deviceCopy, bool) {
	h, g := m.h, m.h.svc.Engine()
	h.Mu.RLock()
	d := h.Devices[m.device]
	if d == nil {
		h.Mu.RUnlock()
		return deviceCopy{}, false
	}
	cp := h.copyDevice(g, d)
	h.Mu.RUnlock()
	for i := range cp.services {
		m.homed(&cp.services[i])
	}
	return cp, true
}

// status tells a device what the hub knows about it and about what it offers.
func (m *deviceCall) status() {
	h := m.h
	// What it says of itself on the way is taken in when it can be read. The
	// question is answered either way: it is what a device lives by.
	var in hubapi.StatusReport
	if json.Unmarshal(m.body, &in) != nil {
		in = hubapi.StatusReport{}
	}
	h.heard(m.device, in, m.from, time.Now())
	cp, ok := m.snapshot()
	if !ok {
		m.fail(errDeviceGone)
		return
	}
	// What the account may use is its own: its plan and what was set for it
	// alone count, as they do everywhere else.
	now := time.Now()
	h.Mu.RLock()
	used, period := h.Usage[m.owner.ID], h.Period
	u := *m.owner
	if live := h.Users[u.ID]; live != nil {
		u = *live
	}
	spare := h.spare(u.ID, now)
	l := h.effectiveLimits(m.cfg, &u, now)
	h.Mu.RUnlock()
	view := cp.view(false, true)
	// Back to the one who said it: what differs from it is said again.
	view["facts"] = factsView(cp.known.latest, cp.known.latestAt)
	m.json(200, map[string]any{"device": view, "account": m.owner.Login, "hub": m.cfg.Origin, "relay": m.cfg.Relay, "pool": h.pool,
		"offered": h.Shelf.offered(), "tunnel": m.cfg.Tunnel.Domain,
		"limits": map[string]any{"devices": l.Devices, "services": l.Services, "streams": l.Streams, "quota": l.Quota, "rate": l.Rate},
		"usage":  map[string]any{"period": period, "bytes": used, "spare": spare}, "plan": planView(m.cfg, &u, now)})
}

// legacyStatus answers a whale of 0.3, which knows one tunnel per computer:
// it is told about the service its tunnel became. That is enough for it to
// keep working, and to find the release that replaces it.
func (m *deviceCall) legacyStatus() {
	m.h.heard(m.device, hubapi.StatusReport{}, m.from, time.Now())
	cp, ok := m.snapshot()
	if !ok {
		m.fail(errMachineGone)
		return
	}
	view := map[string]any{"id": cp.ID, "name": cp.Name, "state": "new", "address": "", "paused": false, "device": nil,
		"traffic": map[string]int64{"up": 0, "down": 0, "streams": 0},
		"account": m.owner.Login, "hub": m.cfg.Origin, "offered": m.h.Shelf.offered()}
	if len(cp.services) > 0 {
		s := cp.services[0].view(true)
		view["id"], view["state"], view["address"], view["paused"], view["traffic"] = s["id"], s["state"], s["address"], s["paused"], s["traffic"]
		view["device"] = map[string]any{"online": s["online"], "target": s["target"], "since": s["since"]}
	}
	m.json(200, view)
}

// renew signs a fresh certificate for the key the device already has. Nothing
// is taken away by it: the certificate in use stays good until its own date,
// so an answer that gets lost costs nothing and is asked for again.
func (m *deviceCall) renew() {
	var in struct {
		CSR string `json:"csr"`
	}
	h := m.h
	if !strings.HasPrefix(m.r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(m.body, &in) != nil {
		m.fail(refusal(422, "invalid", "请求体不是有效的 JSON。"))
		return
	}
	if !h.Meter.Allow("renew/"+m.device, 6, time.Hour) {
		m.fail(refusal(429, "rate_limited", "续期过于频繁，请稍后再试。"))
		return
	}
	pub, e := requested(in.CSR)
	if e != nil {
		m.fail(refusal(422, "invalid", e.Error()))
		return
	}
	if !pub.Equal(m.cert.PublicKey) {
		m.fail(refusal(422, "invalid", "续期只能用这台设备登记时的密钥。要换密钥，请重新运行 whale login。"))
		return
	}
	cert, key, expires, e := h.Certify(pub, m.device)
	if e != nil {
		m.fail(errUnavailable)
		return
	}
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	// Asked again now that nothing else can change it: a key taken away while
	// this request was on its way is not handed back by renewing.
	h.Mu.RLock()
	d := h.Devices[m.device]
	held := d != nil && d.Holds(tunnel.Pin(m.cert), tunnel.KeyPin(m.cert))
	h.Mu.RUnlock()
	if !held {
		m.fail(errDeviceRevoked)
		return
	}
	if expires = expires.Truncate(time.Second); expires.Before(d.Expires) {
		expires = d.Expires
	}
	if h.Store.Exec("UPDATE wb_devices SET fingerprint = ?, expires = ? WHERE id = ?", key, expires.Unix(), d.ID) != nil {
		m.fail(errUnavailable)
		return
	}
	h.Mu.Lock()
	d.Fingerprint, d.Expires = key, expires
	h.Mu.Unlock()
	h.Audit(m.owner.ID, "device.renew", d.ID, d.Name, m.from)
	h.happened(d, saidRenewed(expires), m.from)
	m.json(200, map[string]any{"certificate": string(cert), "expires": tunnel.Stamp(expires)})
}

// leave removes the device from its owner's account for good, with what it
// offers and the addresses of that.
func (m *deviceCall) leave() {
	m.h.Mu.RLock()
	name := ""
	if d := m.h.Devices[m.device]; d != nil {
		name = d.Name
	}
	m.h.Mu.RUnlock()
	if e := m.h.deleteDevice(m.owner, m.device, byDevice, m.from); e != nil && e.Status != 404 {
		m.fail(e)
		return
	}
	m.h.Brief.Store(nil)
	m.h.Audit(m.owner.ID, "device.leave", m.device, name, m.from)
	m.w.WriteHeader(204)
}

// signOut gives up the key of the calling machine. The device stays in the
// account with what it offers, and waits for a machine to sign in as it.
func (m *deviceCall) signOut() {
	if e := m.h.revokeDevice(m.owner, m.device, byDevice, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.Brief.Store(nil)
	m.w.WriteHeader(204)
}

func (m *deviceCall) rename() {
	var in struct {
		Name string `json:"name"`
	}
	if !m.decode(&in) {
		return
	}
	if e := m.h.renameDevice(m.owner, m.device, in.Name, m.from); e != nil {
		m.fail(e)
		return
	}
	cp, ok := m.snapshot()
	if !ok {
		m.fail(errDeviceGone)
		return
	}
	m.json(200, cp.view(false, true))
}

// devices lists the account's devices and what they offer. The addresses of
// what another device offers are not among it: they are that device's to give
// out.
func (m *deviceCall) devices() {
	h, g := m.h, m.h.svc.Engine()
	h.Mu.RLock()
	var list []deviceCopy
	for _, d := range h.Devices {
		if d.User == m.owner.ID {
			list = append(list, h.copyDevice(g, d))
		}
	}
	h.Mu.RUnlock()
	sortDevices(list)
	views := []any{}
	for i := range list {
		for j := range list[i].services {
			m.homed(&list[i].services[j])
		}
		v := list[i].view(false, list[i].ID == m.device)
		v["self"] = list[i].ID == m.device
		views = append(views, v)
	}
	m.json(200, map[string]any{"devices": views})
}

// own finds a service the calling device offers, by its id or its name.
func (m *deviceCall) own(ref string) (string, bool) {
	h := m.h
	h.Mu.RLock()
	s, e := h.find(m.owner.ID, m.device, ref)
	id, mine := "", false
	if s != nil {
		id, mine = s.ID, s.Device == m.device
	}
	h.Mu.RUnlock()
	switch {
	case e != nil:
		m.fail(e)
		return "", false
	case !mine:
		m.fail(refusal(403, "forbidden", "这个服务是另一台设备提供的，只有那台设备自己能改动它。暂停、改名和移除也可以在控制台里做。"))
		return "", false
	}
	return id, true
}

// service renders one service of the account as the calling device may see it.
func (m *deviceCall) service(id string, status int) {
	h, g := m.h, m.h.svc.Engine()
	h.Mu.RLock()
	s := h.Services[id]
	var cp serviceCopy
	if s != nil {
		cp = h.copyService(g, s)
	}
	h.Mu.RUnlock()
	if s == nil {
		m.fail(refusal(404, "not_found", "找不到这个服务。"))
		return
	}
	m.homed(&cp)
	m.json(status, cp.view(cp.Device == m.device))
}

func (m *deviceCall) serviceAdd() {
	var in struct {
		Name  string `json:"name"`
		Proto string `json:"proto"`
		Mode  string `json:"mode"`
	}
	if !m.decode(&in) {
		return
	}
	if in.Proto == "" {
		in.Proto = "tcp"
	}
	if in.Mode == "" {
		in.Mode = "private"
	}
	s, e := m.h.AddService(m.owner, m.device, ServiceAsk{Name: in.Name, Proto: in.Proto, Mode: in.Mode}, m.from)
	if e != nil {
		m.fail(e)
		return
	}
	m.h.Brief.Store(nil)
	m.service(s.ID, 201)
}

func (m *deviceCall) serviceEdit() {
	var in struct {
		Service string    `json:"service"`
		Name    *string   `json:"name"`
		Paused  *bool     `json:"paused"`
		Mode    *string   `json:"mode"`
		Allow   *[]string `json:"allow"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if in.Name == nil && in.Paused == nil && in.Mode == nil && in.Allow == nil {
		m.fail(refusal(422, "invalid", "请给出要修改的 name、paused、mode 或 allow。"))
		return
	}
	if e := m.h.editService(m.owner, id, m.device, serviceEdit{name: in.Name, paused: in.Paused, mode: in.Mode, allow: in.Allow}, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.Brief.Store(nil)
	m.service(id, 200)
}

func (m *deviceCall) serviceRemove() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if e := m.h.deleteService(m.owner, id, m.device, m.from); e != nil {
		m.fail(e)
		return
	}
	m.h.Brief.Store(nil)
	m.w.WriteHeader(204)
}

func (m *deviceCall) serviceAddress() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	if e := m.h.readdress(m.owner, id, m.device, m.from); e != nil {
		m.fail(e)
		return
	}
	m.service(id, 200)
}

// resolve tells a device where a service of its account is reached: the route
// to ask the relay for. Whether the relay lets it in is decided there, by the
// same list this answer is drawn from.
func (m *deviceCall) resolve() {
	var in struct {
		Service string `json:"service"`
		// UDP is set by a program that can carry datagrams, which one of 0.4
		// cannot: it would open a TCP port and send a stream down a route
		// whose device takes it apart as packets.
		UDP bool `json:"udp"`
	}
	if !m.decode(&in) {
		return
	}
	h, g := m.h, m.h.svc.Engine()
	h.Mu.RLock()
	s, e := h.find(m.owner.ID, m.device, in.Service)
	var cp serviceCopy
	allowed := false
	if s != nil {
		cp, allowed = h.copyService(g, s), s.allows(m.device)
	}
	h.Mu.RUnlock()
	switch {
	case e != nil:
		m.fail(e)
		return
	case !allowed:
		m.fail(refusal(403, "forbidden", "“"+cp.device+"/"+cp.Name+"”没有把这台设备列进允许访问的名单。在提供它的设备上运行 whale service update "+cp.Name+" --allow 可以修改。"))
		return
	case cp.Proto == "udp" && !in.UDP:
		m.fail(refusal(409, "upgrade_required", "“"+cp.device+"/"+cp.Name+"”是 UDP 服务，这台电脑上的 whale 还不会连接它。请先运行 whale update。"))
		return
	}
	m.homed(&cp)
	view := cp.view(cp.Device == m.device)
	view["route"], view["server"] = cp.ID, m.cfg.Relay
	m.json(200, view)
}

// probe runs the end-to-end check of a service the calling device offers.
func (m *deviceCall) probe() {
	var in struct {
		Service string `json:"service"`
	}
	if !m.decode(&in) {
		return
	}
	id, ok := m.own(in.Service)
	if !ok {
		return
	}
	p, e := m.h.probe(m.owner.ID, id)
	if e != nil {
		m.fail(e)
		return
	}
	m.json(200, probeView(p))
}

func (m *deviceCall) relays() { m.json(200, map[string]any{"relays": m.h.nodes(m.cfg)}) }

// nodes lists the relays this hub hands its devices to. Process start time
// and software version are omitted to avoid disclosing server internals.
func (h *Hub) nodes(cfg *hubSettings) []any {
	node := map[string]any{"id": "default", "address": cfg.Relay, "region": nil, "default": true}
	if cfg.Region != "" {
		node["region"] = cfg.Region
	}
	return []any{node}
}

func sortDevices(list []deviceCopy) {
	slices.SortFunc(list, func(a, b deviceCopy) int {
		if d := a.Created.Compare(b.Created); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
}
