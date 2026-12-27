package integration

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
)

// eavesdropper stands where a hub would and keeps what it is sent.
type eavesdropper struct {
	*httptest.Server
	mu   sync.Mutex
	sent map[string]map[string]json.RawMessage // path → the last request there
	say  func(w http.ResponseWriter, path string)
}

func eavesdrop(t *testing.T, say func(w http.ResponseWriter, path string)) *eavesdropper {
	t.Helper()
	x := &eavesdropper{sent: map[string]map[string]json.RawMessage{}, say: say}
	x.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]json.RawMessage{}
		_ = json.Unmarshal(raw, &body)
		x.mu.Lock()
		x.sent[r.URL.Path] = body
		x.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		x.say(w, r.URL.Path)
	}))
	t.Cleanup(x.Close)
	return x
}

func (x *eavesdropper) heard(path string) map[string]json.RawMessage {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.sent[path]
}

// factKeys is all a computer says about itself, and it is said in
// docs/security.md too.
var factKeys = []string{"arch", "cpus", "direct", "kernel", "locale", "manager", "memoryGiB", "offset", "package", "release", "scope", "system", "update", "version", "virtual", "zone"}

func keysOf(t *testing.T, raw []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	must(t, json.Unmarshal(raw, &m))
	return slices.Sorted(maps.Keys(m))
}

// TestLoginSaysWhatItSends: what goes out at login is what "whale facts"
// shows, no field more, and the person is told before it goes.
func TestLoginSaysWhatItSends(t *testing.T) {
	d := sit(t, "alices-macbook")
	t.Setenv("LANG", "zh_CN.UTF-8")
	t.Setenv("LC_ALL", "")
	var told []string
	before := 0
	x := eavesdrop(t, func(w http.ResponseWriter, _ string) {
		before = len(told)
		w.WriteHeader(422)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid","message":"这里不是真的门户"}}`))
	})
	t.Setenv("WHALE_KEY", "wbk_01234567_"+strings.Repeat("a", 43))
	_, e := agent.Login(context.Background(), agent.LoginOptions{Hub: x.URL, Name: "书房", Foreground: true, Say: func(format string, a ...any) {
		told = append(told, format)
		d.say(format, a...)
	}})
	if e == nil {
		t.Fatal("被拒绝的登录不应成功")
	}
	sent := x.heard("/api/v1/enroll")
	if keys := slices.Sorted(maps.Keys(sent)); !slices.Equal(keys, []string{"csr", "facts", "name", "platform", "replace", "resume", "unique", "version"}) {
		t.Fatalf("登录请求里的字段不对：%v", keys)
	}
	if keys := keysOf(t, sent["facts"]); !slices.Equal(keys, factKeys) {
		t.Fatalf("登录时发送的应当正好是这些：\n%v\n得到\n%v", factKeys, keys)
	}
	if before == 0 || !strings.Contains(strings.Join(told[:before], "\n"), "whale facts") {
		t.Fatalf("发送之前应当告诉人会发送什么、在哪里看：%q", told)
	}
	// Nothing in the whole request names the person or a place on the computer.
	home, _ := os.UserHomeDir()
	dir, _ := platform.StateDir()
	for _, v := range sent {
		for what, secret := range map[string]string{"主目录": home, "状态目录": dir, "电脑名": "alices-macbook"} {
			if secret != "" && strings.Contains(string(v), secret) {
				t.Fatalf("登录请求里有%s：%s", what, v)
			}
		}
	}
	code, out, _ := typed(t, "facts", "--json")
	var shown, facts hubapi.Facts
	must(t, json.Unmarshal([]byte(out), &shown))
	must(t, json.Unmarshal(sent["facts"], &facts))
	// This login was with --no-service, and came to nothing: the one thing
	// that is different about the computer now.
	facts.Manager = shown.Manager
	if code != 0 || shown != facts || shown.Locale != "zh_CN.UTF-8" {
		t.Fatalf("whale facts 显示的应当就是发送的：\n%+v\n%+v", shown, facts)
	}
	if code, out, _ = typed(t, "facts"); code != 0 || !strings.Contains(out, shown.Release) || !strings.Contains(out, "不会发送") {
		t.Fatalf("whale facts 应当给人看：%d %s", code, out)
	}
}

