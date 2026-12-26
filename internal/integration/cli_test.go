package integration

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// printed runs f and returns what it wrote to standard output.
func printed(t *testing.T, f func()) string {
	t.Helper()
	r, w, e := os.Pipe()
	must(t, e)
	old := os.Stdout
	os.Stdout = w
	text := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(r)
		text <- string(raw)
	}()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	os.Stdout = old
	return <-text
}

// Asking a command for its options is not a failure, and a wrong option says
// where to look.
func TestHelpIsNotAFailure(t *testing.T) {
	sit(t, "mini")
	for _, args := range [][]string{{"login", "-h"}, {"logout", "-h"}, {"setup", "-h"}, {"up", "-h"}, {"up", "--help"}, {"pair", "-h"}, {"status", "-h"}, {"facts", "-h"}, {"start", "-h"}, {"stop", "-h"}, {"down", "-h"}, {"restart", "-h"}, {"logs", "-h"}, {"uninstall", "-h"},
		{"connect", "-h"}, {"ping", "-h"}, {"doctor", "-h"}, {"netcheck", "-h"}, {"service", "-h"}, {"service", "add", "-h"}, {"service", "add", "web", "3000", "-h"}, {"device", "--help"}, {"device", "rename", "-h"}, {"relay", "-h"},
		{"relay", "status", "-h"}, {"help", "service", "add"}, {"help", "login"}, {"version", "-h"}, {"update", "-h"}, {"daemon", "-h"}, {"init", "-h"}, {"run", "-h"}, {"help"}, {"-h"}, {"--help"}} {
		var said bytes.Buffer
		code := -1
		out := printed(t, func() { code = cli.Finish(cli.Execute(args), &said) })
		if code != 0 || said.Len() != 0 {
			t.Fatalf("whale %s 应当以 0 结束且不报错：%d %q", strings.Join(args, " "), code, said.String())
		}
		if strings.Contains(out, "help requested") || !strings.Contains(out, "whale") {
			t.Fatalf("whale %s 应当打印用法：%q", strings.Join(args, " "), out)
		}
	}
	if out := printed(t, func() { cli.Execute([]string{"up", "-h"}) }); !strings.Contains(out, "用法：whale up") || !strings.Contains(out, "-no-service") || !strings.Contains(out, "-name") {
		t.Fatalf("whale up -h 应当列出选项：%q", out)
	}
	if out := printed(t, func() { cli.Execute([]string{"service", "add", "-h"}) }); !strings.Contains(out, "用法：whale service add") || !strings.Contains(out, "-allow-lan") || !strings.Contains(out, "-mode") {
		t.Fatalf("whale service add -h 应当列出选项：%q", out)
	}
	for _, args := range [][]string{{"login", "--nosuch"}, {"up", "--nosuch"}, {"status", "-x"}, {"update", "--auto"}, {"run", "-zzz"}} {
		var said bytes.Buffer
		code := -1
		out := printed(t, func() { code = cli.Finish(cli.Execute(args), &said) })
		if code != exit.Usage || !strings.Contains(said.String(), "whale "+args[0]+" -h") || strings.Contains(said.String(), "help requested") || out != "" {
			t.Fatalf("whale %s 应当失败并指出怎么查看选项：%d %q %q", strings.Join(args, " "), code, said.String(), out)
		}
	}
	// A command that has said what went wrong is not said again.
	var said bytes.Buffer
	if code := cli.Finish(exit.ErrSaid, &said); code != 1 || said.Len() != 0 {
		t.Fatalf("已经说明过的失败不应再打印：%d %q", code, said.String())
	}
}

