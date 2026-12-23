package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// hubRig is a relay with a hub, a stand-in for GitHub and helpers that act
// like a browser and like the command line.
type hubRig struct {
	t      *testing.T
	root   string
	relay  *service
	hub    *hub
	base   string
	github *httptest.Server
	echo   net.Listener
	target string // where the next device forwards to, the echo server when empty

	mu         sync.Mutex
	challenges map[string]string // state → PKCE challenge seen at the authorize step
	services   []*service
}

const hubTestSecret = "0123456789abcdef0123456789abcdef01234567"

// hubStage starts the rig. With WHALEBRIDGE_TEST_POSTGRES set to a database
// address the hub keeps its records there instead of in SQLite; the tables
// are emptied first, so point it at a database made for tests.
func hubStage(t *testing.T, tune func(*HubConfig)) *hubRig {
	t.Helper()
	r := &hubRig{t: t, root: t.TempDir(), challenges: map[string]string{}, echo: listener(t)}
	go echoServer(r.echo)
	relay, admin, web := listener(t), listener(t), listener(t)
	r.base = "http://" + web.Addr().String()
	kit := filepath.Join(r.root, "kit")
	must(t, initializeHub(options{dir: kit, server: relay.Addr().String(), listen: relay.Addr().String(), admin: admin.Addr().String(), hub: r.base, web: web.Addr().String()}))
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
			r.mu.Unlock()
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
			json.NewEncoder(w).Encode(map[string]any{"id": n, "login": login, "name": nil, "avatar_url": "https://avatars.githubusercontent.com/u/" + id + "?v=4"})
		default:
			w.WriteHeader(404)
		}
	}))

	var c HubConfig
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
	raw, e = yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
	if c.Database != "" {
		s := loadTest(t, filepath.Join(dir, "bridge.yaml"))
		store, e := openHubStore(s.portal.dsn, "")
		must(t, e)
		for _, table := range []string{"wb_meta", "wb_users", "wb_sessions", "wb_keys", "wb_bridges", "wb_identities", "wb_totals", "wb_audit"} {
			must(t, store.exec("DELETE FROM "+table+" WHERE 1 = 1"))
		}
		store.db.Close()
	}
	relay.Close()
	admin.Close()
	web.Close()
	t.Cleanup(func() {
		for i := len(r.services) - 1; i >= 0; i-- {
			r.services[i].close()
		}
		if r.relay != nil {
			r.relay.close()
		}
		r.github.Close()
		r.echo.Close()
	})
	r.relay = launch(t, filepath.Join(dir, "bridge.yaml"))
	r.hub = r.relay.hub
	r.hub.endpoint.authorize, r.hub.endpoint.token, r.hub.endpoint.user = r.github.URL+"/authorize", r.github.URL+"/token", r.github.URL+"/user"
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
func (r *hubRig) restart(change func(*Config)) {
	r.t.Helper()
	path := filepath.Join(r.root, "kit", "relay", "bridge.yaml")
	r.relay.close()
	if change != nil {
		c := loadTest(r.t, path).Config
		change(&c)
		writeTest(r.t, path, c)
	}
	r.relay = launch(r.t, path)
	r.hub = r.relay.hub
	r.hub.endpoint.authorize, r.hub.endpoint.token, r.hub.endpoint.user = r.github.URL+"/authorize", r.github.URL+"/token", r.github.URL+"/user"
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
	if q.Get("client_id") != "Iv1.testclient" || q.Get("redirect_uri") != r.base+"/auth/github/callback" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "" {
		r.t.Fatalf("授权参数不对：%v", q)
	}
	r.mu.Lock()
	r.challenges[q.Get("state")] = q.Get("code_challenge")
	r.mu.Unlock()
	res, e = b.Get(r.base + "/auth/github/callback?code=" + url.QueryEscape(strconv.FormatInt(id, 10)+":"+login) + "&state=" + url.QueryEscape(q.Get("state")))
	must(r.t, e)
	res.Body.Close()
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
	if code := r.do(b, "POST", "/api/v1/keys", map[string]any{"name": "测试", "ttl": 3600, "scopes": scopes}, &out); code != 201 || !validKey.MatchString(out.Secret) || out.Key.Prefix != out.Secret[:12] {
		r.t.Fatalf("创建密钥失败：%d %+v", code, out)
	}
	return out.Secret
}

// enlist enrols a machine the way the command line does and starts it.
func (r *hubRig) enlist(key, bridge, role, name string, replace bool) (dir string, e error) {
	r.t.Helper()
	r.t.Setenv("WHALE_KEY", key)
	dir = filepath.Join(r.root, name)
	o := joinOptions{hub: r.base, bridge: bridge, role: role, dir: dir, label: name, replace: replace}
	if role == "device" {
		if o.target = r.target; o.target == "" {
			o.target = r.echo.Addr().String()
		}
	} else {
		l := listener(r.t)
		o.local = l.Addr().String()
		l.Close()
	}
	if e = join(o); e != nil {
		return dir, e
	}
	r.tune(filepath.Join(dir, "bridge.yaml"))
	s := launch(r.t, filepath.Join(dir, "bridge.yaml"))
	r.services = append(r.services, s)
	return dir, nil
}

type bridgeJSON struct {
	ID, Name, State string
	Address         *string
	Paused          bool
	Device          *struct {
		ID, Label, Target string
		Online            bool
	}
	Access []struct {
		ID, Label string
		Online    bool
		Conns     int
	}
	Pool    struct{ Idle, Active int }
	Traffic struct{ Up, Down, Streams int64 }
	Probe   struct {
		State, Error string
		Ms           float64
	}
	Owner *struct {
		ID    int64
		Login string
	}
}

