package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"whalebridge/internal/hub"
)

type lookupSeen struct {
	Matches []struct {
		What    string
		Account struct {
			ID          int64
			Login, Name string
		}
		Device  *struct{ ID, Name string }
		Service *struct{ ID, Name, Proto, Mode string }
	}
}

// brief is an answer in a line: what was found, whose it is, on which device,
// which service.
func (v *lookupSeen) brief() string {
	out := []string{}
	for _, m := range v.Matches {
		line := m.What + ":" + m.Account.Login
		if m.Device != nil {
			line += "/" + m.Device.Name
		}
		if m.Service != nil {
			line += "/" + m.Service.Name + "(" + m.Service.Proto + "," + m.Service.Mode + ")"
		}
		out = append(out, line)
	}
	return strings.Join(out, " ")
}

// TestLookupFindsTheOwner: whatever a complaint contains leads an
// administrator to whoever it belongs to. The address that was asked about is
// neither in the answer nor in the records.
func TestLookupFindsTheOwner(t *testing.T) {
	w := webStage(t, func(c *hub.Config) { c.Aliases = []string{"https://old.example.com"} })
	captain, bob := browser(), browser()
	w.signIn(captain, 1001, "captain", "")
	w.signIn(bob, 4002, "Bob-Smith", "")
	bobs, e := w.device(w.newKey(bob, "enroll"), "bobs-computer", false)
	must(t, e)
	address, label := w.web(w.home, "site", "public")
	socket := newWebTarget(t)
	w.target = socket.l.Addr().String()
	link, e := w.offer(bobs, "orca", "chat", "")
	must(t, e)
	secret := link.Seen.Address[strings.LastIndexByte(link.Seen.Address, '/')+1:]
	if len(secret) != hub.LinkLength {
		t.Fatalf("link 地址的样子不对：%s", link.Seen.Address)
	}
	near := secret[:len(secret)-1] + "a"
	if near == secret {
		near = secret[:len(secret)-1] + "b"
	}

	// ask looks something up and reads the whole answer: nothing in it may be
	// an address, or the part of one that leads somewhere.
	ask := func(q string) string {
		t.Helper()
		var raw json.RawMessage
		code := w.do(captain, "POST", "/api/v1/admin/lookup", map[string]any{"q": q}, &raw)
		var v lookupSeen
		must(t, json.Unmarshal(raw, &v))
		if code != 200 || v.Matches == nil {
			t.Fatalf("查 %q 返回 %d %s", q, code, raw)
		}
		for _, hidden := range []string{secret, label, "tunnel.test", "/t/", "address", "host"} {
			if strings.Contains(string(raw), hidden) {
				t.Fatalf("查 %q 的回答里不应有 %q：%s", q, hidden, raw)
			}
		}
		return v.brief()
	}
	const site, chat = "service:alice/home/site(http,public)", "service:Bob-Smith/bobs-computer/chat(ws,link)"
	for _, c := range []struct{ what, q, want string }{
		{"网页服务的地址", address, site},
		{"带路径和参数的网页地址", "https://" + label + ".tunnel.test/any/path?x=/t/1#y", site},
		{"前面装成别的网站的地址", "https://bank.example@" + label + ".tunnel.test/login", site},
		{"大写、带端口和结尾的点、前后有空格的域名", "  " + strings.ToUpper(label) + ".Tunnel.Test.:8443 ", site},
		{"域名", label + ".tunnel.test", site},
		{"没写协议、带路径", label + ".tunnel.test/any", site},
		{"域名里的名字", label, site},
		{"link 地址", link.Seen.Address, chat},
		{"以前的地址上的 link 地址", "wss://old.example.com/t/" + secret + "/socket?a=b", chat},
		{"写成 https 的 link 地址", "HTTPS://old.example.com/t/" + secret, chat},
		{"没写协议的 link 地址", "old.example.com/t/" + secret, chat},
		{"只有 26 个字符", secret, chat},
		{"服务 ID", link.Seen.ID, chat},
		{"设备 ID", bobs.State.Device.ID, "device:Bob-Smith/bobs-computer"},
		{"账号的数字 ID", "4002", "account:Bob-Smith"},
		{"用户名，大小写不同", "bob-SMITH", "account:Bob-Smith"},

		{"差一个字符的 link 地址", "wss://old.example.com/t/" + near, ""},
		{"差一个字符的 26 个字符", near, ""},
		{"少一个字符", secret[:len(secret)-1], ""},
		{"多一个字符", secret + "a", ""},
		{"用户名的一部分", "bob", ""},
		{"门户自己的页面", w.base + "/app", ""},
		{"网页域名本身", "https://tunnel.test/", ""},
		{"网页域名下没有的名字", "https://nothing.tunnel.test/", ""},
		{"别的域名下的同一个名字", "https://" + label + ".example.com/", ""},
		{"别的协议", "ftp://" + label + ".tunnel.test/", ""},
		{"服务的名字", "chat", ""},
		{"不成样子的", "://%zz", ""},
	} {
		if got := ask(c.q); got != c.want {
			t.Fatalf("%s：应当得到 %q，得到 %q", c.what, c.want, got)
		}
	}
	// One word may mean two things: an account may be called what is the
	// number of another.
	w.signIn(browser(), 5001, "4002", "")
	if got := ask("4002"); got != "account:Bob-Smith account:4002" {
		t.Fatalf("一个词同时是两个账号时应当都给出：%q", got)
	}
	// An address that was replaced leads nowhere any more, here as elsewhere.
	if code := w.do(bob, "POST", "/api/v1/services/"+link.Seen.ID+"/address", nil, nil); code != 200 {
		t.Fatalf("换地址返回 %d", code)
	}
	if got := ask(secret); got != "" {
		t.Fatalf("换掉的地址不应再查得到：%q", got)
	}

	// Of each that found something the records say who looked and who was
	// found. What was typed is in none of them.
	var audit struct {
		Entries []struct {
			User                    int64
			Action, Subject, Origin string
		}
	}
	if code := w.do(captain, "GET", "/api/v1/admin/audit?limit=500", nil, &audit); code != 200 {
		t.Fatalf("操作记录返回 %d", code)
	}
	found := map[string]int{}
	for _, a := range audit.Entries {
		if a.Action == "admin.lookup" {
			if found[a.Subject]++; a.User != 1001 || a.Origin != "127.0.0.1" {
				t.Fatalf("查找的记录不对：%+v", a)
			}
		}
		if all := a.Action + a.Subject + a.Origin; strings.Contains(all, secret) || strings.Contains(all, label) {
			t.Fatalf("操作记录里不应有查的内容：%+v", a)
		}
	}
	if len(found) != 3 || found["3001"] != 7 || found["4002"] != 10 || found["5001"] != 1 {
		t.Fatalf("每次查到了什么，应当记下查到的账号，没有查到的不记：%v", found)
	}
}

