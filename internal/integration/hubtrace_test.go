package integration

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
)

// disguised is a browser that names itself and comes from an address.
type disguised struct{ agent, from string }

func (d disguised) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", d.agent)
	r.Header.Set("X-Forwarded-For", d.from)
	return http.DefaultTransport.RoundTrip(r)
}

type entranceSeen struct {
	At            time.Time
	Origin, Agent string
}

// personSeen is what the API shows of how somebody signs in.
type personSeen struct {
	ID     int64
	Login  string
	Logins *struct {
		First, Latest entranceSeen
		Count         int
	}
	Github *struct {
		Created        *time.Time
		Email, Profile *string
	}
}

// TestLoginsAreKept: the first sign-in stays beside the latest, and of what
// GitHub says of an account only three things are kept.
func TestLoginsAreKept(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.ProxyHeader, c.Proxies = "X-Forwarded-For", []string{"127.0.0.1/32"} })
	says := func(v map[string]any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.says = v
	}
	says(map[string]any{"created_at": "2011-01-25T18:44:36Z", "email": "alice@example.com", "html_url": "https://github.com/alice",
		"company": "不该留下的公司", "location": "不该留下的地点", "bio": "不该留下的简介", "blog": "https://secret.example", "twitter_username": "secretbird",
		"public_repos": 4242, "followers": 4243, "node_id": "MDQ6VXNlcjE=", "gravatar_id": "abc123"})
	alice, bob, captain := browser(), browser(), browser()
	alice.Transport = disguised{"Mozilla/5.0 (Macintosh) 第一个" + strings.Repeat("x", 300), "198.51.100.7"}
	r.signIn(alice, 2001, "alice", "")
	me := func(who any) (p personSeen) {
		t.Helper()
		if code := r.do(who, "GET", "/api/v1/me", nil, &p); code != 200 {
			t.Fatalf("/me 返回 %d", code)
		}
		return p
	}
	p := me(alice)
	if p.Logins == nil || p.Logins.Count != 1 || p.Logins.First != p.Logins.Latest || p.Logins.First.Origin != "198.51.100.7" || time.Since(p.Logins.First.At) > time.Minute {
		t.Fatalf("第一次登录没有记对：%+v", p.Logins)
	}
	if agent := []rune(p.Logins.First.Agent); len(agent) != 200 || !strings.HasPrefix(string(agent), "Mozilla/5.0 (Macintosh) 第一个x") {
		t.Fatalf("浏览器应当截到 200 个字：%d %s", len(agent), string(agent))
	}
	if g := p.Github; g == nil || g.Created == nil || g.Created.Year() != 2011 || g.Email == nil || *g.Email != "alice@example.com" || g.Profile == nil || *g.Profile != "https://github.com/alice" {
		t.Fatalf("GitHub 的三项没有记对：%+v", p.Github)
	}
	first := p.Logins.First

	// The second time from elsewhere, with a browser that calls itself
	// something no database takes. The address is no longer shown there, and
	// is gone here.
	says(map[string]any{"created_at": "昨天", "email": nil, "html_url": "javascript:alert(1)"})
	again := browser()
	again.Transport = disguised{"坏\xff的\t浏览器", "2001:db8::9"}
	r.signIn(again, 2001, "alice", "")
	check := func(when string, p personSeen) {
		t.Helper()
		if p.Logins == nil || p.Logins.Count != 2 || p.Logins.First != first || p.Logins.Latest.Origin != "2001:db8::9" || p.Logins.Latest.Agent != "坏的浏览器" {
			t.Fatalf("%s：最初的应当不变，最近的应当是第二次：%+v", when, p.Logins)
		}
		if p.Github == nil || p.Github.Created != nil || p.Github.Email != nil || p.Github.Profile != nil {
			t.Fatalf("%s：GitHub 不再给出的、不像样的都不应留着：%+v", when, p.Github)
		}
	}
	check("第二次登录之后", me(alice))
	r.restart(nil)
	check("重新启动之后", me(alice))

	// Whoever runs the hub sees the same of everybody; others see nothing.
	says(nil)
	r.signIn(bob, 3002, "bob", "")
	r.signIn(captain, 1001, "captain", "")
	var all struct{ Users []personSeen }
	if code := r.do(captain, "GET", "/api/v1/admin/users", nil, &all); code != 200 || len(all.Users) != 3 {
		t.Fatalf("账号列表不对：%d %+v", code, all)
	}
	check("管理员的列表里", all.Users[slices.IndexFunc(all.Users, func(p personSeen) bool { return p.ID == 2001 })])
	var one personSeen
	if code := r.do(captain, "GET", "/api/v1/admin/users/2001", nil, &one); code != 200 || one.ID != 2001 {
		t.Fatalf("管理员应当能看一个账号：%d %+v", code, one)
	}
	check("管理员看一个账号", one)
	for path, want := range map[string]int{"/api/v1/admin/users/2001": 403, "/api/v1/admin/users/2001/timeline": 403} {
		if code := r.do(bob, "GET", path, nil, nil); code != want {
			t.Fatalf("普通账号访问 %s 应当返回 %d，得到 %d", path, want, code)
		}
	}
	for path, want := range map[string]int{"/api/v1/admin/users/4004": 404, "/api/v1/admin/users/alice": 422, "/api/v1/admin/users/4004/timeline": 404, "/api/v1/admin/users/alice/timeline": 422} {
		if code := r.do(captain, "GET", path, nil, nil); code != want {
			t.Fatalf("%s 应当返回 %d，得到 %d", path, want, code)
		}
	}
	// A program with an API key is not told where the person was.
	var bare map[string]json.RawMessage
	if code := r.do(r.newKey(alice, "read"), "GET", "/api/v1/me", nil, &bare); code != 200 || bare["login"] == nil || bare["logins"] != nil || bare["github"] != nil {
		t.Fatalf("API 密钥不应看到登录的来源和邮箱：%d %v", code, bare)
	}

	// Nothing else of what GitHub said is anywhere in the tables.
	for _, table := range []string{"wb_users", "wb_logins", "wb_audit"} {
		var n int
		must(t, r.hub.Store.Row([]any{&n}, "SELECT COUNT(*) FROM "+table+" WHERE "+map[string]string{
			"wb_users":  "name LIKE '%不该留下%' OR avatar LIKE '%secret%'",
			"wb_logins": "email LIKE '%secret%' OR page LIKE '%secret%' OR latest_agent LIKE '%不该留下%'",
			"wb_audit":  "subject LIKE '%不该留下%' OR subject LIKE '%example.com%'"}[table]))
		if n != 0 {
			t.Fatalf("%s 里有不该留下的东西", table)
		}
	}
}

