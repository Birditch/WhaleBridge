package integration

import (
	"os"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/tunnel"
)

// A device that has just dropped off is waited for by the relay. "whale
// connect --stdio" asked why nothing had come back only once that wait was
// over, and the relay waited as long again before it answered: ssh sat for
// twice the relay's wait before it said that the computer is not there. The
// reason is asked while the connection still waits, so it is there when the
// one wait ends. What is said, and the exit status, stay as they were.
func TestStdioAsksWhyWhileItWaits(t *testing.T) {
	const wait = 2 * time.Second
	r := hubStage(t, nil)
	r.restart(func(c *tunnel.Config) { c.Wait = wait })
	enrolDesk(t, r, "laptop")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	fleet := r.run(home)
	r.ready(home, "echo")

	// The command waits as long as the relay does, as it does outside a test,
	// and asks soon enough for the two waits to be told apart.
	quick, ask := agent.Adjust, cli.StdioAsk
	agent.Adjust = func(c *tunnel.Config) { quick(c); c.Wait = wait }
	cli.StdioAsk = 100 * time.Millisecond
	// Nothing is typed into it: its input ends at once, wherever the tests run.
	nothing, e := os.Open(os.DevNull)
	must(t, e)
	keyboard := os.Stdin
	os.Stdin = nothing
	t.Cleanup(func() {
		agent.Adjust, cli.StdioAsk, os.Stdin = quick, ask, keyboard
		nothing.Close()
	})

	// The device is there and the service has nothing to say: no complaint.
	if code, out, said := typed(t, "connect", "home/echo", "--stdio"); code != 0 || out != "" || said != "" {
		t.Fatalf("接得上而对方没有话说，不是错误：%d %q %q", code, out, said)
	}

	fleet.Close()
	gone := false
	for end := time.Now().Add(5 * time.Second); !gone && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		at := r.relay.Engine().Peek(added.Seen.ID)
		gone = at != nil && !at.Snapshot().Online
	}
	if !gone {
		t.Fatal("中继没有发现设备离线")
	}
	start := time.Now()
	code, out, said := typed(t, "connect", "home/echo", "--stdio")
	took := time.Since(start)
	if code != 1 || out != "" || !strings.Contains(said, "没能接上 home/echo：被连接的电脑没有连上中继") {
		t.Fatalf("设备刚离线时应当说明原因，标准输出不写一个字节：%d %q %q", code, out, said)
	}
	if took < wait-wait/4 {
		t.Fatalf("设备刚离线时，中继应当先等它回来：只用了 %v", took)
	}
	if took > wait+wait/2 {
		t.Fatalf("原因应当在等待期间就问，不该再等一遍：用了 %v，中继只等 %v", took, wait)
	}
}
