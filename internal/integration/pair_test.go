package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/hub"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
)

// pairLink is an access link as Orca makes them: longer than anything
// platform.Plain lets through whole.
var pairLink = "orca://pair?code=" + strings.Repeat("eyJ2IjoyLCJlbmRwb2ludCI6", 20) + "_-9"

// envelope is what orca pair --json prints about this offer.
func envelope(offer map[string]any) string {
	raw, _ := json.MarshalIndent(map[string]any{"id": "local", "ok": true, "result": offer, "_meta": map[string]any{"runtimeId": "r"}}, "", "  ")
	return string(raw) + "\n"
}

// orcaStub puts a pretend Orca command line on the desk, which makes a link.
// It writes down what it was called with; called returns that, once.
func (d *desk) orcaStub() (called func() string) {
	d.t.Helper()
	return d.orcaSays(envelope(map[string]any{"available": true, "scope": "runtime", "pairingUrl": pairLink}), 0)
}

// orcaSays is an orcaStub that prints this and ends with that status.
func (d *desk) orcaSays(what string, status int) (called func() string) {
	d.t.Helper()
	bin, seen := filepath.Join(d.home, named("orca")), filepath.Join(d.home, "orca.args")
	must(d.t, os.WriteFile(bin, []byte(standIn(act{Record: seen, Say: what, Code: status})), 0755))
	d.t.Setenv("WHALE_ORCA", bin)
	return func() string {
		raw, _ := os.ReadFile(seen)
		os.Remove(seen)
		return string(raw)
	}
}

