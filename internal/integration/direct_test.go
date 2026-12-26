package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// What is connected directly is seen where somebody looks: on the computer
// that offers the service, at the hub, in the relay's own readings. And a
// computer can ask whether the relay would help it to such a connection.
func TestDirectIsShownWhereOneLooks(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, desk := enrolDesk(t, r, "home")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	office, e := r.device(r.newKey(alice, "enroll"), "office", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	added, e := cli.AddService(context.Background(), desk, cli.AddOptions{Template: "tcp", Name: "echo", Target: r.echo.Addr().String(), Yes: true})
	must(t, e)
	id := added.Seen.ID
	meets(t)
	r.run(mustOpen(t, dir))
	r.ready(desk, "echo")

	shown := func() (n int) {
		for _, v := range agent.Survey(context.Background(), dir).Services {
			if v.ID == id {
				n = v.Direct
			}
		}
		return n
	}
	if _, out, _ := typed(t, "status"); shown() != 0 || strings.Contains(out, "直连") || r.relay.Vitals().Direct != 0 {
		t.Fatalf("还没有人直连，不该提到直连：%q", out)
	}
	local, e := r.reach(office, "home/echo")
	must(t, e)
	eventually(t, directNow(r.way()))
	held(t, local)
	eventually(t, func() bool { return shown() == 1 })
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "直连  有 1 台电脑正和它直连") {
		t.Fatalf("whale status 应当说有一台电脑在直连：%q", out)
	}
	if s, code := r.serviceOf(alice, id); code != 200 || s.Direct != 1 || s.Traffic.Streams != 0 {
		t.Fatalf("门户应当知道这个服务上有 1 条直连，而且没有记流量：%d %+v", code, s)
	}
	if v := r.relay.Vitals(); v.Direct != 1 || v.Active != 0 {
		t.Fatalf("中继的读数里应当有 1 条直连、没有它在转发的连接：%+v", v)
	}

	// The relay answers on UDP, at the port it listens on: that is what a
	// direct connection between two networks begins with.
	type seen struct {
		Direct *struct {
			OK, Off, Same bool
			Seen          []string
		}
	}
	ask := func() (out string, got seen) {
		t.Helper()
		code, out, said := typed(t, "netcheck")
		if code != 0 || said != "" {
			t.Fatalf("whale netcheck 应当通过，直连成不成都不是故障：%d %q %q", code, out, said)
		}
		_, raw, _ := typed(t, "netcheck", "--json")
		must(t, json.Unmarshal([]byte(raw), &got))
		if got.Direct == nil {
			t.Fatalf("whale netcheck --json 里应当有直连这一项：%s", raw)
		}
		return out, got
	}
	if out, got := ask(); !got.Direct.OK || !got.Direct.Same || len(got.Direct.Seen) != 1 || !strings.HasPrefix(got.Direct.Seen[0], "127.0.0.1:") ||
		!strings.Contains(out, "中继有回应，它看到这台电脑的地址是 127.0.0.1:") {
		t.Fatalf("中继在 UDP 上应当有回应：%+v\n%s", got.Direct, out)
	}
	// A relay that arranges no direct connections does not answer there
	// either, and says nothing is wrong with that.
	r.restart(func(c *tunnel.Config) { c.Direct = "off" })
	if out, got := ask(); got.Direct.OK || got.Direct.Off || !strings.Contains(out, "中继没有回应") || !strings.Contains(out, "不影响使用") {
		t.Fatalf("中继不安排直连时应当照实说：%+v\n%s", got.Direct, out)
	}
	// And a computer that was told to keep to the relay says that, wherever
	// it is asked.
	path := filepath.Join(dir, "whale.yaml")
	raw, e := os.ReadFile(path)
	must(t, e)
	must(t, os.WriteFile(path, append(raw, "direct: off\n"...), 0600))
	if out, got := ask(); !got.Direct.Off || got.Direct.OK || !strings.Contains(out, "已关闭  whale.yaml 里写了 direct: off") {
		t.Fatalf("写了 direct: off 的电脑应当照实说：%+v\n%s", got.Direct, out)
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "直连      已关闭：whale.yaml 里写了 direct: off") {
		t.Fatalf("whale status 应当说直连已经关闭：%q", out)
	}
}