// TestServiceTellsWhatChanged: the background service says what is new and
// nothing else, and says nothing once the hub has it.
func TestServiceTellsWhatChanged(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	var has *hubapi.Facts // what the hub in between says it has
	x := eavesdrop(t, func(w http.ResponseWriter, _ string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"device": map[string]any{"id": home.State.Device.ID, "name": "home", "services": []any{}, "facts": has}})
	})
	home.Hub, e = agent.NewPortal(x.URL)
	must(t, e)
	k := agent.NewKeeper(home, true, filepath.Join(r.root, "whale"), false)
	told := func() map[string]json.RawMessage {
		t.Helper()
		if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
			t.Fatal("服务不应停下")
		}
		return x.heard("/api/v1/device/status")
	}
	// A hub of before keeps saying nothing of it. It is told each time, which
	// costs little, and knows at once when it is replaced by a newer one.
	for range 2 {
		sent := told()
		if keys := slices.Sorted(maps.Keys(sent)); !slices.Equal(keys, []string{"facts"}) || !slices.Equal(keysOf(t, sent["facts"]), factKeys) {
			t.Fatalf("状态查询里应当只有 facts，而且正好是这些：%v %s", keys, sent["facts"])
		}
	}
	var mine hubapi.Facts
	must(t, json.Unmarshal(told()["facts"], &mine))
	has = &mine
	told()
	if sent := told(); len(sent) != 0 {
		t.Fatalf("门户已经知道的不应再说：%v", sent)
	}
	// Something the service cannot tell, and somebody's terminal could, is
	// no change. That is the language where only the environment names it;
	// Windows names it itself, and there the service is left with nothing it
	// cannot tell.
	t.Setenv("LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	if agent.Facts(home.State, false).Locale == "" {
		richer := mine
		richer.Locale = "zh_CN.UTF-8"
		has = &richer
		told()
		if sent := told(); len(sent) != 0 {
			t.Fatalf("看不出来的一项不算变化：%v", sent)
		}
	} else if runtime.GOOS != "windows" {
		t.Fatalf("没有环境变量时不应当看得出语言：%q", agent.Facts(home.State, false).Locale)
	}
	home.State.Direct = "off"
	if sent := told(); !strings.Contains(string(sent["facts"]), `"direct":"off"`) {
		t.Fatalf("改了设置应当告诉门户：%v", sent)
	}
}

// profileSeen is what the API shows of a device beyond what others see.
type profileSeen struct {
	ID, Name     string
	Owner        *ownerSeen
	Facts, First *struct {
		hubapi.Facts
		At time.Time
	}
	Enrolled, Called, Linked *struct {
		At     time.Time
		Origin string
	}
}

