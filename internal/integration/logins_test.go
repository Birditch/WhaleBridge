package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
)

// spoken collects what a login says, as it would read on the screen.
type spoken struct {
	mu    sync.Mutex
	lines []string
}

func (s *spoken) say(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, fmt.Sprintf(format, args...))
}

func (s *spoken) has(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Contains(strings.Join(s.lines, "\n"), part)
}

func loginsInTurn(t *testing.T) {
	t.Helper()
	old := agent.LoginRetry
	agent.LoginRetry = 10 * time.Millisecond
	t.Cleanup(func() { agent.LoginRetry = old })
}

// Two logins on one computer at the same time. The second waits for the
// first, and then finds the computer signed in: the hub has one device, and
// its key is the one that is on the disk.
func TestLoginsTakeTurns(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	loginsInTurn(t)
	dir, _ := platform.StateDir()
	lock := filepath.Join(dir, "login.lock")
	ctx := context.Background()

	// The first gets as far as the browser, where nobody answers yet.
	opened := make(chan string, 4)
	d.agree = func(link string) { opened <- link }
	first, second := make(chan error, 1), make(chan error, 1)
	go func() {
		_, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
		first <- e
	}()
	var link string
	select {
	case link = <-opened:
	case e := <-first:
		t.Fatalf("第一条登录应当等在浏览器那一步：%v", e)
	case <-time.After(10 * time.Second):
		t.Fatal("第一条登录没有打开浏览器")
	}
	held, e := os.Stat(lock)
	must(t, e)

	// The second neither asks the hub nor opens a browser. It says what it
	// is waiting for.
	var told spoken
	go func() {
		_, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: told.say})
		second <- e
	}()
	eventually(t, func() bool { return told.has("另一条 whale 命令正在登录") })
	select {
	case l := <-opened:
		t.Fatalf("第二条登录不应当再打开浏览器：%s", l)
	case e := <-second:
		t.Fatalf("第二条登录应当等着：%v", e)
	case <-time.After(100 * time.Millisecond):
	}

	// The person agrees, once.
	r.approve(alice, true, nil)(link)
	for i, done := range []chan error{first, second} {
		select {
		case e := <-done:
			must(t, e)
		case <-time.After(10 * time.Second):
			t.Fatalf("第 %d 条登录没有结束", i+1)
		}
	}
	select {
	case l := <-opened:
		t.Fatalf("第二条登录不应当再打开浏览器：%s", l)
	default:
	}
	if told.has("已登录") || told.has("验证码") {
		t.Fatalf("第二条登录不应当再登记一次：%q", told.lines)
	}
	roster := r.roster(alice)
	if len(roster) != 1 {
		t.Fatalf("账号里应当只有一台设备：%s", asText(roster))
	}
	m := mustOpen(t, dir)
	if _, e := m.Secure(); e != nil || m.State.Device.ID != roster[0].ID {
		t.Fatalf("本机的密钥和证书应当是那一台设备的：%v %s %s", e, m.State.Device.ID, roster[0].ID)
	}
	if _, e := m.Status(ctx); e != nil {
		t.Fatalf("门户应当认本机的密钥：%v", e)
	}
	// The lock was the same file all the way: what the enrolment cleared out
	// of the directory before it wrote into it did not include it.
	if still, e := os.Stat(lock); e != nil || !os.SameFile(held, still) {
		t.Fatalf("登录期间锁文件不应当被删掉或换掉：%v", e)
	}
	// It is one of this program's own files, and goes with the rest.
	if gone, left := agent.ClearState(dir); !gone || len(left) != 0 || platform.Exists(dir) {
		t.Fatalf("锁文件应当随状态目录一起清掉：%v %v", gone, left)
	}
}

