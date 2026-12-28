package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/webui"
)

type hubUser struct {
	ID                  int64
	Login, Name, Avatar string
	Created, Seen       time.Time
	Disabled            bool
	// Plan is the plan the account holds, by its id in hub.yaml, until
	// PlanUntil; a plan without an end was given by an administrator. Own is
	// what an administrator set for this account alone, and Note is theirs
	// too: a line about the account that only administrators see.
	Plan      string
	PlanUntil time.Time
	Own       *Grant
	Note      string
	// How they signed in and what GitHub said of them then, see logins.go.
	logins logins
	github githubFacts
}

// Device is one enrolled computer, server or other machine of an account.
// Its id is the common name of its certificate, and the route of the presence
// connection it keeps with the relay.
type Device struct {
	ID      string
	User    int64
	Name    string
	Created time.Time
	// Fingerprint is the pin of the device's key. It is empty while no machine
	// holds the place: the key was taken away, and what the device offered
	// waits for the machine that takes its place.
	Fingerprint       string
	Expires           time.Time
	Seen              time.Time // when it was last written down as connected
	Platform, Version string    // as it last told the hub
	services          []*Service
}

// Holds reports whether a certificate is this device's. A device is its key:
// every certificate the hub issued for that key counts until it expires, so
// renewing never leaves a machine with a certificate nobody accepts. Records
// written before keys were pinned name one certificate instead.
func (d *Device) Holds(fingerprint, key string) bool {
	return d.Fingerprint != "" && (subtle.ConstantTimeCompare([]byte(d.Fingerprint), []byte(key)) == 1 ||
		subtle.ConstantTimeCompare([]byte(d.Fingerprint), []byte(fingerprint)) == 1)
}

// Service is one thing a device offers. Its id is the route its streams
// travel on. What it leads to is known to the device alone.
type Service struct {
	ID      string
	User    int64
	Device  string
	Name    string
	Proto   string // tcp, http or ws: what travels inside, as far as the hub has to know
	Mode    string // private, login, link or public: who may reach it
	Paused  bool
	Link    string   // mode link: the secret part of the address
	Host    string   // modes login and public: the label of the address
	Allow   []string // devices of the account that may reach it privately; empty for all of them
	Created time.Time
}

// allows reports whether a device of the same account may reach the service
// privately.
func (s *Service) allows(device string) bool {
	return len(s.Allow) == 0 || s.Device == device || slices.Contains(s.Allow, device)
}

type hubCount struct{ up, down, streams int64 }

func (c hubCount) plus(d hubCount) hubCount {
	return hubCount{c.up + d.up, c.down + d.down, c.streams + d.streams}
}

func counters(t *tunnel.Tunnel) hubCount {
	return hubCount{t.Up.Load(), t.Down.Load(), t.Streams.Load()}
}