// TestFirstFactsStay: the hub keeps what a computer first said beside what it
// says now, with when and from where it came, and shows both to the owner and
// to whoever runs the hub, and to nobody else.
func TestFirstFactsStay(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.ProxyHeader, c.Proxies = "X-Forwarded-For", []string{"127.0.0.1/32"} })
	alice, bob, captain := browser(), browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 3002, "bob", "")
	r.signIn(captain, 1001, "captain", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	id := home.State.Device.ID
	profile := func() (p profileSeen) {
		t.Helper()
		if code := r.do(alice, "GET", "/api/v1/devices/"+id, nil, &p); code != 200 {
			t.Fatalf("读设备返回 %d", code)
		}
		return p
	}
	p := profile()
	if p.Facts == nil || p.First == nil || p.Facts.Facts != p.First.Facts || p.Facts.Version == "" || p.Facts.System == "" || p.First.At.IsZero() {
		t.Fatalf("登录时说的应当已经记下：%+v %+v", p.Facts, p.First)
	}
	if p.Enrolled == nil || p.Enrolled.Origin != "127.0.0.1" || time.Since(p.Enrolled.At) > time.Minute || p.Called != nil || p.Linked != nil {
		t.Fatalf("登记的时间和来源不对：%+v %+v %+v", p.Enrolled, p.Called, p.Linked)
	}
	first := *p.First

	say := func(change func(*hubapi.Facts)) {
		t.Helper()
		f := profile().Facts.Facts
		change(&f)
		_, e := home.Report(context.Background(), hubapi.StatusReport{Facts: &f})
		must(t, e)
	}
	say(func(f *hubapi.Facts) {
		f.Release, f.Version, f.Locale = "macOS 99.1", "9.9.9", ""
	})
	p = profile()
	if p.Facts.Release != "macOS 99.1" || p.Facts.Version != "9.9.9" || p.Facts.Locale != first.Locale || *p.First != first {
		t.Fatalf("应当更新现在的、保留最初的，没说的一项不变：现在 %+v 最初 %+v", p.Facts, p.First)
	}
	if p.Called == nil || p.Called.Origin != "127.0.0.1" || time.Since(p.Called.At) > time.Minute {
		t.Fatalf("最近一次查询的时间和来源不对：%+v", p.Called)
	}
	// Where the connection to the relay came from may be another address.
	r.hub.Came(id, "198.51.100.7:4000", false)
	if p = profile(); p.Linked == nil || p.Linked.Origin != "198.51.100.7" || time.Since(p.Linked.At) > time.Minute || p.Called.Origin != "127.0.0.1" {
		t.Fatalf("最近一次连上中继的时间和来源不对：%+v %+v", p.Linked, p.Called)
	}
	// What cannot be shown is not kept, and a hub that starts again knows all
	// of it.
	say(func(f *hubapi.Facts) { f.Kernel, f.Release = "\x1b[2J", strings.Repeat("长", 5000) })
	if p = profile(); p.Facts.Kernel != first.Kernel || len([]rune(p.Facts.Release)) != 100 {
		t.Fatalf("不能显示的和过长的应当去掉或截短：%q %d", p.Facts.Kernel, len(p.Facts.Release))
	}
	r.hub.Settle(r.relay.Engine(), false)
	r.restart(nil)
	if again := profile(); *again.Facts != *p.Facts || *again.First != first || *again.Called != *p.Called || *again.Enrolled != *p.Enrolled || again.Linked == nil || *again.Linked != *p.Linked {
		t.Fatalf("重新启动之后不一样了：%+v 原来 %+v", again, p)
	}
	// The list has it too, and so has whoever runs the hub.
	var mine, all struct{ Devices []profileSeen }
	if code := r.do(alice, "GET", "/api/v1/devices", nil, &mine); code != 200 || len(mine.Devices) != 2 || mine.Devices[0].Facts == nil || mine.Devices[0].Owner != nil {
		t.Fatalf("自己的设备列表里应当有：%d %+v", code, mine)
	}
	if code := r.do(captain, "GET", "/api/v1/admin/devices", nil, &all); code != 200 || len(all.Devices) != 2 || all.Devices[0].First == nil || all.Devices[0].Owner.Login != "alice" {
		t.Fatalf("管理员的设备列表里应当有：%d %+v", code, all)
	}
	if code := r.do(bob, "GET", "/api/v1/devices/"+id, nil, nil); code != 404 {
		t.Fatalf("别人的设备应当返回 404，得到 %d", code)
	}
	// Of one account alone when asked, and of one without devices none.
	_, e = r.device(r.newKey(bob, "enroll"), "bobs", false)
	must(t, e)
	for account, want := range map[string]string{"": "bobs home laptop", "2001": "home laptop", "3002": "bobs", "1001": "", "4004": ""} {
		if code := r.do(captain, "GET", "/api/v1/admin/devices?account="+account, nil, &all); code != 200 || all.Devices == nil {
			t.Fatalf("只看账号 %q 的设备：%d %+v", account, code, all)
		}
		names := []string{}
		for _, d := range all.Devices {
			names = append(names, d.Name)
		}
		if slices.Sort(names); strings.Join(names, " ") != want {
			t.Fatalf("账号 %q 应当有 %q，得到 %q", account, want, names)
		}
	}
	if code := r.do(captain, "GET", "/api/v1/admin/devices?account=bob", nil, nil); code != 422 {
		t.Fatalf("account 不是数字应当返回 422，得到 %d", code)
	}
	if code := r.do(alice, "GET", "/api/v1/admin/devices?account=2001", nil, nil); code != 403 {
		t.Fatalf("普通账号问自己的也应当返回 403，得到 %d", code)
	}
	var one profileSeen
	if code := r.do(captain, "GET", "/api/v1/admin/devices/"+id, nil, &one); code != 200 || one.ID != id || one.Facts == nil || one.Owner == nil || one.Called == nil || one.Linked == nil || one.Linked.Origin != "198.51.100.7" {
		t.Fatalf("管理员应当能看一台设备：%d %+v", code, one)
	}
	if code := r.do(captain, "GET", "/api/v1/admin/devices/d-000000000000", nil, nil); code != 404 {
		t.Fatalf("没有的设备应当返回 404，得到 %d", code)
	}
	if code := r.do(alice, "GET", "/api/v1/admin/devices/"+id, nil, nil); code != 403 {
		t.Fatalf("普通账号走管理员的接口应当返回 403，得到 %d", code)
	}
	// Another computer of the account asks what there is: it learns the name
	// and the services, and nothing of the machine.
	var others map[string]any
	must(t, laptop.Call(context.Background(), "/api/v1/device/devices", nil, &others))
	raw, _ := json.Marshal(others)
	for _, word := range []string{"facts", "first", "enrolled", "called", "linked", "kernel", "127.0.0.1", "198.51.100.7"} {
		if strings.Contains(string(raw), `"`+word+`"`) {
			t.Fatalf("同账号的另一台设备不应看到 %s：%s", word, raw)
		}
	}

	// Another machine takes the place. What it says is its own, and the first
	// word on this device stays.
	second, e := r.newcomer(key, "second", "home", true)
	must(t, e)
	if second.State.Device.ID != id {
		t.Fatalf("应当接替同一台设备")
	}
	if p = profile(); p.Facts.Release != first.Release || p.Facts.Version != first.Version || *p.First != first {
		t.Fatalf("接替之后应当是新机器自己说的：%+v", p.Facts)
	}
	// One that says nothing, as a whale of before does, leaves no trace of the
	// machine it took over from.
	csr := requestFor(t)
	if code := r.do(key, "POST", "/api/v1/enroll", map[string]any{"name": "home", "csr": csr, "platform": "linux/amd64", "version": "0.5.0", "replace": true}, nil); code != 201 {
		t.Fatalf("旧版本的登记返回 %d", code)
	}
	if p = profile(); p.Facts != nil || p.First == nil || *p.First != first {
		t.Fatalf("什么都不说的机器接替之后，不应还显示上一台的情况：%+v", p.Facts)
	}
	// Removed with the device.
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id, nil, nil); code != 204 {
		t.Fatalf("移除返回 %d", code)
	}
	r.hub.Settle(r.relay.Engine(), false)
	var left int
	must(t, r.hub.Store.Row([]any{&left}, "SELECT COUNT(*) FROM wb_facts WHERE device = ?", id))
	if left != 0 {
		t.Fatal("移除设备之后，关于那台电脑的记录应当一起删掉")
	}
}

