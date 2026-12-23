package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	_ "github.com/lib/pq"
	"go.yaml.in/yaml/v3"
)

// The hub is the optional public face of a relay: people sign in with GitHub,
// create bridges and enrol their own machines. It runs inside the relay
// process and is the relay's directory of run-time routes. It never learns a
// private key or a destination: a machine sends a signing request for a key
// it generated itself, and the target stays in the device's own file.

// HubConfig is hub.yaml, which sits beside the relay's bridge.yaml. The file
// being there is what switches the hub on.
type HubConfig struct {
	URL         string   // the address people open in a browser
	Listen      string   // loopback address the reverse proxy forwards to
	Relay       string   // what devices and access sides dial, as in the relay certificate
	Database    string   `yaml:",omitempty"` // postgres://user@host:port/name, empty for the bundled SQLite file
	Proxies     []string `yaml:",omitempty"` // networks whose proxy_header is believed
	ProxyHeader string   `yaml:"proxy_header,omitempty"`
	GitHub      struct {
		ClientID string `yaml:"client_id,omitempty"`
	} `yaml:"github,omitempty"`
	Admins []string  `yaml:",omitempty"` // GitHub logins or numeric ids
	Allow  []string  `yaml:",omitempty"` // empty admits every GitHub account
	Block  []string  `yaml:",omitempty"`
	Limits HubLimits `yaml:",omitempty"`
	Region string    `yaml:",omitempty"`
	Repo   string    `yaml:",omitempty"`
}

// HubLimits bounds what one account may hold.
type HubLimits struct {
	Bridges int // bridges per account
	Access  int // access identities per bridge
	Keys    int // API keys per account
	Streams int // simultaneous requests per bridge
}

type hubSettings struct {
	HubConfig
	origin  string // scheme and host of URL
	secure  bool
	secret  string // GitHub OAuth client secret, empty while sign-in is not set up
	dsn     string // complete database address, empty for SQLite
	proxies []*net.IPNet
	digest  [32]byte
}

const hubRepo = "https://github.com/Birditch/WhaleBridge"

