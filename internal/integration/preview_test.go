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
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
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
// and the console use, except for the past of one account, mia: weeks of
// traffic and of events are written into the database, see past. GitHub is replaced by a stand-in that signs a browser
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
			says := map[string]any{"id": n, "login": login, "name": strings.ToUpper(login[:1]) + login[1:], "created_at": "2014-05-06T07:08:09Z",
				"html_url": "https://github.com/preview-" + login}
			if login == "mia" { // the others show no address there
				says["email"] = "mia@example.com"
			}
			_ = json.NewEncoder(w).Encode(says)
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
	point := func() {
		r.hub.Endpoint.Authorize, r.hub.Endpoint.Token, r.hub.Endpoint.User = stand.URL+"/authorize", stand.URL+"/token", stand.URL+"/user"
	}
	point()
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
	captain := enter("captain")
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

	// One that is removed further down, after it was used for a while.
	tablet := device(key, "旧平板")
	offer(tablet, "", "tcp", "notes", "")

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

	// Weeks of use, which nobody can wait for, and what came of them.
	change(captain, "PATCH", "/api/v1/admin/users/7001", map[string]any{"limits": map[string]any{"quota": 400 << 30}, "note": "预览用的账号，额度单独调大过"})
	r.past(7001, 20*24*time.Hour, office.State.Device.ID, laptop.State.Device.ID)
	point()
	for _, name := range []string{"ssh", "web", "docs", "events", "db"} {
		r.ready(office, name)
	}
	change(mia, "DELETE", "/api/v1/devices/"+tablet.State.Device.ID, nil)
	change(mia, "PATCH", "/api/v1/services/"+db, map[string]any{"name": "database"})
	change(captain, "POST", "/api/v1/admin/users/7001/packs", map[string]any{"bytes": 50 << 30, "days": 90})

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

