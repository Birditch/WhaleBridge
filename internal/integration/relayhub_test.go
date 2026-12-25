package integration

import (
	"testing"
	"time"

	"whalebridge/internal/tunnel"
)

// A computer that has just dropped off is waited for. One that has been away
// for a while is not: whoever asks is told at once and holds no place in the
// queue, through a public address and through an access side alike.
func TestAwayDeviceIsNotWaitedFor(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	_, b := r.linked(r.newKey(owner), "书房的 Mac")
	path := r.within(b.Address)
	route := r.relay.Engine().Peek(b.ID)
	r.fleets[0].Close()
	r.fleets = nil
	eventually(t, func() bool { return !route.Snapshot().Online })

	wait := r.relay.Engine().Wait
	begin := time.Now()
	if code := r.status(path); code != 503 {
		t.Fatalf("电脑不在线时应当回答 503：%d", code)
	}
	if took := time.Since(begin); took < wait*2/3 {
		t.Fatalf("刚掉线的电脑应当等它回来，只等了 %v（等待上限 %v）", took, wait)
	}
	gone := func(since time.Time) {
		route.Mu.Lock()
		route.Status.Since = since
		route.Mu.Unlock()
	}
	gone(time.Now().Add(-tunnel.AwayGrace - time.Second))
	before := route.Snapshot().QueueTimeouts
	begin = time.Now()
	if code := r.status(path); code != 503 {
		t.Fatalf("电脑离线已久时应当回答 503：%d", code)
	}
	if took := time.Since(begin); took > wait/3 {
		t.Fatalf("离线已久的电脑不应让人等，等了 %v", took)
	}
	if now := route.Snapshot(); now.Waiting != 0 || now.QueueTimeouts != before+1 || now.ErrorCode != "device_offline" {
		t.Fatalf("应当记为设备离线：%+v", now)
	}
}

// After a restart of the relay a visitor who is back before the computer is
// waits for it instead of being turned away.
func TestVisitorWaitsThroughRelayRestart(t *testing.T) {
	r := hubStage(t, nil)
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	home, b := r.linked(r.newKey(owner), "书房的 Mac")

	// Both go down; the relay comes back first, with room to wait in.
	r.fleets[0].Close()
	r.fleets = nil
	r.restart(func(c *tunnel.Config) { c.Wait = 8 * time.Second })
	if r.relay.Engine().Peek(b.ID) != nil {
		t.Fatal("中继刚启动时不应已有这台电脑的状态")
	}
	answered := make(chan string, 1)
	go func() {
		conn, br, status := r.open(b.Address, "")
		if status == "HTTP/1.1 101 Switching Protocols" {
			expectEcho(t, conn, br, "again", "earlyagain")
		}
		conn.Close()
		answered <- status
	}()
	select {
	case status := <-answered:
		t.Fatalf("电脑还没回来时访问者应当在等待，却得到了 %q", status)
	case <-time.After(400 * time.Millisecond):
	}
	r.run(home)
	select {
	case status := <-answered:
		if status != "HTTP/1.1 101 Switching Protocols" {
			t.Fatalf("电脑回来后访问者应当接通：%q", status)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("电脑回来后访问者仍没有接通")
	}
}
