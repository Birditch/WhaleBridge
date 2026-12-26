package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// meets lets the computers of a test connect to each other without the relay
// in between, which the stage turns off for every test that is about what
// passes through the relay. A computer whose whale.yaml says no keeps its no.
func meets(t *testing.T) {
	t.Helper()
	agent.Adjust = func(c *tunnel.Config) {
		own := c.Direct
		quicken(c)
		c.Direct = own
	}
}

// way is the route of the access side opened last, with reach or with
// reachPackets.
func (r *hubRig) way() *tunnel.Tunnel {
	r.t.Helper()
	for _, t := range r.services[len(r.services)-1].Engine().ByRoute {
		return t
	}
	r.t.Fatal("这个接入端没有线路")
	return nil
}

// carried is what the relay has forwarded on a route, in both directions.
func (r *hubRig) carried(route string) int64 {
	at := r.relay.Engine().Peek(route)
	if at == nil {
		return 0
	}
	return at.Up.Load() + at.Down.Load()
}

// arranged is how many direct connections the relay keeps arranged on a
// route.
func (r *hubRig) arranged(route string) int {
	at := r.relay.Engine().Peek(route)
	if at == nil {
		return 0
	}
	return at.Snapshot().Direct
}

func directNow(t *tunnel.Tunnel) func() bool {
	return func() bool { return t.Snapshot().DirectState == "up" }
}

