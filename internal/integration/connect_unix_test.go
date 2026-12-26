//go:build unix

package integration

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/tunnel"
)

// "whale connect" keeps connections to the relay ready before anybody asks
// for one: as many as it is told to, and ConnectPool of them when it is not
// told. There are as many again after one has carried a request, and none
// once the command has ended.
func TestConnectKeepsConnectionsReady(t *testing.T) {
	r := hubStage(t, nil)
	_, _, laptop := enrolDesk(t, r, "laptop")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	r.run(home)
	r.ready(home, "echo")
	// The stage keeps every engine it starts small. How many connections this
	// command keeps ready is the subject here, so that is left as it asked.
	small := agent.Adjust
	agent.Adjust = func(c *tunnel.Config) {
		asked := c.Pool
		small(c)
		c.Pool = asked
	}
	t.Cleanup(func() { agent.Adjust = small })
	// What the relay holds for the service is what the option costs it.
	held := func() int {
		if at := r.relay.Engine().Peek(added.Seen.ID); at != nil {
			return at.Snapshot().Warm
		}
		return 0
	}
	settles := func(want int) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if held() == want {
				return true
			}
		}
		return false
	}
	// A probe and a single stream keep one, as before.
	if cfg, e := cli.AccessTo(laptop, added.Seen.ID, ""); e != nil || cfg.Pool != 1 {
		t.Fatalf("探测只需要一条预备连接：%v", e)
	}

	// The command ends as it does at a terminal, with Ctrl-C. This process is
	// the command, so for as long as the test runs it takes the signal itself
	// and nothing ends with one that comes late.
	late := make(chan os.Signal, 1)
	signal.Notify(late, os.Interrupt)
	t.Cleanup(func() { signal.Stop(late) })

	for _, c := range []struct {
		want int
		args []string
	}{
		{cli.ConnectPool, nil},
		{1, []string{"--pool", "1"}},
		{7, []string{"--pool", "7"}},
	} {
		l := listener(t)
		local := l.Addr().String()
		l.Close()
		wrong := make(chan string, 1)
		go func() {
			defer func() { _ = syscall.Kill(syscall.Getpid(), syscall.SIGINT) }()
			wrong <- func() string {
				if !settles(c.want) {
					return fmt.Sprintf("中继上应当有 %d 条预备连接，实际 %d 条", c.want, held())
				}
				// Whatever else it was going to open is open by now.
				time.Sleep(300 * time.Millisecond)
				if n := held(); n != c.want {
					return fmt.Sprintf("中继上应当只有 %d 条预备连接，实际 %d 条", c.want, n)
				}
				for end := time.Now().Add(5 * time.Second); !comesBack(t, local, "through-the-ready-one"); {
					if time.Now().After(end) {
						return "数据没有经过这个端口回来"
					}
					time.Sleep(20 * time.Millisecond)
				}
				if !settles(c.want) {
					return fmt.Sprintf("用掉一条之后应当补回 %d 条，实际 %d 条", c.want, held())
				}
				return ""
			}()
		}()
		code, out, said := typed(t, append([]string{"connect", "home/echo", "--listen", local}, c.args...)...)
		if why := <-wrong; why != "" || code != 0 || said != "" {
			t.Fatalf("whale connect %s：%s（退出码 %d，%q，%q）", strings.Join(c.args, " "), why, code, out, said)
		}
		if !strings.Contains(out, "已接上 home/echo") || !strings.Contains(out, "端到端探测通过") {
			t.Fatalf("应当说明接上了哪个服务、探测是否通过：%q", out)
		}
		if !settles(0) {
			t.Fatalf("命令结束后中继上不应再有它的预备连接，还有 %d 条", held())
		}
	}
}

// "whale connect" says when its connections stop passing through the relay,
// keeps to the relay when told to, and to the direct connection alone when
// told that.
func TestConnectSaysWhichWayItGoes(t *testing.T) {
	r := hubStage(t, nil)
	enrolDesk(t, r, "laptop")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	id := added.Seen.ID
	meets(t)
	r.run(home)
	r.ready(home, "echo")
	late := make(chan os.Signal, 1)
	signal.Notify(late, os.Interrupt)
	t.Cleanup(func() { signal.Stop(late) })

	const direct, only = "已直连（同一个网络内）", "只走直连"
	for _, c := range []struct {
		args   []string
		says   []string
		silent []string
	}{
		{nil, []string{direct}, []string{only}},
		{[]string{"--direct", "auto"}, []string{direct}, []string{only}},
		{[]string{"--direct", "only"}, []string{direct, only}, nil},
		{[]string{"--direct", "off"}, nil, []string{direct, only, "直连"}},
	} {
		l := listener(t)
		local := l.Addr().String()
		l.Close()
		wrong := make(chan string, 1)
		go func() {
			defer func() { _ = syscall.Kill(syscall.Getpid(), syscall.SIGINT) }()
			wrong <- func() string {
				within := func(f func() bool) bool {
					for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
						if f() {
							return true
						}
					}
					return false
				}
				if !within(func() bool { return comesBack(t, local, "whichever-way") }) {
					return "数据没有经过这个端口回来"
				}
				if len(c.says) == 0 {
					before := r.carried(id)
					time.Sleep(500 * time.Millisecond)
					if !comesBack(t, local, "by-the-relay") || r.carried(id) == before || r.arranged(id) != 0 {
						return fmt.Sprintf("不直连时数据应当经过中继，中继上不该有直连：%d 条", r.arranged(id))
					}
					return ""
				}
				if !within(func() bool { return r.arranged(id) == 1 }) {
					return "没有直连上"
				}
				before := r.carried(id)
				if !comesBack(t, local, "straight-across") || r.carried(id) != before {
					return "直连之后数据不该再经过中继"
				}
				// It looks every now and then, and says what it sees.
				time.Sleep(700 * time.Millisecond)
				return ""
			}()
		}()
		code, out, said := typed(t, append([]string{"connect", "home/echo", "--listen", local}, c.args...)...)
		if why := <-wrong; why != "" || code != 0 || said != "" {
			t.Fatalf("whale connect %s：%s（退出码 %d，%q，%q）", strings.Join(c.args, " "), why, code, out, said)
		}
		for _, text := range c.says {
			if !strings.Contains(out, text) {
				t.Fatalf("whale connect %s 应当说“%s”：%q", strings.Join(c.args, " "), text, out)
			}
		}
		for _, text := range c.silent {
			if strings.Contains(out, text) {
				t.Fatalf("whale connect %s 不该提到“%s”：%q", strings.Join(c.args, " "), text, out)
			}
		}
		for end := time.Now().Add(5 * time.Second); r.arranged(id) != 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("命令结束后中继上不应再有它的直连，还有 %d 条", r.arranged(id))
			}
		}
	}
}
