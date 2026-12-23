package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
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
	for _, args := range [][]string{{"up", "-h"}, {"up", "--help"}, {"pair", "-h"}, {"status", "-h"}, {"down", "-h"}, {"uninstall", "-h"},
		{"update", "-h"}, {"daemon", "-h"}, {"join", "-h"}, {"init", "-h"}, {"run", "-h"}, {"help"}, {"-h"}, {"--help"}} {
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
	for _, args := range [][]string{{"up", "--nosuch"}, {"status", "-x"}, {"update", "--auto"}, {"run", "-zzz"}} {
		var said bytes.Buffer
		code := -1
		out := printed(t, func() { code = finish(execute(args), &said) })
		if code != 1 || !strings.Contains(said.String(), "whale "+args[0]+" -h") || strings.Contains(said.String(), "help requested") || out != "" {
			t.Fatalf("whale %s 应当失败并指出怎么查看选项：%d %q %q", strings.Join(args, " "), code, said.String(), out)
		}
	}
	// A command that has said what went wrong is not said again.
	var said bytes.Buffer
	if code := finish(errSaid, &said); code != 1 || said.Len() != 0 {
		t.Fatalf("已经说明过的失败不应再打印：%d %q", code, said.String())
	}
}

// What the hub said about this computer is passed on in words a person can
// act on, and in one word a program can.
func TestStatusSaysWhatTheHubSaid(t *testing.T) {
	for reason, want := range map[string]string{
		"machine_removed":  "运行 whale up 重新登记",
		"account_disabled": "登记保留",
		"unverified":       "登记没有改动",
		"clock":            "校准系统时间",
		"unreachable":      "连不上门户 https://bridge.example",
		"busy":             "暂时无法从门户取得状态：门户繁忙",
	} {
		o := &standing{Version: version, Enrolled: true, Name: "mini", Hub: "https://bridge.example", Problem: "门户繁忙", Reason: reason, Certificate: "2027-01-01"}
		var said bytes.Buffer
		if o.print(&said); !strings.Contains(said.String(), want) {
			t.Fatalf("%s 时的状态应当提到“%s”：\n%s", reason, want, said.String())
		}
	}
	for want, e := range map[string]error{
		"":                 nil,
		"unreachable":      &offlineError{"连不上"},
		"machine_removed":  &apiError{410, "machine_removed", "x"},
		"account_disabled": &apiError{403, "account_disabled", "x"},
		"unverified":       &apiError{401, "unverified", "x"},
		"clock":            &apiError{401, "clock", "x"},
		"error":            &apiError{418, "something\nelse", "x"},
	} {
		if got := reasonOf(e); got != want {
			t.Fatalf("%v 应当归为 %q，得到 %q", e, want, got)
		}
	}
	// Only the hub saying the computer was removed ends an enrolment.
	for _, e := range []error{&apiError{401, "machine_removed", "x"}, &apiError{410, "gone", "x"}, &apiError{403, "account_disabled", "x"}, &offlineError{"x"}, errStopped, nil} {
		if forgotten(e) {
			t.Fatalf("%v 不应被当作“已移除”", e)
		}
	}
	if !forgotten(&apiError{410, "machine_removed", "x"}) {
		t.Fatal("410 machine_removed 才是“已移除”")
	}
}