func (r *hubRig) bridge(who any, id string) (b bridgeJSON, code int) {
	r.t.Helper()
	code = r.do(who, "GET", "/api/v1/bridges/"+id, nil, &b)
	return b, code
}

func localOf(t *testing.T, dir string) string {
	t.Helper()
	return loadTest(t, filepath.Join(dir, "bridge.yaml")).Routes[0].Local
}

func TestHubEndToEnd(t *testing.T) {
	r := hubStage(t, nil)
	// The rig names its administrator by login, which a hub points out as it starts.
	if n := r.relay.journal.count("admin_by_name"); n != 1 {
		t.Fatalf("按用户名写的管理员在启动时应有一条提醒，记了 %d 条", n)
	}
	var sum struct {
		Signup                                      string
		SignedIn, Login                             bool
		Bridges, Ready, DevicesOnline, AccessOnline int
		StreamsTotal, BytesTotal                    int64
	}
	if code := r.do(nil, "GET", "/api/v1/public/summary", nil, &sum); code != 200 || sum.Signup != "open" || sum.SignedIn || !sum.Login || sum.Bridges != 0 {
		t.Fatalf("匿名汇总不对：%d %+v", code, sum)
	}
	if code := r.do(nil, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("未登录读取 me 应为 401，得到 %d", code)
	}
	b := browser()
	if to := r.signIn(b, 1001, "captain", ""); to != "/app" {
		t.Fatalf("登录后去了 %q", to)
	}
	var me struct {
		ID         int64
		Login, Hub string
		Admin      bool
		Relay      string
		Usage      struct{ Bridges, Keys int }
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, &me); code != 200 || me.ID != 1001 || me.Login != "captain" || !me.Admin || me.Hub != r.base || me.Relay == "" {
		t.Fatalf("me 不对：%d %+v", code, me)
	}
	key := r.newKey(b)

	devDir, e := r.enlist(key, "东京 Mac mini", "device", "mini", false)
	must(t, e)
	accDir, e := r.enlist(key, "东京 Mac mini", "access", "laptop", false)
	must(t, e)
	// The machine holds its own key; the hub's authority is stored apart from
	// the root that verifies the relay.
	root, _ := os.ReadFile(filepath.Join(devDir, "ca.crt"))
	issuer, _ := os.ReadFile(filepath.Join(devDir, "issuer.crt"))
	if bytes.Contains(root, bytes.TrimSpace(issuer)) || len(issuer) == 0 {
		t.Fatal("登记 CA 不应出现在验证中继用的 ca.crt 里")
	}
	if info, e := os.Stat(filepath.Join(devDir, "identity.key")); e != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("私钥权限不对：%v", e)
	}

	var list struct{ Bridges []bridgeJSON }
	if code := r.do(b, "GET", "/api/v1/bridges", nil, &list); code != 200 || len(list.Bridges) != 1 {
		t.Fatalf("隧道列表不对：%d %+v", code, list)
	}
	id := list.Bridges[0].ID
	eventually(t, func() bool { got, _ := r.bridge(b, id); return got.State == "ready" })
	local := localOf(t, accDir)
	payload := bytes.Repeat([]byte("whale"), 4000)
	eventually(t, func() bool { return call(local, payload) == nil })
	got, _ := r.bridge(key, id)
	if got.Name != "东京 Mac mini" || got.Device == nil || !got.Device.Online || got.Device.Target != "reachable" || got.Device.Label != "mini" ||
		len(got.Access) != 1 || got.Access[0].Label != "laptop" || got.Traffic.Streams < 1 || got.Traffic.Up < int64(len(payload)) || got.Traffic.Down < int64(len(payload)) {
		t.Fatalf("隧道详情不对：%+v", got)
	}
	eventually(t, func() bool { got, _ := r.bridge(b, id); return len(got.Access) == 1 && got.Access[0].Online })

	var probe struct {
		State, Error string
	}
	if code := r.do(b, "POST", "/api/v1/bridges/"+id+"/probe", nil, &probe); code != 200 || probe.State != "ok" {
		t.Fatalf("端到端检查没有通过：%d %+v", code, probe)
	}
	// The pool is still filling right after start, so readiness may lag the
	// first requests by a moment.
	eventually(t, func() bool {
		r.hub.brief.Store(nil)
		return r.do(b, "GET", "/api/v1/public/summary", nil, &sum) == 200 && sum.Ready == 1
	})
	if !sum.SignedIn || sum.Bridges != 1 || sum.DevicesOnline != 1 || sum.AccessOnline != 1 || sum.BytesTotal < int64(2*len(payload)) {
		t.Fatalf("汇总不对：%+v", sum)
	}

	// Totals survive what is written down, and keep counting.
	r.hub.settle(r.relay.engine(), false)
	must(t, call(local, payload))
	again, _ := r.bridge(b, id)
	if again.Traffic.Up < got.Traffic.Up+int64(len(payload)) || again.Traffic.Streams <= got.Traffic.Streams {
		t.Fatalf("流量累计倒退：之前 %+v 之后 %+v", got.Traffic, again.Traffic)
	}

	// Pausing refuses with a reason and resumes cleanly.
	if code := r.do(b, "PATCH", "/api/v1/bridges/"+id, map[string]any{"paused": true}, &got); code != 200 || got.State != "paused" {
		t.Fatalf("暂停失败：%d %+v", code, got)
	}
	if call(local, []byte("x")) == nil {
		t.Fatal("暂停后仍然可以通过")
	}
	if code := r.do(b, "PATCH", "/api/v1/bridges/"+id, map[string]any{"paused": false, "name": "改过的名字"}, &got); code != 200 || got.Name != "改过的名字" {
		t.Fatalf("恢复失败：%d %+v", code, got)
	}
	eventually(t, func() bool { return call(local, payload) == nil })

	// Revoking the access identity closes it at once and keeps it out.
	stream, e := net.Dial("tcp", local)
	must(t, e)
	defer stream.Close()
	_, e = stream.Write([]byte("hold"))
	must(t, e)
	hold := make([]byte, 4)
	stream.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, e = io.ReadFull(stream, hold)
	must(t, e)
	access := again.Access[0].ID
	if code := r.do(b, "DELETE", "/api/v1/bridges/"+id+"/identities/"+access, nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	stream.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e = stream.Read(hold); e == nil {
		t.Fatal("吊销后进行中的连接没有断开")
	}
	time.Sleep(700 * time.Millisecond)
	if call(local, []byte("x")) == nil {
		t.Fatal("吊销后的接入端仍然可以通过")
	}

	// Deleting the bridge disconnects the device and forgets the route, while
	// the site totals keep what it carried.
	before := r.hub.summarize(r.hub.cfg.Load()).Bytes
	if code := r.do(b, "DELETE", "/api/v1/bridges/"+id, nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	if _, code := r.bridge(b, id); code != 404 {
		t.Fatalf("删除后仍能读到隧道：%d", code)
	}
	if r.relay.engine().peek(id) != nil {
		t.Fatal("删除后中继仍保留这条隧道的状态")
	}
	r.hub.brief.Store(nil)
	if after := r.hub.summarize(r.hub.cfg.Load()); after.Bytes < before || after.Bridges != 0 {
		t.Fatalf("删除隧道后全站累计倒退：%d → %d", before, after.Bytes)
	}
	time.Sleep(500 * time.Millisecond)
	if r.hub.admits(id, got.Device.ID, "", "", true) || r.relay.engine().peek(id) != nil {
		t.Fatal("被删除的隧道又被重新接纳")
	}
}

func TestHubIsolation(t *testing.T) {
	r := hubStage(t, nil)
	alice, bob := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 2002, "bob", "")
	aliceKey, bobKey := r.newKey(alice), r.newKey(bob)
	devDir, e := r.enlist(aliceKey, "alice 的隧道", "device", "alice-mini", false)
	must(t, e)
	accDir, e := r.enlist(aliceKey, "alice 的隧道", "access", "alice-laptop", false)
	must(t, e)
	var list struct{ Bridges []bridgeJSON }
	r.do(alice, "GET", "/api/v1/bridges", nil, &list)
	if len(list.Bridges) != 1 {
		t.Fatalf("alice 应有 1 条隧道：%+v", list)
	}
	id := list.Bridges[0].ID
	eventually(t, func() bool { return call(localOf(t, accDir), []byte("ok")) == nil })

	// Another account sees nothing of it, through the browser or with a key.
	r.do(bob, "GET", "/api/v1/bridges", nil, &list)
	if len(list.Bridges) != 0 {
		t.Fatalf("bob 看到了别人的隧道：%+v", list)
	}
	for _, who := range []any{bob, bobKey} {
		if _, code := r.bridge(who, id); code != 404 {
			t.Fatalf("别的账号读到了隧道：%d", code)
		}
	}
	checks := []struct {
		method, path string
		body         any
	}{
		{"PATCH", "/api/v1/bridges/" + id, map[string]any{"paused": true}},
		{"DELETE", "/api/v1/bridges/" + id, nil},
		{"DELETE", "/api/v1/bridges/" + id + "/identities/" + list0(t, r, alice).Device.ID, nil},
		{"POST", "/api/v1/bridges/" + id + "/probe", nil},
		{"DELETE", "/api/v1/keys/" + aliceKey[4:12], nil},
	}
	for _, c := range checks {
		if code := r.do(bob, c.method, c.path, c.body, nil); code != 404 {
			t.Fatalf("%s %s 对别的账号应为 404，得到 %d", c.method, c.path, code)
		}
	}
	if code := r.do(bob, "GET", "/api/v1/bridges?all=1", nil, nil); code != 403 {
		t.Fatalf("普通账号查看全部隧道应为 403，得到 %d", code)
	}
	if code := r.do(bob, "GET", "/api/v1/admin/users", nil, nil); code != 403 {
		t.Fatalf("普通账号读取用户列表应为 403，得到 %d", code)
	}
	// Naming someone else's bridge by its id only ever makes one of your own.
	r.t.Setenv("WHALE_KEY", bobKey)
	bobDir := filepath.Join(r.root, "bob-mini")
	must(t, join(joinOptions{hub: r.base, bridge: id, role: "device", target: r.echo.Addr().String(), dir: bobDir}))
	r.do(bob, "GET", "/api/v1/bridges", nil, &list)
	if len(list.Bridges) != 1 || list.Bridges[0].ID == id || list.Bridges[0].Name != id {
		t.Fatalf("bob 的登记落到了别处：%+v", list)
	}
	if got, _ := r.bridge(alice, id); got.Device == nil || got.Device.Label != "alice-mini" || got.State != "ready" {
		t.Fatalf("alice 的隧道被动过：%+v", got)
	}

	// A valid certificate for one bridge opens no other: bob's machine, pointed
	// at alice's route, is turned away without an answer.
	c := loadTest(t, filepath.Join(bobDir, "bridge.yaml")).Config
	c.Routes[0].Name = id
	writeTest(t, filepath.Join(bobDir, "bridge.yaml"), c)
	r.tune(filepath.Join(bobDir, "bridge.yaml"))
	intruder := launch(t, filepath.Join(bobDir, "bridge.yaml"))
	r.services = append(r.services, intruder)
	time.Sleep(600 * time.Millisecond)
	if st := intruder.engine().routes[id].snapshot(); st.Online || st.Spare != 0 {
		t.Fatalf("别的账号的设备接上了这条隧道：%+v", st)
	}
	if got, _ := r.bridge(alice, id); got.Device.Label != "alice-mini" || !got.Device.Online {
		t.Fatalf("alice 的设备被顶替：%+v", got)
	}
	must(t, call(localOf(t, accDir), []byte("still mine")))

	// The administrator sees every bridge with its owner, and can switch an
	// account off, which closes its tunnels and its sessions.
	captain := browser()
	r.signIn(captain, 1001, "captain", "")
	r.do(captain, "GET", "/api/v1/bridges?all=1", nil, &list)
	if len(list.Bridges) != 2 || list.Bridges[0].Owner == nil {
		t.Fatalf("管理员应看到 2 条带所有者的隧道：%+v", list)
	}
	var user struct {
		Disabled bool
		Bridges  int
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": true}, &user); code != 200 || !user.Disabled || user.Bridges != 1 {
		t.Fatalf("停用失败：%d %+v", code, user)
	}
	if code := r.do(alice, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("停用后会话应失效，得到 %d", code)
	}
	if _, code := r.bridge(aliceKey, id); code != 401 {
		t.Fatalf("停用后密钥应失效，得到 %d", code)
	}
	time.Sleep(600 * time.Millisecond)
	if call(localOf(t, accDir), []byte("x")) == nil {
		t.Fatal("停用账号后隧道仍然可用")
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/1001", map[string]any{"disabled": true}, nil); code != 409 {
		t.Fatalf("管理员不应能停用自己，得到 %d", code)
	}
	if to := r.signIn(alice, 2001, "alice", ""); to != "/?login=denied" {
		t.Fatalf("停用的账号重新登录去了 %q", to)
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": false}, &user); code != 200 || user.Disabled {
		t.Fatalf("恢复失败：%d", code)
	}
	eventually(t, func() bool { return call(localOf(t, accDir), []byte("back")) == nil })
	_ = devDir
}