type Hub struct {
	svc    *tunnel.Service
	Store  *hubStore
	CA     *tunnel.Authority
	Issuer []byte // the enrolment CA, as peers store it beside their certificate
	Root   []byte // what peers verify the relay with
	pool   int    // idle slots the relay holds per route
	Cfg    atomic.Pointer[hubSettings]
	Born   time.Time // when this hub was first set up
	since  time.Time // when this process started
	// When a program that writes down what happens at which time first ran on
	// this database.
	recording time.Time

	// Wmu serialises changes and is never taken by the relay's data path. mu
	// guards the maps below and is only ever held for a few instructions, so a
	// slow database cannot stall a connection that is being admitted.
	Wmu         sync.Mutex
	Mu          sync.RWMutex
	Users       map[int64]*hubUser
	Devices     map[string]*Device
	Services    map[string]*Service
	links       map[string]string           // secret of an address → service
	hosts       map[string]string           // label of a public name → service
	totals      map[string]hubCount         // traffic already written down, per route
	marks       map[*tunnel.Tunnel]hubCount // how much of a live counter that includes
	dirty       map[string]bool
	Period      string                   // the month usage is counted for, as 2006-01
	Usage       map[int64]int64          // bytes each account has moved in it
	Owed        map[int64]bool           // accounts whose usage has changed since it was written down
	capped      map[int64]bool           // accounts over their quota, whose streams have been closed
	packs       map[int64][]*trafficPack // traffic beyond the month's allowance, per account, soonest to end first
	devicePacks map[int64][]*devicePack  // annual extra device slots, per account, soonest to end first
	spent       map[string]bool          // packs whose use has changed since it was written down
	buckets     map[stretchKey]*stretch  // traffic of the hour and the day it is now, see traffic.go
	reports     map[string]*reported     // what devices said went over direct connections, per service, see direct.go
	known       map[string]*acquaintance // what is known of each device's computer, see facts.go
	booking     sync.Mutex               // held while what is owed to the database is written down, see writeDown
	diary       diary                    // what happened to devices, on its way to the database, see events.go
	exhausted   map[int64]bool           // accounts last said to have used up their month

	web      *http.Server
	site     *webui.Site            // the pages
	proxy    *httputil.ReverseProxy // carries the requests of mapped web services
	github   *http.Client
	Endpoint struct{ Authorize, Token, User string }
	Fmu      sync.Mutex
	Flows    map[string]hubFlow
	Grants   map[string]*hubGrant // devices waiting to be let in, by the code a person confirms
	Polls    map[string]*hubGrant // the same, by what the command line asks with
	Tickets  map[string]*Ticket   // approved enrolments not yet carried out
	Replays  map[string]time.Time // signed requests already seen, until they are too old anyway
	passes   map[string]*hubPass  // browsers let in to services that ask for a sign-in
	probing  map[string]bool
	Meter    meter
	keyMu    sync.Mutex
	keyHits  map[string]keyHit
	dlMu     sync.Mutex
	dlTotal  int
	dlByIP   map[string]int
	stop     chan struct{}
	done     sync.WaitGroup
	Brief    atomic.Pointer[hubBrief]
	Shelf    shelf        // the programs offered for download
	pruned   atomic.Int64 // when old audit records were last removed, in Unix seconds
}

const idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// randomID draws n characters that are safe in a route name, a certificate
// subject, a host name and a shell command.
func randomID(prefix string, n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	for i := range b {
		b[i] = idAlphabet[b[i]&31]
	}
	return prefix + string(b)
}

// The hub makes itself known to the relay it runs beside. Everything the
// relay does with a hub goes through what is set here, see controls.
func init() {
	tunnel.Controls.Load = func(dir string) (any, error) {
		cfg, e := Load(dir)
		if cfg == nil {
			// Not a nil of this package's type inside an interface: that
			// would not compare equal to nil where the relay asks.
			return nil, e
		}
		return cfg, e
	}
	tunnel.Controls.Open = func(with any, relay *tunnel.Settings, dir string, svc *tunnel.Service) (tunnel.Control, error) {
		cfg, ok := with.(*hubSettings)
		if !ok {
			return nil, errors.New("hub.yaml 没有读出来")
		}
		return openHub(cfg, relay, dir, svc)
	}
}

// Of is the hub a relay runs, nil when it has none.
func Of(svc *tunnel.Service) *Hub {
	h, _ := svc.Hub.(*Hub)
	return h
}

// SettingsOf is what a relay's configuration says about its hub, nil
// when it has none.
func SettingsOf(s *tunnel.Settings) *hubSettings {
	cfg, _ := s.Portal.(*hubSettings)
	return cfg
}

func (h *Hub) Authority() *x509.Certificate { return h.CA.Cert }

