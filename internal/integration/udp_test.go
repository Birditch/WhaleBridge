package integration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/tunnel"
)

// packetEcho is a UDP service on this computer that sends back what it is
// sent.
func packetEcho(t *testing.T) *net.UDPConn {
	t.Helper()
	c, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, e := c.ReadFromUDPAddrPort(buf)
			if e != nil {
				return
			}
			_, _ = c.WriteToUDPAddrPort(buf[:n], from)
		}
	}()
	return c
}

// packetPort finds a UDP port of this computer that nobody listens on.
func packetPort(t *testing.T) string {
	t.Helper()
	for range 200 {
		at := fmt.Sprintf("127.0.0.1:%d", portsFrom+int(nextPort.Add(1)%portsEach))
		ua, _ := net.ResolveUDPAddr("udp", at)
		if c, e := net.ListenUDP("udp", ua); e == nil {
			c.Close()
			return at
		}
	}
	t.Fatal("找不到空闲的 UDP 端口")
	return ""
}

// reachPackets opens the access side of a UDP service, as "whale connect"
// does, and returns the loopback address that datagrams for it are sent to.
func (r *hubRig) reachPackets(m *agent.Machine, ref string) string {
	r.t.Helper()
	where, e := cli.Resolved(context.Background(), m, ref)
	must(r.t, e)
	if where.Proto != "udp" {
		r.t.Fatalf("%s 应当是 UDP 服务：%+v", ref, where)
	}
	for try := 0; ; try++ {
		local := packetPort(r.t)
		cfg, e := cli.AccessWith(m, tunnel.Route{Name: where.Route, Local: local, Proto: "udp"}, 1)
		must(r.t, e)
		s, e := tunnel.Serve(cfg, false)
		if e != nil && try < 5 && strings.Contains(e.Error(), "监听失败") {
			continue
		}
		must(r.t, e)
		r.services = append(r.services, s)
		return local
	}
}

// answered reports whether a datagram sent to an address comes back.
func answered(t *testing.T, address string, payload []byte) bool {
	t.Helper()
	to, e := net.ResolveUDPAddr("udp", address)
	must(t, e)
	c, e := net.DialUDP("udp", nil, to)
	must(t, e)
	defer c.Close()
	if _, e = c.Write(payload); e != nil {
		return false
	}
	_ = c.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	got := make([]byte, 65536)
	n, e := c.Read(got)
	return e == nil && bytes.Equal(got[:n], payload)
}

// A UDP service the whole way: one computer offers it, another of the same
// account sends it datagrams through the relay and hears the answers.
func TestUDPServiceOfferedAndReached(t *testing.T) {
	r := hubStage(t, nil)
	ada := browser()
	r.signIn(ada, 7, "ada", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)

	r.target = packetEcho(t).LocalAddr().String()
	// It is reached by the account's own devices and in no other way.
	for _, mode := range []string{"link", "login", "public"} {
		_, e := r.offer(home, "udp", "game", mode)
		var fail *agent.APIError
		if !errors.As(e, &fail) || fail.Status != 422 || fail.Code != "unsupported" {
			t.Fatalf("UDP 服务不该有 %s 方式：%v", mode, e)
		}
	}
	added, e := r.offer(home, "udp", "game", "")
	must(t, e)
	if added.Seen.Mode != "private" || added.Seen.Proto != "udp" || added.Seen.Address != "" {
		t.Fatalf("UDP 服务应当是私有的、没有地址：%+v", added.Seen)
	}
	if got := home.State.Find("game"); got == nil || got.Target != r.target || got.Proto != "udp" || got.Carries() != "udp" {
		t.Fatalf("目标和协议应当记在本机：%+v", home.State.Services)
	}
	r.run(home)
	r.run(office)
	if s := r.ready(home, "game"); !s.Online || s.Target != "reachable" {
		t.Fatalf("服务就绪却不在线，或者目标不算可达：%+v", s)
	}

	local := r.reachPackets(office, "home/game")
	eventually(t, func() bool { return answered(t, local, []byte("ping-through-the-relay")) })
	big := bytes.Repeat([]byte{0, 255, 7}, 2000)
	eventually(t, func() bool { return answered(t, local, big) })
	// The hub counted what went through, as for any other service.
	eventually(t, func() bool {
		for _, s := range r.seen(home).Device.Services {
			if s.Name == "game" {
				return s.Traffic.Streams >= 1 && s.Traffic.Up > 6000 && s.Traffic.Down > 6000
			}
		}
		return false
	})

	// The whole way can be tried without a datagram of anybody's.
	cfg, e := cli.AccessTo(office, added.Seen.ID, "")
	must(t, e)
	if _, e = cli.ProbeRoute(context.Background(), cfg); e != nil {
		t.Fatalf("同账号设备的探测应当通过：%v", e)
	}
	var p agent.ProbeSeen
	must(t, home.Call(context.Background(), "/api/v1/device/probe", map[string]string{"service": "game"}, &p))
	if p.State != "ok" {
		t.Fatalf("端到端探测应当通过：%+v", p)
	}

	// A program that knows nothing of datagrams is told to update rather
	// than handed a route it would send a stream down.
	var old agent.ServiceSeen
	e = office.Call(context.Background(), "/api/v1/device/resolve", map[string]string{"service": "home/game"}, &old)
	var fail *agent.APIError
	if !errors.As(e, &fail) || fail.Code != "upgrade_required" {
		t.Fatalf("不会 UDP 的旧程序应当被告知升级：%v", e)
	}
	// What is not UDP is found by it as before.
	_, e = r.offer(home, "tcp", "echo", "")
	if e != nil {
		t.Fatal(e)
	}
	must(t, office.Call(context.Background(), "/api/v1/device/resolve", map[string]string{"service": "home/echo"}, &old))
	if old.Proto != "tcp" || old.Route == "" {
		t.Fatalf("旧程序找 TCP 服务不该受影响：%+v", old)
	}
}