// A login that comes to nothing leaves nothing: not the lock, and not the
// directory it made for it. A directory that was there before stays as it
// was.
func TestLoginThatFailsLeavesNoLock(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	loginsInTurn(t)
	dir, _ := platform.StateDir()
	lock := filepath.Join(dir, "login.lock")
	ctx := context.Background()
	refused := func(when string) {
		t.Helper()
		d.agree = r.approve(alice, false, nil)
		if _, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say}); e == nil || !strings.Contains(e.Error(), "拒绝") {
			t.Fatalf("%s：在浏览器里拒绝的登录应当失败：%v", when, e)
		}
		if len(r.roster(alice)) != 0 {
			t.Fatalf("%s：没有登录成，账号里不应当有设备", when)
		}
	}

	refused("没有状态目录")
	if platform.Exists(dir) {
		t.Fatalf("没有登录成的电脑不应当留下状态目录：%v", names(t, dir))
	}

	must(t, os.Mkdir(dir, 0700))
	must(t, os.Chmod(dir, 0750)) //nolint:gosec // G302: a directory somebody made their own way
	was, e := os.Stat(dir)
	must(t, e)
	refused("状态目录原来就在")
	if st, e := os.Stat(dir); e != nil || st.Mode() != was.Mode() || len(names(t, dir)) != 0 {
		t.Fatalf("原来就在的目录应当原样留着、里面什么都没有：%v %v", e, names(t, dir))
	}
	must(t, os.Remove(dir))

	// Told to stop while it waits for another login, it stops, and leaves
	// what is there to that one.
	must(t, os.Mkdir(dir, 0700))
	give, ok, e := platform.Take(lock)
	if e != nil || !ok {
		t.Fatalf("拿不到锁：%v", e)
	}
	var told spoken
	short, cancel := context.WithCancel(ctx)
	defer cancel()
	waiting := make(chan error, 1)
	go func() {
		_, e := agent.Login(short, agent.LoginOptions{Hub: r.base, Foreground: true, Say: told.say})
		waiting <- e
	}()
	eventually(t, func() bool { return told.has("另一条 whale 命令正在登录") })
	cancel()
	if e := <-waiting; !errors.Is(e, agent.ErrStopped) {
		t.Fatalf("等待中被叫停应当直接结束：%v", e)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != "login.lock" {
		t.Fatalf("等待的那一条不应当动别人的锁：%v", got)
	}

	// The other login comes to nothing and takes its lock and its directory
	// away. The one that waited makes its own, and signs the computer in.
	t.Setenv("WHALE_KEY", r.newKey(alice))
	go func() {
		_, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
		waiting <- e
	}()
	time.Sleep(50 * time.Millisecond)
	give(true)
	_ = os.Remove(dir)
	select {
	case e := <-waiting:
		must(t, e)
	case <-time.After(10 * time.Second):
		t.Fatal("前一条结束后，等待的那条应当接着登录")
	}
	if m := mustOpen(t, dir); len(r.roster(alice)) != 1 || m.State.Device.ID != r.roster(alice)[0].ID {
		t.Fatalf("等待的那条应当把这台电脑登记上：%s", asText(r.roster(alice)))
	}
	if _, ok, _ := platform.Take(lock); !ok {
		t.Fatal("登录结束后锁应当已经放开")
	}
}

// A lock that goes away with its file. Whoever asks for it while it is being
// given up either gets a lock on the file that is there, or none: never one
// on a file that has just been deleted, beside which a third could take the
// name again.
func TestLockThatGoesWithItsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	give, ok, e := platform.Take(path)
	if e != nil || !ok {
		t.Fatalf("拿不到锁：%v", e)
	}
	if _, ok, e := platform.Take(path); ok || e != nil {
		t.Fatalf("有人拿着的锁不应当再给出去：%v %v", ok, e)
	}
	give(false)
	if !platform.Exists(path) {
		t.Fatal("只是放开的锁，文件应当留着")
	}
	give, ok, _ = platform.Take(path)
	if !ok {
		t.Fatal("放开之后应当拿得到")
	}
	give(true)
	if platform.Exists(path) {
		t.Fatal("连文件一起放开的锁，文件应当不在了")
	}
	if _, _, e := platform.Take(filepath.Join(path, "missing", "x.lock")); e == nil {
		t.Fatal("目录不存在时不能假装拿到了锁")
	}

	// One side takes the lock and gives it up with its file, over and over.
	// Whenever the other side has the lock, nobody else can get it.
	stop, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if give, ok, _ := platform.Take(path); ok {
				give(true)
			}
		}
	}()
	got := 0
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
		give, ok, e := platform.Take(path)
		if e != nil {
			t.Fatalf("拿锁出错：%v", e)
		}
		if !ok {
			continue
		}
		got++
		if other, ok, _ := platform.Take(path); ok {
			other(false)
			t.Fatalf("第 %d 次拿到锁之后，别人也拿到了：拿到的是一个已经删掉的文件的锁", got)
		}
		give(got%2 == 0)
	}
	close(stop)
	<-ended
	if got == 0 {
		t.Fatal("一次都没有拿到锁，这个测试什么都没有检查")
	}
}