// TestAccountsOfBeforeHaveNoLogins: an account from before this was kept is
// shown without it, and its next sign-in is the first that is known.
func TestAccountsOfBeforeHaveNoLogins(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	must(t, r.hub.Store.Exec("DELETE FROM wb_logins"))
	r.restart(nil)
	var p personSeen
	if code := r.do(alice, "GET", "/api/v1/me", nil, &p); code != 200 || p.Logins != nil || p.Github != nil {
		t.Fatalf("没有记录的账号应当是空的：%d %+v", code, p)
	}
	r.signIn(alice, 2001, "alice", "")
	if code := r.do(alice, "GET", "/api/v1/me", nil, &p); code != 200 || p.Logins == nil || p.Logins.Count != 1 {
		t.Fatalf("下一次登录应当开始记：%d %+v", code, p.Logins)
	}
}

type stepSeen struct {
	Source, Kind, Code, Detail, Name, Origin string
	Args                                     map[string]any
	At                                       time.Time
	By                                       *ownerSeen
	Device                                   *struct{ ID, Name string }
}

// TestRecordsKeepNames: keys, devices and services are found in the records by
// a number, and once they are gone there is nothing left to ask what they were
// called. So each record keeps the name of then: also where it has another one
// today, or belongs to somebody else.
func TestRecordsKeepNames(t *testing.T) {
	w := webStage(t, nil)
	alice, captain := w.owner, browser()
	w.signIn(captain, 1001, "captain", "")
	id := w.home.State.Device.ID
	do := func(who *http.Client, method, path string, body any, want int) {
		t.Helper()
		if code := w.do(who, method, path, body, nil); code != want {
			t.Fatalf("%s %s 返回 %d", method, path, code)
		}
	}
	site, e := w.offer(w.home, "web", "site", "public")
	must(t, e)
	service := "/api/v1/services/" + site.Seen.ID
	do(alice, "PATCH", service, map[string]any{"name": "blog", "paused": true}, 200)
	do(alice, "POST", service+"/address", nil, 200)
	do(alice, "PATCH", "/api/v1/devices/"+id, map[string]any{"name": "旧电脑"}, 200)
	do(alice, "PATCH", service, map[string]any{"mode": "private"}, 200)
	do(alice, "DELETE", service, nil, 204)
	do(alice, "DELETE", "/api/v1/devices/"+id+"/key", nil, 204)
	do(alice, "DELETE", "/api/v1/devices/"+id, nil, 204)
	do(alice, "DELETE", "/api/v1/keys/"+w.key[4:12], nil, 204)
	do(captain, "PATCH", "/api/v1/admin/users/3001", map[string]any{"note": "常客"}, 200)
	do(captain, "POST", "/api/v1/admin/users/3001/packs", map[string]any{"bytes": 1 << 30, "days": 3}, 200)
	do(captain, "PATCH", "/api/v1/admin/users/3001", map[string]any{"disabled": true}, 200)
	do(captain, "PATCH", "/api/v1/admin/users/3001", map[string]any{"disabled": false}, 200)
	do(captain, "POST", "/api/v1/admin/lookup", map[string]any{"q": "3001"}, 200)
	do(captain, "GET", "/api/v1/admin/users/3001/export", nil, 200)
	do(captain, "DELETE", "/api/v1/keys/"+w.key[4:12], nil, 404)
	// What it is called later does not change what was written down.
	w.signIn(alice, 3001, "alice-renamed", "")

	want := []string{"login=", "key.create=测试", "device.enrol=home", "login=",
		"service.add=home/site", "service.public=home/site", "service.rename=home/blog", "service.pause=home/blog", "service.readdress=home/blog",
		"device.rename=旧电脑", "service.mode.private=旧电脑/blog", "service.delete=旧电脑/blog", "device.revoke=旧电脑", "device.delete=旧电脑", "key.delete=测试",
		"user.note=alice", "user.pack=alice", "user.disable=alice", "user.enable=alice", "admin.lookup=alice", "user.export=alice", "login="}
	var audit struct{ Entries []recordSeen }
	if code := w.do(captain, "GET", "/api/v1/admin/audit?limit=500", nil, &audit); code != 200 || !slices.Equal(entitled(audit.Entries), slices.Sorted(slices.Values(want))) {
		t.Fatalf("操作记录里的名字应当是\n%q\n得到 %d\n%q", want, code, entitled(audit.Entries))
	}
	// The other two places that show the records have them as well. There the
	// sign-in of the administrator is not, nor what they looked up.
	own := slices.Delete(slices.Clone(want), 3, 4)
	own = slices.DeleteFunc(own, func(s string) bool { return strings.HasPrefix(s, "admin.") })
	own = slices.Sorted(slices.Values(append(own, "user.export=alice-renamed"))) // the export that comes now is in its own file
	var file struct{ Audit []recordSeen }
	if code := w.do(captain, "GET", "/api/v1/admin/users/3001/export", nil, &file); code != 200 || !slices.Equal(entitled(file.Audit), own) {
		t.Fatalf("导出的文件里的名字应当是\n%q\n得到 %d\n%q", own, code, entitled(file.Audit))
	}
	var line struct{ Entries []stepSeen }
	if code := w.do(captain, "GET", "/api/v1/admin/users/3001/timeline?limit=500", nil, &line); code != 200 {
		t.Fatalf("时间线返回 %d", code)
	}
	var got []recordSeen
	for _, s := range line.Entries {
		if s.Args == nil || (s.Source == "event") != (s.Code != "") {
			t.Fatalf("时间线的每一项应当有同样的字段：%+v", s)
		}
		if s.Source == "audit" {
			got = append(got, recordSeen{Action: s.Kind, Subject: s.Detail, Name: s.Name})
		}
	}
	if !slices.Equal(entitled(got), own) {
		t.Fatalf("时间线里的名字应当是\n%q\n得到\n%q", own, entitled(got))
	}
}

