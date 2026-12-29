package integration

import (
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
)

// doorway is one address of the relay. It can lose its way there as a name
// does that was taken out of the DNS: behind a proxy which makes up an
// address for every name, the connection still comes about and then nothing
// answers in it.
type doorway struct {
	l     net.Listener
	mu    sync.Mutex
	lost  bool
	conns map[net.Conn]bool
}

func newDoorway(t *testing.T, relay string) *doorway {
	t.Helper()
	d := &doorway{l: listener(t), conns: map[net.Conn]bool{}}
	t.Cleanup(func() { d.l.Close(); d.lose(true) })
	go func() {
		for {
			c, e := d.l.Accept()
			if e != nil {
				return
			}
			go d.pass(c, relay)
		}
	}()
	return d
}

func (d *doorway) at() string { return d.l.Addr().String() }

func (d *doorway) pass(c net.Conn, relay string) {
	defer c.Close()
	d.mu.Lock()
	lost := d.lost
	if !lost {
		d.conns[c] = true
	}
	d.mu.Unlock()
	if lost {
		_, _ = c.Read(make([]byte, 1)) // the hello of a handshake nobody will take up
		return
	}
	defer func() { d.mu.Lock(); delete(d.conns, c); d.mu.Unlock() }()
	up, e := net.Dial("tcp", relay)
	if e != nil {
		return
	}
	defer up.Close()
	go func() { _, _ = io.Copy(up, c); up.Close() }()
	_, _ = io.Copy(c, up)
}

// lose takes the way to the relay from every connection to come, and from
// those that are there when all is set.
func (d *doorway) lose(all bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lost = true
	for c := range d.conns {
		if all {
			c.Close()
		}
	}
}

// twoDoors gives the relay of a stage a second address, and has the hub hand
// its devices to the first. The hub is asked every quarter of an hour while
// all is well, as it is outside of a test: whoever is quicker than that had a
// reason to ask.
func twoDoors(t *testing.T, r *hubRig) (old, next *doorway) {
	t.Helper()
	brisk(t)
	ask, halted, trouble := agent.AskEvery, agent.HaltedEvery, agent.TroubleWait
	t.Cleanup(func() { agent.AskEvery, agent.HaltedEvery, agent.TroubleWait = ask, halted, trouble })
	agent.AskEvery, agent.HaltedEvery, agent.TroubleWait = 200*time.Millisecond, 200*time.Millisecond, 200*time.Millisecond
	at := loadTest(t, r.root+"/kit/relay/bridge.yaml").Listen
	old, next = newDoorway(t, at), newDoorway(t, at)
	r.reconfigure(func(c *hub.Config) { c.Relay = old.at() })
	return old, next
}

// The relay got another name and the old one leads nowhere. A computer that
// loses the relay goes to the new address by itself, within moments, however
// recently the hub was asked.
func TestComputerFindsARelayThatMoved(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	d, dir, m := enrolDesk(t, r, "mini")
	if m.State.Relay != old.at() {
		t.Fatalf("登记时拿到的应当是当时的中继地址：%s", m.State.Relay)
	}
	online := func() bool { return agent.Survey(context.Background(), dir).Online }
	said := overhear(t)
	s := d.start()
	eventually(t, online)
	eventually(t, func() bool { return r.seen(m).Device.Services[0].State == "ready" })

	// A service that has just come up may have the hub asked once more. After
	// that, while the old address works, the next question is a quarter of an
	// hour away and nothing hurries it.
	time.Sleep(5 * agent.TroubleWait)
	r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
	time.Sleep(5 * agent.TroubleWait)
	if now := mustOpen(t, dir).State.Relay; now != old.at() {
		t.Fatalf("老地址还通的时候不必提前去问：%s", now)
	}

	old.lose(true)
	eventually(t, func() bool { return mustOpen(t, dir).State.Relay == next.at() })
	eventually(t, online)
	eventually(t, func() bool { return r.seen(m).Device.Services[0].State == "ready" })
	if said.count("门户把这台电脑交给了另一台中继") != 1 || s.exited() {
		t.Fatal("应当换一次中继，后台服务不必重新开始")
	}
}

