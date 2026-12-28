package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/logs"
	"whalebridge/internal/tunnel"
)

// portsFrom is where the ports begin that listener takes in this package. The
// tests of internal/tunnel have the ones after them.
const portsFrom = 25000

// hubRig is a relay with a hub, a stand-in for GitHub and helpers that act
// like a browser and like the command line.
type hubRig struct {
	t      *testing.T
	root   string
	relay  *tunnel.Service
	hub    *hub.Hub
	base   string
	github *httptest.Server
	echo   net.Listener
	target string // where the next device forwards to, the echo server when empty

	app    string // the callback address the stand-in's OAuth App names: where it sends people back
	former bool   // the hub lists addresses it had before

	mu         sync.Mutex
	challenges map[string]string // state → PKCE challenge seen at the authorize step
	says       map[string]any    // what the stand-in answers about an account beyond, or instead of, the usual
	asked      map[string]string // PKCE challenge → the way back that request named, "" when it named none
	services   []*tunnel.Service
	fleets     []*agent.Fleet
}

const hubTestSecret = "0123456789abcdef0123456789abcdef01234567"

// hubTables are the tables a hub ever made: those of this layout and those
// of the one before.
var hubTables = []string{"wb_meta", "wb_users", "wb_sessions", "wb_keys", "wb_devices", "wb_services", "wb_totals", "wb_usage", "wb_audit", "wb_bridges", "wb_identities", "wb_accounts", "wb_packs", "wb_device_packs", "wb_orders",
	"wb_traffic_hours", "wb_traffic_days", "wb_direct", "wb_facts", "wb_events", "wb_logins"}

// unmetered lifts what a hub allows one address, and one machine, in signed
// requests. A test waits for things to happen by asking the hub from one
// address every few milliseconds. At 240 a minute, a wait that took longer
// than two seconds or so was refused from then on, whatever had happened in
// the meantime, and failed for that and nothing else: on a machine that is
// busy, about as often as the machine was slow. The limit itself is looked at
// by TestSignedRequestsAreCounted, which puts it back.
func unmetered(t *testing.T) {
	was := hub.SignedPerMinute
	hub.SignedPerMinute = 1 << 20
	t.Cleanup(func() { hub.SignedPerMinute = was })
}

