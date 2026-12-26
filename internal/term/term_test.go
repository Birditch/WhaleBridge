package term

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"whalebridge/internal/exit"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// asking has --color say something for one test, and takes away what the
// environment of whoever runs the tests says about colour.
func asking(t *testing.T, choice string) {
	t.Helper()
	old := Asked
	t.Cleanup(func() { Asked = old })
	Asked = choice
	for _, name := range []string{"WHALE_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE", "NO_COLOR", "TERM"} {
		t.Setenv(name, "")
	}
}

// Whoever speaks to this program goes before whoever speaks to all of them,
// and only where nobody said anything does the terminal decide.
func TestWhatDecides(t *testing.T) {
	type env map[string]string
	for _, c := range []struct {
		name         string
		asked        string
		env          env
		screen, pipe bool // what is wanted on a terminal, and anywhere else
	}{
		{"nothing said", "", nil, true, false},
		{"an ordinary terminal", "", env{"TERM": "xterm-256color"}, true, false},
		{"NO_COLOR", "", env{"NO_COLOR": "1"}, false, false},
		{"NO_COLOR with any value", "", env{"NO_COLOR": "0"}, false, false},
		{"NO_COLOR empty", "", env{"NO_COLOR": ""}, true, false},
		{"a terminal that cannot", "", env{"TERM": "dumb"}, false, false},
		{"FORCE_COLOR", "", env{"FORCE_COLOR": "1"}, true, true},
		{"FORCE_COLOR=0 asks for nothing", "", env{"FORCE_COLOR": "0"}, true, false},
		{"CLICOLOR_FORCE", "", env{"CLICOLOR_FORCE": "1"}, true, true},
		{"CLICOLOR_FORCE=0 asks for nothing", "", env{"CLICOLOR_FORCE": "0"}, true, false},
		{"FORCE_COLOR goes before NO_COLOR and dumb", "", env{"FORCE_COLOR": "1", "NO_COLOR": "1", "TERM": "dumb"}, true, true},
		{"WHALE_COLOR=always", "", env{"WHALE_COLOR": "always"}, true, true},
		{"WHALE_COLOR=always goes before NO_COLOR and dumb", "", env{"WHALE_COLOR": "always", "NO_COLOR": "1", "TERM": "dumb"}, true, true},
		{"WHALE_COLOR=never", "", env{"WHALE_COLOR": "never"}, false, false},
		{"WHALE_COLOR=never goes before FORCE_COLOR", "", env{"WHALE_COLOR": "never", "FORCE_COLOR": "1"}, false, false},
		{"WHALE_COLOR=auto", "", env{"WHALE_COLOR": "auto", "NO_COLOR": "1"}, false, false},
		{"WHALE_COLOR nobody understands", "", env{"WHALE_COLOR": "pink"}, true, false},
		{"--color=always", "always", env{"NO_COLOR": "1", "TERM": "dumb", "WHALE_COLOR": "never"}, true, true},
		{"--color=never", "never", env{"FORCE_COLOR": "1", "CLICOLOR_FORCE": "1", "WHALE_COLOR": "always"}, false, false},
		{"--color=auto goes before WHALE_COLOR", "auto", env{"WHALE_COLOR": "always"}, true, false},
		{"--color=auto still heeds NO_COLOR", "auto", env{"NO_COLOR": "1"}, false, false},
	} {
		look := func(name string) string { return c.env[name] }
		if got := decide(c.asked, look, true); got != c.screen {
			t.Errorf("%s：在终端上应当是 %v，得到 %v", c.name, c.screen, got)
		}
		if got := decide(c.asked, look, false); got != c.pipe {
			t.Errorf("%s：不在终端上应当是 %v，得到 %v", c.name, c.pipe, got)
		}
	}
}

// A buffer, a file and a pipe are no terminals. Each stream is asked by
// itself, and colour that was asked for goes wherever the text goes.
func TestEachStreamByItself(t *testing.T) {
	file, e := os.Create(filepath.Join(t.TempDir(), "out"))
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	defer w.Close()
	null, e := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer null.Close()
	asking(t, "")
	if For(&bytes.Buffer{}).on || For(file).on || For(w).on || For(null).on {
		t.Fatal("缓冲区、文件、管道和空设备都不是终端，不应有颜色")
	}
	asking(t, Always)
	if !For(&bytes.Buffer{}).on || !For(file).on || !For(w).on {
		t.Fatal("写明 --color=always 时，写到哪里都应当有颜色")
	}
	asking(t, Never)
	t.Setenv("FORCE_COLOR", "1")
	if For(&bytes.Buffer{}).on || For(file).on {
		t.Fatal("写明 --color=never 时不应有颜色")
	}
}

