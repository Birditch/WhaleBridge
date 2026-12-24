package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/logs"
	"whalebridge/internal/version"
	"whalebridge/internal/webui"
)

// TestPreview serves the hub's pages with something in them, for a person or
// a browser under automation to look at. It is no check of anything and does
// not run unless asked to:
//
//	(cd web && npm ci && npm run build)
//	WHALE_PREVIEW=1 go test ./internal/integration -run TestPreview -timeout 60m -count=1 -v
//
// The pages are the real ones, as the build of web/ left them in this
// program; every other test serves a small site of its own instead.
//
// Everything is on loopback and made through the same API the command line
// and the console use. GitHub is replaced by a stand-in that signs a browser
// in as whoever /as/<login> of the preview's own address chose last.
func TestPreview(t *testing.T) {
	if os.Getenv("WHALE_PREVIEW") == "" {
		t.Skip("只在 WHALE_PREVIEW 设置时运行")
	}
	staged := hub.Pages
	hub.Pages = webui.Embedded
	t.Cleanup(func() { hub.Pages = staged })
	if site, e := webui.Embedded(); e != nil || !site.Built() {
		t.Fatalf("预览要用真实的网页，而这次编译里没有：先在 web/ 里运行 npm ci && npm run build（%v）", e)
	}
	const quota = 4 << 20
	r := hubStage(t, func(c *hub.Config) {
		c.Tunnel.Domain = "tunnel.localhost" // browsers take every name below localhost for this computer
		c.Limits = hub.Limits{Devices: 8, Services: 8, Keys: 10, Streams: 32, Quota: quota}
	})
	accounts := map[string]int64{"mia": 7001, "nova": 7002, "quinn": 7003, "captain": 7004}

	// The stand-in for GitHub, and the preview's own few addresses.
	var mu sync.Mutex
	who := "mia"
	quit := make(chan struct{})
	var once sync.Once
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch path := q.URL.Path; {
		case path == "/authorize":
			mu.Lock()
			code := strconv.FormatInt(accounts[who], 10) + ":" + who
			mu.Unlock()
			http.Redirect(w, q, q.URL.Query().Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.URL.Query().Get("state")}}.Encode(), http.StatusFound)
		case path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": q.FormValue("code")})
		case path == "/user":
			id, login, _ := strings.Cut(strings.TrimPrefix(q.Header.Get("Authorization"), "Bearer "), ":")
			n, _ := strconv.ParseInt(id, 10, 64)
			// No picture: showing one would have the browser ask the real GitHub.
			_ = json.NewEncoder(w).Encode(map[string]any{"id": n, "login": login, "name": strings.ToUpper(login[:1]) + login[1:]})
		case strings.HasPrefix(path, "/as/"):
			login := strings.TrimPrefix(path, "/as/")
			if accounts[login] == 0 {
				http.NotFound(w, q)
				return
			}
			mu.Lock()
			who = login
			mu.Unlock()
			http.Redirect(w, q, r.base+"/auth/github?next="+url.QueryEscape(q.URL.Query().Get("next")), http.StatusFound)
		case path == "/begin":
			// A command line asking to be let in: /begin?name=…&named=1&replace=1&resume=d-…
			v := q.URL.Query()
			body, _ := json.Marshal(map[string]any{"name": v.Get("name"), "platform": "linux/amd64", "version": version.Current,
				"replace": v.Get("replace") != "", "named": v.Get("named") != "", "resume": v.Get("resume")})
			res, e := http.Post(r.base+"/api/v1/cli/start", "application/json", bytes.NewReader(body))
			if e != nil {
				http.Error(w, e.Error(), http.StatusBadGateway)
				return
			}
			defer res.Body.Close()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(res.StatusCode)
			_, _ = io.Copy(w, res.Body)
		case path == "/quit":
			once.Do(func() { close(quit) })
		default:
			http.NotFound(w, q)
		}
	}))
	defer stand.Close()
	r.hub.Endpoint.Authorize, r.hub.Endpoint.Token, r.hub.Endpoint.User = stand.URL+"/authorize", stand.URL+"/token", stand.URL+"/user"
	enter := func(login string) *http.Client {
		b := browser()
		b.CheckRedirect = nil
		mu.Lock()
		who = login
		mu.Unlock()
		res, e := b.Get(r.base + "/auth/github")
		must(t, e)
		res.Body.Close()
		if res.StatusCode != 200 || res.Request.URL.Path != "/app" {
			t.Fatalf("预览账号 %s 没有登录成功：%s", login, res.Request.URL)
		}
		return b
	}

	// What the devices offer: a small site, and an echo server for the rest.
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><title>预览站点</title><h1>这是设备上的网页</h1><p>%s</p>", time.Now().Format(time.TimeOnly))
	}))
	defer site.Close()
	closed := listener(t)
	nobody := closed.Addr().String()
	closed.Close()

	enter("nova") // an account with nothing in it
	enter("captain")
	mia, quinn := enter("mia"), enter("quinn")
	key := r.newKey(mia, "enroll")
	device := func(key, name string) *agent.Machine {
		m, e := r.device(key, name, false)
		must(t, e)
		return m
	}
	offer := func(m *agent.Machine, target, template, name, mode string) string {
		r.target = target
		a, e := r.offer(m, template, name, mode)
		must(t, e)
		r.target = ""
		return a.Seen.ID
	}
	change := func(b *http.Client, method, path string, body any) {
		if code := r.do(b, method, path, body, nil); code < 200 || code > 299 {
			t.Fatalf("%s %s 返回 %d", method, path, code)
		}
	}
	web := strings.TrimPrefix(site.URL, "http://")

	// One device with a service in every mode and in most states.
	office := device(key, "office-mac")
	laptop := device(key, "laptop")
	offer(office, "", "ssh", "", "")
	offer(office, web, "web", "", "")
	offer(office, web, "web", "docs", "public")
	offer(office, "", "ws", "events", "link")
	db := offer(office, "", "tcp", "db", "")
	offer(office, nobody, "api", "", "")
	offer(office, "", "tcp", "game", "")
	unserved := offer(office, "", "tcp", "backup", "")
	change(mia, "PATCH", "/api/v1/services/"+db, map[string]any{"allow": []string{laptop.State.Device.ID}})
	f, e := agent.NewFleet(office, logs.NewJournal())
	must(t, e)
	r.fleets = append(r.fleets, f)
	f.Apply(office.State.Services, map[string]bool{unserved: true})
	r.run(laptop)
	for _, name := range []string{"ssh", "web", "docs", "events", "db", "game"} {
		r.ready(office, name)
	}
	local, e := r.reach(laptop, "office-mac/ssh")
	must(t, e)
	for range 12 {
		if !comesBack(t, local, strings.Repeat("whale", 20000)) {
			t.Fatal("预览的流量没有回来")
		}
	}
	for _, d := range r.devicesOf(mia) {
		for _, s := range d.Services {
			if s.Name == "game" {
				change(mia, "PATCH", "/api/v1/services/"+s.ID, map[string]any{"paused": true})
			}
		}
	}

	// One that was connected and is not any more.
	nas := device(key, "书房 NAS")
	offer(nas, web, "nas", "", "")
	gone, e := agent.NewFleet(nas, logs.NewJournal())
	must(t, e)
	gone.Apply(nas.State.Services, nil)
	r.ready(nas, "nas")
	r.hub.Settle(r.relay.Engine(), false)
	gone.Close()

	// One whose key was taken away, and one with a name out to do harm.
	old := device(key, "old-laptop")
	offer(old, "", "rdp", "", "")
	offer(old, "", "ws", "notes", "link")
	change(mia, "DELETE", "/api/v1/devices/"+old.State.Device.ID+"/key", nil)
	hostile := device(key, "<img src=x onerror=alert(1)>")
	offer(hostile, "", "tcp", "x", "")
	change(mia, "POST", "/api/v1/keys", map[string]any{"name": "<img src=x onerror=alert(2)>", "ttl": 3600, "scopes": []string{"read"}})
	change(mia, "POST", "/api/v1/keys", map[string]any{"name": "监控脚本", "ttl": 0, "scopes": []string{"read", "manage"}})

	// An account that has used up its month.
	other := r.newKey(quinn, "enroll")
	server, desk := device(other, "build-server"), device(other, "desk")
	offer(server, "", "tcp", "artifacts", "")
	r.run(server)
	r.ready(server, "artifacts")
	local, e = r.reach(desk, "build-server/artifacts")
	must(t, e)
	for range 5 {
		comesBack(t, local, strings.Repeat("whale", 100000))
	}
	r.hub.Settle(r.relay.Engine(), false)

	code, pending := r.beginFrom("", map[string]any{"name": "new-server", "platform": "linux/amd64", "version": version.Current})
	if code != 201 {
		t.Fatalf("发起登录返回 %d", code)
	}
	secret, e := os.ReadFile(r.root + "/kit/relay/admin.token")
	must(t, e)
	fmt.Printf("\n首页      %s/\n登录为    %s/as/mia  /as/nova（空账号）  /as/quinn（额度用完）  /as/captain（管理员）\n批准页    %s\n再发起    %s/begin?name=…&named=1&replace=1&resume=d-…\n管理页    http://%s/  admin:%s\n结束      %s/quit\n\n",
		r.base, stand.URL, pending.URL, stand.URL, r.relay.Engine().Admin, strings.TrimSpace(string(secret)), stand.URL)
	select {
	case <-quit:
	case <-time.After(55 * time.Minute):
	}
}
