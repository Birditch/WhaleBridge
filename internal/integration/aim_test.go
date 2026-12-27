package integration

import (
	"encoding/json"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/templates"
)

// greeter is a program on this computer that says something to whoever
// connects, piece by piece, or nothing, and then keeps the connection.
func greeter(t *testing.T, says ...string) (port string) {
	t.Helper()
	l := listener(t)
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
			go func() {
				for i, piece := range says {
					if i > 0 {
						time.Sleep(50 * time.Millisecond)
					}
					if piece != "" {
						c.Write([]byte(piece))
					}
				}
			}()
		}
	}()
	_, port, _ = net.SplitHostPort(l.Addr().String())
	return port
}

// nobodyAt is a port of this computer at which nothing listens.
func nobodyAt(t *testing.T) string {
	t.Helper()
	l := listener(t)
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	return port
}

// usually moves a template's usual port for one test: what the computer the
// tests run on has at 22 is nothing a test may depend on, or touch.
func usually(t *testing.T, name, port string) {
	t.Helper()
	i := slices.IndexFunc(templates.All, func(v templates.Template) bool { return v.Name == name })
	was := templates.All[i].Port
	templates.All[i].Port, _ = strconv.Atoi(port)
	t.Cleanup(func() { templates.All[i].Port = was })
}

// asked is what the person at the terminal was told and asked, in order.
type asked struct{ found, questions []string }

// answering puts a person at the terminal who types these lines, one for each
// question. A question beyond them fails the test.
func answering(t *testing.T, lines ...string) *asked {
	t.Helper()
	was, a := cli.Ask, &asked{}
	t.Cleanup(func() { cli.Ask = was })
	cli.Ask = func(found, question string) (string, bool) {
		a.found, a.questions = append(a.found, found), append(a.questions, question)
		if len(a.questions) > len(lines) {
			t.Errorf("多问了一次：%q %q", found, question)
			return "q", true
		}
		return lines[len(a.questions)-1], true
	}
	return a
}

// leads is where the service of that name on the current desk leads, "" when
// there is none.
func leads(t *testing.T, dir, name string) string {
	t.Helper()
	for _, s := range mustOpen(t, dir).State.Services {
		if s.Name == name {
			return s.Target
		}
	}
	return ""
}