// What the hub said about this computer is passed on in words a person can
// act on, and in one word a program can.
func TestStatusSaysWhatTheHubSaid(t *testing.T) {
	for reason, want := range map[string]string{
		"device_removed":   "已经从账号里移除。运行 whale login 重新登录",
		"device_revoked":   "设备和服务都还在，运行 whale login 重新登录",
		"upgrade_required": "whale update",
		"account_disabled": "登记保留",
		"unverified":       "登记没有改动",
		"clock":            "校准系统时间",
		"unreachable":      "连不上门户 https://bridge.example",
		"busy":             "暂时无法从门户取得状态：门户繁忙",
	} {
		o := &agent.Standing{Version: version.Current, Enrolled: true, Name: "mini", Hub: "https://bridge.example", Problem: "门户繁忙", Reason: reason, Certificate: "2027-01-01"}
		var said bytes.Buffer
		if o.Print(&said); !strings.Contains(said.String(), want) {
			t.Fatalf("%s 时的状态应当提到“%s”：\n%s", reason, want, said.String())
		}
	}
	for want, e := range map[string]error{
		"":                 nil,
		"unreachable":      &agent.OfflineError{Text: "连不上"},
		"device_removed":   &agent.APIError{Status: 410, Code: "device_removed", Message: "x"},
		"device_revoked":   &agent.APIError{Status: 410, Code: "device_revoked", Message: "x"},
		"upgrade_required": &agent.APIError{Status: 426, Code: "upgrade_required", Message: "x"},
		"account_disabled": &agent.APIError{Status: 403, Code: "account_disabled", Message: "x"},
		"unverified":       &agent.APIError{Status: 401, Code: "unverified", Message: "x"},
		"clock":            &agent.APIError{Status: 401, Code: "clock", Message: "x"},
		"error":            &agent.APIError{Status: 418, Code: "something\nelse", Message: "x"},
	} {
		if got := agent.ReasonOf(e); got != want {
			t.Fatalf("%v 应当归为 %q，得到 %q", e, want, got)
		}
	}
	// A hub that has not been updated yet says the same in its own word.
	if got := agent.ReasonOf(&agent.APIError{Status: 410, Code: "machine_removed", Message: "x"}); got != "device_removed" {
		t.Fatalf("旧门户说的 machine_removed 应当归为 device_removed，得到 %q", got)
	}
	// Only the hub saying the computer was removed ends an enrolment.
	for _, e := range []error{&agent.APIError{Status: 401, Code: "device_removed", Message: "x"}, &agent.APIError{Status: 410, Code: "gone", Message: "x"}, &agent.APIError{Status: 410, Code: "device_revoked", Message: "x"}, &agent.APIError{Status: 403, Code: "account_disabled", Message: "x"}, &agent.OfflineError{Text: "x"}, agent.ErrStopped, nil} {
		if agent.Forgotten(e) {
			t.Fatalf("%v 不应被当作“已移除”", e)
		}
	}
	for _, code := range []string{"device_removed", "machine_removed"} {
		if e := (&agent.APIError{Status: 410, Code: code, Message: "x"}); !agent.Forgotten(e) || agent.Revoked(e) {
			t.Fatalf("410 %s 才是“已移除”", code)
		}
	}
	// A key that was taken away is not a device that was removed.
	if !agent.Revoked(&agent.APIError{Status: 410, Code: "device_revoked", Message: "x"}) || agent.Revoked(&agent.APIError{Status: 401, Code: "device_revoked", Message: "x"}) || agent.Revoked(nil) {
		t.Fatal("只有 410 device_revoked 是“密钥被吊销”")
	}
}

// The way whale 0.3 had two computers join is gone. Asking for it says what
// takes its place, and does nothing.
func TestJoinSaysWhatTookItsPlace(t *testing.T) {
	d := sit(t, "mini")
	code, out, said := typed(t, "join", "--hub", "https://hub.invalid", "orca")
	if code != exit.Usage || out != "" || !strings.Contains(said, "whale login") || !strings.Contains(said, "whale service add") || !strings.Contains(said, "whale connect") {
		t.Fatalf("whale join 应当说明现在怎么做：%d %q %q", code, out, said)
	}
	if dir, _ := platform.StateDir(); platform.Exists(dir) || len(d.seen) != 0 || len(d.calls) != 0 {
		t.Fatal("whale join 不应做任何事")
	}
}