// Pairing asks about a computer that offers Orca and changes nothing on it: a
// service that was stopped, or left to the person, is not started behind
// their back, and nobody is signed in by it.
func TestPairLeavesTheServiceAsItIs(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	ctx := context.Background()
	d := sit(t, "mini")
	wait := agent.ReachWait
	t.Cleanup(func() { agent.ReachWait = wait })
	agent.ReachWait = 200 * time.Millisecond
	called := d.orcaStub()
	t.Setenv("WHALE_HUB", r.base)
	dir, _ := platform.StateDir()
	orcaAddr := r.echo.Addr().String()
	address := func() string {
		t.Helper()
		s := agent.Survey(ctx, dir)
		if len(s.Services) != 1 {
			t.Fatalf("应当恰好有一个服务：%+v", s.Services)
		}
		return s.Services[0].Address
	}

	// Not signed in: that is said, with what to do about it, and nothing is
	// started: no sign-in, no service, no link.
	d.agree = r.approve(alice, true, nil)
	code, out, said := typed(t, "pair")
	if code != exit.SignedOut || !strings.Contains(said, "whale login") || !strings.Contains(said, "whale up orca") || len(d.seen) != 0 || d.live || d.ran("launchctl bootstrap") != 0 || called() != "" || platform.Exists(dir) {
		t.Fatalf("没有登录时 whale pair 应当说明怎么做，什么都不动：%d %q %q %v", code, out, said, d.calls)
	}
	// Signed in, and Orca is not offered yet: the same.
	if code, out, said = typed(t, "login"); code != 0 || said != "" || len(d.seen) != 1 || !d.live || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("whale login 应当登录并装好后台服务：%d %q %q %v", code, out, said, d.calls)
	}
	if code, _, said = typed(t, "pair"); code != exit.Failed || !strings.Contains(said, "还没有接出 Orca") || !strings.Contains(said, "whale service add orca") || called() != "" || len(r.roster(alice)[0].Services) != 0 {
		t.Fatalf("没有接出 Orca 时 whale pair 应当说明怎么做：%d %q", code, said)
	}
	// One command does both, and pairing hands Orca the address it was given.
	if code, out, said = typed(t, "up", "orca", orcaAddr); code != 0 || said != "" || len(d.seen) != 1 || !d.live || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("whale up orca：%d %q %q", code, out, said)
	}
	first := address()
	if code, out, said = typed(t, "pair"); code != 0 || said != "" {
		t.Fatalf("whale pair：%d %q %q", code, out, said)
	}
	if got := called(); got != "pair\n--address\n"+first+"\n--json\n" || !orca.OwnAddress(r.base, first) {
		t.Fatalf("交给 Orca 的应当是这台电脑的地址：%q", got)
	}

	// Stopped with down, the other name of stop: pairing does not start it
	// again. It says that the computer cannot be reached, and still has Orca
	// make the link.
	if code, out, said = typed(t, "down"); code != 0 || d.live {
		t.Fatalf("停止后台服务：%d %q %q", code, out, said)
	}
	code, out, said = typed(t, "pair", "--mobile")
	if code != 0 || said != "" || d.live || d.ran("launchctl bootstrap") != 1 || len(d.seen) != 1 {
		t.Fatalf("已经停掉的后台服务不应被 whale pair 重新装上：%d %q %q %v", code, out, said, d.calls)
	}
	if !strings.Contains(out, "后台服务没有在运行") || !strings.Contains(out, "whale start") {
		t.Fatalf("后台服务没在运行时应当明确提示：%q", out)
	}
	if got := called(); got != "pair\n--mobile\n--address\n"+first+"\n--json\n" {
		t.Fatalf("链接仍应照常生成：%q", got)
	}
	if _, out, _ = typed(t, "status"); !strings.Contains(out, "后台服务已经停掉") || !strings.Contains(out, "已经停掉，不会自动启动") {
		t.Fatalf("状态里应当说明后台服务是停掉的：%q", out)
	}
	// up is the person asking for the service: it comes back, and the earlier
	// decision is forgotten. So does start.
	if code, out, said = typed(t, "up"); code != 0 || !d.live || d.ran("launchctl bootstrap") != 2 || agent.Parked(dir) != "" {
		t.Fatalf("whale up 应当重新装上后台服务：%d %q %q", code, out, said)
	}
	if _, out, _ = typed(t, "status"); strings.Contains(out, "停掉") {
		t.Fatalf("恢复之后不应再说它被停掉：%q", out)
	}
	if code, _, _ = typed(t, "stop"); code != 0 || d.live || agent.Parked(dir) != agent.ParkedStopped {
		t.Fatal("停止后台服务")
	}
	if code, out, said = typed(t, "start"); code != 0 || said != "" || !d.live || d.ran("launchctl bootstrap") != 3 || agent.Parked(dir) != "" {
		t.Fatalf("whale start 应当重新装上后台服务：%d %q %q", code, out, said)
	}

	// --no-service does not install a service. It does not take away one that
	// is there either, and says so instead of leaving the person guessing.
	if code, out, said = typed(t, "up", "--no-service"); code != 0 || !d.live || !strings.Contains(out, "--no-service 不会把它卸掉") || !strings.Contains(out, "whale stop") {
		t.Fatalf("后台服务已经装着时 --no-service 应当说明：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "up"); code != 0 || !d.live || d.ran("launchctl bootstrap") != 3 || agent.Parked(dir) != "" {
		t.Fatalf("whale up：%d %q %q", code, out, said)
	}

	// The service is gone without this program having been asked: switched off
	// in the system, or taken out by hand. Pairing reads what there is and
	// installs nothing, also where nothing was decided.
	b, e := platform.NewBackground()
	must(t, e)
	d.live = false
	must(t, os.Remove(b.Plist()))
	code, out, said = typed(t, "pair")
	if code != 0 || said != "" || d.live || platform.Exists(b.Plist()) || d.ran("launchctl bootstrap") != 3 || !strings.Contains(out, "后台服务没有在运行") || called() != "pair\n--address\n"+first+"\n--json\n" {
		t.Fatalf("已登录的电脑，whale pair 只应读取状态：%d %q %q", code, out, said)
	}

	// Left to the person with --no-service: pairing leaves it at that as well.
	if code, _, _ = typed(t, "stop"); code != 0 || d.live {
		t.Fatal("停止后台服务")
	}
	if code, out, said = typed(t, "up", "--no-service"); code != 0 || d.live || agent.Parked(dir) != agent.ParkedManual {
		t.Fatalf("whale up --no-service：%d %q %q", code, out, said)
	}
	code, out, said = typed(t, "pair")
	if code != 0 || said != "" || d.live || d.ran("launchctl bootstrap") != 3 || !strings.Contains(out, "whale daemon") || called() != "pair\n--address\n"+first+"\n--json\n" {
		t.Fatalf("自己运行后台服务的电脑，whale pair 不应替它装服务：%d %q %q", code, out, said)
	}

	// No link is made that leads nowhere: Orca is not running, the service is
	// paused, or it is not reached by an address at all.
	gone := listener(t)
	gone.Close()
	for _, c := range []struct {
		change, undo []string
		want         string
	}{
		{[]string{"service", "update", "orca", "--target", gone.Addr().String()}, []string{"service", "update", "orca", "--target", orcaAddr}, "Orca 没有在这台电脑上运行"},
		{[]string{"service", "disable", "orca"}, []string{"service", "enable", "orca"}, "已暂停"},
		{[]string{"service", "update", "orca", "--mode", "private"}, []string{"service", "update", "orca", "--mode", "link"}, "--mode link"},
	} {
		if code, out, said = typed(t, c.change...); code != 0 || said != "" {
			t.Fatalf("%v：%d %q %q", c.change, code, out, said)
		}
		if code, _, said = typed(t, "pair"); code != exit.Failed || !strings.Contains(said, c.want) || called() != "" {
			t.Fatalf("%v 之后 whale pair 应当说明 %q 而不生成链接：%d %q", c.change, c.want, code, said)
		}
		if code, out, said = typed(t, c.undo...); code != 0 || said != "" {
			t.Fatalf("%v：%d %q %q", c.undo, code, out, said)
		}
	}
	first = address()

	// Removed in the panel: that is said. Signing in is for the person to ask
	// for, and what was decided about the service still holds.
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+mustOpen(t, dir).State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	code, _, said = typed(t, "pair")
	if code != exit.Failed || !strings.Contains(said, "whale login") || len(d.seen) != 1 || d.live || d.ran("launchctl bootstrap") != 3 || agent.Parked(dir) != agent.ParkedManual || called() != "" {
		t.Fatalf("被移除后 whale pair 应当说明，并且什么都不动：%d %q %v", code, said, d.calls)
	}
	if code, out, said = typed(t, "up", "orca", orcaAddr, "--no-service"); code != 0 || said != "" || len(d.seen) != 2 || d.live || d.ran("launchctl bootstrap") != 3 || agent.Parked(dir) != agent.ParkedManual {
		t.Fatalf("whale up orca 应当重新登录并重新接出：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "pair"); code != 0 || said != "" {
		t.Fatalf("whale pair：%d %q %q", code, out, said)
	}
	if got, now := called(), address(); now == first || got != "pair\n--address\n"+now+"\n--json\n" {
		t.Fatalf("重新登录后交给 Orca 的应当是新的地址：%q", got)
	}
}

// The address the hub answers with becomes an argument of another program.
// It is passed on only when it is what this computer's hub hands out.
func TestPairChecksTheAddress(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	called := d.orcaStub()

	// From here on the computer asks a hub that answers whatever it likes.
	var mu sync.Mutex
	answer := ""
	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"account": "alice", "device": map[string]any{"id": m.State.Device.ID, "name": "mini", "online": true, "services": []any{
			map[string]any{"id": m.State.Services[0].ID, "name": "orca", "proto": "ws", "mode": "link", "state": "ready", "online": true, "address": answer}}}})
	}))
	t.Cleanup(odd.Close)
	moved, e := agent.ReadState(dir)
	must(t, e)
	moved.Hub = odd.URL
	must(t, moved.Save(dir))
	host, link := strings.TrimPrefix(odd.URL, "http://"), strings.Repeat("a", hub.LinkLength)
	good := "ws://" + host + "/t/" + link
	for _, bad := range []string{
		"--help",
		"-x",
		"wss://elsewhere.example/t/" + link,
		"ws://" + host + ".elsewhere.example/t/" + link,
		"wss://" + host + "/t/" + link,
		"ws://someone@" + host + "/t/" + link,
		good + "/more",
		good + "?x=1",
		good + "#x",
		good + "\n--mobile",
		good + " --mobile",
		" " + good,
		"ws://" + host + "/t/short",
		"ws://" + host + "/t/" + strings.ToUpper(link),
		"ws://" + host + "/x/" + link,
		"ws://" + host + "/t/",
		"\x1b[2J" + good,
	} {
		mu.Lock()
		answer = bad
		mu.Unlock()
		code, out, said := typed(t, "pair")
		if code != 1 || !strings.Contains(said, "没有交给 Orca") || called() != "" || strings.ContainsAny(strings.TrimSuffix(said, "\n"), "\n\x1b") {
			t.Fatalf("不是本门户的地址 %q 不应交给 Orca：%d %q %q", bad, code, out, said)
		}
	}
	mu.Lock()
	answer = good
	mu.Unlock()
	if code, out, said := typed(t, "pair", "--mobile"); code != 0 || said != "" || called() != "pair\n--mobile\n--address\n"+good+"\n--json\n" {
		t.Fatalf("本门户的地址应当交给 Orca：%d %q %q", code, out, said)
	}

	// A hub reached over TLS hands out wss addresses, and only those.
	for address, want := range map[string]bool{
		"wss://bridge.example/t/" + link:         true,
		"ws://bridge.example/t/" + link:          false,
		"wss://bridge.example:8443/t/" + link:    false,
		"wss://bridge.example.evil/t/" + link:    false,
		"wss://bridge.example/t/" + link + "0":   false,
		"wss://bridge.example/t/" + link[1:]:     false,
		"https://bridge.example/t/" + link:       false,
		"wss://bridge.example/t/" + link + "/..": false,
		"":                                       false,
	} {
		if orca.OwnAddress("https://bridge.example", address) != want {
			t.Fatalf("%q 是否算本门户的地址应当是 %v", address, want)
		}
	}
	if orca.OwnAddress("ftp://bridge.example", "wss://bridge.example/t/"+link) || orca.OwnAddress("", "ws:///t/"+link) {
		t.Fatal("门户地址本身不对时什么都不应放行")
	}
}