func openHub(cfg *hubSettings, relay *tunnel.Settings, dir string, svc *tunnel.Service) (*Hub, error) {
	store, e := OpenStore(cfg.DSN, dir)
	if e != nil {
		return nil, e
	}
	h := &Hub{svc: svc, Store: store, Root: relay.CAPEM, pool: relay.Pool,
		Users: map[int64]*hubUser{}, Devices: map[string]*Device{}, Services: map[string]*Service{},
		links: map[string]string{}, hosts: map[string]string{},
		totals: map[string]hubCount{}, marks: map[*tunnel.Tunnel]hubCount{}, dirty: map[string]bool{},
		Usage: map[int64]int64{}, Owed: map[int64]bool{}, capped: map[int64]bool{}, packs: map[int64][]*trafficPack{}, devicePacks: map[int64][]*devicePack{}, spent: map[string]bool{},
		buckets: map[stretchKey]*stretch{}, reports: map[string]*reported{}, known: map[string]*acquaintance{}, exhausted: map[int64]bool{},
		diary: diary{hours: map[string]*eventHour{}, wake: make(chan struct{}, 1)},
		Flows: map[string]hubFlow{}, Grants: map[string]*hubGrant{}, Polls: map[string]*hubGrant{}, Tickets: map[string]*Ticket{},
		Replays: map[string]time.Time{}, passes: map[string]*hubPass{}, probing: map[string]bool{},
		keyHits: map[string]keyHit{}, dlByIP: map[string]int{}, stop: make(chan struct{}),
		since: time.Now().UTC()}
	h.Cfg.Store(cfg)
	h.caution(cfg)
	h.Shelf.Dir = filepath.Join(relay.Dir, "downloads")
	h.Endpoint.Authorize = "https://github.com/login/oauth/authorize"
	h.Endpoint.Token = "https://github.com/login/oauth/access_token"
	h.Endpoint.User = "https://api.github.com/user"
	h.github = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	h.proxy = h.newProxy()
	fail := func(e error) (*Hub, error) { store.DB.Close(); return nil, e }
	if h.site, e = Pages(); e != nil {
		return fail(fmt.Errorf("这个程序里的网页是坏的，请重新构建：%w", e))
	}
	if !h.site.Built() && svc != nil {
		svc.Journal.Add("warn", "", "", "no_pages", "这个程序编译时没有带上网页：首页、控制台和批准设备登录的页面都打不开，命令行和 API 不受影响。请使用发布页上的程序，或先在 web/ 里构建网页再编译")
	}
	born, e := store.meta("born", strconv.FormatInt(time.Now().Unix(), 10))
	if e != nil {
		return fail(errHubStore)
	}
	sec, _ := strconv.ParseInt(born, 10, 64)
	h.Born = time.Unix(sec, 0).UTC()
	// The first start of a program that writes down when things happened. A
	// hub may be older than that, and knows nothing of the time before.
	recording, e := store.meta("recording", strconv.FormatInt(time.Now().Unix(), 10))
	if e != nil {
		return fail(errHubStore)
	}
	sec, _ = strconv.ParseInt(recording, 10, 64)
	h.recording = time.Unix(sec, 0).UTC()
	h.Period = time.Now().UTC().Format("2006-01")
	if e = h.restore(); e != nil {
		return fail(errHubStore)
	}
	if h.CA, h.Issuer, e = OpenCA(dir); e != nil {
		return fail(e)
	}
	return h, nil
}

