package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
)

// moved takes the hub to another address, as its operator would: hub.yaml
// names the new one, with those it had before when given, and the relay is
// started again. It listens where it did: only the name changes.
func (r *hubRig) moved(to string, former ...string) {
	r.t.Helper()
	path := filepath.Join(r.root, "kit", "relay", "hub.yaml")
	raw, e := os.ReadFile(path)
	must(r.t, e)
	var c hub.Config
	must(r.t, yaml.Unmarshal(raw, &c))
	c.URL, c.Aliases = to, former
	raw, e = yaml.Marshal(c)
	must(r.t, e)
	must(r.t, os.WriteFile(path, raw, 0600))
	r.former = len(former) > 0
	r.restart(nil)
}

// elsewhere is the rig's hub under its other name: the same listener,
// reached as localhost instead of by number.
func (r *hubRig) elsewhere() string {
	return "http://localhost" + r.base[strings.LastIndex(r.base, ":"):]
}

// A computer that logged in before the hub changed its address goes on
// being served at the old one for as long as the hub lists it, and is told
// where the hub is now.
func TestFormerAddressStillServesComputers(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	if _, e = r.offer(m, "tcp", "db", ""); e != nil {
		t.Fatal(e)
	}
	before, after := r.base, r.elsewhere()

	// A hub that only changed its url has never heard of the address this
	// computer signs its requests for.
	r.moved(after)
	_, e = m.Status(context.Background())
	refused(t, e, 401, "unverified")

	// Listed as an address it had, the old one answers, and says where the
	// hub is now. The list is read while the hub runs, as it is on a start.
	for _, list := range []func(...string){
		func(former ...string) { r.reconfigure(func(c *hub.Config) { c.Aliases = former }) },
		func(former ...string) { r.moved(after, former...) },
	} {
		list(before)
		if v := r.seen(m); v.Hub != after || v.Device.ID != m.State.Device.ID || len(v.Device.Services) != 1 {
			t.Fatalf("老地址上应当照常回答，并说出新地址：%+v", v)
		}
		list()
		_, e = m.Status(context.Background())
		refused(t, e, 401, "unverified")
	}
}

