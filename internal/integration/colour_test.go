package integration

import (
	"regexp"
	"strings"
	"testing"

	"whalebridge/internal/exit"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// uncoloured leaves colour to be decided for one test by what the test says,
// not by the environment of whoever runs it.
func uncoloured(t *testing.T) {
	t.Helper()
	old := term.Asked
	t.Cleanup(func() { term.Asked = old })
	term.Asked = ""
	for _, name := range []string{"WHALE_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE", "NO_COLOR"} {
		t.Setenv(name, "")
	}
}

// inColour types a command twice, as it is and with colour asked for. The
// first has none, since nothing it is printed to is a terminal. The second
// says the same, byte for byte, once its colours are taken out. It returns
// the second.
func inColour(t *testing.T, args ...string) (out, said string) {
	t.Helper()
	uncoloured(t)
	line := "whale " + strings.Join(args, " ")
	code, out, said := typed(t, args...)
	if strings.Contains(out+said, "\x1b") {
		t.Fatalf("%s 不是写给终端的，不应有颜色：%q %q", line, out, said)
	}
	code2, out2, said2 := typed(t, append([]string{"--color=always"}, args...)...)
	if code2 != code || escapes.ReplaceAllString(out2, "") != out || escapes.ReplaceAllString(said2, "") != said {
		t.Fatalf("%s 加上颜色之后说的话应当一字不差：\n%d %q %q\n%d %q %q", line, code, out, said, code2, out2, said2)
	}
	return out2, said2
}

// What a command says about itself, and what it says when it was written
// wrongly, has colour where that is wanted and nowhere else.
func TestHelpAndErrorsInColour(t *testing.T) {
	sit(t, "mini")
	for _, args := range [][]string{{"help"}, {"service", "-h"}, {"service", "add", "-h"}, {"up", "-h"}, {"logs", "-h"}, {"init", "-h"}} {
		if out, _ := inColour(t, args...); !strings.Contains(out, "\x1b[1m") || !strings.Contains(out, "\x1b[36mwhale ") {
			t.Fatalf("whale %s 的标题和命令应当有样式：%q", strings.Join(args, " "), out)
		}
	}
	// The option is what there is to type, not what is said about it.
	if out, _ := inColour(t, "logs", "-h"); !strings.Contains(out, "\n  \x1b[36m-f\x1b[0m\t") || !strings.Contains(out, "\n  \x1b[36m-n int\x1b[0m\n") {
		t.Fatalf("选项的名字应当有样式：%q", out)
	}
	for _, args := range [][]string{{"frobnicate"}, {"service", "frobnicate"}, {"service", "list"}, {"ping"}, {"status", "-x"}, {"start"}} {
		if _, said := inColour(t, args...); !strings.HasPrefix(said, "\x1b[31m") {
			t.Fatalf("whale %s 的报错应当以红色开头：%q", strings.Join(args, " "), said)
		}
	}
	// Written with nothing at all, nothing is wrong yet.
	if _, said := inColour(t); strings.Contains(said, "\x1b[31m") || !strings.Contains(said, "\x1b[1m") {
		t.Fatalf("不带命令时应当列出命令，不是报错：%q", said)
	}
}

// Like --system, --color stands in front of the command, in either order.
func TestColourOption(t *testing.T) {
	sit(t, "mini")
	uncoloured(t)
	for _, args := range [][]string{{"--color=always", "--user", "help"}, {"--user", "--color", "always", "help"}} {
		if code, out, _ := typed(t, args...); code != 0 || !strings.Contains(out, "\x1b[") {
			t.Fatalf("%q 应当有颜色：%d %q", args, code, out)
		}
	}
	for _, args := range [][]string{{"--color=pink", "help"}, {"--color"}, {"--color", "help"}} {
		if code, out, said := typed(t, args...); code != exit.Usage || out != "" || !strings.Contains(said, "auto、always 或 never") {
			t.Fatalf("%q 应当说明可以填什么：%d %q %q", args, code, out, said)
		}
	}
	term.Asked = ""
	t.Setenv("WHALE_COLOR", "always")
	if _, out, _ := typed(t, "help"); !strings.Contains(out, "\x1b[") {
		t.Fatalf("WHALE_COLOR=always 应当有颜色：%q", out)
	}
	if _, out, _ := typed(t, "--color=never", "help"); strings.Contains(out, "\x1b") {
		t.Fatalf("写在命令里的 --color=never 应当优先：%q", out)
	}
}

// What a program reads never has colour, whatever was asked for.
func TestProgramsReadNoColour(t *testing.T) {
	sit(t, "mini")
	uncoloured(t)
	for _, args := range [][]string{{"version", "--json"}, {"status", "--json"}, {"doctor", "--json"}, {"service", "templates", "--json"}} {
		if _, out, _ := typed(t, append([]string{"--color=always"}, args...)...); strings.Contains(out, "\x1b") || !strings.HasPrefix(out, "{") {
			t.Fatalf("whale %s 是给程序读的，不应有颜色：%q", strings.Join(args, " "), out)
		}
	}
	// The installers and an update of an earlier version ask a program which
	// one it is, in the environment of whoever runs them, and read the first
	// two words of the answer.
	term.Asked = ""
	t.Setenv("FORCE_COLOR", "1")
	if _, out, _ := typed(t, "version"); !strings.HasPrefix(out, "WhaleBridge "+version.Current+" ") {
		t.Fatalf("版本那一行的头两个词应当原样可读：%q", out)
	}
	// What the service says as it ends is in its log.
	if _, _, said := typed(t, "daemon", "extra"); strings.Contains(said, "\x1b") || said == "" {
		t.Fatalf("后台服务的话会进日志，不应有颜色：%q", said)
	}
}