// restore reads every record into memory. The relay's data path is answered
// from there, never from the database.
func (h *Hub) restore() error {
	st := h.Store
	if e := st.rows(func(r *sql.Rows) error {
		u := &hubUser{}
		var created, seen, disabled int64
		if e := r.Scan(&u.ID, &u.Login, &u.Name, &u.Avatar, &created, &seen, &disabled); e != nil {
			return e
		}
		u.Created, u.Seen, u.Disabled = time.Unix(created, 0).UTC(), time.Unix(seen, 0).UTC(), disabled != 0
		h.Users[u.ID] = u
		return nil
	}, "SELECT id, login, name, avatar, created, seen, disabled FROM wb_users"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		var uid, until int64
		var plan, own, note string
		if e := r.Scan(&uid, &plan, &until, &own, &note); e != nil {
			return e
		}
		u := h.Users[uid]
		if u == nil {
			return nil
		}
		u.Plan, u.Note = plan, note
		if until != 0 {
			u.PlanUntil = time.Unix(until, 0).UTC()
		}
		if own != "" {
			g := &Grant{}
			// What cannot be read gives nothing: the limits everybody has apply.
			if json.Unmarshal([]byte(own), g) == nil && g.valid() && !g.empty() {
				u.Own = g
			}
		}
		return nil
	}, "SELECT uid, plan, plan_until, own, note FROM wb_accounts"); e != nil {
		return e
	}
	if e := h.restoreLogins(); e != nil {
		return e
	}
	now := time.Now()
	if e := st.rows(func(r *sql.Rows) error {
		p := &trafficPack{}
		var created, expires int64
		if e := r.Scan(&p.ID, &p.User, &p.Bytes, &p.Used, &created, &expires, &p.Source); e != nil {
			return e
		}
		p.Created, p.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
		if p.left(now) > 0 {
			h.keep(p)
		}
		return nil
	}, "SELECT id, uid, bytes, used, created, expires, source FROM wb_packs ORDER BY expires, id"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		p := &devicePack{}
		var created, expires int64
		if e := r.Scan(&p.ID, &p.User, &p.Count, &created, &expires, &p.Source); e != nil {
			return e
		}
		p.Created, p.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
		if p.active(now) {
			h.keepDevicePack(p)
		}
		return nil
	}, "SELECT id, uid, count, created, expires, source FROM wb_device_packs ORDER BY expires, id"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		d := &Device{}
		var created, expires, seen int64
		if e := r.Scan(&d.ID, &d.User, &d.Name, &d.Fingerprint, &created, &expires, &seen, &d.Platform, &d.Version); e != nil {
			return e
		}
		d.Created, d.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
		if seen > 0 {
			d.Seen = time.Unix(seen, 0).UTC()
		}
		h.Devices[d.ID] = d
		return nil
	}, "SELECT id, uid, name, fingerprint, created, expires, seen, platform, version FROM wb_devices"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		s := &Service{}
		var created, paused int64
		var allow string
		if e := r.Scan(&s.ID, &s.User, &s.Device, &s.Name, &s.Proto, &s.Mode, &paused, &s.Link, &s.Host, &allow, &created); e != nil {
			return e
		}
		s.Created, s.Paused = time.Unix(created, 0).UTC(), paused != 0
		if allow != "" {
			s.Allow = strings.Split(allow, ",")
		}
		d := h.Devices[s.Device]
		if d == nil {
			return nil // belongs to nothing: never reachable, and not listed
		}
		h.Services[s.ID] = s
		d.services = append(d.services, s)
		if s.Link != "" {
			h.links[s.Link] = s.ID
		}
		if s.Host != "" {
			h.hosts[s.Host] = s.ID
		}
		return nil
	}, "SELECT id, uid, device, name, proto, mode, paused, link, host, allow, created FROM wb_services ORDER BY created, id"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		var route string
		var c hubCount
		if e := r.Scan(&route, &c.up, &c.down, &c.streams); e != nil {
			return e
		}
		h.totals[route] = c
		return nil
	}, "SELECT route, up, down, streams FROM wb_totals"); e != nil {
		return e
	}
	if e := h.restoreTraffic(now); e != nil {
		return e
	}
	if e := h.restoreKnown(); e != nil {
		return e
	}
	if e := h.restoreEvents(); e != nil {
		return e
	}
	return st.rows(func(r *sql.Rows) error {
		var uid, n int64
		if e := r.Scan(&uid, &n); e != nil {
			return e
		}
		h.Usage[uid] = n
		return nil
	}, "SELECT uid, bytes FROM wb_usage WHERE period = ?", h.Period)
}

// Start begins the hub's housekeeping.
func (h *Hub) Start() {
	h.done.Go(func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-h.diary.wake:
				h.keepEvents(h.Store.round())
				continue
			case <-tick.C:
			}
			h.Settle(h.svc.Engine(), false)
			h.Sweep(time.Now())
		}
	})
}

// AuditKeep is how long the record of who did what is kept. It holds the
// addresses people came from, which is no reason to keep it for ever.
const AuditKeep = 180 * 24 * time.Hour

// usageKeep is how many months of traffic sums are kept per account.
const usageKeep = 13