// At an address it had before, the hub sends people who open a page to where
// it is now, and goes on answering programs: they cannot be sent anywhere.
// A program that asks to sign in there is given a link at that same address,
// the only one a release from before the move accepts.
func TestFormerAddressSendsPagesOnAndAnswersPrograms(t *testing.T) {
	r := hubStage(t, nil)
	before, after := r.base, r.elsewhere()
	r.moved(after, before)
	ask := func(method, address string) (int, string) {
		t.Helper()
		req, e := http.NewRequest(method, address, strings.NewReader("{}"))
		must(t, e)
		req.Header.Set("Content-Type", "application/json")
		res, e := browser().Do(req)
		must(t, e)
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Location")
	}
	for _, path := range []string{"/", "/app", "/admin", "/link?code=ABCD-EFGH", "/docs/guide?x=1&y=2", "/auth/github?next=%2Fapp", "/nothing-here"} {
		if code, to := ask("GET", before+path); code != 308 || to != after+path {
			t.Fatalf("老地址上的页面 %s 应当转到新地址：%d %s", path, code, to)
		}
	}
	if code, to := ask("HEAD", before+"/app"); code != 308 || to != after+"/app" {
		t.Fatalf("HEAD 也应当转到新地址：%d %s", code, to)
	}
	for _, path := range []string{"/healthz", "/api/v1/public/summary", "/install.sh", "/setup.md"} {
		if code, to := ask("GET", before+path); code != 200 || to != "" {
			t.Fatalf("老地址上给程序用的 %s 应当原地回答：%d %s", path, code, to)
		}
		if code, to := ask("GET", after+path); code != 200 || to != "" {
			t.Fatalf("新地址上的 %s：%d %s", path, code, to)
		}
	}
	for _, path := range []string{"/dl/whale-linux-amd64", "/t/abcdefghijklmnopqrstuvwxyz"} {
		if code, to := ask("GET", before+path); code == 308 || to != "" {
			t.Fatalf("老地址上的 %s 不应被转走：%d %s", path, code, to)
		}
	}
	// Nothing but a page that is read is sent on: what is posted stays.
	if code, to := ask("POST", before+"/app"); code == 308 || to != "" {
		t.Fatalf("POST 不应被转走：%d %s", code, to)
	}
	// A request line that is not a path, which a browser never sends, is not
	// sent anywhere: put after the hub's address it could name another host.
	for _, line := range []string{"s:@elsewhere.example/", "http:elsewhere.example", "//elsewhere.example/x"} {
		c, e := net.Dial("tcp", strings.TrimPrefix(before, "http://"))
		must(t, e)
		_, e = io.WriteString(c, "GET "+line+" HTTP/1.1\r\nHost: "+strings.TrimPrefix(before, "http://")+"\r\nConnection: close\r\n\r\n")
		must(t, e)
		res, e := http.ReadResponse(bufio.NewReader(c), nil)
		must(t, e)
		res.Body.Close()
		c.Close()
		if to, e := url.Parse(res.Header.Get("Location")); res.StatusCode == 308 && (e != nil || to.Host != strings.TrimPrefix(after, "http://") || to.User != nil) {
			t.Fatalf("请求行 %q 不应被转到门户之外：%d %q", line, res.StatusCode, res.Header.Get("Location"))
		}
	}
	// The hub's own address is not one it had before.
	if code, to := ask("GET", after+"/app"); code == 308 || to != "" {
		t.Fatalf("新地址上的页面不应再被转走：%d %s", code, to)
	}
	for _, at := range []string{before, after} {
		var start struct{ Code, URL string }
		r.base = at
		if code := r.do(nil, "POST", "/api/v1/cli/start", map[string]any{"name": "mini", "platform": "linux/amd64", "version": "0.5.0"}, &start); code != 201 || start.URL != at+"/link?code="+start.Code {
			t.Fatalf("在 %s 上发起登录，给的链接应当是同一个地址上的：%d %+v", at, code, start)
		}
	}
}

func TestHubConfigFormerAddresses(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), []byte(text), 0600))
	}
	good := "url: https://whalebridge.example\nlisten: 127.0.0.1:19480\nrelay: relay.example.com:24443\n"
	// They are written the way url is, and read the same way.
	write(good + "aliases: [https://bridge.example.com/, \"https://Old.example.net:8443\", http://127.0.0.1:8080]\n")
	s, e := hub.Load(dir)
	must(t, e)
	if strings.Join(s.Aliases, " ") != "https://bridge.example.com https://Old.example.net:8443 http://127.0.0.1:8080" {
		t.Fatalf("以前用过的地址读得不对：%q", s.Aliases)
	}
	nine := ""
	for _, c := range "abcdefghi" {
		nine += "https://" + string(c) + ".example.com, "
	}
	for name, text := range map[string]string{
		"和 url 相同":   good + "aliases: [https://whalebridge.example]\n",
		"和 url 只差斜杠": good + "aliases: [https://whalebridge.example/]\n",
		"重复":         good + "aliases: [https://a.example.com, https://a.example.com/]\n",
		"明文公网地址":     good + "aliases: [http://bridge.example.com]\n",
		"带路径":        good + "aliases: [https://bridge.example.com/old]\n",
		"带查询":        good + "aliases: [\"https://bridge.example.com?x=1\"]\n",
		"带账号":        good + "aliases: [https://me@bridge.example.com]\n",
		"只有域名":       good + "aliases: [bridge.example.com]\n",
		"不是域名":       good + "aliases: [https://bridge_example]\n",
		"超过 8 个":     good + "aliases: [" + nine + "]\n",
	} {
		write(text)
		if _, e := hub.Load(dir); e == nil || !strings.Contains(e.Error(), "aliases") {
			t.Fatalf("%s 应被拒绝，并说出是 aliases：%v", name, e)
		}
	}
}