// hubStage starts the rig. With WHALEBRIDGE_TEST_POSTGRES set to a database
// address the hub keeps its records there instead of in SQLite; the hub's
// tables are dropped first, so point it at a database made for tests.
func hubStage(t *testing.T, tune func(*hub.Config)) *hubRig {
	t.Helper()
	unmetered(t)
	r := &hubRig{t: t, root: t.TempDir(), challenges: map[string]string{}, asked: map[string]string{}, echo: listener(t)}
	go echoServer(r.echo)
	relay, admin, web := listener(t), listener(t), listener(t)
	r.base = "http://" + web.Addr().String()
	r.app = r.base + "/auth/github/callback"
	kit := filepath.Join(r.root, "kit")
	must(t, hub.Initialize(tunnel.Options{Dir: kit, Server: relay.Addr().String(), Listen: relay.Addr().String(), Admin: admin.Addr().String(), Hub: r.base, Web: web.Addr().String()}))
	dir := filepath.Join(kit, "relay")
	r.tune(filepath.Join(dir, "bridge.yaml"))

	r.github = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/token":
			q.ParseForm()
			sum := sha256.Sum256([]byte(q.Form.Get("code_verifier")))
			r.mu.Lock()
			known := false
			for _, c := range r.challenges {
				known = known || c == base64.RawURLEncoding.EncodeToString(sum[:])
			}
			// The way back is named here as it was when the code was asked for,
			// or not at all. A test that went to GitHub by hand, at a hub that
			// has not moved, had the App's own address named.
			back, named := r.asked[base64.RawURLEncoding.EncodeToString(sum[:])]
			if !named {
				back = r.app
			}
			r.mu.Unlock()
			if known && (q.Form.Get("redirect_uri") != back || q.Form.Has("redirect_uri") != (back != "")) {
				json.NewEncoder(w).Encode(map[string]string{"error": "redirect_uri_mismatch"})
				return
			}
			if q.Form.Get("client_secret") != hubTestSecret || q.Form.Get("client_id") != "Iv1.testclient" || !known || q.Header.Get("Accept") != "application/json" {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"access_token": q.Form.Get("code"), "token_type": "bearer"})
		case "/user":
			id, login, _ := strings.Cut(strings.TrimPrefix(q.Header.Get("Authorization"), "Bearer "), ":")
			n, e := strconv.ParseInt(id, 10, 64)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			answer := map[string]any{"id": n, "login": login, "name": nil, "avatar_url": "https://avatars.githubusercontent.com/u/" + id + "?v=4"}
			r.mu.Lock()
			maps.Copy(answer, r.says)
			r.mu.Unlock()
			json.NewEncoder(w).Encode(answer)
		default:
			w.WriteHeader(404)
		}
	}))

	var c hub.Config
	raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
	must(t, e)
	must(t, yaml.Unmarshal(raw, &c))
	c.GitHub.ClientID = "Iv1.testclient"
	c.Admins = []string{"captain"}
	must(t, os.WriteFile(filepath.Join(dir, "github.secret"), []byte(hubTestSecret+"\n"), 0600))
	if dsn := os.Getenv("WHALEBRIDGE_TEST_POSTGRES"); dsn != "" {
		c.Database = dsn
		must(t, os.WriteFile(filepath.Join(dir, "database.secret"), []byte(os.Getenv("WHALEBRIDGE_TEST_POSTGRES_PASSWORD")), 0600))
	}
	if tune != nil {
		tune(&c)
	}
	r.former = len(c.Aliases) > 0
	raw, e = yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
	if c.Database != "" {
		// A database nobody has opened before, which the SQLite file of every
		// other run is. Not through the hub's own store: that would first
		// bring up to date, or refuse, whatever the test before left there.
		db, e := sql.Open("postgres", hub.SettingsOf(loadTest(t, filepath.Join(dir, "bridge.yaml"))).DSN)
		must(t, e)
		for _, table := range hubTables {
			_, e = db.Exec("DROP TABLE IF EXISTS " + table)
			must(t, e)
		}
		must(t, db.Close())
	}
	relay.Close()
	admin.Close()
	web.Close()
	agent.Adjust = quicken
	t.Cleanup(func() {
		agent.Adjust = nil
		for _, f := range r.fleets {
			f.Close()
		}
		for i := len(r.services) - 1; i >= 0; i-- {
			r.services[i].Close()
		}
		if r.relay != nil {
			r.relay.Close()
		}
		r.github.Close()
		r.echo.Close()
	})
	r.relay = launch(t, filepath.Join(dir, "bridge.yaml"))
	r.hub = hub.Of(r.relay)
	r.hub.Endpoint.Authorize, r.hub.Endpoint.Token, r.hub.Endpoint.User = r.github.URL+"/authorize", r.github.URL+"/token", r.github.URL+"/user"
	return r
}

// tune shortens the timers of a generated configuration for tests.
func (r *hubRig) tune(path string) {
	r.t.Helper()
	c := loadTest(r.t, path).Config
	c.Pool, c.BurstPool = min(c.Pool, 4), 0
	c.Heartbeat, c.Pong, c.Handshake, c.Dial = 150*time.Millisecond, time.Second, 2*time.Second, time.Second
	c.Wait, c.Drain, c.RetryMin, c.RetryMax, c.SelfTest = 600*time.Millisecond, 250*time.Millisecond, 100*time.Millisecond, 300*time.Millisecond, 0
	writeTest(r.t, path, c)
}

// restart stops the relay with its hub and starts it again, with the relay's
// configuration changed on the way when asked.
func (r *hubRig) restart(change func(*tunnel.Config)) {
	r.t.Helper()
	path := filepath.Join(r.root, "kit", "relay", "bridge.yaml")
	r.relay.Close()
	if change != nil {
		c := loadTest(r.t, path).Config
		change(&c)
		writeTest(r.t, path, c)
	}
	r.relay = launch(r.t, path)
	r.hub = hub.Of(r.relay)
	r.hub.Endpoint.Authorize, r.hub.Endpoint.Token, r.hub.Endpoint.User = r.github.URL+"/authorize", r.github.URL+"/token", r.github.URL+"/user"
}

// browser is an HTTP client that keeps cookies and never follows redirects.
func browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// signIn walks a browser through the GitHub sign-in as the given account and
// reports where the hub sent it afterwards.
func (r *hubRig) signIn(b *http.Client, id int64, login, next string) string {
	r.t.Helper()
	return r.returned(b, r.sent(b, next), id, login)
}