func list0(t *testing.T, r *hubRig, who any) bridgeJSON {
	t.Helper()
	var list struct{ Bridges []bridgeJSON }
	if r.do(who, "GET", "/api/v1/bridges", nil, &list); len(list.Bridges) == 0 || list.Bridges[0].Device == nil {
		t.Fatalf("没有可用的隧道：%+v", list)
	}
	return list.Bridges[0]
}

func TestHubSessionRules(t *testing.T) {
	r := hubStage(t, func(c *HubConfig) { c.Block = []string{"mallory"} })
	b := browser()
	// The destination after sign-in never leaves the site.
	for next, want := range map[string]string{"https://evil.example/": "/app", "//evil.example": "/app", "/app#/keys": "/app#/keys", "/\\evil": "/app"} {
		if to := r.signIn(browser(), 3001, "carol", next); to != want {
			t.Fatalf("next=%q 去了 %q，应为 %q", next, to, want)
		}
	}
	r.signIn(b, 3001, "carol", "")
	// A page on another site can send the cookie but not the header.
	if code := r.do(bareBrowser{b}, "POST", "/api/v1/bridges", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("缺少请求头的写操作应为 403，得到 %d", code)
	}
	if code := r.do(bareBrowser{b}, "POST", "/auth/logout", nil, nil); code != 403 {
		t.Fatalf("缺少请求头的退出应为 403，得到 %d", code)
	}
	var made bridgeJSON
	if code := r.do(b, "POST", "/api/v1/bridges", map[string]any{"name": "  第一条  "}, &made); code != 201 || made.Name != "第一条" || made.State != "new" {
		t.Fatalf("创建隧道失败：%d %+v", code, made)
	}
	if code := r.do(b, "POST", "/api/v1/bridges", map[string]any{"name": "第一条"}, nil); code != 409 {
		t.Fatalf("重名应为 409，得到 %d", code)
	}
	for _, bad := range []string{"", "   ", "换\n行", strings.Repeat("长", 49), "a\x00b"} {
		if code := r.do(b, "POST", "/api/v1/bridges", map[string]any{"name": bad}, nil); code != 422 {
			t.Fatalf("名称 %q 应为 422，得到 %d", bad, code)
		}
	}
	// A key cannot manage keys, a read-only key cannot enrol, and a key works
	// without the browser header.
	full, readOnly := r.newKey(b), r.newKey(b, "read")
	if code := r.do(full, "GET", "/api/v1/keys", nil, nil); code != 403 {
		t.Fatalf("密钥读取密钥列表应为 403，得到 %d", code)
	}
	if code := r.do(full, "DELETE", "/api/v1/bridges/"+made.ID, nil, nil); code != 403 {
		t.Fatalf("密钥删除隧道应为 403，得到 %d", code)
	}
	if code := r.do(readOnly, "POST", "/api/v1/bridges", map[string]any{"name": "只读"}, nil); code != 403 {
		t.Fatalf("只读密钥创建隧道应为 403，得到 %d", code)
	}
	if code := r.do(readOnly, "POST", "/api/v1/enroll", map[string]any{"bridge": "第一条", "role": "device", "csr": "x"}, nil); code != 403 {
		t.Fatalf("只读密钥登记应为 403，得到 %d", code)
	}
	if code := r.do(b, "POST", "/api/v1/enroll", map[string]any{"bridge": "第一条", "role": "device", "csr": "x"}, nil); code != 401 {
		t.Fatalf("会话不能代替密钥登记，得到 %d", code)
	}
	if got, code := r.bridge(readOnly, made.ID); code != 200 || got.ID != made.ID {
		t.Fatalf("只读密钥读取失败：%d", code)
	}
	for _, wrong := range []string{"wbk_" + full[4:12] + "_" + strings.Repeat("A", 43), "wbk_zzzzzzzz_" + full[13:], "nonsense", ""} {
		if code := r.do(wrong, "GET", "/api/v1/bridges", nil, nil); code != 401 {
			t.Fatalf("错误的密钥 %q 应为 401，得到 %d", wrong, code)
		}
	}
	// An expired key stops working.
	must(t, r.hub.store.exec("UPDATE wb_keys SET expires = ? WHERE id = ?", time.Now().Add(-time.Minute).Unix(), readOnly[4:12]))
	if code := r.do(readOnly, "GET", "/api/v1/bridges", nil, nil); code != 401 {
		t.Fatalf("过期密钥应为 401，得到 %d", code)
	}
	// A signing request must be a real one for an Ed25519 key.
	for _, csr := range []string{"x", "-----BEGIN CERTIFICATE REQUEST-----\nAAAA\n-----END CERTIFICATE REQUEST-----\n"} {
		if code := r.do(full, "POST", "/api/v1/enroll", map[string]any{"bridge": "第一条", "role": "device", "csr": csr}, nil); code != 422 {
			t.Fatalf("无效的签名请求应为 422，得到 %d", code)
		}
	}
	// The request is looked at first, so that one which cannot be signed
	// never creates anything; a good one for a bridge that is not there and
	// may not be created is told so.
	if code := r.do(full, "POST", "/api/v1/enroll", map[string]any{"bridge": "不存在", "role": "device", "csr": requestFor(t)}, nil); code != 404 {
		t.Fatalf("不允许新建时登记到不存在的隧道应为 404，得到 %d", code)
	}
	var kept struct{ Bridges []bridgeJSON }
	if code := r.do(full, "POST", "/api/v1/enroll", map[string]any{"bridge": "还没有的", "role": "device", "create": true, "csr": "x"}, nil); code != 422 {
		t.Fatalf("无效的签名请求应为 422，得到 %d", code)
	}
	if r.do(full, "GET", "/api/v1/bridges", nil, &kept); slices.ContainsFunc(kept.Bridges, func(b bridgeJSON) bool { return b.Name == "还没有的" }) {
		t.Fatal("签不了的登记请求不应留下空的隧道")
	}

	// A sign-in can only be finished by the browser that began it, and once.
	res, e := b.Get(r.base + "/auth/github")
	must(t, e)
	res.Body.Close()
	to, _ := url.Parse(res.Header.Get("Location"))
	state := to.Query().Get("state")
	r.mu.Lock()
	r.challenges[state] = to.Query().Get("code_challenge")
	r.mu.Unlock()
	finish := func(c *http.Client) string {
		res, e := c.Get(r.base + "/auth/github/callback?code=3002:dave&state=" + url.QueryEscape(state))
		must(t, e)
		res.Body.Close()
		return res.Header.Get("Location")
	}
	if to := finish(browser()); to != "/?login=failed" {
		t.Fatalf("别的浏览器完成了登录：%q", to)
	}
	if to := finish(b); to != "/app" {
		t.Fatalf("发起登录的浏览器没能完成：%q", to)
	}
	if to := finish(b); to != "/?login=failed" {
		t.Fatalf("同一个 state 被用了两次：%q", to)
	}
	// A blocked account is turned away.
	if to := r.signIn(browser(), 3003, "Mallory", ""); to != "/?login=denied" {
		t.Fatalf("被封禁的账号登录去了 %q", to)
	}
	// Signing out ends the session on the server.
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 204 {
		t.Fatalf("退出返回 %d", code)
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("退出后应为 401，得到 %d", code)
	}
	// Pages carry the policy headers; unknown paths answer in the API's shape.
	res, e = http.Get(r.base + "/")
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") != hubCSP || res.Header.Get("X-Frame-Options") != "DENY" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("首页响应头不对：%d %v", res.StatusCode, res.Header)
	}
	var fail struct{ Error struct{ Code string } }
	if code := r.do(nil, "GET", "/nothing/here", nil, &fail); code != 404 || fail.Error.Code != "not_found" {
		t.Fatalf("未知地址应为 404：%d %+v", code, fail)
	}
}