// A computer that logged in before the hub changed its address moves to the
// new one by itself: the enrolment, the key and the services stay, and the
// process that found out goes on running.
func TestComputerFollowsTheHubToItsNewAddress(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	if _, e = r.offer(m, "tcp", "db", ""); e != nil {
		t.Fatal(e)
	}
	before, after := r.base, r.elsewhere()

	r.moved(after, before)
	said := overhear(t)
	k := agent.NewKeeper(m, true, filepath.Join(r.root, "whale"), false)
	if vouched, stop := k.Consult(context.Background(), time.Now(), true); !vouched || stop {
		t.Fatalf("问过门户之后应当照常继续：vouched=%v stop=%v", vouched, stop)
	}
	now, e := agent.ReadState(m.Dir)
	must(t, e)
	if now.Hub != after || now.Device.ID != m.State.Device.ID || len(now.Services) != 1 || now.Relay != m.State.Relay {
		t.Fatalf("状态文件应当只换了门户地址：%+v", now)
	}
	if k.Machine.Hub.Base != after || k.Machine.State.Hub != after || k.Moved != "" {
		t.Fatalf("这个进程应当接着用新地址，不必重启：%s %s %q", k.Machine.Hub.Base, k.Machine.State.Hub, k.Moved)
	}
	if n := said.count("门户换了地址：" + after + "（原来是 " + before + "）"); n != 1 {
		t.Fatalf("换地址应当在日志里说一次，说了 %d 次", n)
	}
	// Asked again there is nothing left to do, and nothing more is said.
	if _, stop := k.Consult(context.Background(), time.Now(), true); stop || said.count("门户换了地址") != 1 {
		t.Fatal("跟过去之后再问一次，不应再说换地址，也不应结束")
	}

	// From then on its requests are made for the new address: the old one
	// can be taken off the list.
	r.moved(after)
	fresh := mustOpen(t, m.Dir)
	if v := r.seen(fresh); v.Hub != after || v.Device.ID != m.State.Device.ID {
		t.Fatalf("跟过去之后应当用新地址签名：%+v", v)
	}
	if v := r.seen(k.Machine); v.Device.ID != m.State.Device.ID {
		t.Fatalf("没有重启的进程也应当用新地址签名：%+v", v)
	}
}

// What a hub says about having moved is not taken on its word. The computer
// has to be known at the new address, by the same key, and the hub there has
// to call that address its own; otherwise it stays where it is and asks
// again later.
func TestComputerStaysWhenTheNewAddressIsNotItsHub(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	before := r.base

	var answer atomic.Value // what the place the hub points at says of a device
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		asked.Add(1)
		f, _ := answer.Load().(func(http.ResponseWriter))
		f(w)
	}))
	defer other.Close()
	say := func(v map[string]any) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { json.NewEncoder(w).Encode(v) }
	}
	device := map[string]any{"id": m.State.Device.ID, "name": "mini"}
	r.moved(other.URL, before)
	k := agent.NewKeeper(m, true, filepath.Join(r.root, "whale"), false)
	said := overhear(t)
	for name, f := range map[string]func(http.ResponseWriter){
		"不认识这台电脑":  func(w http.ResponseWriter) { w.WriteHeader(404) },
		"说的是另一台设备": say(map[string]any{"device": map[string]any{"id": "d_someoneelse", "name": "mini"}, "account": "alice", "hub": other.URL}),
		"说自己在别的地址": say(map[string]any{"device": device, "account": "alice", "hub": "http://localhost:9"}),
		"没说自己的地址":  say(map[string]any{"device": device, "account": "alice"}),
	} {
		answer.Store(f)
		n := asked.Load()
		if vouched, stop := k.Consult(context.Background(), time.Now(), true); !vouched || stop {
			t.Fatalf("%s：原来的门户还认这台电脑，应当照常继续", name)
		}
		if asked.Load() == n {
			t.Fatalf("%s：应当到门户说的新地址去核对", name)
		}
		if now, e := agent.ReadState(m.Dir); e != nil || now.Hub != before || k.Machine.Hub.Base != before || said.count("门户换了地址") != 0 {
			t.Fatalf("%s：不应跟过去：%v %+v", name, e, now)
		}
	}
	// A hub on the internet does not move to plain http on this computer,
	// whatever answers there.
	answer.Store(say(map[string]any{"device": device, "account": "alice", "hub": other.URL}))
	remote := *m
	remote.Hub = &agent.Portal{Base: "https://hub.example", Client: m.Hub.Client}
	if n := asked.Load(); remote.Reaches(context.Background(), other.URL) || asked.Load() != n {
		t.Fatal("https 的门户不应把电脑引到本机的明文地址，也不应到那里去问")
	}
	// The place answering for this computer, under that address, is the hub.
	answer.Store(say(map[string]any{"device": device, "account": "alice", "hub": other.URL}))
	if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
		t.Fatal("跟过去不应结束进程")
	}
	if now, e := agent.ReadState(m.Dir); e != nil || now.Hub != other.URL || k.Machine.Hub.Base != other.URL {
		t.Fatalf("新地址认这台电脑时应当跟过去：%v %+v", e, now)
	}
}