// sent starts a sign-in: the hub sends the browser to GitHub. It reports the
// state the request carried, which GitHub hands back.
func (r *hubRig) sent(b *http.Client, next string) string {
	r.t.Helper()
	target := r.base + "/auth/github"
	if next != "" {
		target += "?next=" + url.QueryEscape(next)
	}
	res, e := b.Get(target)
	must(r.t, e)
	res.Body.Close()
	to, e := url.Parse(res.Header.Get("Location"))
	must(r.t, e)
	if res.StatusCode != 302 || !strings.HasPrefix(to.String(), r.github.URL+"/authorize?") {
		r.t.Fatalf("登录没有跳到 GitHub：%d %s", res.StatusCode, to)
	}
	q := to.Query()
	// A hub names its own address as the way back, and none while it lists
	// addresses it had before.
	want := r.base + "/auth/github/callback"
	if r.former {
		want = ""
	}
	if q.Get("client_id") != "Iv1.testclient" || q.Get("redirect_uri") != want || q.Has("redirect_uri") != (want != "") || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "" {
		r.t.Fatalf("授权参数不对：%v", q)
	}
	// GitHub sends the person to the one address its App names, and shows
	// an error instead when the request names another.
	if want != "" && want != r.app {
		r.t.Fatalf("GitHub 会拒绝这次登录：请求里的回调地址 %s 不是 App 里登记的 %s", want, r.app)
	}
	r.mu.Lock()
	r.challenges[q.Get("state")] = q.Get("code_challenge")
	r.asked[q.Get("code_challenge")] = want
	r.mu.Unlock()
	return q.Get("state")
}