// The hub has moved, and the service of this computer has not gone after it
// yet: whale pair goes by what the hub says where it is now, once the
// computer is found there, and hands Orca the address under the new one. It
// only asks, so whale.yaml still names the address the computer logged in
// at. A place the hub points to that does not know the computer changes
// nothing: Orca is handed the address under the old one, as before the move.
func TestPairWhileTheHubMoves(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	called := d.orcaStub()
	before, after := r.base, r.elsewhere()
	address := r.seen(m).Device.Services[0].Address
	if !orca.OwnAddress(before, address) {
		t.Fatalf("搬家之前的地址：%s", address)
	}
	knows := func() string {
		t.Helper()
		s, e := agent.ReadState(dir)
		must(t, e)
		return s.Hub
	}

	r.moved(after, before)
	if code, out, said := typed(t, "pair"); code != 0 || said != "" || called() != "pair\n--address\n"+under(after, address)+"\n--json\n" {
		t.Fatalf("门户搬家之后 whale pair 应当照常，交给 Orca 的是新地址下面的：%d %q %q", code, out, said)
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, under(after, address)) || strings.Contains(out, under(before, address)) {
		t.Fatalf("whale status 显示的也应当是新地址下面的：%q", out)
	}
	if knows() != before {
		t.Fatalf("whale pair 和 whale status 只是问一问，不应改动本机记着的门户地址：%s", knows())
	}

	var asked atomic.Int32
	nowhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(404)
	}))
	t.Cleanup(nowhere.Close)
	r.moved(nowhere.URL, before)
	if code, out, said := typed(t, "pair", "--mobile"); code != 0 || said != "" || called() != "pair\n--mobile\n--address\n"+address+"\n--json\n" || asked.Load() == 0 {
		t.Fatalf("门户说的新地址不认这台电脑时，照原来的地址办：%d %q %q（去核对了 %d 次）", code, out, said, asked.Load())
	}
	if knows() != before {
		t.Fatalf("本机记着的门户地址不应改动：%s", knows())
	}
}