func TestHubQuotaAndReplace(t *testing.T) {
	r := hubStage(t, func(c *HubConfig) { c.Limits = HubLimits{Bridges: 1, Access: 2, Keys: 2, Streams: 1} })
	b := browser()
	r.signIn(b, 4001, "erin", "")
	key := r.newKey(b)
	r.newKey(b)
	if code := r.do(b, "POST", "/api/v1/keys", map[string]any{"name": "第三把", "ttl": 0}, nil); code != 409 {
		t.Fatalf("超出密钥配额应为 409，得到 %d", code)
	}
	_, e := r.enlist(key, "唯一的隧道", "device", "first", false)
	must(t, e)
	if code := r.do(b, "POST", "/api/v1/bridges", map[string]any{"name": "第二条"}, nil); code != 409 {
		t.Fatalf("超出隧道配额应为 409，得到 %d", code)
	}
	id := list0(t, r, b).ID
	old := list0(t, r, b).Device.ID
	eventually(t, func() bool { got, _ := r.bridge(b, id); return got.Device != nil && got.Device.Online })

	// A second device is refused unless it is told to take over, and taking
	// over cuts the old one off.
	if _, e := r.enlist(key, "唯一的隧道", "device", "second", false); e == nil || !strings.Contains(e.Error(), "-replace") {
		t.Fatalf("重复登记设备端应被拒绝并提示 -replace：%v", e)
	}
	if _, e := os.Stat(filepath.Join(r.root, "second")); e == nil {
		t.Fatal("登记失败后留下了配置目录")
	}
	_, e = r.enlist(key, "唯一的隧道", "device", "second", true)
	must(t, e)
	eventually(t, func() bool {
		got, _ := r.bridge(b, id)
		return got.Device != nil && got.Device.ID != old && got.Device.Label == "second" && got.Device.Online
	})
	if r.hub.admits(id, old, "", "", true) {
		t.Fatal("被替换的设备仍被接纳")
	}

	one, e := r.enlist(key, "唯一的隧道", "access", "a1", false)
	must(t, e)
	_, e = r.enlist(key, "唯一的隧道", "access", "a2", false)
	must(t, e)
	if _, e := r.enlist(key, "唯一的隧道", "access", "a3", false); e == nil || !strings.Contains(e.Error(), "最多 2 个接入端") {
		t.Fatalf("超出接入端配额应被拒绝：%v", e)
	}
	// Running join again in a directory that is already enrolled changes nothing.
	r.t.Setenv("WHALE_KEY", key)
	before, _ := os.ReadFile(filepath.Join(one, "identity.crt"))
	must(t, join(joinOptions{hub: r.base, bridge: "唯一的隧道", role: "access", local: localOf(t, one), dir: one}))
	if after, _ := os.ReadFile(filepath.Join(one, "identity.crt")); !bytes.Equal(before, after) {
		t.Fatal("重复执行 join 改动了已有的证书")
	}
	if got, _ := r.bridge(b, id); len(got.Access) != 2 {
		t.Fatalf("重复执行 join 多占了名额：%+v", got.Access)
	}

	// The hub's cap on simultaneous requests holds for its routes.
	local := localOf(t, one)
	eventually(t, func() bool { return call(local, []byte("warm")) == nil })
	hold, e := net.Dial("tcp", local)
	must(t, e)
	defer hold.Close()
	_, e = hold.Write([]byte("hold"))
	must(t, e)
	buf := make([]byte, 4)
	hold.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, e = io.ReadFull(hold, buf)
	must(t, e)
	if call(local, []byte("second")) == nil {
		t.Fatal("超过并发上限的请求没有被拒绝")
	}
	hold.Close()
	eventually(t, func() bool { return call(local, []byte("again")) == nil })
}