// A service asked for without a port is not simply pointed at the usual one:
// that port is looked at first. What answers there as a program of the kind
// does is taken without a word.
func TestUsualPortIsLookedAtFirst(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, _ := enrolDesk(t, r, "mini")
	cli.TargetWait = 400 * time.Millisecond
	t.Cleanup(func() { cli.TargetWait = 2 * time.Second })
	gone := func(name string) {
		t.Helper()
		if code, out, said := typed(t, "service", "remove", name, "--yes"); code != 0 {
			t.Fatalf("移除 %s：%d %q %q", name, code, out, said)
		}
	}
	finding := "端口上现在没有程序在等连接"

	// The real thing at the usual port: nobody is asked, nothing is remarked.
	ssh := greeter(t, "SSH-2.0-OpenSSH_9.9\r\n")
	usually(t, "ssh", ssh)
	a := answering(t)
	code, out, said := typed(t, "service", "add", "ssh")
	if code != 0 || said != "" || len(a.questions) != 0 || !strings.Contains(out, "已接出服务 ssh") || strings.Contains(out, "不像是") || strings.Contains(out, finding) || leads(t, dir, "ssh") != "127.0.0.1:"+ssh {
		t.Fatalf("常用端口上就是 SSH 时应当直接接出：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")

	// Nothing at the usual port, and the person says where it is instead.
	usually(t, "ssh", nobodyAt(t))
	usual := strconv.Itoa(templates.Of("ssh").Port)
	a = answering(t, ssh)
	code, out, said = typed(t, "service", "add", "ssh")
	if code != 0 || said != "" || len(a.questions) != 1 || !strings.Contains(a.found[0], "这台电脑的 "+usual+" "+finding) || !strings.Contains(a.questions[0], "直接回车就按 "+usual+" 接出") ||
		!strings.Contains(out, "→ 127.0.0.1:"+ssh+"\n") || strings.Contains(out, finding) || leads(t, dir, "ssh") != "127.0.0.1:"+ssh {
		t.Fatalf("常用端口上没有程序时应当问端口，并按回答接出：%d %q %q %+v", code, out, said, a)
	}
	// How it is switched on is said for the system this is, where the
	// template knows.
	if how := templates.Of("ssh").Start[runtime.GOOS]; how != "" && !strings.HasSuffix(a.found[0], "\n"+how) {
		t.Fatalf("应当说明在这个系统上怎么打开它：%q", a.found[0])
	}
	gone("ssh")

	// What is typed is read as carefully as what is written on the command
	// line, and the port given is looked at like the usual one: a program
	// that does not begin as SSH does is said to be something else. The
	// person may still have it their way.
	web := greeter(t, "HTTP/1.1 400 Bad Request\r\n\r\n")
	a = answering(t, "不是端口", "192.168.1.5:22", web, "")
	code, out, said = typed(t, "service", "add", "ssh")
	if code != 0 || said != "" || len(a.questions) != 4 || !strings.Contains(a.found[1], usual+" "+finding) || !strings.Contains(a.found[2], usual+" "+finding) ||
		!strings.Contains(a.found[3], "这台电脑的 "+web+" 端口上有程序，但不像是 ssh 服务") || !strings.Contains(a.found[3], "“SSH-”") || !strings.Contains(a.questions[3], "直接回车就按 "+web+" 接出") ||
		!strings.Contains(out, "目标请写成") || !strings.Contains(out, "→ 127.0.0.1:"+web+"\n") || leads(t, dir, "ssh") != "127.0.0.1:"+web {
		t.Fatalf("回答要照样检查，最后听人的：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")

	// A program that takes the connection and says nothing is not SSH either.
	usually(t, "ssh", greeter(t, ""))
	a = answering(t, "")
	if code, out, said = typed(t, "service", "add", "ssh"); code != 0 || len(a.questions) != 1 || !strings.Contains(a.found[0], "不像是 ssh 服务") || leads(t, dir, "ssh") != "127.0.0.1:"+strconv.Itoa(templates.Of("ssh").Port) {
		t.Fatalf("不出声的程序不算 SSH，直接回车仍按常用端口：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")

	// Calling it off makes nothing, here or at the hub.
	usually(t, "ssh", nobodyAt(t))
	a = answering(t, "Q")
	code, out, said = typed(t, "service", "add", "ssh")
	if code == 0 || len(a.questions) != 1 || !strings.Contains(said, "已取消，没有接出服务") || strings.Contains(out, "已接出") || leads(t, dir, "ssh") != "" {
		t.Fatalf("取消之后不应留下服务：%d %q %q", code, out, said)
	}
	if _, list, _ := typed(t, "service", "list", "--json"); strings.Contains(list, `"name":"ssh"`) {
		t.Fatalf("取消之后门户上不应有这个服务：%s", list)
	}

	// A port that was written out is the writer's word: it is not looked at,
	// and nobody is asked.
	a = answering(t)
	written := nobodyAt(t)
	if code, out, said = typed(t, "service", "add", "ssh", written); code != 0 || said != "" || len(a.questions) != 0 || strings.Contains(out, finding) || leads(t, dir, "ssh") != "127.0.0.1:"+written {
		t.Fatalf("写明的端口照写的接出：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")

	// An SSH server may say a line of its own before its version, and one
	// that sends its first words in pieces is the same server.
	usually(t, "ssh", greeter(t, "ready when you are\r\nSSH-2.0-OpenSSH_9.9\r\n"))
	a = answering(t)
	if code, out, said = typed(t, "service", "add", "ssh"); code != 0 || said != "" || len(a.questions) != 0 || strings.Contains(out, "不像是") {
		t.Fatalf("版本之前多说一行的 SSH 也是 SSH：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")
	usually(t, "ssh", greeter(t, "SS", "H-2.0-dropbear\r\n"))
	if code, out, said = typed(t, "service", "add", "ssh"); code != 0 || said != "" || len(a.questions) != 0 || strings.Contains(out, "不像是") {
		t.Fatalf("开头分两次发来的 SSH 也是 SSH：%d %q %q %+v", code, out, said, a)
	}
	gone("ssh")

	// A kind of program that waits to be spoken to counts as there once it
	// takes the connection.
	usually(t, "rdp", greeter(t, ""))
	a = answering(t)
	if code, out, said = typed(t, "service", "add", "rdp"); code != 0 || said != "" || len(a.questions) != 0 || strings.Contains(out, "不像是") {
		t.Fatalf("先等对方开口的程序连得上就算在：%d %q %q", code, out, said)
	}
	gone("rdp")
}

// With nobody at the terminal the command does what it did before the look
// was there, so that no script stops working: the service is made at the
// usual port. What was found is said with it, and how to move it.
func TestUsualPortWithNobodyToAsk(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, _ := enrolDesk(t, r, "mini")
	cli.TargetWait = 400 * time.Millisecond
	t.Cleanup(func() { cli.TargetWait = 2 * time.Second })
	usually(t, "ssh", nobodyAt(t))
	usual := strconv.Itoa(templates.Of("ssh").Port)

	code, out, said := typed(t, "service", "add", "ssh")
	if code != 0 || said != "" || leads(t, dir, "ssh") != "127.0.0.1:"+usual ||
		!strings.Contains(out, "已接出服务 ssh") || !strings.Contains(out, "注意：这台电脑的 "+usual+" 端口上现在没有程序在等连接") ||
		!strings.Contains(out, "这个服务仍然按 127.0.0.1:"+usual+" 接出了。它在别的端口上的话，改过去："+agent.Invocation()+" service update ssh --target <端口>\n") ||
		strings.Contains(out, "输入端口后回车") || strings.Count(out, "没有程序在等连接") != 1 {
		t.Fatalf("没有人可问时照常接出，并说明看到了什么、怎么改：%d %q %q", code, out, said)
	}
	// The command it names does what it says.
	ssh := greeter(t, "SSH-2.0-OpenSSH_9.9\r\n")
	if code, out, said = typed(t, "service", "update", "ssh", "--target", ssh); code != 0 || leads(t, dir, "ssh") != "127.0.0.1:"+ssh {
		t.Fatalf("改端口：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "service", "remove", "ssh", "--yes"); code != 0 {
		t.Fatalf("移除：%d %q %q", code, out, said)
	}

	// For a program the answer is one JSON document, with what was found in
	// it, and nobody is asked even where somebody is.
	a := answering(t)
	usually(t, "ssh", greeter(t, "220 mail.example ESMTP\r\n"))
	usual = strconv.Itoa(templates.Of("ssh").Port)
	code, out, said = typed(t, "service", "add", "ssh", "--json")
	var got struct{ Name, Target, Note string }
	if e := json.Unmarshal([]byte(out), &got); e != nil || code != 0 || said != "" || len(a.questions) != 0 || got.Name != "ssh" || got.Target != "127.0.0.1:"+usual || !strings.Contains(got.Note, usual+" 端口上有程序，但不像是 ssh 服务") {
		t.Fatalf("--json 时不问人，把看到的写进 note：%d %q %q %v", code, out, said, e)
	}
}

// "whale up" with a template looks at the usual port the same way, and
// calling it off leaves the computer signed in with no service made.
func TestUpLooksAtTheUsualPort(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, _ := enrolDesk(t, r, "mini")
	cli.TargetWait = 400 * time.Millisecond
	t.Cleanup(func() { cli.TargetWait = 2 * time.Second })
	usually(t, "ssh", nobodyAt(t))

	a := answering(t, "q")
	code, out, said := typed(t, "up", "ssh", "--no-service")
	if code == 0 || len(a.questions) != 1 || !strings.Contains(said, "已取消，没有接出服务") || leads(t, dir, "ssh") != "" || agent.Survey(t.Context(), dir).ID == "" {
		t.Fatalf("取消之后登录还在，服务没有：%d %q %q", code, out, said)
	}
	ssh := greeter(t, "SSH-2.0-dropbear\r\n")
	a = answering(t, "127.0.0.1:"+ssh)
	code, out, said = typed(t, "up", "ssh", "--no-service")
	if code != 0 || said != "" || len(a.questions) != 1 || !strings.Contains(out, "已接出服务 ssh") || leads(t, dir, "ssh") != "127.0.0.1:"+ssh {
		t.Fatalf("whale up 应当按回答的端口接出：%d %q %q %+v", code, out, said, a)
	}
	// Once it is there, running it again asks nothing.
	a = answering(t)
	if code, out, said = typed(t, "up", "ssh", "--no-service"); code != 0 || len(a.questions) != 0 {
		t.Fatalf("已经接出的服务不再检查：%d %q %q", code, out, said)
	}
}