// under is the address of a service's link under another of the hub's
// addresses.
func under(origin, address string) string {
	return "ws://" + strings.TrimPrefix(origin, "http://") + address[strings.LastIndex(address, "/t/"):]
}

// A computer is told the addresses of its services under the address it
// knows the hub by. One that logged in before the hub moved asks at the old
// address, and a program from before the move hands Orca nothing that is not
// under it: it is answered with those. Asked at the new address the hub
// gives the new ones. Both lead to the service for as long as the old
// address is listed.
func TestServiceAddressesAreUnderTheAddressAskedAt(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, s := r.linked(r.newKey(alice), "mini")
	before, after := r.base, r.elsewhere()
	if s.Address != under(before, s.Address) {
		t.Fatalf("搬家之前的地址应当在门户自己的地址下面：%s", s.Address)
	}

	r.moved(after, before)
	r.ready(m, "orca")
	there := *m
	there.Hub = &agent.Portal{Base: after, Client: m.Hub.Client}
	ctx := context.Background()
	address := s.Address
	for i, c := range []struct {
		who          *agent.Machine
		asked, apart string
	}{{m, before, after}, {&there, after, before}} {
		mine, other := under(c.asked, address), under(c.apart, address)
		v := r.seen(c.who)
		if v.Hub != after || len(v.Device.Services) != 1 || v.Device.Services[0].Address != mine || !orca.OwnAddress(c.asked, mine) || orca.OwnAddress(c.asked, other) {
			t.Fatalf("在 %s 上问，服务的地址应当在这个地址下面，门户现在的地址照样说：%+v", c.asked, v)
		}
		// Every answer that carries the address says the same.
		for path, ask := range map[string]any{
			"/api/v1/device/devices":      nil,
			"/api/v1/device/resolve":      map[string]any{"service": s.ID},
			"/api/v1/device/service/edit": map[string]any{"service": s.ID, "paused": false},
			"/api/v1/device/rename":       map[string]any{"name": []string{"mini-a", "mini-b"}[i]},
		} {
			var told map[string]any
			must(t, c.who.Call(ctx, path, ask, &told))
			if text := jsonText(told); !strings.Contains(text, mine) || strings.Contains(text, other) {
				t.Fatalf("在 %s 上问 %s，地址应当在这个地址下面：%s", c.asked, path, text)
			}
		}
		// And it is an address that works.
		conn, br, status := r.open(mine, "/pair")
		if status != "HTTP/1.1 101 Switching Protocols" {
			t.Fatalf("%s 应当连得上服务：%q", c.asked, status)
		}
		expectEcho(t, conn, br, "", "early")
		expectEcho(t, conn, br, "ping", "ping")
		conn.Close()
	}
	// The owner in the browser, who is at the new address, sees the new one.
	r.base = after
	r.signIn(alice, 2001, "alice", "")
	if got, code := r.serviceOf(alice, s.ID); code != 200 || got.Address != under(after, address) {
		t.Fatalf("控制台里显示的应当是新地址下面的：%d %+v", code, got)
	}
	// A new address for the service is told the same way.
	var fresh agent.ServiceSeen
	must(t, m.Call(ctx, "/api/v1/device/service/address", map[string]any{"service": s.ID}, &fresh))
	if fresh.Address == address || fresh.Address != under(before, fresh.Address) || !orca.OwnAddress(before, fresh.Address) {
		t.Fatalf("在老地址上换的新地址也应当在老地址下面：%+v", fresh)
	}
	if v := r.seen(&there); v.Device.Services[0].Address != under(after, fresh.Address) {
		t.Fatalf("同一个新地址，在新地址上问应当在新地址下面：%+v", v.Device.Services[0])
	}
}