// An option whale pair does not have is not guessed at. The person is told
// where options for orca go, and what is written there is passed on as it is.
func TestPairSaysWhereOrcaOptionsGo(t *testing.T) {
	r := hubStage(t, nil)
	d, _, _ := enrolDesk(t, r, "mini")
	called := d.orcaStub()
	code, out, said := typed(t, "pair", "--rotate")
	if code != exit.Usage || out != "" || !strings.Contains(said, "选项不对") || !strings.Contains(said, "要传给 orca 的选项请写在 -- 之后：whale pair -- --rotate\n") || called() != "" {
		t.Fatalf("不认识的选项应当提示写在 -- 之后：%d %q %q", code, out, said)
	}
	if code, _, said = typed(t, "pair", "--mobile", "--rotate", "x"); code != exit.Usage || !strings.Contains(said, "whale pair --mobile -- --rotate x\n") {
		t.Fatalf("提示里 whale 自己的选项应当留在前面：%d %q", code, said)
	}
	// Written after --, it reaches orca untouched.
	code, _, said = typed(t, "pair", "--mobile", "--", "--rotate", "x")
	if got := called(); code != 0 || said != "" || !strings.HasPrefix(got, "pair\n--mobile\n") || !strings.HasSuffix(got, "\n--json\n--rotate\nx\n") {
		t.Fatalf("写在 -- 之后的选项应当原样交给 orca：%d %q %q", code, said, got)
	}
	// Asking for help is still that.
	if code, out, said = typed(t, "pair", "-h"); code != 0 || said != "" || !strings.Contains(out, "mobile") {
		t.Fatalf("whale pair -h：%d %q %q", code, out, said)
	}
}