// Sweep forgets what has run out: sessions, old audit records, and the
// sign-ins, tickets and seen signatures that live in memory only.
func (h *Hub) Sweep(now time.Time) {
	// What a round leaves behind, the next one takes: an expired session is
	// refused whether its row is gone or not.
	r := h.Store.round()
	_ = r.Exec("DELETE FROM wb_sessions WHERE expires < ?", now.Unix())
	if last := h.pruned.Load(); now.Unix()-last >= 3600 && h.pruned.CompareAndSwap(last, now.Unix()) {
		_ = r.Exec("DELETE FROM wb_audit WHERE at < ?", now.Add(-AuditKeep).UnixMilli())
		_ = r.Exec("DELETE FROM wb_usage WHERE period < ?", now.UTC().AddDate(0, -usageKeep, 0).Format("2006-01"))
		h.pruneTraffic(r, now)
		_ = r.Exec("DELETE FROM wb_events WHERE at < ?", now.Add(-EventsKeep).UnixMilli())
		_ = r.Exec("DELETE FROM wb_facts WHERE device NOT IN (SELECT id FROM wb_devices)")
	}
	h.Fmu.Lock()
	for k, f := range h.Flows {
		if now.After(f.expires) {
			delete(h.Flows, k)
		}
	}
	h.expire(now)
	h.Fmu.Unlock()
	h.Meter.Sweep(now)
	h.sweepEvents(now)
	h.flushKeys(r)
}

func (h *Hub) Close() {
	close(h.stop)
	if h.web != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = h.web.Shutdown(ctx) // whatever is still open after that is closed below
		cancel()
		h.web.Close()
	}
	h.done.Wait()
	// What came in since the relay counted for the last time: a device may
	// have called while the web server was still finishing.
	h.flushKeys(h.writeDown(time.Now().UTC()))
	h.Store.DB.Close()
}

// caution says what in a configuration is allowed but unwise. A GitHub login
// can be changed, and the name its owner gave up is free for anyone to take, so
// an administrator or blocked account written by login follows the name rather
// than the person.
func (h *Hub) caution(cfg *hubSettings) {
	if h.svc == nil {
		return
	}
	if names := cfg.renamable(); len(names) > 0 {
		h.svc.Journal.Add("warn", "", "", "admin_by_name", "hub.yaml 的 admins 按用户名写了 "+strings.Join(names, "、")+
			"：GitHub 用户名可以更改，原来的名字随后谁都能注册，拿到它的人就成了管理员。请换成不会变的数字 ID（https://api.github.com/users/<用户名> 返回的 id）")
	}
	if names := renamableIn(cfg.Block); len(names) > 0 {
		h.svc.Journal.Add("warn", "", "", "block_by_name", "hub.yaml 的 block 按用户名写了 "+strings.Join(names, "、")+
			"：被封禁账号改名后可能绕过限制。建议改用不会变的 GitHub 数字 ID")
	}
	if cfg.Limits.Quota == 0 && len(cfg.Allow) == 0 {
		h.svc.Journal.Add("warn", "", "", "no_quota", "hub.yaml 没有设置 limits.quota，而任何 GitHub 账号都可以登录：每个账号能经过这台服务器的流量没有上限。按流量计费的主机请设一个每月额度")
	}
	if cfg.Limits.Access != 0 {
		h.svc.Journal.Add("info", "", "", "limit_unused", "hub.yaml 的 limits.access 从 0.4 起不再使用：同一账号的设备之间能不能互访，由每个服务自己的名单决定")
	}
}

// Audit records who did what. subject is what it was done to, by an id where
// there is one, and name what that was called just then: what is gone later is
// not there to ask. It is empty where the subject is a name itself. The action
// has already happened and is not undone when the record cannot be written;
// that it is missing is said where whoever runs the hub will see it.
func (h *Hub) Audit(uid int64, action, subject, name, origin string) {
	if h.Store.Exec("INSERT INTO wb_audit (at, uid, action, subject, name, origin) VALUES (?, ?, ?, ?, ?, ?)", time.Now().UnixMilli(), uid, action, subject, name, origin) != nil && h.svc != nil {
		h.svc.Journal.Add("warn", "", "", "audit_lost", "操作记录没有写进数据库："+action+"。请检查数据库是否可用")
	}
}
