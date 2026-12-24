package cli

import (
	"context"
	"errors"
	"testing"

	"whalebridge/internal/agent"
)

// The whole way once: two computers of one account sign in, one offers a
// service that leads to its own loopback, the other reaches it through the
// relay, and a computer of somebody else's account does not.
func TestDeviceOffersAndAnotherReaches(t *testing.T) {
	r := hubStage(t, nil)
	ada, eve := browser(), browser()
	r.signIn(ada, 7, "ada", "")
	r.signIn(eve, 8, "eve", "")
	key := r.newKey(ada, "enroll")

	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	if added.seen.Mode != "private" || added.seen.Proto != "tcp" || added.seen.Address != "" {
		t.Fatalf("TCP 服务应当是私有的、没有地址：%+v", added.seen)
	}
	if got := home.State.Find("echo"); got == nil || got.Target != r.echo.Addr().String() || got.ID != added.seen.ID {
		t.Fatalf("目标应当只记在本机：%+v", home.State.Services)
	}
	r.run(home)
	r.run(office)
	if s := r.ready(home, "echo"); !s.Online {
		t.Fatalf("服务就绪却不在线：%+v", s)
	}
	if v := r.seen(home); !v.Device.Online || v.Account != "ada" {
		t.Fatalf("设备应当在线：%+v", v.Device)
	}

	local, e := r.reach(office, "home/echo")
	must(t, e)
	eventually(t, func() bool { return comesBack(t, local, "ping-through-the-relay") })

	// Somebody else's computer learns nothing about it, by name or by id.
	stranger, e := r.device(r.newKey(eve, "enroll"), "elsewhere", false)
	must(t, e)
	r.run(stranger)
	for _, ref := range []string{"home/echo", "echo", added.seen.ID} {
		_, e := resolved(context.Background(), stranger, ref)
		var fail *agent.APIError
		if !errors.As(e, &fail) || fail.Status != 404 {
			t.Fatalf("别的账号不应当找得到 %s：%v", ref, e)
		}
	}
	// And the relay turns it away even when it names the route outright.
	cfg, e := accessTo(stranger, added.seen.ID, "")
	must(t, e)
	if _, e = probeRoute(context.Background(), cfg); e == nil {
		t.Fatal("别的账号的设备不应当能占用这条路由")
	}
	// The device that offers it asks the relay to try the whole way.
	var p agent.ProbeSeen
	must(t, home.Call(context.Background(), "/api/v1/device/probe", map[string]string{"service": "echo"}, &p))
	if p.State != "ok" {
		t.Fatalf("端到端探测应当通过：%+v", p)
	}
	// From the other device the same is asked directly.
	cfg, e = accessTo(office, added.seen.ID, "")
	must(t, e)
	if _, e = probeRoute(context.Background(), cfg); e != nil {
		t.Fatalf("同账号设备的探测应当通过：%v", e)
	}
}
