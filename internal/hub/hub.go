package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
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

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
	"whalebridge/internal/wire"
)

// The hub is the control plane of a relay: people sign in with GitHub, enrol
// their devices, and each device registers the services it offers. It runs
// inside the relay process and is the relay's directory of run-time routes.
//
// It decides who may reach what, and nothing else. It never learns a private
// key or a destination: a device sends a signing request for a key it
// generated itself, and where a service leads stays in the device's own file.
// It cannot widen what a device offers either: only a request the device
// signs can open a service further than it was.

// Config is hub.yaml, which sits beside the relay's bridge.yaml. The file
// being there is what switches the hub on.
type Config struct {
	URL         string   // the address people open in a browser
	Listen      string   // loopback address the reverse proxy forwards to
	Relay       string   // what devices dial, as in the relay certificate
	Database    string   `yaml:",omitempty"` // postgres://user@host:port/name, empty for the bundled SQLite file
	Proxies     []string `yaml:",omitempty"` // networks whose proxy_header is believed
	ProxyHeader string   `yaml:"proxy_header,omitempty"`
	GitHub      struct {
		ClientID string `yaml:"client_id,omitempty"`
	} `yaml:"github,omitempty"`
	Admins []string     `yaml:",omitempty"` // GitHub logins or numeric ids
	Allow  []string     `yaml:",omitempty"` // empty admits every GitHub account
	Block  []string     `yaml:",omitempty"`
	Limits Limits       `yaml:",omitempty"`
	Region string       `yaml:",omitempty"`
	Repo   string       `yaml:",omitempty"`
	Tunnel TunnelConfig `yaml:",omitempty"`
}

// Limits bounds what one account may hold and use.
type Limits struct {
	Devices  int   `yaml:",omitempty"` // devices per account
	Services int   `yaml:",omitempty"` // services per device
	Keys     int   // API keys per account
	Streams  int   // simultaneous requests per service
	Quota    int64 `yaml:",omitempty"` // bytes an account may move in a calendar month, 0 for no limit
	Rate     int64 `yaml:",omitempty"` // bytes per second one stream may move, 0 for the relay's own rate

	// As files written before 0.4 name them. bridges is read as devices;
	// access has no counterpart any more and is only accepted.
	Bridges int `yaml:",omitempty"`
	Access  int `yaml:",omitempty"`
}

// TunnelConfig gives mapped web services names of their own, apart from the
// hub's: https://<label>.<domain>. A page served there is the service's, with
// its own cookies, and can touch nothing of the hub or of another service.
type TunnelConfig struct {
	Domain string `yaml:",omitempty"`
}

type hubSettings struct {
	Config
	Origin  string `json:"-" yaml:"-"` // scheme and host of URL
	host    string // host of URL without a port, in lower case
	Secure  bool   `json:"-" yaml:"-"`
	Secret  string `json:"-" yaml:"-"` // GitHub OAuth client secret, empty while sign-in is not set up
	DSN     string `json:"-" yaml:"-"` // complete database address, empty for SQLite
	proxies []*net.IPNet
	digest  [32]byte
}

const Repo = "https://github.com/Birditch/WhaleBridge"