// returned is GitHub sending the browser back as the given account, to the
// address its App names. It reports where the hub sent the browser then.
func (r *hubRig) returned(b *http.Client, state string, id int64, login string) string {
	r.t.Helper()
	res, e := b.Get(r.app + "?code=" + url.QueryEscape(strconv.FormatInt(id, 10)+":"+login) + "&state=" + url.QueryEscape(state))
	must(r.t, e)
	res.Body.Close()
	// An address the hub had before sends the browser on to where the hub is now.
	if res.StatusCode == http.StatusPermanentRedirect {
		on := res.Header.Get("Location")
		if !strings.HasPrefix(on, r.base+"/auth/github/callback?") {
			r.t.Fatalf("老地址把回跳转到了 %s", on)
		}
		res, e = b.Get(on)
		must(r.t, e)
		res.Body.Close()
	}
	if res.StatusCode != 302 {
		r.t.Fatalf("回跳返回 %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}

// do sends one API request. A string credential is used as an API key; a
// browser sends its cookies and, unless bare is set, the anti-forgery header.
func (r *hubRig) do(who any, method, path string, body, out any) int {
	r.t.Helper()
	var payload io.Reader
	if body != nil {
		raw, e := json.Marshal(body)
		must(r.t, e)
		payload = bytes.NewReader(raw)
	}
	req, e := http.NewRequest(method, r.base+path, payload)
	must(r.t, e)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := browser()
	switch v := who.(type) {
	case string:
		req.Header.Set("Authorization", "Bearer "+v)
	case *http.Client:
		client = v
		if method != "GET" {
			req.Header.Set("X-Whale-Hub", "1")
		}
	case bareBrowser:
		client = v.Client
	}
	res, e := client.Do(req)
	must(r.t, e)
	defer res.Body.Close()
	raw, e := io.ReadAll(res.Body)
	must(r.t, e)
	if out != nil && len(raw) > 0 {
		if e := json.Unmarshal(raw, out); e != nil {
			r.t.Fatalf("%s %s 的回答不是 JSON：%s", method, path, raw)
		}
	}
	return res.StatusCode
}

// bareBrowser is a signed-in browser that leaves the anti-forgery header out,
// as a page on another site would.
type bareBrowser struct{ *http.Client }

func (r *hubRig) newKey(b *http.Client, scopes ...string) string {
	r.t.Helper()
	var out struct {
		Secret string
		Key    struct{ ID, Prefix string }
	}
	if code := r.do(b, "POST", "/api/v1/keys", map[string]any{"name": "测试", "ttl": 3600, "scopes": scopes}, &out); code != 201 || !hubapi.ValidKey.MatchString(out.Secret) || out.Key.Prefix != out.Secret[:12] {
		r.t.Fatalf("创建密钥失败：%d %+v", code, out)
	}
	return out.Secret
}

// quicken shortens the timers of the engines a signed-in computer runs, the
// way tune does for a relay. What these tests are about passes through the
// relay, where the hub counts and limits it, so two computers do not connect
// directly unless a test says so with direct.
func quicken(c *tunnel.Config) {
	c.Direct = "off"
	c.Pool, c.BurstPool = min(c.Pool, 4), 0
	c.Heartbeat, c.Pong, c.Handshake, c.Dial = 150*time.Millisecond, time.Second, 2*time.Second, time.Second
	c.Wait, c.Drain, c.RetryMin, c.RetryMax = 600*time.Millisecond, 250*time.Millisecond, 100*time.Millisecond, 300*time.Millisecond
}

// device signs a computer in with an API key, the way "whale login" does
// where WHALE_KEY is set, into a state directory of its own.
func (r *hubRig) device(key, name string, replace bool) (*agent.Machine, error) {
	r.t.Helper()
	r.t.Setenv("WHALE_KEY", key)
	dir := filepath.Join(r.root, "state-"+name)
	var prior *agent.LocalState
	if _, e := agent.OpenMachine(dir); e != nil && !isNotEnrolled(e) {
		if prior, e = agent.ReadState(dir); e != nil {
			return nil, e
		}
	}
	return agent.Enlist(context.Background(), dir, agent.LoginOptions{Hub: r.base, Name: name, Replace: replace}, prior, func(string, ...any) {})
}

func isNotEnrolled(e error) bool { return e == agent.ErrNotEnrolled }

// offer has a device offer the rig's echo server, or r.target when set, as a
// service of the given template.
func (r *hubRig) offer(m *agent.Machine, template, name, mode string) (*cli.Addition, error) {
	r.t.Helper()
	target := r.target
	if target == "" {
		target = r.echo.Addr().String()
	}
	a, e := cli.AddService(context.Background(), m, cli.AddOptions{Template: template, Name: name, Mode: mode, Target: target, Yes: true})
	if e != nil {
		return nil, e
	}
	s, e := agent.ReadState(m.Dir)
	must(r.t, e)
	m.State = s
	return a, nil
}

// run keeps a device connected the way its background service would, without
// the housekeeping: one engine for the device and one for each service.
func (r *hubRig) run(m *agent.Machine) *agent.Fleet {
	r.t.Helper()
	f, e := agent.NewFleet(m, logs.NewJournal())
	must(r.t, e)
	f.Apply(m.State.Services, nil)
	r.fleets = append(r.fleets, f)
	return f
}

// seen asks the hub, as the device, what it has of it.
func (r *hubRig) seen(m *agent.Machine) *agent.StatusSeen {
	r.t.Helper()
	v, e := m.Status(context.Background())
	must(r.t, e)
	return v
}

// ready waits until the hub says a service of the device can be reached.
func (r *hubRig) ready(m *agent.Machine, name string) agent.ServiceSeen {
	r.t.Helper()
	var last agent.ServiceSeen
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		for _, s := range r.seen(m).Device.Services {
			if s.Name == name {
				if last = s; s.State == "ready" {
					return s
				}
			}
		}
	}
	r.t.Fatalf("服务 %s 没有就绪：%+v", name, last)
	return last
}

// reach opens the access side of a service on a device, as "whale connect"
// does, and returns the loopback address that leads to it.
func (r *hubRig) reach(m *agent.Machine, ref string) (local string, e error) {
	r.t.Helper()
	where, e := cli.Resolved(context.Background(), m, ref)
	if e != nil {
		return "", e
	}
	// A port that is free is found, given back, and listened on. In between
	// the system may hand it to something else, and then another is found.
	for try := 0; ; try++ {
		l := listener(r.t)
		local = l.Addr().String()
		l.Close()
		cfg, e := cli.AccessTo(m, where.Route, local)
		if e != nil {
			return "", e
		}
		s, e := tunnel.Serve(cfg, false)
		if e != nil && try < 5 && strings.Contains(e.Error(), "监听失败") {
			continue
		}
		if e != nil {
			return "", e
		}
		r.services = append(r.services, s)
		return local, nil
	}
}

// echoes reports whether what is written to an address comes back.
func comesBack(t *testing.T, address, text string) bool {
	t.Helper()
	c, e := net.DialTimeout("tcp", address, 2*time.Second)
	if e != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Write([]byte(text)); e != nil {
		return false
	}
	got := make([]byte, len(text))
	_, e = io.ReadFull(c, got)
	return e == nil && string(got) == text
}
