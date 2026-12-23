package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two sessions of one user may each start the service. One of them runs it;
// the other waits its turn instead of ending and being started again.
func TestOnlyOneServicePerComputer(t *testing.T) {
	old := lockRetry
	lockRetry = 10 * time.Millisecond
	t.Cleanup(func() { lockRetry = old })
	dir := t.TempDir()
	ctx := context.Background()
	first, e := alone(ctx, dir)
	must(t, e)
	if _, ok, e := hold(filepath.Join(dir, "daemon.lock")); ok || e != nil {
		t.Fatalf("已经有服务在运行时，锁不应再给出去：%v %v", ok, e)
	}
	turn := make(chan error, 1)
	go func() {
		release, e := alone(ctx, dir)
		if e == nil {
			release()
		}
		turn <- e
	}()
	select {
	case e := <-turn:
		t.Fatalf("第二个服务应当等待：%v", e)
	case <-time.After(150 * time.Millisecond):
	}
	first()
	select {
	case e := <-turn:
		must(t, e)
	case <-time.After(5 * time.Second):
		t.Fatal("前一个结束后，等待的那个应当接手")
	}

	// Told to stop while waiting, it stops.
	first, e = alone(ctx, dir)
	must(t, e)
	short, cancel := context.WithCancel(ctx)
	go func() {
		_, e := alone(short, dir)
		turn <- e
	}()
	cancel()
	if e := <-turn; !errors.Is(e, errStopped) {
		t.Fatalf("等待中被叫停应当直接结束：%v", e)
	}
	first()
	// The lock is one of this program's own files and goes with the rest.
	if gone, left := clearState(dir); !gone || len(left) != 0 || exists(dir) {
		t.Fatalf("锁文件应当随状态目录一起清掉：%v %v", gone, left)
	}
	if _, e := alone(ctx, filepath.Join(dir, "missing")); e == nil {
		t.Fatal("目录不存在时不能假装拿到了锁")
	}
}

// The service holds the lock for as long as it runs, and a second one for the
// same computer starts work only when the first has ended.
func TestServiceHoldsTheLock(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	old := lockRetry
	lockRetry = 20 * time.Millisecond
	t.Cleanup(func() { lockRetry = old })
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e := up(context.Background(), upOptions{hub: r.base, target: target.l.Addr().String(), foreground: true, say: d.say})
	must(t, e)
	dir, _ := stateDir()
	path := filepath.Join(dir, "bridge.yaml")
	c := loadTest(t, path).Config
	c.Pool, c.BurstPool, c.AllowSleep = min(c.Pool, 2), 0, true
	c.Heartbeat, c.Pong, c.Handshake, c.Dial = 150*time.Millisecond, time.Second, 2*time.Second, time.Second
	c.Wait, c.Drain, c.RetryMin, c.RetryMax = 600*time.Millisecond, 250*time.Millisecond, 100*time.Millisecond, 300*time.Millisecond
	writeTest(t, path, c)

	one, stopOne := context.WithCancel(context.Background())
	two, stopTwo := context.WithCancel(context.Background())
	defer stopOne()
	defer stopTwo()
	ended := make(chan int, 2)
	go func() { daemonIn(one, dir, d.exe, false); ended <- 1 }()
	online := func() bool {
		m, e := openMachine(dir)
		return e == nil && survey(context.Background(), dir, m).Online
	}
	eventually(t, online)
	if _, ok, _ := hold(filepath.Join(dir, "daemon.lock")); ok {
		t.Fatal("服务运行期间应当一直持有锁")
	}
	go func() { daemonIn(two, dir, d.exe, false); ended <- 2 }()
	select {
	case who := <-ended:
		t.Fatalf("两个服务应当一个运行、一个等待，%d 却结束了", who)
	case <-time.After(300 * time.Millisecond):
	}
	stopOne()
	if who := <-ended; who != 1 {
		t.Fatalf("先结束的应当是被叫停的那个：%d", who)
	}
	eventually(t, online)
	stopTwo()
	if who := <-ended; who != 2 {
		t.Fatalf("接手的那个应当在被叫停后结束：%d", who)
	}
	if _, e := os.Stat(filepath.Join(dir, "join.json")); e != nil {
		t.Fatal("交接不应动登记")
	}
}