// The enrolment authority can be held by the relay's own process, so it must
// be useless for impersonating the relay: its certificate is limited to
// vouching for clients, and a relay certificate signed by it is rejected even
// by a peer that was wrongly made to trust it.
func TestHubAuthorityCannotVouchForRelay(t *testing.T) {
	ca, _, e := openHubCA(t.TempDir())
	must(t, e)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	fake := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "relay"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true}
	der, e := x509.CreateCertificate(rand.Reader, fake, ca.cert, pub, ca.key)
	must(t, e)
	leaf, e := x509.ParseCertificate(der)
	must(t, e)
	trusted := x509.NewCertPool()
	trusted.AddCert(ca.cert)
	if _, e := leaf.Verify(x509.VerifyOptions{Roots: trusted, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); e == nil {
		t.Fatal("登记 CA 签出的服务端证书被接受了")
	}
	if !ca.cert.MaxPathLenZero || len(ca.cert.ExtKeyUsage) != 1 || ca.cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		t.Fatalf("登记 CA 的用途限制不对：%+v", ca.cert.ExtKeyUsage)
	}
	// The same directory yields the same authority again.
	dir := t.TempDir()
	first, pem1, e := openHubCA(dir)
	must(t, e)
	second, pem2, e := openHubCA(dir)
	must(t, e)
	if !first.cert.Equal(second.cert) || !bytes.Equal(pem1, pem2) {
		t.Fatal("重新打开得到了不同的登记 CA")
	}
	if block, _ := pem.Decode(pem1); block == nil {
		t.Fatal("登记 CA 不是 PEM")
	}
}