// Two computers of one account that can reach each other do: what they send
// each other, streams and datagrams, no longer passes through the relay. The
// relay knows that they are connected, and counts nothing.
func TestComputersOfOneAccountConnectDirectly(t *testing.T) {
	r := hubStage(t, nil)
	meets(t)
	ada := browser()
	r.signIn(ada, 7, "ada", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	echo, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	r.target = packetEcho(t).LocalAddr().String()
	game, e := r.offer(home, "udp", "game", "")
	must(t, e)
	r.run(home)
	r.run(office)
	r.ready(home, "echo")
	r.ready(home, "game")

	local, e := r.reach(office, "home/echo")
	must(t, e)
	streams := r.way()
	eventually(t, directNow(streams))
	payload := bytes.Repeat([]byte("straight-across "), 20000)
	must(t, call(local, payload))
	if !comesBack(t, local, "and once more") {
		t.Fatal("直连上的第二条连接没有通")
	}
	st := streams.Snapshot()
	if st.DirectUp < int64(len(payload)) || st.DirectDown < int64(len(payload)) || !st.DirectNear || st.Direct != 1 {
		t.Fatalf("数据应当走了直连，而且是同一个网络内的直连：%+v", st)
	}
	if n := r.carried(echo.Seen.ID); n != 0 {
		t.Fatalf("直连之后不该再有数据经过中继，中继转发了 %d 字节", n)
	}
	if n := r.arranged(echo.Seen.ID); n != 1 {
		t.Fatalf("中继应当知道这条线路上有 1 条直连，得到 %d", n)
	}

	packets := r.reachPackets(office, "home/game")
	flows := r.way()
	eventually(t, directNow(flows))
	eventually(t, func() bool { return answered(t, packets, []byte("ping-straight-across")) })
	big := bytes.Repeat([]byte{0, 255, 7}, 2000)
	eventually(t, func() bool { return answered(t, packets, big) })
	if st := flows.Snapshot(); st.DirectUp < int64(len(big)) || st.DirectDown < int64(len(big)) {
		t.Fatalf("数据报应当走了直连：%+v", st)
	}
	if n := r.carried(game.Seen.ID); n != 0 {
		t.Fatalf("直连之后数据报不该再经过中继，中继转发了 %d 字节", n)
	}

	// What does not pass through the relay is not counted by the hub: neither
	// as traffic of the service nor against the account's month.
	r.hub.Settle(r.relay.Engine(), false)
	for _, s := range r.seen(home).Device.Services {
		if s.Traffic.Up != 0 || s.Traffic.Down != 0 || s.Traffic.Streams != 0 {
			t.Fatalf("门户不该记到直连上的流量：%s %+v", s.Name, s.Traffic)
		}
	}
	if n := r.usage(7); n != 0 {
		t.Fatalf("直连上的流量不计入额度，却记了 %d 字节", n)
	}
}

// A direct connection is arranged by the relay for those it would carry
// data for, and lasts as long as it would carry it: a stranger gets none,
// and a service that is paused, an account whose month is used up and a
// computer that is taken away lose theirs at once.
func TestDirectEndsWhereTheRelayWouldRefuse(t *testing.T) {
	const quota = 1 << 20
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	meets(t)
	ada, bob := browser(), browser()
	r.signIn(ada, 7, "ada", "")
	r.signIn(bob, 8, "bob", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	theirs, e := r.device(r.newKey(bob, "enroll"), "theirs", false)
	must(t, e)
	echo, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	id := echo.Seen.ID
	r.run(home)
	r.ready(home, "echo")

	// Somebody else's computer is not answered at all, as on every other way
	// in. The account's own is, with the same knock.
	if _, b := r.knocked(theirs, id, wire.RoleMeet); b != 0 {
		t.Fatalf("别的账号的电脑约直连，应当得不到任何回答，得到 %q", b)
	}
	eventually(t, func() bool {
		// A place of the device's that is busy this moment is no refusal.
		c, b := r.knocked(office, id, wire.RoleMeet)
		c.Close()
		if b != wire.CtlReady && b != wire.WhyWait {
			t.Fatalf("同账号的电脑约直连应当被受理，得到 %q", b)
		}
		return b == wire.CtlReady
	})
	eventually(t, func() bool { return r.arranged(id) == 0 })

	local, e := r.reach(office, "home/echo")
	must(t, e)
	link := r.way()
	// hold opens a connection that stays, and makes sure it is a direct one.
	// It returns how to see that it still carries, and that it has ended
	// together with the direct connection it was on.
	hold := func() (alive, ended func()) {
		t.Helper()
		eventually(t, directNow(link))
		before := r.carried(id)
		c, br := held(t, local)
		if r.carried(id) != before || r.arranged(id) != 1 {
			t.Fatalf("这条连接应当在直连上：中继转发了 %d 字节，安排着 %d 条直连", r.carried(id)-before, r.arranged(id))
		}
		return func() { t.Helper(); expectEcho(t, c, br, "still", "still") }, func() {
			t.Helper()
			expectClosed(t, c, br)
			eventually(t, func() bool { return link.Snapshot().Direct == 0 && r.arranged(id) == 0 })
		}
	}

	// Paused: the connection ends, nothing new gets through, by no way.
	alive, ended := hold()
	alive()
	if code := r.do(ada, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停返回 %d", code)
	}
	ended()
	if call(local, []byte("x")) == nil {
		t.Fatal("暂停之后不应当还能连上")
	}
	if _, b := r.knocked(office, id, wire.RoleMeet); b != wire.WhyPaused {
		t.Fatalf("暂停的服务约直连应当得到 %q，得到 %q", wire.WhyPaused, b)
	}
	if code := r.do(ada, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复返回 %d", code)
	}

	// Resumed, it is direct again without anybody asking. Then the month is
	// used up. Nothing that goes directly counts towards it: it is the last
	// of what the account sends through the relay, from a program that keeps
	// to it, that ends the direct connection with everything else.
	alive, ended = hold()
	alive()
	l := listener(t)
	relayed := l.Addr().String()
	l.Close()
	cfg, e := cli.AccessTo(office, id, relayed)
	must(t, e)
	cfg.Direct = "off"
	other, e := tunnel.Serve(cfg, false)
	must(t, e)
	r.services = append(r.services, other)
	r.used(7, quota-10)
	alive()
	eventually(t, func() bool {
		_ = call(relayed, []byte("the last of this month"))
		r.hub.Settle(r.relay.Engine(), false)
		return r.usage(7) >= quota
	})
	ended()
	if _, b := r.knocked(office, id, wire.RoleMeet); b != wire.WhyQuota {
		t.Fatalf("额度用完后约直连应当得到 %q，得到 %q", wire.WhyQuota, b)
	}
	r.reconfigure(func(c *hub.Config) { c.Limits.Quota = 0 })

	// The computer that connects is taken away: its direct connection goes
	// with everything else it had.
	alive, ended = hold()
	alive()
	if code := r.do(ada, "DELETE", "/api/v1/devices/"+office.State.Device.ID+"/key", nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	ended()
	if _, b := r.knocked(office, id, wire.RoleMeet); b != 0 {
		t.Fatalf("被吊销的电脑约直连，应当得不到任何回答，得到 %q", b)
	}
}

// A computer can be told to keep to the relay, whichever end it is: in its
// whale.yaml for everything it does, or for one command.
func TestDirectCanBeTurnedOffOnOneComputer(t *testing.T) {
	r := hubStage(t, nil)
	meets(t)
	ada := browser()
	r.signIn(ada, 7, "ada", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	echo, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	id := echo.Seen.ID

	// direct: off is a line somebody writes into whale.yaml. The program
	// keeps it when it writes the file itself.
	decline := func(m *agent.Machine) *agent.Machine {
		t.Helper()
		path := filepath.Join(m.Dir, "whale.yaml")
		raw, e := os.ReadFile(path)
		must(t, e)
		must(t, os.WriteFile(path, append(raw, "direct: off\n"...), 0600))
		again := mustOpen(t, m.Dir)
		if again.State.Direct != "off" {
			t.Fatalf("whale.yaml 里的 direct: off 没有读到：%+v", again.State)
		}
		return again
	}
	through := func(m *agent.Machine, want string) {
		t.Helper()
		local, e := r.reach(m, "home/echo")
		must(t, e)
		link := r.way()
		eventually(t, func() bool { return link.Snapshot().DirectState == want })
		before := r.carried(id)
		eventually(t, func() bool { return comesBack(t, local, "by-the-relay") })
		if st := link.Snapshot(); st.Direct != 0 || st.DirectUp != 0 || r.carried(id) == before {
			t.Fatalf("这台电脑说了不直连，数据应当经过中继：%+v", st)
		}
		last := r.services[len(r.services)-1]
		last.Close()
		r.services = r.services[:len(r.services)-1]
	}

	// The computer that connects says no: it never asks. Another one, which
	// says nothing, connects directly meanwhile.
	fleet := r.run(home)
	r.ready(home, "echo")
	through(decline(office), "")
	if n := r.arranged(id); n != 0 {
		t.Fatalf("没有人约直连，中继上却有 %d 条", n)
	}

	// The computer that is connected to says no: the other asks, is told, and
	// goes on through the relay without asking again for a while.
	fleet.Close()
	r.fleets = nil
	home = decline(home)
	if _, e = cli.AddService(t.Context(), home, cli.AddOptions{Template: "tcp", Name: "more", Target: r.echo.Addr().String(), Yes: true}); e != nil {
		t.Fatal(e)
	}
	if home = mustOpen(t, home.Dir); home.State.Direct != "off" || home.State.Find("more") == nil {
		t.Fatalf("程序自己改写 whale.yaml 之后，direct: off 应当还在：\n%s", content(filepath.Join(home.Dir, "whale.yaml")))
	}
	r.run(home)
	r.ready(home, "echo")
	eventually(t, func() bool {
		at := r.relay.Engine().Peek(id)
		return at != nil && at.Snapshot().Online
	})
	through(laptop, "off")
	if n := r.arranged(id); n != 0 {
		t.Fatalf("被连接的电脑不接受直连，中继上却有 %d 条", n)
	}
}