// pairDesk is a computer that offers Orca, and the address it has for it.
func pairDesk(t *testing.T) (d *desk, address string) {
	t.Helper()
	d, dir, _ := enrolDesk(t, hubStage(t, nil), "mini")
	s := agent.Survey(context.Background(), dir)
	if len(s.Services) != 1 || s.Services[0].Address == "" {
		t.Fatalf("应当恰好有一个带地址的服务：%+v", s.Services)
	}
	return d, s.Services[0].Address
}

// Orca also names a page to open in a browser. That page lies where the hub
// answers WebSocket connections only, so the person never gets to see it. The
// link that works is on a line of its own, whole.
func TestPairShowsTheLinkThatWorks(t *testing.T) {
	d, address := pairDesk(t)
	page := "http" + strings.TrimPrefix(address, "ws") + "/web-index.html#pairing=orca%3A%2F%2Fpair"
	called := d.orcaSays(envelope(map[string]any{"available": true, "scope": "runtime", "pairingUrl": pairLink, "endpoint": address, "deviceId": "d1", "webClientUrl": page, "connectionMode": nil, "qr": nil}), 0)
	code, out, said := typed(t, "pair")
	if code != 0 || said != "" || called() != "pair\n--address\n"+address+"\n--json\n" {
		t.Fatalf("whale pair：%d %q %q", code, out, said)
	}
	if !strings.Contains(out, "\n"+pairLink+"\n") || !strings.Contains(out, "Settings → Remote Orca Servers → Add Server") || !strings.Contains(out, "粘贴") {
		t.Fatalf("应当说明把链接粘贴到哪里，链接独占一行、一个字不少：%q", out)
	}
	if strings.Contains(out, "web-index") || strings.Contains(out, "http") || strings.Contains(out, "浏览器") || strings.Contains(out, "{") || strings.Contains(out, "二维码") {
		t.Fatalf("不应出现浏览器链接或 Orca 的原始输出：%q", out)
	}
	if strings.Count(out, "等同于密码") != 1 || strings.Count(out, "安装鲸桥") != 1 || strings.Count(out, "\n"+pairLink) != 1 {
		t.Fatalf("同一件事不应说两遍：%q", out)
	}

	// The fields without the envelope around them are understood as well, and
	// so is an answer that something was said before. Terminal commands in the
	// link are not passed on.
	raw, _ := json.Marshal(map[string]any{"pairingUrl": "\x1b[2J" + pairLink + "\n", "webClientUrl": page, "qr": 7, "new": []int{1}})
	called = d.orcaSays("starting\n"+string(raw)+"\nbye\n", 0)
	if code, out, said = typed(t, "pair"); code != 0 || said != "" || called() == "" || !strings.Contains(out, "[2J"+pairLink+"\n") || strings.ContainsAny(out, "\x1b{") || strings.Contains(out, "web-index") {
		t.Fatalf("没有外层的回答也应当读得懂：%d %q %q", code, out, said)
	}
}