var (
	validAccount = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})|[0-9]{1,15})$`)
	validClient  = regexp.MustCompile(`^[A-Za-z0-9._-]{8,80}$`)
	validHeader  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	validDomain  = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

// Load reads hub.yaml and its secrets. It returns nil when the relay has
// no hub.
func Load(dir string) (*hubSettings, error) {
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
	s.Limits = Limits{Keys: 10, Streams: 32}
	s.Repo = Repo
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s.Config); err != nil {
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
	s.Origin, s.Secure, s.host = u.Scheme+"://"+u.Host, u.Scheme == "https", strings.ToLower(u.Hostname())
	if !tunnel.Addr(s.Listen, true) {
		return nil, errors.New("hub.yaml listen 请使用 127.0.0.1:端口，公网的 HTTPS 交给反向代理")
	}
	if !tunnel.Addr(s.Relay, false) {
		return nil, errors.New("hub.yaml relay 请填写设备拨号的中继地址 host:port")
	}
	for _, list := range [][]string{s.Admins, s.Allow, s.Block} {
		for _, v := range list {
			if !validAccount.MatchString(v) {
				return nil, errors.New("hub.yaml admins/allow/block 请填写 GitHub 用户名或数字 ID")
			}
		}
	}
	l := &s.Limits
	// A file from before 0.4 says bridges where this one says devices.
	if l.Devices == 0 {
		if l.Devices = l.Bridges; l.Devices == 0 {
			l.Devices = 5
		}
	}
	if l.Services == 0 {
		l.Services = 8
	}
	if l.Devices < 1 || l.Devices > 1000 || l.Services < 1 || l.Services > 64 || l.Keys < 1 || l.Keys > 100 || l.Streams < 1 || l.Streams > 4096 ||
		l.Bridges < 0 || l.Access < 0 {
		return nil, errors.New("hub.yaml limits 需要 devices 1..1000、services 1..64、keys 1..100、streams 1..4096")
	}
	if l.Quota < 0 || l.Rate < 0 || l.Rate != 0 && l.Rate < 4096 {
		return nil, errors.New("hub.yaml limits 的 quota 是每个账号每月可以经过的字节数，rate 是每条连接每秒的字节数（至少 4096），0 表示不限")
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
	if d := s.Tunnel.Domain; d != "" {
		// The hub's own name under the tunnel domain would be taken for a
		// service. A tunnel domain beside or below the hub's name is the same
		// site to a browser, which is why every cookie of the hub carries the
		// __Host- prefix: no other name can set or shadow one.
		switch {
		case d != strings.ToLower(d) || len(d) > 190 || !validDomain.MatchString(d):
			return nil, errors.New("hub.yaml tunnel.domain 请填写一个小写的域名，例如 t.example.net；它和它的所有子域名都要解析到这台服务器")
		case d == s.host || strings.HasSuffix(s.host, "."+d):
			return nil, errors.New("hub.yaml tunnel.domain 不能是门户自己的域名，也不能是它的上级域名：服务的页面要和门户分开")
		}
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
		s.Secret = strings.TrimSpace(string(secret))
		if len(s.Secret) < 16 || len(s.Secret) > 256 || strings.ContainsAny(s.Secret, "\r\n \t") {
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
		s.DSN = d.String()
	}
	copy(s.digest[:], h.Sum(nil))
	return s, nil
}

// Listed reports whether an account is named in a list, by login or by id.
// An entry made of digits is an id and nothing else: GitHub lets a login be
// all digits too, and whoever registered the number of an administrator as
// their name would otherwise pass for them.
func Listed(list []string, login string, id int64) bool {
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

func (s *hubSettings) admin(u *hubUser) bool { return Listed(s.Admins, u.Login, u.ID) }

// Welcome reports whether an account may sign in at all.
func (s *hubSettings) Welcome(login string, id int64) bool {
	if Listed(s.Block, login, id) {
		return false
	}
	return len(s.Allow) == 0 || Listed(s.Allow, login, id) || Listed(s.Admins, login, id)
}

// --- storage -----------------------------------------------------------------

// hubStore keeps the hub's records in PostgreSQL or in a SQLite file. Every
// statement is written once, in the subset both understand.
type hubStore struct {
	DB *sql.DB
	pg bool
}

// hubSchemaVersion is the layout of the tables below. A database of an older
// layout is brought up to it when the hub starts, see hubmigrate.go; one of a
// newer layout is refused.
const hubSchemaVersion = "2"

const Schema = `
CREATE TABLE IF NOT EXISTS wb_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_users (id BIGINT PRIMARY KEY, login TEXT NOT NULL, name TEXT NOT NULL, avatar TEXT NOT NULL,
 created BIGINT NOT NULL, seen BIGINT NOT NULL, disabled BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_sessions (hash TEXT PRIMARY KEY, uid BIGINT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_keys (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL, scopes TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0, used_count BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_devices (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, fingerprint TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL DEFAULT 0, platform TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '',
 UNIQUE (uid, name));
CREATE TABLE IF NOT EXISTS wb_services (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, device TEXT NOT NULL, name TEXT NOT NULL, proto TEXT NOT NULL,
 mode TEXT NOT NULL, paused BIGINT NOT NULL DEFAULT 0, link TEXT NOT NULL DEFAULT '', host TEXT NOT NULL DEFAULT '', allow TEXT NOT NULL DEFAULT '',
 created BIGINT NOT NULL, UNIQUE (device, name));
CREATE TABLE IF NOT EXISTS wb_totals (route TEXT PRIMARY KEY, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_usage (uid BIGINT NOT NULL, period TEXT NOT NULL, bytes BIGINT NOT NULL, PRIMARY KEY (uid, period));
CREATE TABLE IF NOT EXISTS wb_audit (at BIGINT NOT NULL, uid BIGINT NOT NULL, action TEXT NOT NULL, subject TEXT NOT NULL, origin TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS wb_audit_at ON wb_audit (at);
CREATE INDEX IF NOT EXISTS wb_sessions_uid ON wb_sessions (uid);
CREATE INDEX IF NOT EXISTS wb_keys_uid ON wb_keys (uid);
CREATE INDEX IF NOT EXISTS wb_devices_uid ON wb_devices (uid);
CREATE INDEX IF NOT EXISTS wb_services_device ON wb_services (device);
`

var errHubStore = errors.New("门户数据库不可用，请检查数据库地址、口令、权限和磁盘空间")

func OpenStore(dsn, dir string) (*hubStore, error) {
	s := &hubStore{pg: dsn != ""}
	var e error
	if s.pg {
		if s.DB, e = sql.Open("postgres", dsn); e != nil {
			return nil, errHubStore
		}
		s.DB.SetMaxOpenConns(8)
		s.DB.SetMaxIdleConns(2)
		s.DB.SetConnMaxIdleTime(5 * time.Minute)
	} else {
		file := filepath.Join(dir, "hub.db")
		if os.MkdirAll(dir, 0700) != nil {
			return nil, errHubStore
		}
		f, e := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil || f.Close() != nil {
			return nil, errHubStore
		}
		if s.DB, e = sql.Open("sqlite", file); e != nil {
			return nil, errHubStore
		}
		s.DB.SetMaxOpenConns(1)
		if _, e = s.DB.Exec("PRAGMA busy_timeout=3000"); e != nil {
			s.DB.Close()
			return nil, errHubStore
		}
	}
	// A database that is still starting is given a little time.
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		e = s.DB.PingContext(ctx)
		cancel()
		if e == nil {
			break
		}
		if attempt == 4 {
			s.DB.Close()
			return nil, errHubStore
		}
		time.Sleep(2 * time.Second)
	}
	for _, stmt := range strings.Split(Schema, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if e = s.Exec(stmt); e != nil {
			s.DB.Close()
			return nil, errHubStore
		}
	}
	// A database nobody has opened before is of this layout. One that says it
	// is of an older layout is brought up to this one, once, in one step.
	version, e := s.meta("schema", hubSchemaVersion)
	if e == nil && version == "1" {
		if e = s.migrate1(); e == nil {
			version = hubSchemaVersion
		} else {
			s.DB.Close()
			return nil, fmt.Errorf("门户数据库没能从旧版本的格式升级，原来的数据没有改动：%w", e)
		}
	}
	if e != nil {
		s.DB.Close()
		return nil, errHubStore
	}
	if version != hubSchemaVersion {
		s.DB.Close()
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
func (s *hubStore) Exec(query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	_, e := s.DB.ExecContext(ctx, s.q(query), args...) //nolint:gosec // G701: see above
	return e
}

// tx runs several statements as one change.
func (s *hubStore) tx(f func(run func(query string, args ...any) error) error) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	return s.txWithin(ctx, f)
}

func (s *hubStore) txWithin(ctx context.Context, f func(run func(query string, args ...any) error) error) error {
	tx, e := s.DB.BeginTx(ctx, nil)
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

func (s *hubStore) Row(dest []any, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	return s.DB.QueryRowContext(ctx, s.q(query), args...).Scan(dest...) //nolint:gosec // G701: see exec
}

func (s *hubStore) rows(scan func(*sql.Rows) error, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	rows, e := s.DB.QueryContext(ctx, s.q(query), args...)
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
	if e := s.Exec("INSERT INTO wb_meta (k, v) VALUES (?, ?) ON CONFLICT (k) DO NOTHING", key, initial); e != nil {
		return "", e
	}
	var v string
	e := s.Row([]any{&v}, "SELECT v FROM wb_meta WHERE k = ?", key)
	return v, e
}

// --- records -----------------------------------------------------------------

type hubUser struct {
	ID                  int64
	Login, Name, Avatar string
	Created, Seen       time.Time
	Disabled            bool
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

	// Wmu serialises changes and is never taken by the relay's data path. mu
	// guards the maps below and is only ever held for a few instructions, so a
	// slow database cannot stall a connection that is being admitted.
	Wmu      sync.Mutex
	Mu       sync.RWMutex
	Users    map[int64]*hubUser
	Devices  map[string]*Device
	Services map[string]*Service
	links    map[string]string           // secret of an address → service
	hosts    map[string]string           // label of a public name → service
	totals   map[string]hubCount         // traffic already written down, per route
	marks    map[*tunnel.Tunnel]hubCount // how much of a live counter that includes
	dirty    map[string]bool
	Period   string          // the month usage is counted for, as 2006-01
	Usage    map[int64]int64 // bytes each account has moved in it
	Owed     map[int64]bool  // accounts whose usage has changed since it was written down
	capped   map[int64]bool  // accounts over their quota, whose streams have been closed

	web      *http.Server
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
		Usage: map[int64]int64{}, Owed: map[int64]bool{}, capped: map[int64]bool{},
		Flows: map[string]hubFlow{}, Grants: map[string]*hubGrant{}, Polls: map[string]*hubGrant{}, Tickets: map[string]*Ticket{},
		Replays: map[string]time.Time{}, passes: map[string]*hubPass{}, probing: map[string]bool{}, stop: make(chan struct{}),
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
	born, e := store.meta("born", strconv.FormatInt(time.Now().Unix(), 10))
	if e != nil {
		return fail(errHubStore)
	}
	sec, _ := strconv.ParseInt(born, 10, 64)
	h.Born = time.Unix(sec, 0).UTC()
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
	_ = h.Store.Exec("DELETE FROM wb_sessions WHERE expires < ?", now.Unix())
	if last := h.pruned.Load(); now.Unix()-last >= 3600 && h.pruned.CompareAndSwap(last, now.Unix()) {
		_ = h.Store.Exec("DELETE FROM wb_audit WHERE at < ?", now.Add(-AuditKeep).UnixMilli())
		_ = h.Store.Exec("DELETE FROM wb_usage WHERE period < ?", now.UTC().AddDate(0, -usageKeep, 0).Format("2006-01"))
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
	h.Store.DB.Close()
}

// caution says what in a configuration is allowed but unwise. A GitHub login
// can be changed, and the name its owner gave up is free for anyone to take, so
// an administrator written by login is whoever holds that name today.
func (h *Hub) caution(cfg *hubSettings) {
	if h.svc == nil {
		return
	}
	if names := cfg.renamable(); len(names) > 0 {
		h.svc.Journal.Add("warn", "", "", "admin_by_name", "hub.yaml 的 admins 按用户名写了 "+strings.Join(names, "、")+
			"：GitHub 用户名可以更改，原来的名字随后谁都能注册，拿到它的人就成了管理员。请换成不会变的数字 ID（https://api.github.com/users/<用户名> 返回的 id）")
	}
	if cfg.Limits.Quota == 0 && len(cfg.Allow) == 0 {
		h.svc.Journal.Add("warn", "", "", "no_quota", "hub.yaml 没有设置 limits.quota，而任何 GitHub 账号都可以登录：每个账号能经过这台服务器的流量没有上限。按流量计费的主机请设一个每月额度")
	}
	if cfg.Limits.Access != 0 {
		h.svc.Journal.Add("info", "", "", "limit_unused", "hub.yaml 的 limits.access 从 0.4 起不再使用：同一账号的设备之间能不能互访，由每个服务自己的名单决定")
	}
}

// Apply takes over a changed hub.yaml. Policy takes effect at once; what the
// process is bound to needs a restart.
func (h *Hub) Apply(read any) error {
	next, ok := read.(*hubSettings)
	if !ok {
		return errors.New("hub.yaml 没有读出来，请重新启动")
	}
	old := h.Cfg.Load()
	if old.digest == next.digest {
		return nil
	}
	if old.Listen != next.Listen || old.DSN != next.DSN || old.Origin != next.Origin {
		return errors.New("hub.yaml 的 url、listen 或 database 变化，请重新启动")
	}
	h.Cfg.Store(next)
	h.caution(next)
	h.Brief.Store(nil)
	// An account the new lists shut out loses what it has connected, as one
	// an administrator switches off does. Its devices stay enrolled, and come
	// back by themselves once the lists let the account in again.
	h.Mu.RLock()
	routes := map[string]bool{}
	for _, d := range h.Devices {
		if u := h.Users[d.User]; u != nil && !u.Disabled && old.Welcome(u.Login, u.ID) && !next.Welcome(u.Login, u.ID) {
			routes[d.ID] = true
			for _, s := range d.services {
				routes[s.ID] = true
			}
		}
	}
	h.Mu.RUnlock()
	// A quota that was changed is applied anew by the next round of settle:
	// accounts it no longer holds back are let in at once, see over.
	if next.Limits.Quota != old.Limits.Quota {
		h.Mu.Lock()
		h.capped = map[int64]bool{}
		h.Mu.Unlock()
	}
	if len(routes) > 0 && h.svc != nil {
		h.cut(func(route, _ string) bool { return routes[route] })
		h.svc.Journal.Add("warn", "", "", "accounts_barred", fmt.Sprintf("hub.yaml 的名单变化后，有账号不再被允许使用：已断开它们的 %d 条线路，登记保留", len(routes)))
	}
	return nil
}

// barred reports whether an account may not use the hub right now: switched
// off by an administrator, or shut out by the lists in hub.yaml. What it has
// enrolled stays, and nothing of it is carried.
func (h *Hub) barred(u *hubUser) bool {
	return u == nil || u.Disabled || !h.Cfg.Load().Welcome(u.Login, u.ID)
}

// over reports whether an account has used up what it may move this month.
// The caller holds mu.
func (h *Hub) over(uid int64) bool {
	q := h.Cfg.Load().Limits.Quota
	return q > 0 && h.Usage[uid] >= q
}

// --- the relay's directory ----------------------------------------------------

// Admits answers the relay, which has checked the certificate itself: issued
// by this hub and not expired. A device is let in on the route that carries
// its own name, to say that it is there, and as the device side of the
// services it offers. On the other side of a service it is let in when it
// belongs to the same account and the service's list has it.
func (h *Hub) Admits(route, identity, fingerprint, key string, device bool) bool {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	d := h.Devices[identity]
	if d == nil || !d.Holds(fingerprint, key) || h.barred(h.Users[d.User]) {
		return false
	}
	if route == identity {
		return device
	}
	s := h.Services[route]
	if s == nil {
		return false
	}
	if device {
		return s.Device == identity
	}
	return s.User == d.User && s.allows(identity)
}

// Presence reports whether a route is the one a device says it is there on.
// Such a route carries no streams.
func (h *Hub) Presence(route string) bool {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	return h.Devices[route] != nil
}

// Refusal says why a route carries nothing for the time being, 0 when it does.
func (h *Hub) Refusal(route string) byte {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	if d := h.Devices[route]; d != nil {
		if h.barred(h.Users[d.User]) {
			return wire.WhyPaused
		}
		return 0
	}
	s := h.Services[route]
	switch {
	case s == nil || s.Paused:
		return wire.WhyPaused
	// An account that is switched off or shut out has all its services switched
	// off. The relay asks this again after registering a stream, which is what
	// stops one that came in while the account was being closed.
	case h.barred(h.Users[s.User]):
		return wire.WhyPaused
	case h.over(s.User):
		return wire.WhyQuota
	}
	return 0
}

func (h *Hub) Streams(string) int { return h.Cfg.Load().Limits.Streams }

func (h *Hub) Rate(string) int64 { return h.Cfg.Load().Limits.Rate }

// cut closes the relay connections of the selected routes or identities.
func (h *Hub) cut(match func(route, identity string) bool) {
	if g := h.svc.Engine(); g != nil && g.Management != nil {
		g.Management.Kick(match)
	}
}

// --- traffic totals ------------------------------------------------------------

// Settle adds what the live counters gained since the last call to the totals
// and to what each account has used this month, and writes both down. With
// final set the engine is gone for good.
func (h *Hub) Settle(g *tunnel.Engine, final bool) {
	if g == nil {
		return
	}
	now := time.Now().UTC()
	period := now.Format("2006-01")
	quota := h.Cfg.Load().Limits.Quota
	var closing []int64 // accounts that have just used up their month
	type glimpse struct {
		id, platform, version string
	}
	var online []glimpse
	h.Mu.Lock()
	if period != h.Period {
		h.Period, h.Usage, h.Owed, h.capped = period, map[int64]int64{}, map[int64]bool{}, map[int64]bool{}
	}
	for _, t := range g.Tunnels() {
		now, mark := counters(t), h.marks[t]
		if now != mark {
			gain := hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams}
			h.totals[t.Name] = h.totals[t.Name].plus(gain)
			h.dirty[t.Name] = true
			if s := h.Services[t.Name]; s != nil && gain.up+gain.down > 0 {
				h.Usage[s.User] += gain.up + gain.down
				h.Owed[s.User] = true
				if quota > 0 && h.Usage[s.User] >= quota && !h.capped[s.User] {
					h.capped[s.User] = true
					closing = append(closing, s.User)
				}
			}
		}
		if final {
			delete(h.marks, t)
		} else {
			h.marks[t] = now
		}
		if d := h.Devices[t.Name]; d != nil && !final {
			if st := t.Snapshot(); st.Online && (time.Since(d.Seen) > 10*time.Minute || st.Version != "" && (st.Version != d.Version || st.Platform != d.Platform)) {
				d.Seen = time.Now().UTC().Truncate(time.Second)
				if st.Version != "" {
					d.Version, d.Platform = st.Version, st.Platform
				}
				online = append(online, glimpse{d.ID, d.Platform, d.Version})
			}
		}
	}
	pending := map[string]hubCount{}
	for route := range h.dirty {
		pending[route] = h.totals[route]
	}
	used := map[int64]int64{}
	for uid := range h.Owed {
		used[uid] = h.Usage[uid]
	}
	shut := map[string]bool{}
	for _, uid := range closing {
		for _, s := range h.Services {
			if s.User == uid {
				shut[s.ID] = true
			}
		}
	}
	h.Mu.Unlock()
	for route, c := range pending {
		if h.Store.Exec(`INSERT INTO wb_totals (route, up, down, streams) VALUES (?, ?, ?, ?)
 ON CONFLICT (route) DO UPDATE SET up = excluded.up, down = excluded.down, streams = excluded.streams`, route, c.up, c.down, c.streams) != nil {
			continue // stays dirty and is written with the next round
		}
		h.Mu.Lock()
		if h.totals[route] == c {
			delete(h.dirty, route)
		}
		h.Mu.Unlock()
	}
	for uid, n := range used {
		if h.Store.Exec(`INSERT INTO wb_usage (uid, period, bytes) VALUES (?, ?, ?)
 ON CONFLICT (uid, period) DO UPDATE SET bytes = excluded.bytes`, uid, period, n) != nil {
			continue
		}
		h.Mu.Lock()
		if h.Period == period && h.Usage[uid] == n {
			delete(h.Owed, uid)
		}
		h.Mu.Unlock()
	}
	for _, d := range online {
		// When a device was last seen is for display. A round that misses it
		// is made up for by the next.
		_ = h.Store.Exec("UPDATE wb_devices SET seen = ?, platform = ?, version = ? WHERE id = ?", now.Unix(), d.platform, d.version, d.id)
	}
	// Also after a reload, when the engine that is gone was the one to reach the
	// limit: the one in its place already has streams.
	if len(shut) > 0 {
		h.cut(func(route, _ string) bool { return shut[route] })
		if h.svc != nil {
			h.svc.Journal.Add("warn", "", "", "quota_reached", fmt.Sprintf("有 %d 个账号用完了本月的流量额度：它们的服务到下个月之前不再转发，设备的登记保留", len(closing)))
		}
	}
}

// traffic is a route's total including what its live tunnel has not yet had
// written down. The caller holds mu.
func (h *Hub) traffic(route string, t *tunnel.Tunnel) hubCount {
	c := h.totals[route]
	if t != nil {
		now, mark := counters(t), h.marks[t]
		c = c.plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
	}
	return c
}

// retire folds the totals of a removed route into the site-wide remainder, so
// the public sums never go down. What it moved since the last round of settle
// is still its account's: removing a service is no way around the quota.
func (h *Hub) retire(uid int64, route string, t *tunnel.Tunnel) {
	h.Mu.Lock()
	c, counted := h.traffic(route, t), h.totals[route]
	if gain := c.up + c.down - counted.up - counted.down; gain > 0 {
		h.Usage[uid] += gain
		h.Owed[uid] = true
	}
	delete(h.totals, route)
	delete(h.dirty, route)
	if t != nil {
		delete(h.marks, t)
	}
	h.totals[""] = h.totals[""].plus(c)
	h.dirty[""] = true
	h.Mu.Unlock()
	// A row that stays behind belongs to no service and is counted nowhere.
	_ = h.Store.Exec("DELETE FROM wb_totals WHERE route = ?", route)
}

// --- changes -------------------------------------------------------------------

// hubError is a refusal with the status and code the API reports.
type hubError struct {
	Status     int
	Code, Text string
}

func (e *hubError) Error() string { return e.Text }

func refusal(status int, code, text string) *hubError { return &hubError{status, code, text} }

var errUnavailable = refusal(503, "unavailable", "门户数据库暂时不可用，请稍后再试。")

const badDeviceName = "设备的名字需要 1–48 个字符，不能包含 /、换行、不可见或改变文字方向的字符。"

// DeviceName validates what a device is called. A slash is kept out because
// the command line writes a service of another device as device/service.
func DeviceName(s string) (string, bool) {
	s, ok := hubapi.CleanName(s, 48)
	return s, ok && !strings.Contains(s, "/")
}

// Audit records who did what. The action itself has already happened and is
// not undone when the record cannot be written; that it is missing is said
// where whoever runs the hub will see it.
func (h *Hub) Audit(uid int64, action, subject, origin string) {
	if h.Store.Exec("INSERT INTO wb_audit (at, uid, action, subject, origin) VALUES (?, ?, ?, ?, ?)", time.Now().UnixMilli(), uid, action, subject, origin) != nil && h.svc != nil {
		h.svc.Journal.Add("warn", "", "", "audit_lost", "操作记录没有写进数据库："+action+"。请检查数据库是否可用")
	}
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
	resume            string // the device this machine was before its key was taken away
	replace           bool   // take the place of the device that has the name
	unique            bool   // take a free name when this one belongs to another device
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
	if !version.Valid.MatchString(ask.version) {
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
	h.Mu.RUnlock()
	limit := h.Cfg.Load().Limits.Devices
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
		if h.Store.Exec("INSERT INTO wb_devices (id, uid, name, fingerprint, created, expires, seen, platform, version) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)",
			d.ID, d.User, d.Name, fingerprint, now.Unix(), expires.Unix(), ask.platform, ask.version) != nil {
			return nil, nil, errUnavailable
		}
	} else if h.Store.Exec("UPDATE wb_devices SET fingerprint = ?, expires = ?, platform = ?, version = ? WHERE id = ?", fingerprint, expires.Unix(), ask.platform, ask.version, d.ID) != nil {
		return nil, nil, errUnavailable
	}
	h.Mu.Lock()
	d.Fingerprint, d.Expires, d.Platform, d.Version = fingerprint, expires, ask.platform, ask.version
	h.Devices[d.ID] = d
	h.Mu.Unlock()
	if held {
		// The machine that had the place is out: its key is no longer the
		// device's, and what it has connected is closed now.
		h.cut(func(_, identity string) bool { return identity == d.ID })
		h.Audit(u.ID, "device.replace", d.ID, origin)
	}
	h.Audit(u.ID, "device.enrol", d.ID, origin)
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
	h.Audit(u.ID, "device.rename", id, origin)
	return nil
}

// revokeDevice takes a device's key away. The machine that held it is out at
// once. The place stays, with the services and their addresses, for the
// machine that is enrolled in its stead.
func (h *Hub) revokeDevice(u *hubUser, id, origin string) *hubError {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	d, e := h.mine(u, id)
	if e != nil {
		return e
	}
	if h.Store.Exec("UPDATE wb_devices SET fingerprint = '' WHERE id = ?", id) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	d.Fingerprint = ""
	h.Mu.Unlock()
	h.cut(func(_, identity string) bool { return identity == id })
	h.Audit(u.ID, "device.revoke", id, origin)
	return nil
}

// deleteDevice removes a device for good, with everything it offers.
func (h *Hub) deleteDevice(u *hubUser, id, origin string) *hubError {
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
	h.Mu.RUnlock()
	if h.Store.tx(func(run func(string, ...any) error) error {
		for s, left := range lists {
			if e := run("UPDATE wb_services SET allow = ? WHERE id = ?", strings.Join(left, ","), s.ID); e != nil {
				return e
			}
		}
		if e := run("DELETE FROM wb_services WHERE device = ?", id); e != nil {
			return e
		}
		return run("DELETE FROM wb_devices WHERE id = ?", id)
	}) != nil {
		return errUnavailable
	}
	h.Mu.Lock()
	gone := map[string]bool{id: true}
	delete(h.Devices, id)
	for _, s := range d.services {
		gone[s.ID] = true
		h.unlist(s)
	}
	for s, left := range lists {
		s.Allow = left
	}
	h.Mu.Unlock()
	// The register no longer knows the device, so nothing new gets in. What
	// is connected is closed now.
	h.cut(func(route, identity string) bool { return gone[route] || identity == id })
	for route := range gone {
		var t *tunnel.Tunnel
		if g := h.svc.Engine(); g != nil {
			t = g.Forget(route)
		}
		h.retire(u.ID, route, t)
	}
	h.Audit(u.ID, "device.delete", id, origin)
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
		h.cut(func(route, _ string) bool { return routes[route] })
		h.Audit(admin.ID, "user.disable", strconv.FormatInt(uid, 10), origin)
	} else {
		h.Audit(admin.ID, "user.enable", strconv.FormatInt(uid, 10), origin)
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