var (
	validAccount = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})|[0-9]{1,15})$`)
	validClient  = regexp.MustCompile(`^[A-Za-z0-9._-]{8,80}$`)
	validHeader  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
)

// loadHub reads hub.yaml and its secrets. It returns nil when the relay has
// no hub.
func loadHub(dir string) (*hubSettings, error) {
	h := sha256.New()
	read := func(name string, optional bool) ([]byte, error) {
		f, e := os.Open(filepath.Join(dir, name))
		if e != nil {
			if optional && errors.Is(e, os.ErrNotExist) {
				fmt.Fprintf(h, "-%s:", name)
				return nil, nil
			}
			return nil, fmt.Errorf("%s 请检查文件和读权限", name)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 1<<20))
		if e != nil || len(b) >= 1<<20 {
			return nil, fmt.Errorf("%s 无法读取或超过 1 MiB", name)
		}
		fmt.Fprintf(h, "%s:%d:", name, len(b))
		h.Write(b)
		return b, nil
	}
	b, e := read("hub.yaml", true)
	if b == nil {
		return nil, e
	}
	s := &hubSettings{}
	s.Limits = HubLimits{Bridges: 5, Access: 8, Keys: 10, Streams: 32}
	s.Repo = hubRepo
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s.HubConfig); err != nil {
		loc := regexp.MustCompile(`line [0-9]+(:( field [A-Za-z0-9_-]+)?)?`).FindString(err.Error())
		return nil, fmt.Errorf("hub.yaml %s 请核对字段拼写、缩进和类型", loc)
	}
	u, e := url.Parse(s.URL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("hub.yaml url 请填写门户的访问地址，例如 https://bridge.example.com")
	}
	local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, errors.New("hub.yaml url 必须是 https 地址，只有本机调试才可以用 http")
	}
	s.origin, s.secure = u.Scheme+"://"+u.Host, u.Scheme == "https"
	if !addr(s.Listen, true) {
		return nil, errors.New("hub.yaml listen 请使用 127.0.0.1:端口，公网的 HTTPS 交给反向代理")
	}
	if !addr(s.Relay, false) {
		return nil, errors.New("hub.yaml relay 请填写设备端和接入端拨号的中继地址 host:port")
	}
	for _, list := range [][]string{s.Admins, s.Allow, s.Block} {
		for _, v := range list {
			if !validAccount.MatchString(v) {
				return nil, errors.New("hub.yaml admins/allow/block 请填写 GitHub 用户名或数字 ID")
			}
		}
	}
	l := s.Limits
	if l.Bridges < 1 || l.Bridges > 1000 || l.Access < 1 || l.Access > 128 || l.Keys < 1 || l.Keys > 100 || l.Streams < 1 || l.Streams > 4096 {
		return nil, errors.New("hub.yaml limits 需要 bridges 1..1000、access 1..128、keys 1..100、streams 1..4096")
	}
	if utf8.RuneCountInString(s.Region) > 32 || strings.ContainsFunc(s.Region, unicode.IsControl) {
		return nil, errors.New("hub.yaml region 最多 32 个字符")
	}
	if r, e := url.Parse(s.Repo); e != nil || r.Scheme != "https" || r.Host == "" {
		return nil, errors.New("hub.yaml repo 请填写 https 地址")
	}
	if s.ProxyHeader != "" && !validHeader.MatchString(s.ProxyHeader) {
		return nil, errors.New("hub.yaml proxy_header 请填写请求头名称，例如 X-Real-IP")
	}
	for _, p := range s.Proxies {
		if !strings.Contains(p, "/") {
			if ip := net.ParseIP(p); ip != nil && ip.To4() != nil {
				p += "/32"
			} else {
				p += "/128"
			}
		}
		_, n, e := net.ParseCIDR(p)
		if e != nil {
			return nil, errors.New("hub.yaml proxies 请填写 IP 或 CIDR，例如 127.0.0.1")
		}
		s.proxies = append(s.proxies, n)
	}
	if id := s.GitHub.ClientID; id != "" {
		if !validClient.MatchString(id) {
			return nil, errors.New("hub.yaml github.client_id 请填写 GitHub OAuth App 的 Client ID")
		}
		secret, e := read("github.secret", false)
		if e != nil {
			return nil, e
		}
		s.secret = strings.TrimSpace(string(secret))
		if len(s.secret) < 16 || len(s.secret) > 256 || strings.ContainsAny(s.secret, "\r\n \t") {
			return nil, errors.New("github.secret 请只写入 GitHub OAuth App 的 Client secret")
		}
	}
	if s.Database != "" {
		d, e := url.Parse(s.Database)
		if e != nil || d.Scheme != "postgres" && d.Scheme != "postgresql" || d.Host == "" || d.User == nil || d.User.Username() == "" || strings.Trim(d.Path, "/") == "" {
			return nil, errors.New("hub.yaml database 请填写 postgres://用户@主机:端口/库名，留空则使用自带的 SQLite")
		}
		if _, set := d.User.Password(); set {
			return nil, errors.New("hub.yaml database 不要写口令，口令请放进同目录的 database.secret")
		}
		secret, e := read("database.secret", true)
		if e != nil {
			return nil, e
		}
		if pass := strings.TrimSpace(string(secret)); pass != "" {
			d.User = url.UserPassword(d.User.Username(), pass)
		}
		q := d.Query()
		if q.Get("connect_timeout") == "" {
			q.Set("connect_timeout", "5")
		}
		if q.Get("application_name") == "" {
			q.Set("application_name", "whalebridge")
		}
		d.RawQuery = q.Encode()
		s.dsn = d.String()
	}
	copy(s.digest[:], h.Sum(nil))
	return s, nil
}

// listed reports whether an account is named in a list, by login or by id.
// An entry made of digits is an id and nothing else: GitHub lets a login be
// all digits too, and whoever registered the number of an administrator as
// their name would otherwise pass for them.
func listed(list []string, login string, id int64) bool {
	n := strconv.FormatInt(id, 10)
	for _, v := range list {
		if byID(v) {
			if v == n {
				return true
			}
		} else if v != "" && strings.EqualFold(v, login) {
			return true
		}
	}
	return false
}

// byID reports whether a list entry names an account by its number.
func byID(entry string) bool {
	return entry != "" && strings.Trim(entry, "0123456789") == ""
}

// renamable lists the administrators named by login. A login can be given
// up and taken by somebody else, an id cannot.
func (s *hubSettings) renamable() (logins []string) {
	for _, v := range s.Admins {
		if !byID(v) {
			logins = append(logins, v)
		}
	}
	return logins
}

func (s *hubSettings) admin(u *hubUser) bool { return listed(s.Admins, u.Login, u.ID) }

// welcome reports whether an account may sign in at all.
func (s *hubSettings) welcome(login string, id int64) bool {
	if listed(s.Block, login, id) {
		return false
	}
	return len(s.Allow) == 0 || listed(s.Allow, login, id) || listed(s.Admins, login, id)
}

// --- storage -----------------------------------------------------------------

// hubStore keeps the hub's records in PostgreSQL or in a SQLite file. Every
// statement is written once, in the subset both understand.
type hubStore struct {
	db *sql.DB
	pg bool
}

const hubSchema = `
CREATE TABLE IF NOT EXISTS wb_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_users (id BIGINT PRIMARY KEY, login TEXT NOT NULL, name TEXT NOT NULL, avatar TEXT NOT NULL,
 created BIGINT NOT NULL, seen BIGINT NOT NULL, disabled BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_sessions (hash TEXT PRIMARY KEY, uid BIGINT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_keys (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL, scopes TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0, used_count BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_bridges (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, created BIGINT NOT NULL,
 paused BIGINT NOT NULL DEFAULT 0, link TEXT NOT NULL DEFAULT '', UNIQUE (uid, name));
CREATE TABLE IF NOT EXISTS wb_identities (id TEXT PRIMARY KEY, bridge TEXT NOT NULL, role TEXT NOT NULL, label TEXT NOT NULL,
 fingerprint TEXT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_totals (route TEXT PRIMARY KEY, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_audit (at BIGINT NOT NULL, uid BIGINT NOT NULL, action TEXT NOT NULL, subject TEXT NOT NULL, origin TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS wb_audit_at ON wb_audit (at);
CREATE INDEX IF NOT EXISTS wb_sessions_uid ON wb_sessions (uid);
CREATE INDEX IF NOT EXISTS wb_keys_uid ON wb_keys (uid);
`

var errHubStore = errors.New("门户数据库不可用，请检查数据库地址、口令、权限和磁盘空间")

func openHubStore(dsn, dir string) (*hubStore, error) {
	s := &hubStore{pg: dsn != ""}
	var e error
	if s.pg {
		if s.db, e = sql.Open("postgres", dsn); e != nil {
			return nil, errHubStore
		}
		s.db.SetMaxOpenConns(8)
		s.db.SetMaxIdleConns(2)
		s.db.SetConnMaxIdleTime(5 * time.Minute)
	} else {
		file := filepath.Join(dir, "hub.db")
		if os.MkdirAll(dir, 0700) != nil {
			return nil, errHubStore
		}
		f, e := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil || f.Close() != nil {
			return nil, errHubStore
		}
		if s.db, e = sql.Open("sqlite", file); e != nil {
			return nil, errHubStore
		}
		s.db.SetMaxOpenConns(1)
		if _, e = s.db.Exec("PRAGMA busy_timeout=3000"); e != nil {
			s.db.Close()
			return nil, errHubStore
		}
	}
	// A database that is still starting is given a little time.
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		e = s.db.PingContext(ctx)
		cancel()
		if e == nil {
			break
		}
		if attempt == 4 {
			s.db.Close()
			return nil, errHubStore
		}
		time.Sleep(2 * time.Second)
	}
	for _, stmt := range strings.Split(hubSchema, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if e = s.exec(stmt); e != nil {
			s.db.Close()
			return nil, errHubStore
		}
	}
	version, e := s.meta("schema", "1")
	if e != nil || version != "1" {
		s.db.Close()
		return nil, errors.New("门户数据库来自更新的版本，请使用对应版本的程序")
	}
	return s, nil
}

// q turns the ? placeholders into the numbered ones PostgreSQL wants.
func (s *hubStore) q(query string) string {
	if !s.pg {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hubDeadline() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// Every statement handed to the store is written out in this program, joined
// at most with a constant list of columns or a formatted number. What comes
// from outside travels in args.
func (s *hubStore) exec(query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	_, e := s.db.ExecContext(ctx, s.q(query), args...) //nolint:gosec // G701: see above
	return e
}

// tx runs several statements as one change.
func (s *hubStore) tx(f func(run func(query string, args ...any) error) error) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	if e = f(func(query string, args ...any) error {
		_, e := tx.ExecContext(ctx, s.q(query), args...)
		return e
	}); e != nil {
		_ = tx.Rollback() // the statement's own failure is the one to report
		return e
	}
	return tx.Commit()
}

func (s *hubStore) row(dest []any, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	return s.db.QueryRowContext(ctx, s.q(query), args...).Scan(dest...) //nolint:gosec // G701: see exec
}

func (s *hubStore) rows(scan func(*sql.Rows) error, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	rows, e := s.db.QueryContext(ctx, s.q(query), args...)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		if e = scan(rows); e != nil {
			return e
		}
	}
	return rows.Err()
}

// meta returns a stored setting, storing the given value first when there is
// none yet.
func (s *hubStore) meta(key, initial string) (string, error) {
	if e := s.exec("INSERT INTO wb_meta (k, v) VALUES (?, ?) ON CONFLICT (k) DO NOTHING", key, initial); e != nil {
		return "", e
	}
	var v string
	e := s.row([]any{&v}, "SELECT v FROM wb_meta WHERE k = ?", key)
	return v, e
}

// --- records -----------------------------------------------------------------

type hubUser struct {
	ID                  int64
	Login, Name, Avatar string
	Created, Seen       time.Time
	Disabled            bool
}

type hubIdentity struct {
	ID, Bridge, Role, Label, Fingerprint string
	Created, Expires                     time.Time
}

type hubBridge struct {
	ID      string
	User    int64
	Name    string
	Created time.Time
	Paused  bool
	Link    string // the secret part of the bridge's public address
	device  *hubIdentity
	access  []*hubIdentity
}

type hubCount struct{ up, down, streams int64 }

func (c hubCount) plus(d hubCount) hubCount {
	return hubCount{c.up + d.up, c.down + d.down, c.streams + d.streams}
}

func counters(t *tunnel) hubCount {
	return hubCount{t.up.Load(), t.down.Load(), t.streams.Load()}
}

type hub struct {
	svc    *service
	store  *hubStore
	ca     *authority
	issuer []byte // the enrolment CA, as peers store it beside their certificate
	root   []byte // what peers verify the relay with
	pool   int    // idle slots the relay holds per route
	cfg    atomic.Pointer[hubSettings]
	born   time.Time

	// wmu serialises changes and is never taken by the relay's data path. mu
	// guards the maps below and is only ever held for a few instructions, so a
	// slow database cannot stall a connection that is being admitted.
	wmu     sync.Mutex
	mu      sync.RWMutex
	users   map[int64]*hubUser
	bridges map[string]*hubBridge
	links   map[string]string // link → bridge
	ids     map[string]*hubIdentity
	totals  map[string]hubCount  // traffic already written down, per route
	marks   map[*tunnel]hubCount // how much of a live counter that includes
	dirty   map[string]bool

	web      *http.Server
	github   *http.Client
	endpoint struct{ authorize, token, user string }
	fmu      sync.Mutex
	flows    map[string]hubFlow
	grants   map[string]*hubGrant  // computers waiting to be let in, by the code a person confirms
	polls    map[string]*hubGrant  // the same, by what the command line asks with
	tickets  map[string]*hubTicket // approved enrolments not yet carried out
	replays  map[string]time.Time  // signed requests already seen, until they are too old anyway
	probing  map[string]bool
	meter    meter
	stop     chan struct{}
	done     sync.WaitGroup
	brief    atomic.Pointer[hubBrief]
	shelf    shelf        // the programs offered for download
	pruned   atomic.Int64 // when old audit records were last removed, in Unix seconds
}

const idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// randomID draws n characters that are safe in a route name, a certificate
// subject and a shell command.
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

func openHub(cfg *hubSettings, relay *settings, dir string, svc *service) (*hub, error) {
	store, e := openHubStore(cfg.dsn, dir)
	if e != nil {
		return nil, e
	}
	h := &hub{svc: svc, store: store, root: relay.caPEM, pool: relay.Pool,
		users: map[int64]*hubUser{}, bridges: map[string]*hubBridge{}, links: map[string]string{}, ids: map[string]*hubIdentity{},
		totals: map[string]hubCount{}, marks: map[*tunnel]hubCount{}, dirty: map[string]bool{},
		flows: map[string]hubFlow{}, grants: map[string]*hubGrant{}, polls: map[string]*hubGrant{}, tickets: map[string]*hubTicket{},
		replays: map[string]time.Time{}, probing: map[string]bool{}, stop: make(chan struct{})}
	h.cfg.Store(cfg)
	h.caution(cfg)
	h.shelf.dir = filepath.Join(relay.dir, "downloads")
	h.endpoint.authorize = "https://github.com/login/oauth/authorize"
	h.endpoint.token = "https://github.com/login/oauth/access_token"
	h.endpoint.user = "https://api.github.com/user"
	h.github = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fail := func(e error) (*hub, error) { store.db.Close(); return nil, e }
	born, e := store.meta("born", strconv.FormatInt(time.Now().Unix(), 10))
	if e != nil {
		return fail(errHubStore)
	}
	sec, _ := strconv.ParseInt(born, 10, 64)
	h.born = time.Unix(sec, 0).UTC()
	if e = h.restore(); e != nil {
		return fail(errHubStore)
	}
	if h.ca, h.issuer, e = openHubCA(dir); e != nil {
		return fail(e)
	}
	return h, nil
}

// restore reads every record into memory. The relay's data path is answered
// from there, never from the database.
func (h *hub) restore() error {
	st := h.store
	if e := st.rows(func(r *sql.Rows) error {
		u := &hubUser{}
		var created, seen, disabled int64
		if e := r.Scan(&u.ID, &u.Login, &u.Name, &u.Avatar, &created, &seen, &disabled); e != nil {
			return e
		}
		u.Created, u.Seen, u.Disabled = time.Unix(created, 0).UTC(), time.Unix(seen, 0).UTC(), disabled != 0
		h.users[u.ID] = u
		return nil
	}, "SELECT id, login, name, avatar, created, seen, disabled FROM wb_users"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		b := &hubBridge{}
		var created, paused int64
		if e := r.Scan(&b.ID, &b.User, &b.Name, &created, &paused, &b.Link); e != nil {
			return e
		}
		b.Created, b.Paused = time.Unix(created, 0).UTC(), paused != 0
		h.bridges[b.ID] = b
		if b.Link != "" {
			h.links[b.Link] = b.ID
		}
		return nil
	}, "SELECT id, uid, name, created, paused, link FROM wb_bridges"); e != nil {
		return e
	}
	if e := st.rows(func(r *sql.Rows) error {
		id := &hubIdentity{}
		var created, expires int64
		if e := r.Scan(&id.ID, &id.Bridge, &id.Role, &id.Label, &id.Fingerprint, &created, &expires); e != nil {
			return e
		}
		id.Created, id.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
		b := h.bridges[id.Bridge]
		if b == nil {
			return nil
		}
		h.ids[id.ID] = id
		if id.Role == "device" {
			b.device = id
		} else {
			b.access = append(b.access, id)
		}
		return nil
	}, "SELECT id, bridge, role, label, fingerprint, created, expires FROM wb_identities ORDER BY created, id"); e != nil {
		return e
	}
	return st.rows(func(r *sql.Rows) error {
		var route string
		var c hubCount
		if e := r.Scan(&route, &c.up, &c.down, &c.streams); e != nil {
			return e
		}
		h.totals[route] = c
		return nil
	}, "SELECT route, up, down, streams FROM wb_totals")
}

// start begins the hub's housekeeping.
func (h *hub) start() {
	h.done.Go(func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-tick.C:
			}
			h.settle(h.svc.engine(), false)
			h.sweep(time.Now())
		}
	})
}

// auditKeep is how long the record of who did what is kept. It holds the
// addresses people came from, which is no reason to keep it for ever.
const auditKeep = 180 * 24 * time.Hour

// sweep forgets what has run out: sessions, old audit records, and the
// sign-ins, tickets and seen signatures that live in memory only.
func (h *hub) sweep(now time.Time) {
	// What a round leaves behind, the next one takes: an expired session is
	// refused whether its row is gone or not.
	_ = h.store.exec("DELETE FROM wb_sessions WHERE expires < ?", now.Unix())
	if last := h.pruned.Load(); now.Unix()-last >= 3600 && h.pruned.CompareAndSwap(last, now.Unix()) {
		_ = h.store.exec("DELETE FROM wb_audit WHERE at < ?", now.Add(-auditKeep).UnixMilli())
	}
	h.fmu.Lock()
	for k, f := range h.flows {
		if now.After(f.expires) {
			delete(h.flows, k)
		}
	}
	h.expire(now)
	h.fmu.Unlock()
	h.meter.sweep(now)
}

func (h *hub) close() {
	close(h.stop)
	if h.web != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = h.web.Shutdown(ctx) // whatever is still open after that is closed below
		cancel()
		h.web.Close()
	}
	h.done.Wait()
	h.store.db.Close()
}

// caution says what in a configuration is allowed but unwise. A GitHub login
// can be changed, and the name its owner gave up is free for anyone to take, so
// an administrator written by login is whoever holds that name today.
func (h *hub) caution(cfg *hubSettings) {
	if names := cfg.renamable(); len(names) > 0 && h.svc != nil {
		h.svc.journal.add("warn", "", "", "admin_by_name", "hub.yaml 的 admins 按用户名写了 "+strings.Join(names, "、")+
			"：GitHub 用户名可以更改，原来的名字随后谁都能注册，拿到它的人就成了管理员。请换成不会变的数字 ID（https://api.github.com/users/<用户名> 返回的 id）")
	}
}

// apply takes over a changed hub.yaml. Policy takes effect at once; what the
// process is bound to needs a restart.
func (h *hub) apply(next *hubSettings) error {
	old := h.cfg.Load()
	if old.digest == next.digest {
		return nil
	}
	if old.Listen != next.Listen || old.dsn != next.dsn || old.origin != next.origin {
		return errors.New("hub.yaml 的 url、listen 或 database 变化，请重新启动")
	}
	h.cfg.Store(next)
	h.caution(next)
	h.brief.Store(nil)
	// An account the new lists shut out loses what it has connected, as one
	// an administrator switches off does. Its computers stay enrolled, and
	// come back by themselves once the lists let the account in again.
	h.mu.RLock()
	routes := map[string]bool{}
	for _, b := range h.bridges {
		if u := h.users[b.User]; u != nil && !u.Disabled && old.welcome(u.Login, u.ID) && !next.welcome(u.Login, u.ID) {
			routes[b.ID] = true
		}
	}
	h.mu.RUnlock()
	if len(routes) > 0 && h.svc != nil {
		h.cut(func(route, _ string) bool { return routes[route] })
		h.svc.journal.add("warn", "", "", "accounts_barred", fmt.Sprintf("hub.yaml 的名单变化后，%d 台电脑所属的账号不再被允许使用：已断开它们的连接，登记保留", len(routes)))
	}
	return nil
}

// barred reports whether an account may not use the hub right now: switched
// off by an administrator, or shut out by the lists in hub.yaml. What it has
// enrolled stays, and nothing of it is carried.
func (h *hub) barred(u *hubUser) bool {
	return u == nil || u.Disabled || !h.cfg.Load().welcome(u.Login, u.ID)
}

// --- the relay's directory ----------------------------------------------------

// admits answers the relay, which has checked the certificate itself: issued
// by this hub and not expired.
func (h *hub) admits(route, identity, fingerprint, key string, device bool) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	b, id := h.bridges[route], h.ids[identity]
	if b == nil || id == nil || id.Bridge != route || (id.Role == "device") != device {
		return false
	}
	if h.barred(h.users[b.User]) {
		return false
	}
	return id.holds(fingerprint, key)
}

// holds reports whether a certificate is this identity's. An identity is its
// key: every certificate the hub issued for that key counts until it expires,
// so renewing never leaves a computer with a certificate nobody accepts.
// Records written before keys were pinned name one certificate instead.
func (id *hubIdentity) holds(fingerprint, key string) bool {
	return id.Fingerprint != "" && (subtle.ConstantTimeCompare([]byte(id.Fingerprint), []byte(key)) == 1 ||
		subtle.ConstantTimeCompare([]byte(id.Fingerprint), []byte(fingerprint)) == 1)
}

func (h *hub) paused(route string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	b := h.bridges[route]
	if b == nil || b.Paused {
		return true
	}
	// An account that is switched off or shut out has all its bridges switched
	// off. The relay asks this again after registering a stream, which is what
	// stops one that came in while the account was being closed.
	return h.barred(h.users[b.User])
}

func (h *hub) streams(string) int { return h.cfg.Load().Limits.Streams }

// cut closes the relay connections of the selected routes or identities.
func (h *hub) cut(match func(route, identity string) bool) {
	if g := h.svc.engine(); g != nil && g.management != nil {
		g.management.kick(match)
	}
}

// --- traffic totals ------------------------------------------------------------

// settle adds what the live counters gained since the last call to the totals
// and writes those down. With final set the engine is gone for good.
func (h *hub) settle(g *engine, final bool) {
	if g == nil {
		return
	}
	h.mu.Lock()
	for _, t := range g.tunnels() {
		now, mark := counters(t), h.marks[t]
		if now != mark {
			h.totals[t.Name] = h.totals[t.Name].plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
			h.dirty[t.Name] = true
		}
		if final {
			delete(h.marks, t)
		} else {
			h.marks[t] = now
		}
	}
	pending := map[string]hubCount{}
	for route := range h.dirty {
		pending[route] = h.totals[route]
	}
	h.mu.Unlock()
	for route, c := range pending {
		if h.store.exec(`INSERT INTO wb_totals (route, up, down, streams) VALUES (?, ?, ?, ?)
 ON CONFLICT (route) DO UPDATE SET up = excluded.up, down = excluded.down, streams = excluded.streams`, route, c.up, c.down, c.streams) != nil {
			continue // stays dirty and is written with the next round
		}
		h.mu.Lock()
		if h.totals[route] == c {
			delete(h.dirty, route)
		}
		h.mu.Unlock()
	}
}

// traffic is a route's total including what its live tunnel has not yet had
// written down. The caller holds mu.
func (h *hub) traffic(route string, t *tunnel) hubCount {
	c := h.totals[route]
	if t != nil {
		now, mark := counters(t), h.marks[t]
		c = c.plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
	}
	return c
}

// retire folds the totals of a removed route into the site-wide remainder, so
// the public sums never go down.
func (h *hub) retire(route string, t *tunnel) {
	h.mu.Lock()
	c := h.traffic(route, t)
	delete(h.totals, route)
	delete(h.dirty, route)
	if t != nil {
		delete(h.marks, t)
	}
	h.totals[""] = h.totals[""].plus(c)
	h.dirty[""] = true
	h.mu.Unlock()
	// A row that stays behind belongs to no bridge and is counted nowhere.
	_ = h.store.exec("DELETE FROM wb_totals WHERE route = ?", route)
}

// --- the enrolment authority ----------------------------------------------------

// openHubCA loads the authority that signs the certificates of enrolled
// machines, creating it on first use. The relay accepts it for client
// certificates only, and it is marked for that single purpose, so it cannot
// vouch for a relay even if it were added to a peer's trust store. Holding it
// is not enough to get in either: every certificate is also matched against
// the fingerprint registered at enrolment.
func openHubCA(dir string) (*authority, []byte, error) {
	bad := errors.New("门户登记 CA 不可用，请检查数据目录里的 hub-ca.crt 和 hub-ca.key")
	crt, key := filepath.Join(dir, "hub-ca.crt"), filepath.Join(dir, "hub-ca.key")
	cb, ce := os.ReadFile(crt)
	kb, ke := os.ReadFile(key)
	if errors.Is(ce, os.ErrNotExist) && errors.Is(ke, os.ErrNotExist) {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return nil, nil, bad
		}
		serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if e != nil {
			return nil, nil, bad
		}
		now := time.Now()
		t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "WhaleBridge Hub CA"},
			NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(10, 0, 0), BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
			KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		der, e := x509.CreateCertificate(rand.Reader, t, t, pub, priv)
		if e != nil {
			return nil, nil, bad
		}
		pk, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			return nil, nil, bad
		}
		if os.MkdirAll(dir, 0700) != nil || save(dir, "hub-ca.key", encode("PRIVATE KEY", pk)) != nil || save(dir, "hub-ca.crt", encode("CERTIFICATE", der)) != nil {
			return nil, nil, bad
		}
		cb, kb = encode("CERTIFICATE", der), encode("PRIVATE KEY", pk)
	} else if ce != nil || ke != nil {
		return nil, nil, bad
	}
	c, _ := pem.Decode(cb)
	k, _ := pem.Decode(kb)
	if c == nil || k == nil {
		return nil, nil, bad
	}
	cert, e := x509.ParseCertificate(c.Bytes)
	if e != nil || !cert.IsCA || time.Now().After(cert.NotAfter) {
		return nil, nil, bad
	}
	parsed, e := x509.ParsePKCS8PrivateKey(k.Bytes)
	priv, ok := parsed.(ed25519.PrivateKey)
	if e != nil || !ok || !priv.Public().(ed25519.PublicKey).Equal(cert.PublicKey) {
		return nil, nil, bad
	}
	return &authority{cert, priv}, encode("CERTIFICATE", cert.Raw), nil
}

// requested reads the key a machine asks a certificate for. Nothing but the
// key is taken from the request.
func requested(request string) (ed25519.PublicKey, error) {
	bad := errors.New("csr 需要是本机生成的 Ed25519 证书签名请求（PEM）")
	block, _ := pem.Decode([]byte(request))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, bad
	}
	csr, e := x509.ParseCertificateRequest(block.Bytes)
	if e != nil || csr.CheckSignature() != nil {
		return nil, bad
	}
	pub, ok := csr.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, bad
	}
	return pub, nil
}

// certify signs a machine's own public key as the given identity. The
// fingerprint it returns is the pin of that key.
func (h *hub) certify(pub ed25519.PublicKey, identity string) (certificate []byte, fingerprint string, expires time.Time, err error) {
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return nil, "", expires, e
	}
	now := time.Now()
	expires = now.AddDate(1, 0, 0)
	if expires.After(h.ca.cert.NotAfter) {
		expires = h.ca.cert.NotAfter
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: identity}, NotBefore: now.Add(-5 * time.Minute), NotAfter: expires,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, t, h.ca.cert, pub, h.ca.key)
	if e != nil {
		return nil, "", expires, e
	}
	cert, e := x509.ParseCertificate(der)
	if e != nil {
		return nil, "", expires, e
	}
	return encode("CERTIFICATE", der), keyPin(cert), cert.NotAfter.UTC(), nil
}

// --- changes -------------------------------------------------------------------

// hubError is a refusal with the status and code the API reports.
type hubError struct {
	status     int
	code, text string
}

func (e *hubError) Error() string { return e.text }

func refusal(status int, code, text string) *hubError { return &hubError{status, code, text} }

var errUnavailable = refusal(503, "unavailable", "门户数据库暂时不可用，请稍后再试。")

// cleanName validates a name a person typed. It ends up in commands and in
// the text handed to an assistant, so control characters never get in.
func cleanName(s string, most int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > most || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		// Invisible characters and the ones that reorder text would let one
		// name pass for another on the page where a person decides. The two
		// joiners stay: several scripts and emoji are written with them.
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d' {
			return "", false
		}
	}
	return s, true
}

// audit records who did what. The action itself has already happened and is
// not undone when the record cannot be written; that it is missing is said
// where whoever runs the hub will see it.
func (h *hub) audit(uid int64, action, subject, origin string) {
	if h.store.exec("INSERT INTO wb_audit (at, uid, action, subject, origin) VALUES (?, ?, ?, ?, ?)", time.Now().UnixMilli(), uid, action, subject, origin) != nil && h.svc != nil {
		h.svc.journal.add("warn", "", "", "audit_lost", "操作记录没有写进数据库："+action+"。请检查数据库是否可用")
	}
}

// owned returns one of the account's bridges, by id or by its name.
func (h *hub) owned(uid int64, ref string) *hubBridge {
	if b := h.bridges[ref]; b != nil && b.User == uid {
		return b
	}
	for _, b := range h.bridges {
		if b.User == uid && b.Name == ref {
			return b
		}
	}
	return nil
}

func (h *hub) count(uid int64) (n int) {
	for _, b := range h.bridges {
		if b.User == uid {
			n++
		}
	}
	return n
}

// room is how many bridges the relay can still hold. Out of the relay's
// connection limit every bridge needs its base pool of idle slots, and as
// much again for the slots that are carrying a stream while the device tops
// the pool up.
func (h *hub) room() int {
	g := h.svc.engine()
	if g == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return g.Limit/(2*max(g.Pool, 1)) - len(g.routes) - len(h.bridges)
}

func (h *hub) createBridge(u *hubUser, name, origin string) (*hubBridge, *hubError) {
	name, ok := cleanName(name, 48)
	if !ok {
		return nil, refusal(422, "invalid", "名字需要 1–48 个字符，不能包含换行、不可见或改变文字方向的字符。")
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	taken, n := h.owned(u.ID, name) != nil, h.count(u.ID)
	h.mu.RUnlock()
	switch {
	case taken:
		return nil, refusal(409, "conflict", "你已经有一台同名的电脑。")
	case n >= h.cfg.Load().Limits.Bridges:
		return nil, refusal(409, "quota", fmt.Sprintf("每个账号最多 %d 台电脑，请先移除不用的。", h.cfg.Load().Limits.Bridges))
	case h.room() <= 0:
		return nil, refusal(409, "quota", "服务器的容量已满，暂时不能增加新的电脑。")
	}
	b := &hubBridge{ID: randomID("b-", 12), User: u.ID, Name: name, Created: time.Now().UTC().Truncate(time.Second), Link: randomID("", linkLength)}
	if h.store.exec("INSERT INTO wb_bridges (id, uid, name, created, paused, link) VALUES (?, ?, ?, ?, 0, ?)", b.ID, b.User, b.Name, b.Created.Unix(), b.Link) != nil {
		return nil, errUnavailable
	}
	h.mu.Lock()
	h.bridges[b.ID] = b
	h.links[b.Link] = b.ID
	h.mu.Unlock()
	h.audit(u.ID, "bridge.create", b.ID, origin)
	return b, nil
}

func (h *hub) editBridge(u *hubUser, id string, name *string, paused *bool, origin string) *hubError {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	b := h.bridges[id]
	mine := b != nil && b.User == u.ID
	h.mu.RUnlock()
	if !mine {
		return refusal(404, "not_found", "找不到这台电脑。")
	}
	if name != nil {
		clean, ok := cleanName(*name, 48)
		if !ok {
			return refusal(422, "invalid", "名字需要 1–48 个字符，不能包含换行、不可见或改变文字方向的字符。")
		}
		h.mu.RLock()
		other := h.owned(u.ID, clean)
		h.mu.RUnlock()
		if other != nil && other != b {
			return refusal(409, "conflict", "你已经有一台同名的电脑。")
		}
		if h.store.exec("UPDATE wb_bridges SET name = ? WHERE id = ?", clean, id) != nil {
			return errUnavailable
		}
		h.mu.Lock()
		b.Name = clean
		h.mu.Unlock()
		h.audit(u.ID, "bridge.rename", id, origin)
	}
	if paused != nil {
		flag := 0
		if *paused {
			flag = 1
		}
		if h.store.exec("UPDATE wb_bridges SET paused = ? WHERE id = ?", flag, id) != nil {
			return errUnavailable
		}
		h.mu.Lock()
		b.Paused = *paused
		h.mu.Unlock()
		if *paused {
			h.cut(func(route, _ string) bool { return route == id })
			h.audit(u.ID, "bridge.pause", id, origin)
		} else {
			h.audit(u.ID, "bridge.resume", id, origin)
		}
	}
	return nil
}

func (h *hub) deleteBridge(u *hubUser, id, origin string) *hubError {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	b := h.bridges[id]
	mine := b != nil && b.User == u.ID
	h.mu.RUnlock()
	if !mine {
		return refusal(404, "not_found", "找不到这台电脑。")
	}
	if h.store.tx(func(run func(string, ...any) error) error {
		if e := run("DELETE FROM wb_identities WHERE bridge = ?", id); e != nil {
			return e
		}
		return run("DELETE FROM wb_bridges WHERE id = ?", id)
	}) != nil {
		return errUnavailable
	}
	h.mu.Lock()
	delete(h.bridges, id)
	delete(h.links, b.Link)
	if b.device != nil {
		delete(h.ids, b.device.ID)
	}
	for _, a := range b.access {
		delete(h.ids, a.ID)
	}
	h.mu.Unlock()
	// The register no longer knows the route, so nothing new gets in. What is
	// connected is closed now.
	h.cut(func(route, _ string) bool { return route == id })
	var t *tunnel
	if g := h.svc.engine(); g != nil {
		t = g.forget(id)
	}
	h.retire(id, t)
	h.audit(u.ID, "bridge.delete", id, origin)
	return nil
}

func (h *hub) revoke(u *hubUser, bridge, identity, origin string) *hubError {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	b, id := h.bridges[bridge], h.ids[identity]
	ok := b != nil && b.User == u.ID && id != nil && id.Bridge == bridge
	h.mu.RUnlock()
	if !ok {
		return refusal(404, "not_found", "找不到这项登记。")
	}
	if e := h.drop(b, id); e != nil {
		return e
	}
	h.audit(u.ID, "identity.revoke", identity, origin)
	return nil
}

// drop removes one identity and closes its connections. The caller holds wmu.
func (h *hub) drop(b *hubBridge, id *hubIdentity) *hubError {
	if h.store.exec("DELETE FROM wb_identities WHERE id = ?", id.ID) != nil {
		return errUnavailable
	}
	h.mu.Lock()
	delete(h.ids, id.ID)
	if b.device == id {
		b.device = nil
	}
	b.access = slices.DeleteFunc(b.access, func(a *hubIdentity) bool { return a == id })
	h.mu.Unlock()
	h.cut(func(_, identity string) bool { return identity == id.ID })
	return nil
}

type enrolment struct {
	bridge      *hubBridge
	identity    *hubIdentity
	certificate []byte
}

// enrolAsk is what a machine asks for when it enrols.
type enrolAsk struct {
	ref, role, csr, label string
	resume                string // a bridge of the account that lost its computer and gets this one back
	create, replace       bool
	unique                bool // take a free name when this one belongs to another computer
	// Set for a sign-in somebody approved in the browser, which is for one
	// outcome only: fresh never joins a bridge that exists, exact joins the
	// one named by ref or nothing.
	fresh, exact bool
}

// enrol registers one machine for a bridge and signs its key.
func (h *hub) enrol(u *hubUser, ask enrolAsk, origin string) (*enrolment, *hubError) {
	ref, role, request, label, create, replace := ask.ref, ask.role, ask.csr, ask.label, ask.create, ask.replace
	if role != "device" && role != "access" {
		return nil, refusal(422, "invalid", "role 请填 device 或 access。")
	}
	if label == "" {
		label = map[string]string{"device": "设备端", "access": "接入端"}[role]
	}
	label, ok := cleanName(label, 48)
	if !ok {
		return nil, refusal(422, "invalid", "label 最多 48 个字符，不能包含换行、不可见或改变文字方向的字符。")
	}
	// Before anything is created: a request that cannot be signed must not
	// leave an empty bridge behind.
	pub, bad := requested(request)
	if bad != nil {
		return nil, refusal(422, "invalid", bad.Error())
	}
	ref = strings.TrimSpace(ref)
	switch {
	case ask.exact:
	case ask.fresh && ask.unique:
		ref = h.unused(u.ID, ref)
	case ask.fresh:
	default:
		if again := h.vacant(u.ID, ask.resume); again != "" && role == "device" {
			ref = again
		} else if ask.unique && role == "device" && !replace {
			ref = h.spare(u.ID, ref)
		}
	}
	h.mu.RLock()
	b := h.owned(u.ID, ref)
	if ask.exact && (b == nil || b.ID != ref) {
		b = nil
	}
	h.mu.RUnlock()
	switch {
	case b == nil && ask.exact:
		return nil, refusal(404, "not_found", "你批准时的那台电脑刚刚被移除了。请重新运行 whale up。")
	case b != nil && ask.fresh:
		// It appeared after the person agreed to a new place. Its address
		// is not part of what they agreed to.
		return nil, refusal(409, "conflict", "这个名字刚刚被你账号里的另一台电脑占用了。请重新运行 whale up。")
	}
	if b == nil {
		if !create {
			return nil, refusal(404, "not_found", "找不到这台电脑，请核对名称，或加上 create 让门户新建。")
		}
		var e *hubError
		if b, e = h.createBridge(u, ref, origin); e != nil {
			// Two machines enrolling at once may both try to create it. One
			// that was promised a place of its own does not share it.
			h.mu.RLock()
			b = h.owned(u.ID, ref)
			h.mu.RUnlock()
			if b == nil || ask.fresh {
				return nil, e
			}
		}
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	current := h.bridges[b.ID] == b
	old := b.device
	n := len(b.access)
	if role == "access" {
		old = nil
		for _, a := range b.access {
			if a.Label == label {
				old = a
			}
		}
	}
	h.mu.RUnlock()
	switch {
	case !current:
		return nil, refusal(404, "not_found", "这台电脑刚刚被移除。")
	case old != nil && !replace && role == "device":
		return nil, refusal(409, "conflict", "这个名字已经登记了一台电脑。如果就是这一台（重装或恢复），请加 --replace，原来的登记立即失效；如果是另一台，请换个名字。")
	case role == "access" && (old == nil || !replace) && n >= h.cfg.Load().Limits.Access:
		return nil, refusal(409, "quota", fmt.Sprintf("每台电脑最多 %d 个接入端，请先吊销不用的。", h.cfg.Load().Limits.Access))
	}
	id := &hubIdentity{ID: randomID("h-", 12), Bridge: b.ID, Role: role, Label: label, Created: time.Now().UTC().Truncate(time.Second)}
	cert, fingerprint, expires, e := h.certify(pub, id.ID)
	if e != nil {
		return nil, errUnavailable
	}
	id.Fingerprint, id.Expires = fingerprint, expires.Truncate(time.Second)
	if old != nil && replace {
		if e := h.drop(b, old); e != nil {
			return nil, e
		}
		h.audit(u.ID, "identity.replace", old.ID, origin)
	}
	if h.store.exec("INSERT INTO wb_identities (id, bridge, role, label, fingerprint, created, expires) VALUES (?, ?, ?, ?, ?, ?, ?)",
		id.ID, id.Bridge, id.Role, id.Label, id.Fingerprint, id.Created.Unix(), id.Expires.Unix()) != nil {
		return nil, errUnavailable
	}
	h.mu.Lock()
	h.ids[id.ID] = id
	if role == "device" {
		b.device = id
	} else {
		b.access = append(b.access, id)
	}
	h.mu.Unlock()
	h.audit(u.ID, "identity.enrol", id.ID, origin)
	return &enrolment{b, id, cert}, nil
}

// disable switches an account off or on again. Off takes its sessions away
// and closes every tunnel it owns.
func (h *hub) disable(admin *hubUser, uid int64, off bool, origin string) (*hubUser, *hubError) {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.mu.RLock()
	u := h.users[uid]
	h.mu.RUnlock()
	if u == nil {
		return nil, refusal(404, "not_found", "找不到这个用户。")
	}
	if off && uid == admin.ID {
		return nil, refusal(409, "conflict", "不能停用自己的账号。")
	}
	flag := 0
	if off {
		flag = 1
	}
	if h.store.tx(func(run func(string, ...any) error) error {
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
	h.mu.Lock()
	u.Disabled = off
	routes := map[string]bool{}
	for _, b := range h.bridges {
		if b.User == uid {
			routes[b.ID] = true
		}
	}
	h.mu.Unlock()
	if off {
		h.cut(func(route, _ string) bool { return routes[route] })
		h.audit(admin.ID, "user.disable", strconv.FormatInt(uid, 10), origin)
	} else {
		h.audit(admin.ID, "user.enable", strconv.FormatInt(uid, 10), origin)
	}
	return u, nil
}