// A program from before the move signs in at the old address from start to
// finish; the person approves it in a browser that the old address sent to
// the new one. Told the new address afterwards, the same enrolment goes
// there instead of being refused as another hub's.
func TestSigningInAtTheFormerAddress(t *testing.T) {
	r := hubStage(t, nil)
	before, after := r.base, r.elsewhere()
	r.moved(after, before)
	r.base = after // where the browser is from now on
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	var opened atomic.Value
	agent.Browse = func(link string) bool {
		opened.Store(link)
		go r.approve(alice, true, nil)(link)
		return true
	}
	if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: before, Foreground: true, Say: d.say}); e != nil {
		t.Fatal("在老地址上登录：", e)
	}
	if link, _ := opened.Load().(string); !strings.HasPrefix(link, before+"/link?code=") {
		t.Fatalf("程序打开的应当是它登录的那个地址：%s", link)
	}
	dir, e := platform.StateDir()
	must(t, e)
	if m := mustOpen(t, dir); m.State.Hub != before || m.State.Account != "alice" {
		t.Fatalf("登录之后记下的应当是老地址：%+v", m.State)
	}
	id := mustOpen(t, dir).State.Device.ID

	// Another hub is still another hub, also one that claims this computer:
	// only the hub it belongs to can say that it has moved.
	claims := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"device": map[string]any{"id": id, "name": "mini"}, "account": "alice", "hub": "http://" + q.Host})
	}))
	defer claims.Close()
	for _, other := range []string{"http://localhost:9", claims.URL} {
		if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: other, Foreground: true, Say: d.say}); e == nil || !strings.Contains(e.Error(), "已经登记在 "+before) {
			t.Fatalf("别的门户 %s 应当被拒绝：%v", other, e)
		}
		if m := mustOpen(t, dir); m.State.Hub != before {
			t.Fatalf("被拒绝之后不应改动：%s", m.State.Hub)
		}
	}
	// The hub's new address is the same hub.
	if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: after, Foreground: true, Say: d.say}); e != nil {
		t.Fatal("用新地址再登录一次：", e)
	}
	if m := mustOpen(t, dir); m.State.Hub != after || m.State.Device.ID != id {
		t.Fatalf("应当是同一台设备，换到了新地址：%+v", m.State)
	}
	// So it is once the old address is gone for good, which a computer that
	// was away all the while comes back to: the hub no longer takes what is
	// signed for that address, or nothing answers there at all. Named the
	// new address by its owner, the computer is found there and goes on.
	back := func(to string) {
		t.Helper()
		must(t, agent.Amend(dir, func(s *agent.LocalState) (bool, error) {
			s.Hub = to
			return true, nil
		}))
	}
	r.moved(after)
	for _, gone := range []string{before, "http://localhost:9"} {
		back(gone)
		if _, e := mustOpen(t, dir).Status(context.Background()); e == nil {
			t.Fatalf("%s 上不应再有回答", gone)
		}
		// Not to any address that claims it: it has to be known there by its key.
		if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: "http://localhost:10", Foreground: true, Say: d.say}); e == nil || !strings.Contains(e.Error(), "已经登记在 "+gone) {
			t.Fatalf("老地址 %s 没了之后，没有这台电脑的地方仍应被拒绝：%v", gone, e)
		}
		if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: after, Foreground: true, Say: d.say}); e != nil {
			t.Fatalf("老地址 %s 没了之后用新地址登录：%v", gone, e)
		}
		if m := mustOpen(t, dir); m.State.Hub != after || m.State.Device.ID != id {
			t.Fatalf("老地址 %s 没了之后应当接回同一台设备：%+v", gone, m.State)
		}
	}
	if n := len(r.devicesOf(alice)); n != 1 {
		t.Fatalf("账号里应当还是一台设备，有 %d 台", n)
	}
	// A hub that answers, and turns the computer away for a reason of its
	// own, has not gone anywhere: no other address takes its place.
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id+"/key", nil, nil); code != 204 {
		t.Fatalf("在控制台里让这台电脑退出登录返回 %d", code)
	}
	if _, e := mustOpen(t, dir).Status(context.Background()); agent.ReasonOf(e) != "device_revoked" {
		t.Fatalf("门户应当说这台电脑的密钥已经作废：%v", e)
	}
	if _, e := agent.Login(context.Background(), agent.LoginOptions{Hub: claims.URL, Foreground: true, Say: d.say}); e == nil || !strings.Contains(e.Error(), "已经登记在 "+after) {
		t.Fatalf("门户还在、只是不认这把密钥时，别的地址应当被拒绝：%v", e)
	}
}