// A link that leads past WhaleBridge is not passed off as one that goes
// through it. The same address written another way is no reason to warn.
func TestPairWarnsWhenTheLinkLeadsElsewhere(t *testing.T) {
	d, address := pairDesk(t)
	offer := map[string]any{"available": true, "scope": "runtime", "pairingUrl": pairLink, "endpoint": "ws://192.168.1.20:6768\x1b[2J"}
	d.orcaSays(envelope(offer), 0)
	code, out, said := typed(t, "pair", "--", "--address", "192.168.1.20")
	if code != 0 || said != "" || !strings.Contains(out, pairLink) || !strings.Contains(out, "注意：这条链接指向别的地址") || !strings.Contains(out, "ws://192.168.1.20:6768[2J\n") || !strings.Contains(out, address+"\n") || strings.Contains(out, "\x1b") {
		t.Fatalf("链接指向别处时应当提醒，并写出两个地址：%d %q %q", code, out, said)
	}
	for _, same := range []any{address, strings.Replace(address, "ws://", "WS://", 1), nil} {
		offer["endpoint"] = same
		d.orcaSays(envelope(offer), 0)
		if code, out, said = typed(t, "pair"); code != 0 || said != "" || strings.Contains(out, "指向") {
			t.Fatalf("指向 %v 时不应提醒：%d %q %q", same, code, out, said)
		}
	}
}

