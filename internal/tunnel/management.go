package tunnel

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"whalebridge/internal/wire"
)

//go:embed console.html
var console []byte

var (
	consoleStyleTag  = regexp.MustCompile(`(?is)<style[^>]*>(.*?)</style\s*>`)
	consoleScriptTag = regexp.MustCompile(`(?is)<script[^>]*>(.*?)</script\s*>`)
)

func consolePolicy() string {
	hashes := func(re *regexp.Regexp) string {
		var out []string
		for _, m := range re.FindAllSubmatch(console, -1) {
			sum := sha256.Sum256(m[1])
			out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
		if len(out) == 0 {
			return "'none'"
		}
		return strings.Join(out, " ")
	}
	return "default-src 'none'; script-src " + hashes(consoleScriptTag) + "; style-src " + hashes(consoleStyleTag) + "; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
}

var consoleCSP = consolePolicy()

type Rule struct {
	Key    string
	Alias  string
	Paused bool
	// Cap restricts simultaneous access requests (including those queued).
	Cap      int
	Revision int
}
type peer struct {
	route, identity string
	visitor         bool
	ready           bool // an access side's connection kept for later: no visitor yet
	cap             int  // a cap the hub sets on its own routes, 0 for none
}

// narrow combines two caps on simultaneous requests, where 0 means none.
func narrow(a, b int) int {
	if a == 0 || b != 0 && b < a {
		return b
	}
	return a
}

// Kick closes every admitted connection the predicate selects.
func (m *management) Kick(match func(route, identity string) bool) {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	for conn, p := range m.peers {
		if match(p.route, p.identity) {
			conn.Close()
		}
	}
}

type management struct {
	Mu     sync.Mutex
	db     *sql.DB
	rules  map[string]Rule
	peers  map[net.Conn]peer
	visits map[string]int
	kept   map[string]int // connections kept ready for later, by route
}

func openManagement(dir string) (*management, error) {
	failure := errors.New("管理数据库不可用，请检查目录权限、空间、文件和版本")
	file := filepath.Join(dir, "management.db")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, failure
	}
	f, e := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil || f.Close() != nil {
		return nil, failure
	}
	address := file
	if testing.Testing() {
		// The rules of a test do not have to last through a power cut, and a
		// test must not wait for the disk: see platform.Lasting. Outside a
		// test every change is flushed.
		address += "?_pragma=synchronous(OFF)"
	}
	db, e := sql.Open("sqlite", address)
	if e != nil {
		return nil, failure
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	var schema int
	if db.QueryRow("PRAGMA user_version").Scan(&schema) != nil || schema > 1 {
		return nil, failure
	}
	if _, e = db.Exec(`PRAGMA busy_timeout=3000;
 CREATE TABLE IF NOT EXISTS rules (
 key TEXT PRIMARY KEY, alias TEXT NOT NULL, paused INTEGER NOT NULL,
 cap INTEGER NOT NULL, revision INTEGER NOT NULL);
 PRAGMA user_version=1;`); e != nil {
		return nil, failure
	}
	m := &management{db: db, rules: map[string]Rule{}, peers: map[net.Conn]peer{}, visits: map[string]int{}, kept: map[string]int{}}
	rows, e := db.Query("SELECT key,alias,paused,cap,revision FROM rules")
	if e != nil {
		return nil, failure
	}
	defer rows.Close()
	for rows.Next() {
		var r Rule
		if rows.Scan(&r.Key, &r.Alias, &r.Paused, &r.Cap, &r.Revision) != nil {
			return nil, failure
		}
		m.rules[r.Key] = r
	}
	if rows.Err() != nil {
		return nil, failure
	}
	ok = true
	return m, nil
}

// enter admits an authenticated, authorised connection, or returns the reason
// it is declined: whyPaused or whyCap.
func (m *management) enter(c net.Conn, p peer) byte {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	r := m.rules["route/"+p.route]
	if r.Paused || m.rules["peer/"+p.identity].Paused {
		return wire.WhyPaused
	}
	if p.visitor {
		if limit := narrow(r.Cap, p.cap); limit != 0 && m.visits[p.route] >= limit {
			return wire.WhyCap
		}
		m.visits[p.route]++
	}
	if p.ready {
		// A route of the hub's has no more connections kept ready than it may
		// carry at once. One of them costs whoever holds it nothing, and all
		// of them come out of what the relay has for everybody. A route of
		// the configuration file is held by identities its operator named.
		if p.cap != 0 && m.kept[p.route] >= narrow(r.Cap, p.cap) {
			return wire.WhyCap
		}
		m.kept[p.route]++
	}
	m.peers[c] = p
	return 0
}

// activate turns an admitted warm connection into a visitor, or returns the
// reason it may not become one.
func (m *management) activate(c net.Conn) byte {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	p, ok := m.peers[c]
	r := m.rules["route/"+p.route]
	switch {
	case !ok || p.visitor:
		return wire.WhyClosing
	case r.Paused || m.rules["peer/"+p.identity].Paused:
		return wire.WhyPaused
	case narrow(r.Cap, p.cap) != 0 && m.visits[p.route] >= narrow(r.Cap, p.cap):
		return wire.WhyCap
	}
	if p.ready {
		m.release(p.route)
	}
	p.visitor, p.ready = true, false
	m.peers[c] = p
	m.visits[p.route]++
	return 0
}

// release gives back one connection kept ready. The caller holds the lock.
func (m *management) release(route string) {
	if m.kept[route]--; m.kept[route] <= 0 {
		delete(m.kept, route)
	}
}

// paused reports whether the route or its device identity is paused.
func (m *management) paused(route, device string) bool {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	return m.rules["route/"+route].Paused || m.rules["peer/"+device].Paused
}
func (m *management) leave(c net.Conn) {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	p, ok := m.peers[c]
	delete(m.peers, c)
	if ok && p.visitor {
		if m.visits[p.route]--; m.visits[p.route] <= 0 {
			delete(m.visits, p.route)
		}
	}
	if ok && p.ready {
		m.release(p.route)
	}
}
func (m *management) list(c Config) map[string]Rule {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	out := map[string]Rule{}
	add := func(key string) { v := m.rules[key]; v.Key = key; out[key] = v }
	for id := range c.Pins {
		add("peer/" + id)
	}
	for _, r := range c.Routes {
		add("route/" + r.Name)
	}
	return out
}
func badAlias(s string) bool {
	if utf8.RuneCountInString(s) > 48 {
		return true
	}
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

func (m *management) edit(c Config, r Rule) int {
	if _, ok := m.list(c)[r.Key]; !ok || r.Cap < 0 || r.Cap > c.Limit || strings.HasPrefix(r.Key, "peer/") && r.Cap != 0 || badAlias(r.Alias) {
		return 400
	}
	m.Mu.Lock()
	defer m.Mu.Unlock()
	if m.rules[r.Key].Revision != r.Revision {
		return 409
	}
	r.Revision++
	if _, e := m.db.Exec(`INSERT INTO rules VALUES(?,?,?,?,?)
 ON CONFLICT(key) DO UPDATE SET alias=excluded.alias,paused=excluded.paused,cap=excluded.cap,revision=excluded.revision`, r.Key, r.Alias, r.Paused, r.Cap, r.Revision); e != nil {
		return 503
	}
	m.rules[r.Key] = r
	if r.Paused {
		for conn, p := range m.peers {
			if r.Key == "route/"+p.route || r.Key == "peer/"+p.identity {
				conn.Close()
			}
		}
	}
	return 204
}
func sameAdminOrigin(r *http.Request) bool {
	if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	if orig := r.Header.Get("Origin"); orig != "" {
		u, e := url.Parse(orig)
		if e != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return true
}

func (s *Service) admin(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Security-Policy", consoleCSP)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(console)
	case "/rule":
		if r.Method != "POST" || r.Header.Get("X-Whale-Admin") != "edit" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || !sameAdminOrigin(r) {
			w.WriteHeader(403)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		var rule Rule
		if dec.Decode(&rule) != nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.current == nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(s.management.edit(s.current.Config, rule))
	default:
		http.NotFound(w, r)
	}
}

// Stamp renders a time for the API: RFC 3339 in UTC, or null when unset.
func Stamp(t time.Time) any {
	if t.IsZero() || t.Unix() <= 0 {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}