func TestHubConfig(t *testing.T) {
	dir := t.TempDir()
	if s, e := loadHub(dir); s != nil || e != nil {
		t.Fatalf("没有 hub.yaml 时应返回空：%v %v", s, e)
	}
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), []byte(text), 0600))
	}
	good := "url: https://bridge.example.com\nlisten: 127.0.0.1:19480\nrelay: relay.example.com:24443\n"
	write(good)
	s, e := loadHub(dir)
	must(t, e)
	if s.origin != "https://bridge.example.com" || !s.secure || s.secret != "" || s.Limits.Bridges != 5 || s.dsn != "" || !s.welcome("anyone", 1) {
		t.Fatalf("默认值不对：%+v", s)
	}
	for name, text := range map[string]string{
		"明文公网地址":      strings.Replace(good, "https://", "http://", 1),
		"带路径的地址":      strings.Replace(good, "example.com\nlisten", "example.com/x\nlisten", 1),
		"公网监听":        strings.Replace(good, "127.0.0.1:19480", "0.0.0.0:19480", 1),
		"未知字段":        good + "signup: open\n",
		"数据库里写了口令":    good + "database: postgres://u:secret@127.0.0.1:5432/db\n",
		"不是 postgres": good + "database: mysql://u@127.0.0.1/db\n",
		"缺少 secret":   good + "github:\n  client_id: Iv1.abcdefgh\n",
		"配额越界":        good + "limits:\n  bridges: 0\n  access: 8\n  keys: 10\n  streams: 32\n",
		"代理网段无效":      good + "proxies: [not-an-ip]\n",
	} {
		write(text)
		if _, e := loadHub(dir); e == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
	write(good + "database: postgres://bridge@127.0.0.1:5432/bridge?sslmode=disable\nallow: [Alice, \"42\"]\nadmins: [root]\nproxies: [127.0.0.1, 10.0.0.0/8]\nproxy_header: X-Real-IP\n")
	must(t, os.WriteFile(filepath.Join(dir, "database.secret"), []byte("p@ss/word\n"), 0600))
	s, e = loadHub(dir)
	must(t, e)
	u, e := url.Parse(s.dsn)
	must(t, e)
	if pass, _ := u.User.Password(); pass != "p@ss/word" || u.Query().Get("sslmode") != "disable" || u.Query().Get("connect_timeout") == "" {
		t.Fatalf("数据库地址拼装不对：%s", u.Redacted())
	}
	if !s.welcome("alice", 7) || !s.welcome("renamed", 42) || !s.welcome("root", 9) || s.welcome("stranger", 8) {
		t.Fatal("准入名单判断不对")
	}
	// Only a configured proxy is believed about who the caller is.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Real-IP", "203.0.113.9")
	req.RemoteAddr = "127.0.0.1:5000"
	if got := s.caller(req); got != "203.0.113.9" {
		t.Fatalf("代理转发的来访地址没有被采用：%s", got)
	}
	req.RemoteAddr = "198.51.100.7:5000"
	if got := s.caller(req); got != "198.51.100.7" {
		t.Fatalf("非代理来源伪造的请求头被采用了：%s", got)
	}
}

