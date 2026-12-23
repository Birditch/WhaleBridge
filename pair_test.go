package main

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
)

// orcaStub puts a pretend Orca command line on the desk. It writes down what
// it was called with; called returns that, once.
func (d *desk) orcaStub() (called func() string) {
	d.t.Helper()
	bin, seen := filepath.Join(d.home, "orca"), filepath.Join(d.home, "orca.args")
	must(d.t, os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+quoted(seen)+"\n"), 0755))
	d.t.Setenv("WHALE_ORCA", bin)
	return func() string {
		raw, _ := os.ReadFile(seen)
		os.Remove(seen)
		return string(raw)
	}
}

// Pairing asks about an enrolled computer and changes nothing on it: a
// service that was stopped, or left to the person, is not started behind
// their back. Only a computer that is not signed in gets the sign-in.
func TestPairLeavesTheServiceAsItIs(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	ctx := context.Background()
	d := sit(t, "mini")
	wait := reachWait
	t.Cleanup(func() { reachWait = wait })
	reachWait = 200 * time.Millisecond
	called := d.orcaStub()
	t.Setenv("WHALE_HUB", r.base)
	dir, _ := stateDir()
	address := func() string {
		m, e := openMachine(dir)
		must(t, e)
		return survey(ctx, dir, m).Address
	}

	// Not signed in: the sign-in comes up, as it does for up, and the service
	// is installed with it.
	d.agree = r.approve(alice, true, nil)
	code, out, said := typed(t, "pair")
	if code != 0 || said != "" || len(d.seen) != 1 || !d.live || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("没有登录时 whale pair 应当先登录并装好后台服务：%d %q %q %v", code, out, said, d.calls)
	}
	first := address()
	if got := called(); got != "pair\n--address\n"+first+"\n" || !ownAddress(r.base, first) {
		t.Fatalf("交给 Orca 的应当是这台电脑的地址：%q", got)
	}

	// Stopped with down: pairing does not start it again. It says that the
	// computer cannot be reached, and still has Orca make the link.
	if code, out, said = typed(t, "down"); code != 0 || d.live {
		t.Fatalf("停止后台服务：%d %q %q", code, out, said)
	}
	code, out, said = typed(t, "pair", "--mobile")
	if code != 0 || said != "" || d.live || d.ran("launchctl bootstrap") != 1 || len(d.seen) != 1 {
		t.Fatalf("已经停掉的后台服务不应被 whale pair 重新装上：%d %q %q %v", code, out, said, d.calls)
	}
	if !strings.Contains(out, "后台服务没有在运行") || !strings.Contains(out, "whale up") {
		t.Fatalf("后台服务没在运行时应当明确提示：%q", out)
	}
	if got := called(); got != "pair\n--mobile\n--address\n"+first+"\n" {
		t.Fatalf("链接仍应照常生成：%q", got)
	}
	if _, out, _ = typed(t, "status"); !strings.Contains(out, "已经用 whale down 停掉") {
		t.Fatalf("状态里应当说明是谁停的：%q", out)
	}
	// up is the person asking for the service: it comes back, and the earlier
	// decision is forgotten.
	if code, out, said = typed(t, "up"); code != 0 || !d.live || d.ran("launchctl bootstrap") != 2 || parked(dir) != "" {
		t.Fatalf("whale up 应当重新装上后台服务：%d %q %q", code, out, said)
	}
	if _, out, _ = typed(t, "status"); strings.Contains(out, "whale down") {
		t.Fatalf("恢复之后不应再说它被停掉：%q", out)
	}

	// --no-service does not install a service. It does not take away one that
	// is there either, and says so instead of leaving the person guessing.
	if code, out, said = typed(t, "up", "--no-service"); code != 0 || !d.live || !strings.Contains(out, "--no-service 不会把它卸掉") || !strings.Contains(out, "whale down") {
		t.Fatalf("后台服务已经装着时 --no-service 应当说明：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "up"); code != 0 || !d.live || d.ran("launchctl bootstrap") != 2 || parked(dir) != "" {
		t.Fatalf("whale up：%d %q %q", code, out, said)
	}

	// The service is gone without this program having been asked: switched off
	// in the system, or taken out by hand. Pairing reads what there is and
	// installs nothing, also where nothing was decided.
	b, e := newBackground()
	must(t, e)
	d.live = false
	must(t, os.Remove(b.plist()))
	code, out, said = typed(t, "pair")
	if code != 0 || said != "" || d.live || exists(b.plist()) || d.ran("launchctl bootstrap") != 2 || !strings.Contains(out, "后台服务没有在运行") || called() != "pair\n--address\n"+first+"\n" {
		t.Fatalf("已登记的电脑，whale pair 只应读取状态：%d %q %q", code, out, said)
	}

	// Left to the person with --no-service: pairing leaves it at that as well.
	if code, _, _ = typed(t, "down"); code != 0 || d.live {
		t.Fatal("停止后台服务")
	}
	if code, out, said = typed(t, "up", "--no-service"); code != 0 || d.live || parked(dir) != parkedManual {
		t.Fatalf("whale up --no-service：%d %q %q", code, out, said)
	}
	code, out, said = typed(t, "pair")
	if code != 0 || said != "" || d.live || d.ran("launchctl bootstrap") != 2 || !strings.Contains(out, "whale daemon") || called() != "pair\n--address\n"+first+"\n" {
		t.Fatalf("自己运行后台服务的电脑，whale pair 不应替它装服务：%d %q %q", code, out, said)
	}

	// Removed in the panel: the computer is no longer signed in, so the
	// sign-in comes up again. What was decided about the service still holds.
	m, e := openMachine(dir)
	must(t, e)
	if code := r.do(alice, "DELETE", "/api/v1/bridges/"+m.note.Bridge, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	code, out, said = typed(t, "pair")
	if code != 0 || said != "" || len(d.seen) != 2 || d.live || d.ran("launchctl bootstrap") != 2 || parked(dir) != parkedManual {
		t.Fatalf("被移除后 whale pair 应当重新登录，并且仍然不装服务：%d %q %q %v", code, out, said, d.calls)
	}
	if got, now := called(), address(); now == first || got != "pair\n--address\n"+now+"\n" {
		t.Fatalf("重新登记后交给 Orca 的应当是新的地址：%q", got)
	}
}

// The address the hub answers with becomes an argument of another program.
// It is passed on only when it is what this computer's hub hands out.
func TestPairChecksTheAddress(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	called := d.orcaStub()
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e := up(context.Background(), upOptions{hub: r.base, target: "127.0.0.1:9", foreground: true, say: d.say})
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	dir, _ := stateDir()
	m, e := openMachine(dir)
	must(t, e)

	// From here on the computer asks a hub that answers whatever it likes.
	var mu sync.Mutex
	answer := ""
	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"name": "mini", "state": "ready", "address": answer, "device": map[string]any{"online": true, "target": "reachable"}})
	}))
	t.Cleanup(odd.Close)
	note := m.note
	note.Hub = odd.URL
	text, _ := json.Marshal(note)
	must(t, writeFile(filepath.Join(dir, "join.json"), text, 0600))
	host, link := strings.TrimPrefix(odd.URL, "http://"), strings.Repeat("a", linkLength)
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
		if ownAddress("https://bridge.example", address) != want {
			t.Fatalf("%q 是否算本门户的地址应当是 %v", address, want)
		}
	}
	if ownAddress("ftp://bridge.example", "wss://bridge.example/t/"+link) || ownAddress("", "ws:///t/"+link) {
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
	if code != 1 || out != "" || !strings.Contains(said, "选项不对") || !strings.Contains(said, "要传给 orca 的选项请写在 -- 之后：whale pair -- --rotate\n") || called() != "" {
		t.Fatalf("不认识的选项应当提示写在 -- 之后：%d %q %q", code, out, said)
	}
	if code, _, said = typed(t, "pair", "--mobile", "--rotate", "x"); code != 1 || !strings.Contains(said, "whale pair --mobile -- --rotate x\n") {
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