// A phone scans. The QR code is drawn with colours, which have to arrive as
// they are; whatever else a terminal would act on does not.
func TestPairShowsTheQRCode(t *testing.T) {
	d, address := pairDesk(t)
	const drawn = "\x1b[47m\x1b[30m ▄▀█ \x1b[0m\n\x1b[47m\x1b[30m █▀▄ \x1b[0m"
	offer := map[string]any{"available": true, "scope": "mobile", "pairingUrl": pairLink, "endpoint": address, "webClientUrl": nil, "connectionMode": "local-only", "qr": drawn + "\n"}
	called := d.orcaSays(envelope(offer), 0)
	code, out, said := typed(t, "pair", "--mobile")
	if code != 0 || said != "" || called() != "pair\n--mobile\n--address\n"+address+"\n--json\n" {
		t.Fatalf("whale pair --mobile：%d %q %q", code, out, said)
	}
	if !strings.Contains(out, "\n"+drawn+"\n") || !strings.Contains(out, "\n"+pairLink+"\n") || !strings.Contains(out, "扫") || !strings.Contains(out, "Orca Mobile") || strings.Contains(out, "Remote Orca Servers") {
		t.Fatalf("应当有原样的二维码、怎么用和链接：%q", out)
	}

	offer["qr"] = "\x1b[2J\x1b]0;title\x07" + drawn + "\r\n"
	d.orcaSays(envelope(offer), 0)
	if _, out, _ = typed(t, "pair", "--mobile"); !strings.Contains(out, "[2J]0;title"+drawn+"\n") || strings.Contains(out, "\x1b[2J") || strings.ContainsAny(out, "\x07\r") {
		t.Fatalf("二维码里除了颜色不应有别的终端指令：%q", out)
	}
	// An Orca that cannot draw one still makes the link.
	offer["qr"] = nil
	d.orcaSays(envelope(offer), 0)
	if code, out, said = typed(t, "pair", "--mobile"); code != 0 || said != "" || strings.Contains(out, "二维码") || !strings.Contains(out, "粘贴配对码") || !strings.Contains(out, "\n"+pairLink+"\n") {
		t.Fatalf("没有二维码时应当只说粘贴：%d %q %q", code, out, said)
	}
}

// When Orca makes no link, the person reads what Orca says about it and not a
// guess of this program's.
func TestPairSaysWhyThereIsNoLink(t *testing.T) {
	d, _ := pairDesk(t)
	for _, c := range []struct {
		what   string
		status int
		want   string
	}{
		{envelope(map[string]any{"available": false, "reason": "network_exposure_failed", "guidance": "Could not listen on the network.\nRestart Orca \x1b[2Jand retry."}), 1, "它说的原因是：Could not listen on the network. Restart Orca [2Jand retry.\n"},
		{envelope(map[string]any{"available": false, "reason": "network_exposure_failed", "pairingUrl": pairLink}), 0, "它说的原因是：network_exposure_failed\n"},
		{`{"id":"local","ok":false,"error":{"code":"runtime_unavailable","message":"Could not reach Orca."}}`, 1, "它说的原因是：Could not reach Orca.\n"},
		{`{"ok":false,"error":{"code":"runtime_unavailable"},"_meta":{}}`, 1, "它说的原因是：runtime_unavailable\n"},
		{`{"ok":false,"error":"broken"}`, 1, "请确认 Orca 已经打开"},
		{`{"ok":true,"result":{}}`, 0, "请确认 Orca 已经打开"},
	} {
		called := d.orcaSays(c.what, c.status)
		code, out, said := typed(t, "pair")
		if code != exit.Failed || !strings.HasPrefix(said, "Orca 没有生成链接。") || !strings.Contains(said, c.want) || strings.Count(called(), "pair\n") != 1 {
			t.Fatalf("Orca 回答 %s 时应当说明 %q：%d %q", c.what, c.want, code, said)
		}
		if strings.Contains(out, "orca://") || strings.Contains(out, "{") || strings.ContainsAny(said, "\x1b{") {
			t.Fatalf("没有链接时不应显示链接或 Orca 的原始输出：%q %q", out, said)
		}
	}
	// A link Orca did make is not kept from the person, and neither is that
	// Orca ended badly.
	d.orcaSays(envelope(map[string]any{"available": true, "pairingUrl": pairLink}), 1)
	if code, out, said := typed(t, "pair"); code != exit.Failed || !strings.Contains(out, "\n"+pairLink+"\n") || !strings.Contains(said, "结束时报告了错误") {
		t.Fatalf("有链接但 Orca 以失败结束时两样都应当说：%d %q %q", code, out, said)
	}
}

