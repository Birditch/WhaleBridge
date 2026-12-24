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
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/hub"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
)

// orcaStub puts a pretend Orca command line on the desk. It writes down what
// it was called with; called returns that, once.
func (d *desk) orcaStub() (called func() string) {
	d.t.Helper()
	bin, seen := filepath.Join(d.home, "orca"), filepath.Join(d.home, "orca.args")
	must(d.t, os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+platform.Quoted(seen)+"\n"), 0755))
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
	if got := called(); got != "pair\n--address\n"+first+"\n" || !orca.OwnAddress(r.base, first) {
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
	if got := called(); got != "pair\n--mobile\n--address\n"+first+"\n" {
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
	if code != 0 || said != "" || d.live || platform.Exists(b.Plist()) || d.ran("launchctl bootstrap") != 3 || !strings.Contains(out, "后台服务没有在运行") || called() != "pair\n--address\n"+first+"\n" {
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
	if code != 0 || said != "" || d.live || d.ran("launchctl bootstrap") != 3 || !strings.Contains(out, "whale daemon") || called() != "pair\n--address\n"+first+"\n" {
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
	if got, now := called(), address(); now == first || got != "pair\n--address\n"+now+"\n" {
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
	if code, out, said := typed(t, "pair", "--mobile"); code != 0 || said != "" || called() != "pair\n--mobile\n--address\n"+good+"\n" {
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
	if got := called(); code != 0 || said != "" || !strings.HasPrefix(got, "pair\n--mobile\n") || !strings.Contains(got, "\n--rotate\nx\n") {
		t.Fatalf("写在 -- 之后的选项应当原样交给 orca：%d %q %q", code, said, got)
	}
	// Asking for help is still that.
	if code, out, said = typed(t, "pair", "-h"); code != 0 || said != "" || !strings.Contains(out, "mobile") {
		t.Fatalf("whale pair -h：%d %q %q", code, out, said)
	}
}