// What kind of failure it was can be told from the exit status, without
// reading the words.
func TestExitStatuses(t *testing.T) {
	r := hubStage(t, nil)
	// Nobody sits in front of these commands: what they read is not a terminal.
	in, nobody, e := os.Pipe()
	must(t, e)
	nobody.Close()
	old := os.Stdin
	os.Stdin = in
	t.Cleanup(func() { os.Stdin = old; in.Close() })
	status := func(args ...string) (code int) {
		printed(t, func() { code = cli.Finish(cli.Execute(args), io.Discard) })
		return code
	}
	sit(t, "没有登录的")
	t.Setenv("WHALE_HUB", r.base)
	for _, c := range []struct {
		want int
		args []string
	}{
		{exit.Usage, nil},
		{exit.Usage, []string{"frobnicate"}},
		{exit.Usage, []string{"service", "frobnicate"}},
		{exit.Usage, []string{"service"}},
		{exit.Usage, []string{"login", "extra"}},
		{exit.Usage, []string{"service", "add"}},
		{exit.Usage, []string{"up", "nosuchtemplate"}},
		{exit.Usage, []string{"service", "add", "udp"}},
		{exit.Usage, []string{"service", "add", "udp", "example.com:53"}},
		{exit.Usage, []string{"service", "add", "nosuchtemplate"}},
		{exit.Usage, []string{"service", "add", "web", "example.com:80"}},
		{exit.Usage, []string{"uninstall"}},
		{exit.SignedOut, []string{"service", "list"}},
		{exit.SignedOut, []string{"service", "add", "ssh"}},
		{exit.SignedOut, []string{"device", "list"}},
		{exit.SignedOut, []string{"start"}},
		{exit.SignedOut, []string{"logout"}},
		{exit.SignedOut, []string{"connect", "db"}},
		{exit.SignedOut, []string{"connect", "db", "--pool", "16"}},
		{exit.Usage, []string{"connect", "db", "--pool", "17"}},
		{exit.Usage, []string{"connect", "db", "--pool", "-1"}},
		{exit.Usage, []string{"connect", "db", "--pool", "many"}},
		{exit.Usage, []string{"connect", "db", "--stdio", "--pool", "2"}},
		{exit.Usage, []string{"connect", "db", "--direct", "sometimes"}},
		{exit.SignedOut, []string{"pair"}},
		{exit.SignedOut, []string{"update", "--auto", "off"}},
		{0, []string{"status"}},
		{0, []string{"facts"}},
		{exit.Usage, []string{"facts", "more"}},
		{0, []string{"version"}},
		{0, []string{"service", "templates"}},
	} {
		if code := status(c.args...); code != c.want {
			t.Fatalf("没有登录时 whale %s 应当以 %d 结束，得到 %d", strings.Join(c.args, " "), c.want, code)
		}
	}
	if dir, _ := platform.StateDir(); platform.Exists(dir) {
		t.Fatal("这些命令都不应留下任何东西")
	}

	_, dir, m := enrolDesk(t, r, "mini")
	written := content(dir + "/whale.yaml")
	for _, c := range []struct {
		want int
		args []string
	}{
		{exit.Usage, []string{"service", "add", "web"}},
		{exit.Usage, []string{"service", "add", "web", "notaport"}},
		{exit.Usage, []string{"service", "add", "web", "70000"}},
		{exit.Usage, []string{"service", "add", "web", "8.8.8.8:80"}},
		{exit.Usage, []string{"service", "add", "web", "example.com:80"}},
		{exit.Usage, []string{"service", "add", "web", "192.168.1.1:80"}},
		{exit.Usage, []string{"service", "add", "nosuchtemplate", "3000"}},
		{exit.Usage, []string{"service", "add", "web", "3000", "--mode", "public"}}, // nobody to ask, and no --yes
		{exit.Usage, []string{"service", "add", "tcp", "3000", "--name", "Not A Name"}},
		{exit.Usage, []string{"service", "remove", "orca"}}, // no --yes
		{exit.Usage, []string{"service", "update", "orca", "--target", "8.8.8.8:80"}},
		{exit.NotFound, []string{"service", "info", "nosuch"}},
		{exit.NotFound, []string{"ping", "nosuch"}},
		{exit.Conflict, []string{"service", "add", "orca", r.echo.Addr().String()}}, // there is one of that name
	} {
		if code := status(c.args...); code != c.want {
			t.Fatalf("whale %s 应当以 %d 结束，得到 %d", strings.Join(c.args, " "), c.want, code)
		}
	}
	if v := r.seen(m); content(dir+"/whale.yaml") != written || len(v.Device.Services) != 1 {
		t.Fatalf("没有做成的命令不应改动任何东西：%+v", v.Device.Services)
	}

	// Signed out, the key is gone and the services are still written down.
	if code := status("logout"); code != 0 {
		t.Fatalf("whale logout 以 %d 结束", code)
	}
	if code := status("service", "list"); code != exit.SignedOut {
		t.Fatalf("退出登录之后应当以 %d 结束，得到 %d", exit.SignedOut, code)
	}
	// Nobody answers at the hub's address.
	_, dir, m = enrolDesk(t, r, "另一台")
	gone := listener(t)
	gone.Close()
	m.State.Hub = "http://" + gone.Addr().String()
	must(t, m.State.Save(dir))
	for _, args := range [][]string{{"service", "add", "ssh"}, {"device", "list"}} {
		if code := status(args...); code != exit.Offline {
			t.Fatalf("连不上门户时 whale %s 应当以 %d 结束，得到 %d", strings.Join(args, " "), exit.Offline, code)
		}
	}
}