// Without Orca's command line the person makes the link in Orca itself, where
// the browser link stands next to the one that works.
func TestPairWithoutOrcasCommandLine(t *testing.T) {
	_, address := pairDesk(t)
	t.Setenv("WHALE_ORCA", "")
	code, out, said := typed(t, "pair")
	if code != 0 || said != "" || !strings.Contains(out, "\n  "+address+"\n") {
		t.Fatalf("没有 Orca 的命令行时应当给出地址和界面里的步骤：%d %q %q", code, out, said)
	}
	for _, want := range []string{"Custom address", "Create link", "复制 Access link（访问链接）", "不要用 Browser link（浏览器链接）", "配对手机 → 添加自定义地址…", "重启之后要重新填"} {
		if !strings.Contains(out, want) {
			t.Fatalf("界面里的步骤应当说到 %q：%q", want, out)
		}
	}
}

// An Orca that does not know --json answers in its own words. They are passed
// on without the browser link, and Orca is not run a second time for it.
func TestPairWithAnOrcaThatHasNoJSON(t *testing.T) {
	d, address := pairDesk(t)
	page := "http" + strings.TrimPrefix(address, "ws") + "/web-index.html"
	head := "Paste this link in Orca: Settings → Remote Orca Servers → Add Server.\n" + pairLink + "\n"
	tail := "\nThe client will connect to " + address + ".\nTreat the link like a password: it grants access to this Orca.\n"
	for _, link := range []string{page, page + "#pairing=orca%3A%2F%2Fpair%3Fcode%3Dabc"} {
		called := d.orcaSays(head+"\nOr open it in a browser:\n"+link+"\n"+tail, 0)
		code, out, said := typed(t, "pair", "--", "--rotate")
		if got := called(); code != 0 || said != "" || got != "pair\n--address\n"+address+"\n--json\n--rotate\n" {
			t.Fatalf("Orca 只应运行一次：%d %q %q", code, said, got)
		}
		if !strings.Contains(out, head+tail) || strings.Contains(out, "web-index") || strings.Contains(out, "open it in a browser") {
			t.Fatalf("应当只去掉浏览器链接那一段，其余照旧：%q", out)
		}
		if !strings.Contains(out, "浏览器链接") || !strings.Contains(out, "请用 orca:// 开头的那一条") {
			t.Fatalf("应当说明浏览器链接用不了：%q", out)
		}
	}
	// What is not about a link gets nothing added to it.
	d.orcaSays("orca pair\n\nUsage: orca pair\n", 0)
	if code, out, said := typed(t, "pair", "--", "--help"); code != 0 || said != "" || !strings.HasSuffix(out, "\norca pair\n\nUsage: orca pair\n") {
		t.Fatalf("Orca 的帮助应当照样显示：%d %q %q", code, out, said)
	}
	// Nothing said is no link, whatever the exit status.
	for _, status := range []int{0, 1} {
		d.orcaSays("", status)
		if code, _, said := typed(t, "pair"); code != exit.Failed || !strings.Contains(said, "Orca 没有生成链接") {
			t.Fatalf("Orca 什么都没说时应当算失败：%d %q", code, said)
		}
	}
}

// Whoever asks for the machine's form gets it as Orca wrote it, and nothing
// of this program's in between.
func TestPairPassesOnTheJSONThatWasAskedFor(t *testing.T) {
	d, address := pairDesk(t)
	what := envelope(map[string]any{"available": true, "pairingUrl": pairLink, "endpoint": "ws://elsewhere", "webClientUrl": "https://elsewhere/web-index.html"})
	called := d.orcaSays(what, 0)
	code, out, said := typed(t, "pair", "--", "--rotate", "--json")
	if got := called(); code != 0 || out != what || said != "" || got != "pair\n--address\n"+address+"\n--rotate\n--json\n" {
		t.Fatalf("自己写了 --json 时应当原样得到 Orca 的输出：%d %q %q %q", code, out, said, got)
	}
	what = `{"ok":false,"error":{"code":"x","message":"y"}}`
	d.orcaSays(what, 1)
	if code, out, _ = typed(t, "pair", "--", "--json"); code != exit.Failed || out != what {
		t.Fatalf("失败时也应当原样给出，并以失败结束：%d %q", code, out)
	}
}
