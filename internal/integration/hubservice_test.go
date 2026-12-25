package integration

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
)

// TestHubOnlyTheDeviceOpensItsService: what a service lets in is widened by a
// request its own device signed and by nothing else. The console, an API key
// and the other devices of the account can at most close it further.
func TestHubOnlyTheDeviceOpensItsService(t *testing.T) {
	r := hubStage(t, nil)
	owner, ctx := browser(), context.Background()
	r.signIn(owner, 2001, "alice", "")
	key, manage := r.newKey(owner, "enroll"), r.newKey(owner, "manage")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	tablet, e := r.device(key, "tablet", false)
	must(t, e)
	added, e := r.offer(home, "ws", "socket", "")
	must(t, e)
	id := added.Seen.ID
	if added.Seen.Mode != "private" || added.Seen.Address != "" || len(added.Seen.Allow) != 0 {
		t.Fatalf("服务应当从私有开始：%+v", added.Seen)
	}
	asDevice := func(m *agent.Machine, change map[string]any) error {
		change["service"] = id
		return m.Call(ctx, "/api/v1/device/service/edit", change, nil)
	}
	// turned checks that nobody but the device can make this change.
	turned := func(change map[string]any) {
		t.Helper()
		for _, who := range []any{owner, manage} {
			if code := r.do(who, "PATCH", "/api/v1/services/"+id, change, nil); code != 403 {
				t.Fatalf("不是设备自己放宽 %v 应为 403，得到 %d", change, code)
			}
		}
		refused(t, asDevice(laptop, change), 403, "forbidden")
	}
	now := func() agent.ServiceSeen {
		t.Helper()
		s, code := r.serviceOf(owner, id)
		if code != 200 {
			t.Fatalf("读取服务返回 %d", code)
		}
		return s
	}

	// A session or a key is no signature: nothing is offered in a device's name.
	for _, who := range []any{owner, manage, key} {
		if code := r.do(who, "POST", "/api/v1/device/service/add", map[string]any{"name": "planted", "proto": "tcp"}, nil); code != 401 {
			t.Fatalf("没有设备签名的登记应为 401，得到 %d", code)
		}
		if code := r.do(who, "POST", "/api/v1/services", map[string]any{"name": "planted", "proto": "tcp"}, nil); code != 404 {
			t.Fatalf("控制台不应有添加服务的地址，得到 %d", code)
		}
	}

	turned(map[string]any{"mode": "link"})
	if s := now(); s.Mode != "private" || s.Address != "" {
		t.Fatalf("被拒绝的修改不应留下痕迹：%+v", s)
	}
	must(t, asDevice(home, map[string]any{"mode": "link"}))
	address := now().Address
	if address == "" || r.status(r.within(address)) == http.StatusNotFound {
		t.Fatalf("设备自己打开之后应当有可用的地址：%q", address)
	}
	// Closing it again is anybody's who may manage it, and ends the address.
	if code := r.do(manage, "PATCH", "/api/v1/services/"+id, map[string]any{"mode": "private"}, nil); code != 200 {
		t.Fatalf("控制台应能收紧，得到 %d", code)
	}
	if s := now(); s.Mode != "private" || s.Address != "" || r.status(r.within(address)) != http.StatusNotFound {
		t.Fatalf("收紧之后地址应当作废：%+v", s)
	}

	// The list of devices follows the same rule.
	if code := r.do(owner, "PATCH", "/api/v1/services/"+id, map[string]any{"allow": []string{"laptop"}}, nil); code != 200 {
		t.Fatalf("控制台应能收紧名单，得到 %d", code)
	}
	if !r.admitted(laptop, id, false) || r.admitted(tablet, id, false) || !r.admitted(home, id, true) || r.admitted(laptop, id, true) {
		t.Fatal("中继应当只放行名单里的设备，并且只有提供者自己能在设备那一侧")
	}
	_, e = cli.Resolved(ctx, tablet, id)
	refused(t, e, 403, "forbidden")
	turned(map[string]any{"allow": []string{"laptop", "tablet"}})
	turned(map[string]any{"allow": []string{}})
	if r.admitted(tablet, id, false) {
		t.Fatal("被拒绝的修改不应放宽名单")
	}
	must(t, asDevice(home, map[string]any{"allow": []string{"laptop", "tablet"}}))
	if !r.admitted(tablet, id, false) {
		t.Fatal("设备自己放宽之后应当放行")
	}
}

// TestHubListOutlivesItsDevices: an empty list means every device of the
// account, so a list must not become empty because the devices on it were
// removed. Removing a device never lets another one in.
func TestHubListOutlivesItsDevices(t *testing.T) {
	r := hubStage(t, nil)
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	key := r.newKey(owner, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	tablet, e := r.device(key, "tablet", false)
	must(t, e)
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	id := added.Seen.ID
	must(t, home.Call(context.Background(), "/api/v1/device/service/edit", map[string]any{"service": id, "allow": []string{"laptop"}}, nil))
	if !r.admitted(laptop, id, false) || r.admitted(tablet, id, false) {
		t.Fatal("名单应当只放行 laptop")
	}
	if code := r.do(owner, "DELETE", "/api/v1/devices/"+laptop.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("移除设备返回 %d", code)
	}
	shut := func(when string) {
		t.Helper()
		if r.admitted(tablet, id, false) {
			t.Fatalf("%s：名单上唯一的设备被移除后，服务对账号里的所有设备敞开了", when)
		}
		if !r.admitted(home, id, true) {
			t.Fatalf("%s：提供服务的设备应当仍能提供它", when)
		}
		s, _ := r.serviceOf(owner, id)
		if len(s.Allow) == 0 || slices.Contains(s.Allow, tablet.State.Device.ID) {
			t.Fatalf("%s：名单不应变成空的（空名单等于全部放行）：%v", when, s.Allow)
		}
	}
	shut("移除之后")
	r.restart(nil)
	shut("重新启动之后")
}