// TestLookupIsForAdministrators: nobody else can ask, nothing is not a
// question, and neither the answers nor the questions are without a limit.
func TestLookupIsForAdministrators(t *testing.T) {
	r := hubStage(t, nil)
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	const path = "/api/v1/admin/lookup"
	about := func(q string) any { return map[string]any{"q": q} }
	for _, c := range []struct {
		who  any
		want int
	}{{alice, 403}, {browser(), 401}, {r.newKey(captain, "read", "manage"), 403}, {bareBrowser{captain}, 403}} {
		if code := r.do(c.who, "POST", path, about("alice"), nil); code != c.want {
			t.Fatalf("不是管理员在网页里查，应当返回 %d，得到 %d", c.want, code)
		}
	}
	// What is asked about may let in whoever has it: an address that takes it
	// would have it written down along the way.
	if code := r.do(captain, "GET", path+"?q=alice", nil, nil); code != 404 {
		t.Fatalf("要查的内容不应能放在网址里，得到 %d", code)
	}
	asked := 0
	ask := func(q string, out any) int {
		t.Helper()
		asked++
		return r.do(captain, "POST", path, about(q), out)
	}
	asked++
	if code := r.do(captain, "POST", path+"?q=alice", map[string]any{}, nil); code != 422 {
		t.Fatalf("只写在网址里不算，应当返回 422，得到 %d", code)
	}
	for _, q := range []string{"", " \t ", strings.Repeat("鲸", 301)} {
		if code := ask(q, nil); code != 422 {
			t.Fatalf("%d 个字节的问题应当返回 422，得到 %d", len(q), code)
		}
	}
	if code := ask(" "+strings.Repeat("鲸", 300)+" ", nil); code != 200 {
		t.Fatalf("300 个字符应当可以，得到 %d", code)
	}
	// As many accounts as GitHub could ever have had under one name.
	r.hub.Mu.Lock()
	for i := range int64(30) {
		u := *r.hub.Users[2001]
		u.ID = 9000 + i
		r.hub.Users[u.ID] = &u
	}
	r.hub.Mu.Unlock()
	var v lookupSeen
	if code := ask("alice", &v); code != 200 || len(v.Matches) != 20 || v.Matches[0].Account.ID != 2001 || v.Matches[0].Account.Name != "alice" {
		t.Fatalf("最多给出 20 项，顺序固定：%d %d %+v", code, len(v.Matches), v.Matches[:min(1, len(v.Matches))])
	}
	for asked < 60 {
		if code := ask("nobody", nil); code != 200 {
			t.Fatalf("第 %d 次返回 %d", asked, code)
		}
	}
	if code := ask("nobody", nil); code != 429 {
		t.Fatalf("一分钟里第 %d 次应当返回 429，得到 %d", asked, code)
	}
}