// What could not be found out is said to be that, each thing on its own. A
// time zone without a name still has its distance from UTC, and one with
// neither is not put down as UTC, which is a time zone of its own.
func TestFactsSayWhatCouldNotBeFound(t *testing.T) {
	uncoloured(t)
	show := func(f hubapi.Facts) string {
		var b strings.Builder
		cli.PrintFacts(&b, f)
		return b.String()
	}
	const zone, offset = "  时区        ", "  时差        "
	if out := show(hubapi.Facts{}); !strings.Contains(out, zone+"看不出来\n") || !strings.Contains(out, offset+"看不出来\n") || strings.Contains(out, "UTC") {
		t.Fatalf("时区和时差都看不出来时应当照实说，不写成 UTC：%q", out)
	}
	if out := show(hubapi.Facts{Offset: "+08:00"}); !strings.Contains(out, zone+"看不出来\n") || !strings.Contains(out, offset+"UTC+08:00\n") {
		t.Fatalf("只有时差时，时差照常显示：%q", out)
	}
	if out := show(hubapi.Facts{Zone: "Asia/Shanghai", Offset: "+08:00"}); !strings.Contains(out, zone+"Asia/Shanghai\n") || !strings.Contains(out, offset+"UTC+08:00\n") {
		t.Fatalf("都有时照常显示：%q", out)
	}
}