// Off, a style changes nothing. On, it wraps the text and ends with it.
func TestStyles(t *testing.T) {
	off, on := Paint{}, Paint{true}
	for name, c := range map[string]struct {
		style Style
		short func(Paint, string) string
	}{
		"ok": {OK, Paint.OK}, "warn": {Warn, Paint.Warn}, "bad": {Bad, Paint.Bad},
		"accent": {Accent, Paint.Accent}, "dim": {Dim, Paint.Dim}, "bold": {Bold, Paint.Bold},
	} {
		if got := c.short(off, "状态  x"); got != "状态  x" {
			t.Errorf("%s 关着时应当原样返回：%q", name, got)
		}
		if got, want := c.short(on, "状态  x"), "\x1b["+string(c.style)+"m状态  x\x1b[0m"; got != want || on.In(c.style, "状态  x") != want {
			t.Errorf("%s 开着时应当是 %q，得到 %q", name, want, got)
		}
		if got := c.short(on, "") + c.short(on, "  "); got != "  " {
			t.Errorf("%s 不应给空白加上转义：%q", name, got)
		}
	}
	if got := on.In(Plain, "x"); got != "x" {
		t.Errorf("没有样式的文字应当原样返回：%q", got)
	}
}

// marked shows styled text with the accents in braces and the rest of the
// styles in angle marks, for reading in a test.
func marked(s string) string {
	s = regexp.MustCompile("\x1b\\["+string(Accent)+"m([^\x1b]*)\x1b\\[0m").ReplaceAllString(s, "{$1}")
	return regexp.MustCompile("\x1b\\[[0-9]+m([^\x1b]*)\x1b\\[0m").ReplaceAllString(s, "«$1»")
}

func TestLeadAndProse(t *testing.T) {
	on := Paint{true}
	for text, want := range map[string]string{
		"可以访问": "«可以访问»",
		"没有连接：后台服务已经停掉。运行 whale start 恢复":                                "«没有连接»：后台服务已经停掉。运行 {whale start} 恢复",
		"已暂停（whale service enable db 恢复）":                                "«已暂停»（{whale service enable db} 恢复）",
		"请写明是哪个服务，例如 whale service info ssh":                             "«请写明是哪个服务，例如 »{whale service info ssh}",
		"还没有登录。运行 sudo whale --system login 开始":                          "«还没有登录»。运行 {sudo whale --system login} 开始",
		"连不上 https://bridge.example:443，请检查网络":                           "«连不上 https://bridge.example:443，请检查网络»",
		"要接一个：whale service add <模板> [端口|主机:端口]，例如 whale up web 3":       "«要接一个»：{whale service add <模板> [端口|主机:端口]}，例如 {whale up web 3}",
		"访问：whale connect mini/db --listen 127.0.0.1:<端口> 即可":            "«访问»：{whale connect mini/db --listen 127.0.0.1:<端口>} 即可",
		"没有登录\n请运行：\n  ssh -o X='whale connect db' a@b":                  "«没有登录»\n请运行：\n  {ssh -o X='whale connect db' a@b}",
		"下一步：\n  whale pair            给电脑\n  whale pair --mobile   给手机": "«下一步»：\n  {whale pair}            给电脑\n  {whale pair --mobile}   给手机",
		"whale join 没有了：用 whale login":                                   "«whale join 没有了»：用 {whale login}",
		"这个版本的 whale 太旧，由 whale.yaml 决定。whale 命令前加 sudo，whale 0.5.0":     "«这个版本的 whale 太旧，由 whale.yaml 决定»。whale 命令前加 sudo，whale 0.5.0",
		"没有接出：\n  改目标：~/bin/whale service update db --target 1\n  地址":    "«没有接出»：\n  改目标：{~/bin/whale service update db --target 1}\n  {地址}",
		"：x": "«：x»",
		"":   "",
	} {
		got := on.Lead(Warn, text)
		if marked(got) != want {
			t.Errorf("%q\n应当是 %q\n得到了 %q", text, want, marked(got))
		}
		if strip := escapes.ReplaceAllString(got, ""); strip != text {
			t.Errorf("去掉转义之后应当一字不差：%q，得到 %q", text, strip)
		}
		if got := (Paint{}).Lead(Warn, text); got != text {
			t.Errorf("关着时应当原样返回：%q，得到 %q", text, got)
		}
	}
	if got := marked(on.Prose("看状态 whale status。\n  whale doctor\n")); got != "看状态 {whale status}。\n  {whale doctor}\n" {
		t.Errorf("没有要强调的开头时只标出命令：%q", got)
	}
}

func TestTake(t *testing.T) {
	for _, c := range []struct {
		args, rest []string
		asked      string
	}{
		{[]string{"status"}, []string{"status"}, ""},
		{[]string{"--color=always", "status", "--json"}, []string{"status", "--json"}, Always},
		{[]string{"--color", "never", "status"}, []string{"status"}, Never},
		{[]string{"--color=always", "--color=auto"}, []string{}, Auto},
		// Like --system, it stands in front of the command.
		{[]string{"status", "--color=always"}, []string{"status", "--color=always"}, ""},
	} {
		asking(t, "")
		rest, e := Take(c.args)
		if e != nil || !slices.Equal(rest, c.rest) || Asked != c.asked {
			t.Errorf("%q 应当留下 %q 并记下 %q：得到 %q、%q、%v", c.args, c.rest, c.asked, rest, Asked, e)
		}
	}
	for _, args := range [][]string{{"--color"}, {"--color="}, {"--color=pink", "status"}, {"--color", "status"}} {
		asking(t, "")
		var use *exit.UsageError
		if _, e := Take(args); !errors.As(e, &use) || !strings.Contains(e.Error(), "always") || Asked != "" {
			t.Errorf("%q 应当说明可以填什么：%v，记下了 %q", args, e, Asked)
		}
	}
}