// The devices that may reach a service are read out by the names their owner
// gave them. What a script reads keeps the ids, which do not change.
func TestAllowListNamesDevices(t *testing.T) {
	r := hubStage(t, nil)
	enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	tablet, e := r.device(key, "tablet", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	other, third := laptop.State.Device.ID, tablet.State.Device.ID

	// Nobody is left out: there is nothing to read out, and nothing is asked.
	if code, out, said := typed(t, "service", "info", "orca"); code != 0 || said != "" || strings.Contains(out, "允许") {
		t.Fatalf("没有名单时不应有“允许”一行：%d %q %q", code, out, said)
	}
	code, out, said := typed(t, "service", "update", "orca", "--allow", "laptop")
	if code != 0 || said != "" || !strings.Contains(out, "  允许  laptop\n") || strings.Contains(out, other) {
		t.Fatalf("改名单之后应当按名字说明允许了谁：%d %q %q", code, out, said)
	}
	for _, args := range [][]string{{"service", "info", "orca"}, {"service", "list"}} {
		if code, out, said = typed(t, args...); code != 0 || said != "" || !strings.Contains(out, "  允许  laptop\n") || strings.Contains(out, other) {
			t.Fatalf("whale %s 应当按名字列出允许的设备：%d %q %q", strings.Join(args, " "), code, out, said)
		}
	}
	// As data the list is what the hub keeps.
	for _, args := range [][]string{{"service", "info", "orca", "--json"}, {"service", "list", "--json"}, {"service", "update", "orca", "--allow", "laptop", "--json"}} {
		if code, out, said = typed(t, args...); code != 0 || said != "" || !strings.Contains(out, `"allow":["`+other+`"]`) {
			t.Fatalf("whale %s 的 JSON 里名单应当还是设备编号：%d %q %q", strings.Join(args, " "), code, out, said)
		}
	}
	// More than one. The computer that offers the service is always let in,
	// and is not on its own list.
	if code, out, said = typed(t, "service", "update", "orca", "--allow", "laptop, tablet,mini"); code != 0 || said != "" || !strings.Contains(out, "  允许  laptop、tablet\n") || strings.Contains(out, third) {
		t.Fatalf("名单里有几台就列几台的名字：%d %q %q", code, out, said)
	}
	// A device that was renamed is read out under its new name.
	if code := r.do(alice, "PATCH", "/api/v1/devices/"+other, map[string]any{"name": "macbook"}, nil); code != 200 {
		t.Fatalf("改名返回 %d", code)
	}
	if code, out, said = typed(t, "service", "info", "orca"); code != 0 || said != "" || !strings.Contains(out, "  允许  macbook、tablet\n") {
		t.Fatalf("设备改名之后名单里应当是新名字：%d %q %q", code, out, said)
	}
	// A list with nobody else on it says so, and not the name of the one
	// computer that is always let in.
	if code, out, said = typed(t, "service", "update", "orca", "--allow", "mini"); code != 0 || said != "" || !strings.Contains(out, "  允许  只有这台设备自己，别的设备都不能访问\n") {
		t.Fatalf("名单里只有自己时应当说清楚：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "service", "info", "orca"); code != 0 || said != "" || !strings.Contains(out, "  允许  只有这台设备自己") {
		t.Fatalf("名单里只有自己时应当说清楚：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "service", "update", "orca", "--allow", "all"); code != 0 || said != "" || !strings.Contains(out, "  允许  账号里的全部设备\n") {
		t.Fatalf("放开名单：%d %q %q", code, out, said)
	}

	// Neither computer has had its service running: they are not passed off as
	// having been seen at some time.
	if code, out, said = typed(t, "device", "list"); code != 0 || said != "" || strings.Count(out, "离线，还没有上线过") != 3 || strings.Contains(out, "从未") || strings.Contains(out, "最后在线") {
		t.Fatalf("没有上线过的设备应当照实说：%d %q %q", code, out, said)
	}
}
