//go:build unix

package integration

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"whalebridge/internal/hub"
)

// A "whale connect" that is running when the relay gets another address goes
// there too, and the port it opened stays the same.
func TestConnectFollowsTheRelay(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	enrolDesk(t, r, "laptop")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	// The other computer is at the new address already.
	home.State.Relay = next.at()
	r.run(home)
	r.ready(home, "echo")

	late := make(chan os.Signal, 1)
	signal.Notify(late, os.Interrupt)
	t.Cleanup(func() { signal.Stop(late) })
	l := listener(t)
	local := l.Addr().String()
	l.Close()
	passes := func() bool {
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if comesBack(t, local, "through") {
				return true
			}
		}
		return false
	}
	wrong := make(chan string, 1)
	go func() {
		defer func() { _ = syscall.Kill(syscall.Getpid(), syscall.SIGINT) }()
		wrong <- func() string {
			if !passes() {
				return "换地址之前就不通"
			}
			r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
			old.lose(true)
			if !passes() {
				return "换地址之后没有自己接上"
			}
			return ""
		}()
	}()
	code, out, said := typed(t, "connect", "home/echo", "--listen", local, "--direct", "off")
	if why := <-wrong; why != "" || code != 0 {
		t.Fatalf("%s（退出码 %d，%q，%q）", why, code, out, said)
	}
	if !strings.Contains(out+said, "中继换了地址："+next.at()) {
		t.Fatalf("应当说一声中继换了地址：%q %q", out, said)
	}
}
