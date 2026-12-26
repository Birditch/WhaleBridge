package integration

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

var escapes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// measured is what differs between two runs of the same command: how long
// something took, and the port the system picked for it. A connection on this
// computer may take too little to be measured, and then has no line.
var measured = regexp.MustCompile(`(?m)^  TCP  .*\n|[0-9.]+ ms|127\.0\.0\.1:[0-9]+`)

// words is a text without its colours and without what was measured.
func words(s string) string { return measured.ReplaceAllString(escapes.ReplaceAllString(s, ""), "") }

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
	if code2 != code || words(out2) != words(out) || words(said2) != words(said) {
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

// What a computer tells the hub is a list like any other: a title, and labels
// that stand back behind what they are about.
func TestFactsInColour(t *testing.T) {
	sit(t, "mini")
	out, _ := inColour(t, "facts")
	if !strings.HasPrefix(out, "\x1b[1m这台电脑会告诉门户的全部情况\x1b[0m") || !strings.Contains(out, "\n  \x1b[2m鲸桥版本  \x1b[0m  "+version.Current+"\n") {
		t.Fatalf("标题和标签应当有样式，值没有：%q", out)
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
	for _, args := range [][]string{{"version", "--json"}, {"status", "--json"}, {"doctor", "--json"}, {"facts", "--json"}, {"service", "templates", "--json"}} {
		if _, out, _ := typed(t, append([]string{"--color=always"}, args...)...); strings.Contains(out, "\x1b") || !strings.HasPrefix(out, "{") {
			t.Fatalf("whale %s 是给程序读的，不应有颜色：%q", strings.Join(args, " "), out)
		}
	}
	// The installers, the deploy script and an update of an earlier version ask
	// a program which one it is, in the environment of whoever runs them, and
	// take the answer apart. An address is taken as it is printed.
	term.Asked = ""
	for name, value := range map[string]string{"FORCE_COLOR": "1", "CLICOLOR_FORCE": "1", "WHALE_COLOR": "always"} {
		t.Setenv(name, value)
		for _, args := range [][]string{{"version"}, {"--version"}} {
			if _, out, _ := typed(t, args...); out != version.Banner()+"\n" {
				t.Fatalf("环境里有 %s 时，别的程序读到的版本也应当是原样的：%q", name, out)
			}
		}
	}
	if out, _ := inColour(t, "version"); !strings.HasPrefix(out, "\x1b[1mWhaleBridge "+version.Current+"\x1b[0m\x1b[2m ") {
		t.Fatalf("写明 --color=always 时版本应当有样式：%q", out)
	}
	t.Setenv("FORCE_COLOR", "1")
	// What the service says as it ends is in its log.
	if _, _, said := typed(t, "daemon", "extra"); strings.Contains(said, "\x1b") || said == "" {
		t.Fatalf("后台服务的话会进日志，不应有颜色：%q", said)
	}
}

// The state of this computer, of its background service and of each service
// it offers stand out by how they are doing. The words are the same without.
func TestStatusInColour(t *testing.T) {
	uncoloured(t)
	const ok, wait, bad = "\x1b[32m", "\x1b[33m", "\x1b[31m"
	var up agent.Standing
	up.Agent.Installed, up.Agent.Running, up.Agent.PID = true, true, 7
	running := up.Agent
	show := func(o agent.Standing) string {
		t.Helper()
		term.Asked = ""
		plain := statusOf(o)
		term.Asked = term.Always
		out := statusOf(o)
		if strings.Contains(plain, "\x1b") || escapes.ReplaceAllString(out, "") != plain {
			t.Fatalf("加上颜色之后状态应当一字不差：\n%q\n%q", plain, out)
		}
		return out
	}
	for name, c := range map[string]struct {
		o    agent.Standing
		want string
	}{
		"已连上":   {agent.Standing{Online: true, Relay: "relay.example:443"}, ok + "已连上中继 relay.example:443\x1b[0m\n"},
		"正在重试":  {agent.Standing{Relay: "relay.example:443", Agent: running}, wait + "没有连上中继 relay.example:443，正在重试\x1b[0m。\x1b[36mwhale doctor\x1b[0m 可以看"},
		"没有在运行": {agent.Standing{}, bad + "没有连接\x1b[0m：后台服务没有在运行。运行 \x1b[36mwhale start\x1b[0m 启动"},
		"被停掉的":  {agent.Standing{Stopped: true}, wait + "没有连接\x1b[0m："},
		"被移除的":  {agent.Standing{Reason: "device_removed", Problem: "x"}, bad + "这台设备已经从账号里移除\x1b[0m。"},
		"后台服务":  {agent.Standing{Online: true, Agent: running}, "\x1b[2m后台服务\x1b[0m  " + ok + "运行中\x1b[0m（进程 7）"},
		"有新版本":  {agent.Standing{Online: true, Offered: "99.0.0"}, "\x1b[36m有新版本 99.0.0\x1b[0m："},
	} {
		if out := show(c.o); !strings.Contains(out, c.want) || !strings.HasPrefix(out, "\x1b[1m鲸桥 ") {
			t.Fatalf("%s的状态里应当有 %q：%q", name, c.want, out)
		}
	}
	for state, style := range map[string]string{"ready": ok, "paused": wait, "not_served": wait, "device_offline": wait, "no_slots": wait, "target_down": bad, "quota": bad, "": "", "something-new": ""} {
		v := agent.Offered{Name: "whale db", Proto: "http", Mode: "login", State: state, Local: "reachable", Target: "127.0.0.1:5432", Address: "https://db.example"}
		out := show(agent.Standing{Online: true, Services: []agent.Offered{v}})
		if !strings.Contains(out, "\x1b[2m状态\x1b[0m  "+style+string([]rune(agent.StateText(v))[:2])) {
			t.Fatalf("服务的状态是 %q 时样式应当是 %q：%q", state, style, out)
		}
		// A name is a name, whatever it looks like.
		if !strings.Contains(out, "\x1b[1mwhale db\x1b[0m（http，") || !strings.Contains(out, "\x1b[36mhttps://db.example\x1b[0m") {
			t.Fatalf("服务的名字应当加粗，地址应当醒目：%q", out)
		}
	}
	// A target that does not answer is broken, also while the hub is silent.
	if out := show(agent.Standing{Services: []agent.Offered{{Name: "db", Proto: "tcp", Local: "unreachable", Target: "127.0.0.1:1"}}}); !strings.Contains(out, bad+"目标没有在运行\x1b[0m") {
		t.Fatalf("目标连不上时应当标红：%q", out)
	}
}

// styled fails the test unless the text has every one of these pieces.
func styled(t *testing.T, name, out string, pieces ...string) {
	t.Helper()
	for _, piece := range pieces {
		if !strings.Contains(out, piece) {
			t.Fatalf("whale %s 里应当有 %q：%q", name, piece, out)
		}
	}
}

// What looks into a fault marks what holds and what does not, in the words
// and marks it always had.
func TestDiagnosesInColour(t *testing.T) {
	r := hubStage(t, nil)
	_, _, m := enrolDesk(t, r, "mini")
	r.run(m)
	r.ready(m, "orca")
	out, _ := inColour(t, "doctor") // no background service at this desk, which is the one thing it finds
	styled(t, "doctor", out, "\x1b[32m✓\x1b[0m \x1b[1m登录\x1b[0m：", "\x1b[31m✗\x1b[0m \x1b[1m后台服务\x1b[0m：没有在运行\n    \x1b[36m→\x1b[0m \x1b[36mwhale start\x1b[0m\n", "\x1b[31m有 1 项没有通过\x1b[0m。")
	out, _ = inColour(t, "netcheck")
	styled(t, "netcheck", out, "\x1b[1m门户\x1b[0m "+r.base, "\x1b[32m通\x1b[0m，", "\x1b[32m中继接受这台电脑的证书\x1b[0m")
	out, _ = inColour(t, "relay", "status")
	styled(t, "relay status", out, "\x1b[1m中继\x1b[0m ", "\x1b[2mTLS 1.3\x1b[0m ")
	out, _ = inColour(t, "relay", "list")
	styled(t, "relay list", out, "\x1b[32m← 这台设备在用\x1b[0m")
	out, _ = inColour(t, "ping", "orca", "-c", "1")
	styled(t, "ping", out, "mini/orca：\x1b[32m通\x1b[0m，")
	r.echo.Close()
	out, _ = inColour(t, "ping", "orca", "-c", "1")
	styled(t, "ping", out, "mini/orca：\x1b[31m不通\x1b[0m，")
	out, _ = inColour(t, "doctor")
	styled(t, "doctor", out, "\x1b[31m✗\x1b[0m \x1b[1m服务 orca\x1b[0m：", "\x1b[36mwhale service update orca --target\x1b[0m 改到")
}

// Names stand out in a list, and the state of each thing in it by how it is
// doing. Columns are where they were: they are padded before they are styled.
func TestListsInColour(t *testing.T) {
	r := hubStage(t, nil)
	_, _, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	laptop, e := r.device(r.newKey(alice, "enroll"), "laptop", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	_, e = r.offer(laptop, "tcp", "db", "")
	must(t, e)
	r.run(m)
	address := r.ready(m, "orca").Address
	out, _ := inColour(t, "service", "list")
	styled(t, "service list", out, "\x1b[1morca\x1b[0m（ws，", "  \x1b[2m状态\x1b[0m  \x1b[32m可以访问\x1b[0m\n", "  \x1b[2m地址\x1b[0m  \x1b[36m"+address+"\x1b[0m\n")
	out, _ = inColour(t, "service", "list", "--all")
	styled(t, "service list --all", out, "\x1b[1mmini\x1b[0m（这一台）  \x1b[32m在线\x1b[0m", "\x1b[1mlaptop\x1b[0m  \x1b[33m离线\x1b[0m，",
		"    \x1b[1mdb            \x1b[0m tcp   私有，\x1b[33m设备不在线\x1b[0m\n", "    \x1b[1morca          \x1b[0m ws    凭地址访问，\x1b[32m可以访问\x1b[0m\n")
	out, _ = inColour(t, "service", "info", "laptop/db")
	styled(t, "service info", out, "\x1b[1mlaptop/db\x1b[0m（tcp，", "\x1b[36mwhale connect laptop/db\x1b[0m\n")
	out, _ = inColour(t, "device", "list")
	styled(t, "device list", out, "\x1b[1mmini\x1b[0m（这一台）  \x1b[32m在线\x1b[0m\x1b[2m  whale "+version.Current)
	out, _ = inColour(t, "device", "info", "laptop")
	styled(t, "device info", out, "  \x1b[2mID  \x1b[0m  d-", "  \x1b[2m服务\x1b[0m  \x1b[1mdb\x1b[0m（tcp，私有）\x1b[33m设备不在线\x1b[0m\n")
	out, _ = inColour(t, "service", "templates")
	styled(t, "service templates", out, "  \x1b[1mssh   \x1b[0m SSH 登录（端口 22）\n         \x1b[2mtcp，私有，默认 127.0.0.1:22\x1b[0m\n")
	// Scripts take the address as it is printed.
	if _, out, _ = typed(t, "--color=always", "service", "address", "orca"); out != address+"\n" {
		t.Fatalf("地址要能被脚本原样拿去用：%q", out)
	}
	// What was done is said in green, what to mind in yellow.
	_, out, _ = typed(t, "--color=always", "service", "add", "tcp", "5999", "--name", "extra")
	styled(t, "service add", out, "\x1b[32m已接出服务 extra\x1b[0m（tcp，", "\n  \x1b[36mwhale connect mini/extra --listen 127.0.0.1:<端口>\x1b[0m\n", "\x1b[33m注意\x1b[0m：后台服务没有在运行")
	_, out, _ = typed(t, "--color=always", "service", "disable", "extra")
	styled(t, "service disable", out, "\x1b[32m已暂停服务 extra\x1b[0m：", "恢复：\x1b[36mwhale service enable extra\x1b[0m\n")
	_, out, _ = typed(t, "--color=always", "service", "remove", "extra", "--yes")
	styled(t, "service remove", out, "\x1b[32m已移除服务 extra\x1b[0m。\n")
}

// Signing in puts forward the two things a person needs: the address to open
// and the code to compare. With --json they go where the person reads them,
// and that stream is asked by itself.
func TestSigningInInColour(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	agent.Browse = func(link string) bool { go r.approve(alice, true, nil)(link); return true }
	t.Setenv("WHALE_HUB", r.base)
	wait := agent.ReachWait
	t.Cleanup(func() { agent.ReachWait = wait })
	agent.ReachWait = 100 * time.Millisecond
	link := regexp.MustCompile("\n  \x1b\\[36m" + regexp.QuoteMeta(r.base) + "/link\\?code=(\\S{9})\x1b\\[0m\n\n\x1b\\[2m验证码\x1b\\[0m  \x1b\\[1m(\\S{9})\x1b\\[0m\n")
	uncoloured(t)
	code, out, said := typed(t, "--color=always", "login", "--no-service")
	if found := link.FindStringSubmatch(out); code != 0 || found == nil || found[1] != found[2] {
		t.Fatalf("登录时地址和验证码应当醒目：%d %q %q", code, out, said)
	}
	styled(t, "login", out, "\x1b[32m已确认，账号 alice\x1b[0m。\n", "\x1b[32m已登录\x1b[0m：mini\n", "\x1b[1m下一步\x1b[0m：", "service add ssh\x1b[0m          SSH\n")
	term.Asked = ""
	if _, out, _ = typed(t, "logout"); strings.Contains(out, "\x1b") {
		t.Fatalf("没有要求颜色时不应有：%q", out)
	}
	if code, out, said = typed(t, "login", "--no-service"); code != 0 || strings.Contains(out+said, "\x1b") || !strings.Contains(out, "\n\n验证码  ") {
		t.Fatalf("不是写给终端的登录过程不应有颜色：%d %q %q", code, out, said)
	}
	_, out, _ = typed(t, "--color=always", "update", "--auto", "off")
	styled(t, "update --auto off", out, "\x1b[32m已关闭自动更新\x1b[0m。需要时运行 \x1b[36mwhale update\x1b[0m。\n")
	if d.live {
		t.Fatal("--no-service 不应装上后台服务")
	}
}