// Signing in with GitHub works on either side of the day the OAuth App is
// given the hub's new address. The App names one address and GitHub refuses
// a request that names another, so a hub that lists addresses it had before
// names none: the person lands on whichever the App names, and is sent on
// from the old one.
func TestSigningInWhileTheHubMoves(t *testing.T) {
	r := hubStage(t, nil)
	before, after := r.base, r.elsewhere()
	// Who a browser is at the hub's address of the moment.
	is := func(b *http.Client, login string) {
		t.Helper()
		var me struct {
			Login string `json:"login"`
			Hub   string `json:"hub"`
		}
		if code := r.do(b, "GET", "/api/v1/me", nil, &me); code != 200 || me.Login != login || me.Hub != r.base {
			t.Fatalf("应当以 %s 的身份登录在 %s：%d %+v", login, r.base, code, me)
		}
	}
	// A hub that has not moved names its own address; sent checks that.
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	is(alice, "alice")

	r.moved(after, before)
	r.base = after
	// The App still names the old address, where GitHub sends people.
	bob := browser()
	if to := r.signIn(bob, 2002, "bob", "/admin"); to != "/admin" {
		t.Fatalf("经老地址回来之后应当去原来要去的页面：%s", to)
	}
	is(bob, "bob")
	// The session is the new address's alone: the old one has none to give.
	r.base = before
	if code := r.do(bob, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("老地址上不应有登录状态：%d", code)
	}
	r.base = after
	// Somebody else's browser cannot finish it: the state lives in a cookie of the one that began.
	state := r.sent(bob, "")
	res, e := browser().Get(after + "/auth/github/callback?code=" + url.QueryEscape("2009:mallory") + "&state=" + url.QueryEscape(state))
	must(t, e)
	res.Body.Close()
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != "/?login=failed" {
		t.Fatalf("别的浏览器拿着同一个 state 不应登录成功：%d %s", res.StatusCode, to)
	}

	// Its owner gives the App the new address: people come straight back to it.
	r.app = after + "/auth/github/callback"
	carol := browser()
	r.signIn(carol, 2003, "carol", "")
	is(carol, "carol")

	// A sign-in is finished the way it was begun, whatever hub.yaml says by
	// then: begun without a way back, the code is traded without one.
	dave := browser()
	state = r.sent(dave, "")
	r.reconfigure(func(c *hub.Config) { c.Aliases = nil })
	if to := r.returned(dave, state, 2004, "dave"); to != "/app" {
		t.Fatalf("改配置之前开始的登录应当照样完成：%s", to)
	}
	is(dave, "dave")
	// With the old address gone from hub.yaml the hub names its own again.
	erin := browser()
	r.signIn(erin, 2005, "erin", "")
	is(erin, "erin")
	// And the other way round: begun with a way back, finished with it.
	frank := browser()
	state = r.sent(frank, "")
	r.reconfigure(func(c *hub.Config) { c.Aliases = []string{before} })
	if to := r.returned(frank, state, 2006, "frank"); to != "/app" {
		t.Fatalf("改配置之前开始的登录应当照样完成：%s", to)
	}
	is(frank, "frank")
}
