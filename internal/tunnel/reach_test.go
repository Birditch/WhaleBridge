package tunnel

import (
	"context"
	"crypto/tls"
	"io"
	"path/filepath"
	"testing"
	"time"

	"whalebridge/internal/wire"
)

// lapsing is a request budget that runs out right after reach has opened its
// second path. Its Done, which reach evaluates on every turn of its loop, then
// returns only once that path has given up and the warm connection has died.
// That is what a goroutine finds when it is descheduled between opening the
// path and waiting for it: every outcome is ready at the same time.
type lapsing struct {
	context.Context
	g    *Engine
	t    *Tunnel
	sb   *standby
	over chan struct{}
	live chan struct{}
}

func (c *lapsing) opened() bool {
	c.t.Mu.Lock()
	defer c.t.Mu.Unlock()
	return c.t.Status.Failovers > 0
}

func (c *lapsing) Done() <-chan struct{} {
	if !c.opened() {
		return c.live
	}
	c.g.wg.Wait() // the second path, if started, has delivered its nil
	hardClose(c.sb.c)
	for len(c.sb.result) == 0 {
		time.Sleep(50 * time.Microsecond)
	}
	return c.over
}

func (c *lapsing) Err() error {
	if c.opened() {
		return context.DeadlineExceeded
	}
	return nil
}

// A request whose budget ends while its second path fails must return, however
// the simultaneous outcomes are picked. It used to replace the failed path by
// a channel nobody writes to. Either the call then waited on that forever,
// holding one place of the local connection limit, or it left a goroutine
// behind that did, and the engine could not stop any more.
func TestReachReturnsWhenEveryPathFails(t *testing.T) {
	l := listener(t)
	defer l.Close()
	addr := l.Addr().String()
	o := Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: addr, Listen: addr, Target: "127.0.0.1:1", Local: "127.0.0.1:1", Admin: "127.0.0.1:1", Route: "orca"}
	must(t, Initialize(o))
	relay := loadTest(t, filepath.Join(o.Dir, "relay", "bridge.yaml"))
	// A relay that welcomes every connection and never answers again.
	go func() {
		for {
			raw, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer raw.Close()
				c := tls.Server(raw, relay.TLS)
				b := make([]byte, 64)
				if _, e := c.Read(b); e == nil && send(c, wire.CtlReady) == nil {
					io.Copy(io.Discard, c)
				}
			}()
		}
	}()
	// The outcomes are drawn at random. The faulty order comes up once in six
	// tries, so a hundred tries miss it with a probability near 1e-8.
	for i := range 100 {
		s := loadTest(t, filepath.Join(o.Dir, "access", "bridge.yaml"))
		s.Pong = time.Minute // the limit must not be what ends the call
		g := NewEngine(s)
		tn := g.ByRoute["orca"]
		tn.hedge.Store(1)
		c := g.register(tn, wire.RoleStandby)
		if c == nil {
			t.Fatal("预热连接未能注册")
		}
		sb := &standby{g: g, t: tn, c: c, result: make(chan byte, 1)}
		served := make(chan struct{})
		go func() { sb.serve(); close(served) }()
		within(t, 5*time.Second, "预热连接入池", func() bool { return tn.Snapshot().Warm == 1 })
		over := make(chan struct{})
		close(over)
		ctx := &lapsing{Context: context.Background(), g: g, t: tn, sb: sb, over: over, live: make(chan struct{})}
		back := make(chan struct{})
		var got *tls.Conn
		go func() {
			defer close(back)
			got, _ = g.reach(ctx, tn)
		}()
		select {
		case <-back:
		case <-time.After(10 * time.Second):
			t.Fatalf("第 %d 次：预算用完、两条路径都已失败，reach 仍未返回", i+1)
		}
		if got != nil {
			t.Fatal("所有路径都已失败却返回了连接")
		}
		<-served
		idle := make(chan struct{})
		go func() { g.wg.Wait(); close(idle) }()
		select {
		case <-idle:
		case <-time.After(10 * time.Second):
			t.Fatalf("第 %d 次：reach 已返回，但留下了不会结束的 goroutine，引擎将无法停止", i+1)
		}
		g.cmu.Lock()
		open := len(g.dialed)
		g.cmu.Unlock()
		if open != 0 {
			t.Fatalf("reach 返回后仍有 %d 条连接未关闭", open)
		}
		g.Stop(false)
	}
}
