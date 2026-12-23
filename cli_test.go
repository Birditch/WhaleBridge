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