// The operator takes a while: the old address is gone before the hub knows
// the new one. The computer goes on asking.
func TestComputerWaitsForTheRelaysNewAddress(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	d, dir, _ := enrolDesk(t, r, "mini")
	online := func() bool { return agent.Survey(context.Background(), dir).Online }
	d.start()
	eventually(t, online)
	old.lose(true)
	eventually(t, func() bool { return !online() })
	time.Sleep(5 * agent.TroubleWait)
	r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
	eventually(t, online)
	if now := mustOpen(t, dir).State.Relay; now != next.at() {
		t.Fatalf("应当已经换到新地址：%s", now)
	}
}

// Connections from before go on over an address that takes no new ones. The
// relay still has the computer then, and nobody can reach it.
func TestComputerWithoutNewConnectionsAsksWhereTheRelayIs(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	d, dir, m := enrolDesk(t, r, "mini")
	office := r.visitor(t)
	d.start()
	r.ready(m, "orca")
	time.Sleep(5 * agent.TroubleWait) // what a service that has just come up is asked about is over
	old.lose(false)
	r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
	// The other computer comes by way of the new address. It takes every
	// connection that was kept ready, and none comes after it.
	local, e := r.reach(office, "mini/orca")
	must(t, e)
	for range 12 {
		if c, e := net.Dial("tcp", local); e == nil {
			defer c.Close()
			_, _ = c.Write([]byte("x"))
		}
	}
	eventually(t, func() bool { return mustOpen(t, dir).State.Relay == next.at() })
	r.ready(m, "orca")
}

// Whoever looks into it is told that the relay has moved, and how the way to
// the new one is, instead of that something is wrong with the old one. A
// command that only looks changes nothing; whale login does.
func TestCommandsKnowThatTheRelayMoved(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	_, dir, m := enrolDesk(t, r, "mini")
	written := func() string { return mustOpen(t, dir).State.Relay }
	old.lose(true)

	// The hub has nothing better: what is wrong is said about the address
	// there is.
	code, out, _ := typed(t, "relay", "status")
	if code == 0 || !strings.Contains(out, "中继 "+old.at()) || !strings.Contains(out, "TLS 握手没有完成") || strings.Contains(out, "换地址") {
		t.Fatalf("中继没有换地址时照实说它不通：%d %q", code, out)
	}

	r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
	for _, args := range [][]string{{"relay", "status"}, {"netcheck"}} {
		code, out, said := typed(t, args...)
		if code != 0 || !strings.Contains(out, "中继 "+next.at()) || !strings.Contains(out, "本机记的还是 "+old.at()) || !strings.Contains(out, "中继接受这台电脑的证书") {
			t.Fatalf("whale %s 应当说明中继换了地址：%d %q %q", strings.Join(args, " "), code, out, said)
		}
	}
	if _, out, _ = typed(t, "doctor"); !strings.Contains(out, "✓ 中继："+next.at()) {
		t.Fatalf("whale doctor 应当检查新的中继：%q", out)
	}
	if written() != old.at() {
		t.Fatal("只是看一看的命令不应改动本机的状态")
	}

	if _, out, said := typed(t, "login", "--no-service"); !strings.Contains(out+said, "中继换了地址："+next.at()) {
		t.Fatalf("whale login 应当说出它换了中继：%q %q", out, said)
	}
	if written() != next.at() || mustOpen(t, dir).State.Device.ID != m.State.Device.ID {
		t.Fatal("whale login 应当把新的中继地址记在本机，登记不变")
	}
	if _, out, said := typed(t, "login", "--no-service"); strings.Contains(out+said, "中继换了地址") {
		t.Fatalf("已经换过就不必再说：%q %q", out, said)
	}
}

// A computer that only connects to others has no service to follow the relay
// for it. What it asks for is not on a relay of its own.
func TestResolvingFollowsTheRelay(t *testing.T) {
	r := hubStage(t, nil)
	old, next := twoDoors(t, r)
	_, dir, m := enrolDesk(t, r, "mini")
	old.lose(true)
	r.reconfigure(func(c *hub.Config) { c.Relay = next.at() })
	if _, e := cli.Resolved(context.Background(), m, "mini/orca"); e != nil {
		t.Fatalf("中继换了地址，服务并不在另一台中继上：%v", e)
	}
	if m.State.Relay != next.at() || mustOpen(t, dir).State.Relay != next.at() {
		t.Fatal("新的中继地址应当马上用上，并记在本机")
	}
}
