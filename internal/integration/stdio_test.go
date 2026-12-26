package integration

import (
	"os"
	"path/filepath"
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

// "whale connect --stdio" carries one connection and ends: what ssh starts
// for every session. It lets that connection wait a moment for the direct
// one. Where the wait got it nothing, the next command does not wait, until
// somebody asks for it by name or the note is old.
func TestStdioRemembersWhereWaitingGotItNothing(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, _ := enrolDesk(t, r, "laptop")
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

	const words = "hello over there\n"
	typing := filepath.Join(t.TempDir(), "typing")
	must(t, os.WriteFile(typing, []byte(words), 0600))
	keyboard, ask := os.Stdin, cli.StdioAsk
	t.Cleanup(func() { os.Stdin, cli.StdioAsk = keyboard, ask })
	// say runs the command with something to say, and reports whether what
	// was said passed through the relay.
	say := func(args ...string) (relayed bool) {
		t.Helper()
		f, e := os.Open(typing)
		must(t, e)
		defer f.Close()
		os.Stdin = f
		before := r.carried(id)
		code, out, said := typed(t, append([]string{"connect", "home/echo", "--stdio"}, args...)...)
		if code != 0 || out != words || said != "" {
			t.Fatalf("whale connect --stdio %v 应当把话带到并带回来：%d %q %q", args, code, out, said)
		}
		return r.carried(id) != before
	}
	note := filepath.Join(dir, "direct.json")

	if say() {
		t.Fatal("两台电脑连得上，这条连接应当走直连")
	}
	if _, e := os.Stat(note); e == nil {
		t.Fatal("直连成了，没有什么要记的")
	}
	// A command that cannot wait goes through the relay, and says so to the
	// ones after it.
	cli.StdioAsk = time.Microsecond
	if !say() {
		t.Fatal("等不到直连的连接应当经过中继")
	}
	cli.StdioAsk = ask
	if agent.DirectLikely(dir, id) || !agent.DirectLikely(dir, "s-another") {
		t.Fatalf("应当记下这条线路上等直连没有等到，别的线路不受影响：%s", content(note))
	}
	if info, e := os.Stat(note); e != nil || info.Mode().Perm()&0077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("记下来的内容只该本人能读：%v %v", info, e)
	}
	if !say() {
		t.Fatal("记着等直连没有等到，这一次不该再等")
	}
	// Asked for by name it is tried all the same, and what works is no
	// longer held against the route.
	if say("--direct", "auto") {
		t.Fatal("写明 --direct auto 就应当去试直连")
	}
	if !agent.DirectLikely(dir, id) {
		t.Fatalf("直连成了，之前记的就该划掉：%s", content(note))
	}
	if say() {
		t.Fatal("划掉之后应当照常直连")
	}
	// Kept to the relay because it was told to: that is nothing to remember.
	if !say("--direct", "off") || !agent.DirectLikely(dir, id) {
		t.Fatalf("--direct off 应当经中继，并且不留下任何记录：%s", content(note))
	}
	// A note that cannot be read says nothing, and one from another network
	// neither.
	must(t, os.WriteFile(note, []byte("{not json"), 0600))
	if !agent.DirectLikely(dir, id) {
		t.Fatal("读不懂的记录应当当作没有")
	}
	agent.RememberDirect(dir, id, false)
	if agent.DirectLikely(dir, id) {
		t.Fatal("坏掉的记录应当被新的替换")
	}
	must(t, os.WriteFile(note, []byte(`{"network":"somewhere-else","none":{"`+id+`":"`+time.Now().UTC().Format(time.RFC3339)+`"}}`), 0600))
	if !agent.DirectLikely(dir, id) {
		t.Fatal("换了网络，在别处记下的不算数")
	}
}
