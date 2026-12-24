package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"whalebridge/internal/version"

	"whalebridge/internal/exit"

	"whalebridge/internal/platform"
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
	for _, args := range [][]string{{"login", "-h"}, {"logout", "-h"}, {"setup", "-h"}, {"up", "-h"}, {"up", "--help"}, {"pair", "-h"}, {"status", "-h"}, {"start", "-h"}, {"stop", "-h"}, {"down", "-h"}, {"restart", "-h"}, {"logs", "-h"}, {"uninstall", "-h"},
		{"connect", "-h"}, {"ping", "-h"}, {"doctor", "-h"}, {"netcheck", "-h"}, {"service", "-h"}, {"service", "add", "-h"}, {"service", "add", "web", "3000", "-h"}, {"device", "--help"}, {"device", "rename", "-h"}, {"relay", "-h"},
		{"relay", "status", "-h"}, {"help", "service", "add"}, {"help", "login"}, {"version", "-h"}, {"update", "-h"}, {"daemon", "-h"}, {"init", "-h"}, {"run", "-h"}, {"help"}, {"-h"}, {"--help"}} {
		var said bytes.Buffer
		code := -1
		out := printed(t, func() { code = finish(execute(args), &said) })
		if code != 0 || said.Len() != 0 {
			t.Fatalf("whale %s 应当以 0 结束且不报错：%d %q", strings.Join(args, " "), code, said.String())
		}
		if strings.Contains(out, "help requested") || !strings.Contains(out, "whale") {
			t.Fatalf("whale %s 应当打印用法：%q", strings.Join(args, " "), out)
		}
	}
	if out := printed(t, func() { execute([]string{"up", "-h"}) }); !strings.Contains(out, "用法：whale up") || !strings.Contains(out, "-no-service") || !strings.Contains(out, "-name") {
		t.Fatalf("whale up -h 应当列出选项：%q", out)
	}
	if out := printed(t, func() { execute([]string{"service", "add", "-h"}) }); !strings.Contains(out, "用法：whale service add") || !strings.Contains(out, "-allow-lan") || !strings.Contains(out, "-mode") {
		t.Fatalf("whale service add -h 应当列出选项：%q", out)
	}
	for _, args := range [][]string{{"login", "--nosuch"}, {"up", "--nosuch"}, {"status", "-x"}, {"update", "--auto"}, {"run", "-zzz"}} {
		var said bytes.Buffer
		code := -1
		out := printed(t, func() { code = finish(execute(args), &said) })
		if code != exit.Usage || !strings.Contains(said.String(), "whale "+args[0]+" -h") || strings.Contains(said.String(), "help requested") || out != "" {
			t.Fatalf("whale %s 应当失败并指出怎么查看选项：%d %q %q", strings.Join(args, " "), code, said.String(), out)
		}
	}
	// A command that has said what went wrong is not said again.
	var said bytes.Buffer
	if code := finish(exit.ErrSaid, &said); code != 1 || said.Len() != 0 {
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
		o := &standing{Version: version.Current, Enrolled: true, Name: "mini", Hub: "https://bridge.example", Problem: "门户繁忙", Reason: reason, Certificate: "2027-01-01"}
		var said bytes.Buffer
		if o.print(&said); !strings.Contains(said.String(), want) {
			t.Fatalf("%s 时的状态应当提到“%s”：\n%s", reason, want, said.String())
		}
	}
	for want, e := range map[string]error{
		"":                 nil,
		"unreachable":      &offlineError{"连不上"},
		"device_removed":   &apiError{410, "device_removed", "x"},
		"device_revoked":   &apiError{410, "device_revoked", "x"},
		"upgrade_required": &apiError{426, "upgrade_required", "x"},
		"account_disabled": &apiError{403, "account_disabled", "x"},
		"unverified":       &apiError{401, "unverified", "x"},
		"clock":            &apiError{401, "clock", "x"},
		"error":            &apiError{418, "something\nelse", "x"},
	} {
		if got := reasonOf(e); got != want {
			t.Fatalf("%v 应当归为 %q，得到 %q", e, want, got)
		}
	}
	// A hub that has not been updated yet says the same in its own word.
	if got := reasonOf(&apiError{410, "machine_removed", "x"}); got != "device_removed" {
		t.Fatalf("旧门户说的 machine_removed 应当归为 device_removed，得到 %q", got)
	}
	// Only the hub saying the computer was removed ends an enrolment.
	for _, e := range []error{&apiError{401, "device_removed", "x"}, &apiError{410, "gone", "x"}, &apiError{410, "device_revoked", "x"}, &apiError{403, "account_disabled", "x"}, &offlineError{"x"}, errStopped, nil} {
		if forgotten(e) {
			t.Fatalf("%v 不应被当作“已移除”", e)
		}
	}
	for _, code := range []string{"device_removed", "machine_removed"} {
		if e := (&apiError{410, code, "x"}); !forgotten(e) || revoked(e) {
			t.Fatalf("410 %s 才是“已移除”", code)
		}
	}
	// A key that was taken away is not a device that was removed.
	if !revoked(&apiError{410, "device_revoked", "x"}) || revoked(&apiError{401, "device_revoked", "x"}) || revoked(nil) {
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
		printed(t, func() { code = finish(execute(args), io.Discard) })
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
		{exit.Usage, []string{"up", "udp"}},
		{exit.Usage, []string{"uninstall"}},
		{exit.SignedOut, []string{"service", "list"}},
		{exit.SignedOut, []string{"service", "add", "ssh"}},
		{exit.SignedOut, []string{"device", "list"}},
		{exit.SignedOut, []string{"start"}},
		{exit.SignedOut, []string{"logout"}},
		{exit.SignedOut, []string{"connect", "db"}},
		{exit.SignedOut, []string{"pair"}},
		{exit.SignedOut, []string{"update", "--auto", "off"}},
		{0, []string{"status"}},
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
	m.state.Hub = "http://" + gone.Addr().String()
	must(t, m.state.save(dir))
	for _, args := range [][]string{{"service", "add", "ssh"}, {"device", "list"}} {
		if code := status(args...); code != exit.Offline {
			t.Fatalf("连不上门户时 whale %s 应当以 %d 结束，得到 %d", strings.Join(args, " "), exit.Offline, code)
		}
	}
}