// The hub stops taking computers while the relay still has connections for
// the ones it took: each needs its idle pool, and as much again while it is
// in use.
// TestHubAdminsByNumber: an administrator is safest named by the number of
// the account. A login made of digits must not pass for that number, and an
// administrator named by login is pointed out to whoever runs the hub.
func TestHubAdminsByNumber(t *testing.T) {
	for _, c := range []struct {
		list  []string
		login string
		id    int64
		want  bool
	}{
		{[]string{"1001"}, "captain", 1001, true},
		{[]string{"1001"}, "renamed", 1001, true},
		{[]string{"1001"}, "1001", 3003, false}, // somebody took the number for a name
		{[]string{"captain"}, "Captain", 1001, true},
		{[]string{"captain"}, "stranger", 1001, false},
		{[]string{"captain", "1001"}, "1001", 3003, false},
		{[]string{""}, "", 0, false},
		{nil, "captain", 1001, false},
	} {
		if got := listed(c.list, c.login, c.id); got != c.want {
			t.Fatalf("listed(%q, %q, %d) = %v", c.list, c.login, c.id, got)
		}
	}

	r := hubStage(t, func(c *HubConfig) { c.Admins = []string{"1001"} })
	if n := r.relay.journal.count("admin_by_name"); n != 0 {
		t.Fatalf("按数字 ID 写的管理员不该有提醒，记了 %d 条", n)
	}
	captain, squatter := browser(), browser()
	r.signIn(captain, 1001, "renamed-captain", "")
	r.signIn(squatter, 3003, "1001", "")
	if code := r.do(captain, "GET", "/api/v1/admin/users", nil, nil); code != 200 {
		t.Fatalf("改了名的管理员应仍是管理员，得到 %d", code)
	}
	if code := r.do(squatter, "GET", "/api/v1/admin/users", nil, nil); code != 403 {
		t.Fatalf("用户名恰好是管理员数字 ID 的人不应成为管理员，得到 %d", code)
	}

	// Naming one by login keeps working, and is pointed out: at the start, which
	// the other tests see, and when hub.yaml changes.
	dir := filepath.Join(r.root, "kit", "relay")
	raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
	must(t, e)
	var c HubConfig
	must(t, yaml.Unmarshal(raw, &c))
	c.Admins = []string{"1001", "captain"}
	raw, e = yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
	next, e := loadHub(dir)
	must(t, e)
	must(t, r.hub.apply(next))
	if n := r.relay.journal.count("admin_by_name"); n != 1 {
		t.Fatalf("按用户名写的管理员应有一条提醒，记了 %d 条", n)
	}
	if text := r.relay.journal.recent(1)[0].Text; !strings.Contains(text, "captain") || strings.Contains(text, "1001") || !strings.Contains(text, "数字 ID") {
		t.Fatalf("提醒没有说清是谁、该怎么改：%s", text)
	}
}

// TestHubWebSignInsPerOrigin: one address holds a few unfinished sign-ins and
// no more. A newer one takes the place of its own oldest, never of somebody
// else's.
func TestHubWebSignInsPerOrigin(t *testing.T) {
	r := hubStage(t, nil)
	get := func(b *http.Client, from, path string) *http.Response {
		req, e := http.NewRequest("GET", r.base+path, nil)
		must(t, e)
		req.Header.Set("X-Real-IP", from)
		res, e := b.Do(req)
		must(t, e)
		res.Body.Close()
		return res
	}
	begin := func(b *http.Client, from string) string {
		res := get(b, from, "/auth/github")
		to, e := url.Parse(res.Header.Get("Location"))
		must(t, e)
		state := to.Query().Get("state")
		if res.StatusCode != 302 || state == "" {
			t.Fatalf("登录没有开始：%d %s", res.StatusCode, to)
		}
		r.mu.Lock()
		r.challenges[state] = to.Query().Get("code_challenge")
		r.mu.Unlock()
		return state
	}
	finish := func(b *http.Client, from, state string) string {
		return get(b, from, "/auth/github/callback?code="+url.QueryEscape("2001:alice")+"&state="+url.QueryEscape(state)).Header.Get("Location")
	}
	const here, elsewhere = "198.51.100.1", "198.51.100.2"
	first, other, last := browser(), browser(), browser()
	oldest := begin(first, here)
	theirs := begin(other, elsewhere)
	for range flowsPerOrigin - 1 {
		begin(browser(), here)
	}
	held := func() (n int, has bool) {
		r.hub.fmu.Lock()
		defer r.hub.fmu.Unlock()
		_, has = r.hub.flows[oldest]
		return len(r.hub.flows), has
	}
	if n, has := held(); n != flowsPerOrigin+1 || !has {
		t.Fatalf("上限以内的登录不该被顶掉：%d 个，最早的还在=%v", n, has)
	}
	newest := begin(last, here)
	if n, has := held(); n != flowsPerOrigin+1 || has {
		t.Fatalf("同一来源超过上限应顶掉自己最早的一个：%d 个，最早的还在=%v", n, has)
	}
	if to := finish(first, here, oldest); to != "/?login=failed" {
		t.Fatalf("被顶掉的登录不应还能完成：%q", to)
	}
	if to := finish(other, elsewhere, theirs); to != "/app" {
		t.Fatalf("别的来源的登录不应受影响：%q", to)
	}
	if to := finish(last, here, newest); to != "/app" {
		t.Fatalf("最新的登录应能完成：%q", to)
	}
}