type recordSeen struct {
	User                          int64
	Action, Subject, Name, Origin string
}

// entitled is what a list of records says was done to what by name, in the order
// of the alphabet: two records of the same moment have no order.
func entitled(list []recordSeen) (all []string) {
	for _, a := range list {
		all = append(all, a.Action+"="+a.Name)
	}
	slices.Sort(all)
	return all
}

// TestTimelineTellsWhatHappenedAround an account: what its person did, what an
// administrator did to it, and what became of its devices, in one order; and
// nothing of another account, not even of one whose number begins alike.
func TestTimelineTellsWhatHappenedAround(t *testing.T) {
	r := hubStage(t, nil)
	alice, other, captain := browser(), browser(), browser()
	// Two things of the same moment have no order. The clock of Windows
	// stands still for up to a sixtieth of a second.
	later := func() { time.Sleep(20 * time.Millisecond) }
	r.signIn(captain, 1001, "captain", "")
	r.signIn(alice, 2001, "alice", "")
	r.signIn(other, 20015, "other", "")
	later()
	key := r.newKey(alice, "enroll")
	later()
	home, e := r.device(key, "home", false)
	must(t, e)
	id := home.State.Device.ID
	later()
	r.hub.Came(id, "198.51.100.7:4000", false)
	edit := func(uid, note string) {
		t.Helper()
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/"+uid, map[string]any{"note": note}, nil); code != 200 {
			t.Fatalf("改备注返回 %d", code)
		}
		later()
	}
	later()
	edit("2001", "常客")
	edit("20015", "不是同一个人")
	if code := r.do(captain, "POST", "/api/v1/admin/users/2001/packs", map[string]any{"bytes": 1 << 30, "days": 3}, nil); code != 200 {
		t.Fatalf("送流量包返回 %d", code)
	}
	later()
	r.hub.Went(id, tunnel.Cause{Code: "timeout", Text: "心跳应答超时"})
	timeline := func(query string) (list []stepSeen) {
		t.Helper()
		var v struct{ Entries []stepSeen }
		if code := r.do(captain, "GET", "/api/v1/admin/users/2001/timeline"+query, nil, &v); code != 200 {
			t.Fatalf("时间线返回 %d", code)
		}
		return v.Entries
	}
	list := timeline("")
	var got []string
	for _, s := range slices.Backward(list) {
		got = append(got, s.Source+":"+s.Kind)
	}
	// An enrolment is an event and a record of the audit at once.
	slices.Sort(got[2:min(4, len(got))])
	want := []string{"audit:login", "audit:key.create", "audit:device.enrol", "event:enrolled", "event:online", "audit:user.note", "audit:user.pack", "event:offline"}
	if !slices.Equal(got, want) {
		t.Fatalf("时间线应当是\n%v\n得到\n%v", want, got)
	}
	for i := range list[1:] {
		if list[i+1].At.After(list[i].At) {
			t.Fatalf("应当从新到旧：%+v", list)
		}
	}
	if s := list[0]; s.Detail != "心跳应答超时" || s.By != nil || s.Device == nil || s.Device.ID != id || s.Device.Name != "home" || s.Code != "offline.timeout" {
		t.Fatalf("设备的事件不对：%+v", s)
	}
	if s := list[1]; s.By == nil || s.By.Login != "captain" || s.Device != nil || s.Origin != "127.0.0.1" {
		t.Fatalf("管理员做的事应当写明是谁：%+v", s)
	}
	if list = timeline("?limit=3"); len(list) != 3 || list[0].Kind != "offline" || list[2].Kind != "user.note" {
		t.Fatalf("limit 应当只取最近的几条：%+v", list)
	}
}