// past gives an account a history. Everything it has done so far is said to
// have happened some time ago, when the hub began to keep records; from then
// on its services moved traffic every hour, and its devices came and went for
// every reason there is. The rows are written the way the hub writes them,
// and the hub is started again to read them back.
func (r *hubRig) past(uid int64, ago time.Duration, device, second string) {
	r.t.Helper()
	exec := func(query string, args ...any) {
		r.t.Helper()
		must(r.t, r.hub.Store.Exec(query, args...))
	}
	now := time.Now()
	began := now.Add(-ago).Truncate(time.Second)
	exec("UPDATE wb_audit SET at = at - ? WHERE uid = ?", ago.Milliseconds(), uid)
	exec("UPDATE wb_events SET at = at - ? WHERE uid = ? AND kind <> 'offline'", ago.Milliseconds(), uid)
	exec("UPDATE wb_events SET origin = ? WHERE uid = ? AND origin <> ''", "203.0.113.7", uid)
	exec("UPDATE wb_devices SET created = ? WHERE uid = ?", began.Unix(), uid)
	exec("UPDATE wb_users SET created = ? WHERE id = ?", began.Unix(), uid)
	exec("UPDATE wb_logins SET first_at = ?, first_from = ?, first_agent = ?, count = 23 WHERE uid = ?", began.Unix(), "203.0.113.7",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0", uid)

	// What the computers are: made up, and not the one this runs on.
	first := hubapi.Facts{System: "darwin", Release: "macOS 26.1", Kernel: "26.1.0", Arch: "arm64", CPUs: 10, MemoryGiB: 32, Version: "0.5.0",
		Package: "script", Scope: "user", Manager: "launchd", Virtual: "none", Zone: "Asia/Shanghai", Offset: "+08:00", Locale: "zh_CN", Direct: "on", Update: "on"}
	latest := first
	latest.Release, latest.Kernel, latest.Version, latest.Package, latest.Direct = "macOS 26.2", "26.2.0", version.Current, "homebrew", "off"
	fresh, text := first, func(f hubapi.Facts) string {
		raw, e := json.Marshal(f)
		must(r.t, e)
		return string(raw)
	}
	fresh.Version, fresh.Zone = version.Current, "" // the offset is known, and not the name of the zone
	exec("UPDATE wb_facts SET first = ?, latest = ?, first_at = ?, latest_at = ?, enrolled_at = ?, enrolled_from = ? WHERE uid = ?",
		text(fresh), text(fresh), began.Unix(), began.Unix(), began.Unix(), "203.0.113.7", uid)
	exec("UPDATE wb_facts SET first = ?, latest = ?, latest_at = ? WHERE device = ?", text(first), text(latest), now.Add(-12*24*time.Hour).Unix(), device)
	exec("UPDATE wb_facts SET first = '', latest = '', first_at = 0, latest_at = 0 WHERE device = ?", second) // from before there was anything to say
	// These two connect again below, from this computer. Any other that ever did
	// connected back then, and was there until just now.
	exec("UPDATE wb_facts SET linked_at = linked_at - ?, linked_from = ?, called_from = ? WHERE uid = ? AND linked_at > 0 AND device <> ? AND device <> ?",
		int64(ago.Seconds()), "203.0.113.7", "203.0.113.7", uid, device, second)

	// Traffic, up to the hour it is: added to what the hub counted itself.
	type route struct {
		id, name, device, deviceName string
		up, down, streams, direct    int64
	}
	var routes []route
	r.hub.Mu.RLock()
	for _, s := range r.hub.Services {
		d := r.hub.Devices[s.Device]
		if s.User != uid || d == nil {
			continue
		}
		// What an hour at its busiest moves, by what the service is called.
		if busy, ok := map[string][4]int64{"web": {9 << 20, 260 << 20, 180, 0}, "docs": {2 << 20, 70 << 20, 90, 0}, "ssh": {30 << 20, 6 << 20, 4, 700 << 20},
			"nas": {80 << 20, 900 << 20, 12, 3 << 30}, "db": {5 << 20, 14 << 20, 25, 0}, "notes": {1 << 20, 3 << 20, 6, 0}}[s.Name]; ok {
			routes = append(routes, route{s.ID, s.Name, d.ID, d.Name, busy[0], busy[1], busy[2], busy[3]})
		}
	}
	r.hub.Mu.RUnlock()
	add := func(table string, at time.Time, s route, m [5]int64) {
		exec("INSERT INTO "+table+` (service, at, uid, device, device_name, service_name, up, down, streams, direct_up, direct_down) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT (service, at) DO UPDATE SET up = `+table+".up + excluded.up, down = "+table+".down + excluded.down, streams = "+table+`.streams + excluded.streams,
 direct_up = `+table+".direct_up + excluded.direct_up, direct_down = "+table+".direct_down + excluded.direct_down",
			s.id, at.Unix(), uid, s.device, s.deviceName, s.name, m[0], m[1], m[2], m[3], m[4])
	}
	slices.SortFunc(routes, func(a, b route) int { return strings.Compare(a.name+a.deviceName, b.name+b.deviceName) })
	month := now.UTC().Format("2006-01")
	var used int64
	for n, s := range routes {
		var total [5]int64
		days := map[time.Time]*[5]int64{}
		for at := began.UTC().Truncate(time.Hour); at.Before(now.Add(-time.Hour)); at = at.Add(time.Hour) {
			// By day at work, in the evening at home, a little at random, and
			// some days off. The same every time it is run.
			clock, turn := at.Add(8*time.Hour).Hour(), at.Unix()/3600*2654435761+int64(n)*40503
			part := []int64{0, 0, 0, 0, 0, 0, 0, 5, 30, 80, 100, 90, 40, 70, 95, 100, 85, 60, 30, 20, 25, 15, 5, 0}[(clock+map[bool]int{true: 13}[s.name == "nas"])%24]
			part = part * (40 + turn>>7&63) / 100
			if at.Unix()/86400%7 == int64(n%3) || s.name == "notes" && now.Sub(at) < 3*24*time.Hour {
				part = 0
			}
			if part == 0 {
				continue
			}
			m := [5]int64{s.up * part / 100, s.down * part / 100, max(1, s.streams*part/100), s.direct * part / 2000, s.direct * part / 100}
			add("wb_traffic_hours", at, s, m)
			day := at.Truncate(24 * time.Hour)
			if days[day] == nil {
				days[day] = &[5]int64{}
			}
			for i := range m {
				days[day][i] += m[i]
				total[i] += m[i]
			}
			if at.Format("2006-01") == month {
				used += m[0] + m[1]
			}
		}
		for day, m := range days {
			add("wb_traffic_days", day, s, *m)
		}
		exec(`INSERT INTO wb_totals (route, up, down, streams) VALUES (?, ?, ?, ?)
 ON CONFLICT (route) DO UPDATE SET up = wb_totals.up + excluded.up, down = wb_totals.down + excluded.down, streams = wb_totals.streams + excluded.streams`, s.id, total[0], total[1], total[2])
	}
	exec("INSERT INTO wb_usage (uid, period, bytes) VALUES (?, ?, ?) ON CONFLICT (uid, period) DO UPDATE SET bytes = wb_usage.bytes + excluded.bytes", uid, month, used)

	// What happened to the first device, and twice to the account as a whole.
	hours, names := func(n float64) time.Time { return now.Add(-time.Duration(n * float64(time.Hour))) }, map[string]string{"": ""}
	r.hub.Mu.RLock()
	for _, id := range []string{device, second} {
		names[id] = r.hub.Devices[id].Name
	}
	r.hub.Mu.RUnlock()
	period, until := hours(190).UTC().Format("2006-01"), hours(9*24).Add(90*24*time.Hour).UTC()
	const before, after = "203.0.113.7", "2001:db8:52::17"
	for i, e := range []struct {
		at                                 time.Time
		device, code, detail, args, origin string
	}{
		{hours(19 * 24), device, "offline.silent", "对端不再应答", "", ""},
		{hours(18.4 * 24), device, "online", "", "", before},
		{hours(15 * 24), device, "address", before + " → " + after, `{"from":"` + before + `","to":"` + after + `"}`, after},
		{hours(12.02 * 24), device, "offline.closed", "对端关闭了连接", "", ""},
		{hours(12.01 * 24), device, "online", "", "", after},
		{hours(12 * 24), device, "version", "0.5.0 → " + version.Current, `{"from":"0.5.0","to":"` + version.Current + `"}`, ""},
		{hours(9 * 24), device, "renewed", "新的证书到 " + until.Format("2006-01-02") + " 为止", `{"until":"` + until.Format(time.RFC3339) + `"}`, after},
		{hours(190), "", "quota_used", period, `{"period":"` + period + `"}`, ""},
		{hours(186), "", "quota_restored", period, `{"period":"` + period + `"}`, ""},
		{hours(6 * 24), device, "online.reconnected", "接替了还没断开的旧连接", "", after},
		{hours(5 * 24), device, "offline.reset", "连接被重置", "", ""},
		{hours(4.99 * 24), device, "online", "", "", after},
		{hours(4 * 24), device, "offline.garbled", "对端发来意外的控制字节", "", ""},
		{hours(3.99 * 24), device, "online", "", "", after},
		{hours(3 * 24), device, "dropped", "变化太频繁，这一小时里另有 214 条没有逐条记下", `{"count":214}`, ""},
		{hours(2 * 24), device, "offline.timeout", "心跳应答超时", "", ""},
		{hours(1.9 * 24), device, "online", "", "", after},
		{hours(30), device, "offline.broken", "连接中断", "", ""},
		{hours(29), device, "online", "", "", after},
		{hours(17 * 24), second, "offline.cut", "连接已被本端关闭", "", ""},
		{hours(17 * 24), second, "revoked.device", "这台设备自己退出了登录", "", before},
		{hours(16 * 24), second, "enrolled.back", "重新登录，回到原来的位置", "", before},
		{hours(10 * 24), second, "replaced", "新的登录接替了它，原来的密钥失效", "", after},
	} {
		kind, _, _ := strings.Cut(e.code, ".")
		exec("INSERT INTO wb_events (id, at, uid, device, name, kind, code, detail, args, origin) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			fmt.Sprintf("e-preview%07d", i), e.at.UnixMilli(), uid, e.device, names[e.device], kind, e.code, e.detail, e.args, e.origin)
	}
	r.recordingSince(began)
}