// TestHubAuditIsPruned: the record of who did what, and from where, is kept
// for half a year and looked over once an hour.
func TestHubAuditIsPruned(t *testing.T) {
	r := hubStage(t, nil)
	h, now := r.hub, time.Now()
	put := func(action string, age time.Duration) {
		must(t, h.store.exec("INSERT INTO wb_audit (at, uid, action, subject, origin) VALUES (?, ?, ?, ?, ?)", now.Add(-age).UnixMilli(), 1, action, "", "192.0.2.1"))
	}
	has := func(action string) bool {
		var n int
		must(t, h.store.row([]any{&n}, "SELECT COUNT(*) FROM wb_audit WHERE action = ?", action))
		return n > 0
	}
	put("test.old", auditKeep+time.Hour)
	put("test.kept", auditKeep-2*time.Hour)
	h.sweep(now)
	if has("test.old") || !has("test.kept") {
		t.Fatalf("应只清掉超过保留期的记录：旧的还在=%v 新的还在=%v", has("test.old"), has("test.kept"))
	}
	// Not on every round: the table is large and the answer rarely changes.
	put("test.late", auditKeep+time.Hour)
	h.sweep(now.Add(59 * time.Minute))
	if !has("test.late") {
		t.Fatal("一小时内不应再清理一次")
	}
	h.sweep(now.Add(time.Hour))
	if has("test.late") || !has("test.kept") {
		t.Fatalf("满一小时应再清理一次：旧的还在=%v 新的还在=%v", has("test.late"), has("test.kept"))
	}
}

// TestHubStoreOutage: what the hub cannot write down it must not pretend to
// have done.
func TestHubStoreOutage(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		t.Skip("写不进去的数据库是用 SQLite 的只读开关模拟的")
	}
	r := hubStage(t, nil)
	b := browser()
	r.signIn(b, 2001, "alice", "")
	hubURL, e := url.Parse(r.base)
	must(t, e)
	signedIn := func() bool {
		for _, c := range b.Jar.Cookies(hubURL) {
			if c.Name == "wb_session" && c.Value != "" {
				return true
			}
		}
		return false
	}
	if !signedIn() {
		t.Fatal("登录后应有会话 Cookie")
	}
	// The hub keeps one connection to SQLite, so this holds for all it does:
	// reading goes on, writing fails.
	must(t, r.hub.store.exec("PRAGMA query_only = ON"))

	// Signing out ends the session at the hub. When that cannot be done the
	// browser keeps its cookie and is told, instead of looking signed out while
	// the session lives on.
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 503 || !signedIn() {
		t.Fatalf("会话删不掉时退出登录应回答 503 并保留 Cookie，得到 %d，Cookie 还在=%v", code, signedIn())
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, nil); code != 200 {
		t.Fatalf("没能退出的会话应仍然有效，得到 %d", code)
	}
	// A record that could not be written is pointed out.
	lost := r.relay.journal.count("audit_lost")
	r.hub.audit(2001, "test.action", "", "192.0.2.1")
	if n := r.relay.journal.count("audit_lost"); n != lost+1 {
		t.Fatalf("没写进去的操作记录应有一条提醒，多了 %d 条", n-lost)
	}

	must(t, r.hub.store.exec("PRAGMA query_only = OFF"))
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 204 || signedIn() {
		t.Fatalf("数据库恢复后应能退出，得到 %d，Cookie 还在=%v", code, signedIn())
	}
	if n := r.relay.journal.count("audit_lost"); n != lost+1 {
		t.Fatalf("写得进去的操作记录不应有提醒，多了 %d 条", n-lost-1)
	}
}

func TestHubCapacity(t *testing.T) {
	r := hubStage(t, func(c *HubConfig) { c.Limits.Bridges = 10 })
	r.restart(func(c *Config) { c.Limit, c.Pool = 24, 4 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	var made []string
	for i := range 3 {
		var b bridgeJSON
		if code := r.do(alice, "POST", "/api/v1/bridges", map[string]string{"name": "电脑 " + strconv.Itoa(i)}, &b); code != 201 {
			t.Fatalf("第 %d 台应当能创建：%d", i+1, code)
		}
		made = append(made, b.ID)
	}
	var refusal map[string]any
	if code := r.do(alice, "POST", "/api/v1/bridges", map[string]string{"name": "多出来的"}, &refusal); code != 409 || !strings.Contains(asText(refusal), "容量已满") {
		t.Fatalf("超出中继容量时应当拒绝并说明：%d %v", code, refusal)
	}
	if code := r.do(alice, "DELETE", "/api/v1/bridges/"+made[0], nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	if code := r.do(alice, "POST", "/api/v1/bridges", map[string]string{"name": "补上的"}, nil); code != 201 {
		t.Fatalf("腾出位置后应当能再创建：%d", code)
	}
}
