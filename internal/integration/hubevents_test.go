package integration

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hub"
)

type eventSeen struct {
	ID, Kind, Detail, Origin string
	At                       time.Time
	Device                   *struct{ ID, Name string }
}

// happened reads the events of a device, newest first.
func (r *hubRig) happened(who any, path string) (list []eventSeen) {
	r.t.Helper()
	var v struct{ Events []eventSeen }
	if code := r.do(who, "GET", path, nil, &v); code != 200 {
		r.t.Fatalf("%s 返回 %d", path, code)
	}
	for i, e := range v.Events {
		if e.ID == "" || i > 0 && e.At.After(v.Events[i-1].At) {
			r.t.Fatalf("事件应当从新到旧排列：第 %d 条 %+v", i, e)
		}
	}
	return v.Events
}

// kinds names the events of a list, oldest first.
func kinds(list []eventSeen) string {
	names := []string{}
	for _, e := range slices.Backward(list) {
		names = append(names, e.Kind)
	}
	return strings.Join(names, " ")
}

// TestDeviceEventsAreKept follows one device from its first login to its
// removal, and finds each step of it afterwards.
func TestDeviceEventsAreKept(t *testing.T) {
	const quota = 1 << 20
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	alice, bob, captain := browser(), browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 3002, "bob", "")
	r.signIn(captain, 1001, "captain", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	id := home.State.Device.ID
	path := "/api/v1/devices/" + id + "/events"
	seen := "enrolled"
	// next waits for what is to come next, and nothing else may.
	next := func(more string) eventSeen {
		t.Helper()
		seen = strings.TrimSpace(seen + " " + more)
		var list []eventSeen
		eventually(t, func() bool {
			list = r.happened(alice, path)
			return len(list) >= len(strings.Fields(seen))
		})
		if got := kinds(list); got != seen {
			t.Fatalf("事件应当是\n%s\n得到\n%s", seen, got)
		}
		return list[0]
	}
	if v := next(""); v.Origin != "127.0.0.1" || v.Device == nil || v.Device.ID != id || v.Device.Name != "home" || time.Since(v.At) > time.Minute {
		t.Fatalf("登记的事件不对：%+v", v)
	}
	r.run(home)
	if v := next("online"); v.Origin != "127.0.0.1" {
		t.Fatalf("上线的事件应当有来源：%+v", v)
	}
	r.hub.Mu.Lock()
	r.hub.Devices[id].Version = "0.0.1"
	r.hub.Mu.Unlock()
	r.hub.Settle(r.relay.Engine(), false)
	if v := next("version"); !strings.HasPrefix(v.Detail, "0.0.1 → ") {
		t.Fatalf("换版本的事件应当写明从哪个到哪个：%+v", v)
	}
	r.hub.Settle(r.relay.Engine(), false)
	time.Sleep(1100 * time.Millisecond) // a certificate of a later second, or it is not a newer one
	must(t, home.Renew(context.Background()))
	if v := next("renewed"); v.Origin != "127.0.0.1" || !strings.Contains(v.Detail, "20") {
		t.Fatalf("更换证书的事件不对：%+v", v)
	}
	r.fleets[0].Close()
	if v := next("offline"); v.Detail == "" {
		t.Fatalf("下线的事件应当有原因：%+v", v)
	}

	// Another machine takes over, is thrown out, and comes back.
	second, e := r.newcomer(key, filepath.Join(r.root, "second"), "home", true)
	must(t, e)
	next("replaced")
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id+"/key", nil, nil); code != 204 {
		t.Fatalf("撤销返回 %d", code)
	}
	if v := next("revoked"); !strings.Contains(v.Detail, "控制台") {
		t.Fatalf("撤销的事件应当说明是怎么撤销的：%+v", v)
	}
	second, e = r.newcomer(key, filepath.Join(r.root, "third"), "home", false)
	must(t, e)
	if v := next("enrolled"); v.Detail == "新设备" {
		t.Fatalf("回到原来位置的不是新设备：%+v", v)
	}

	// The month's traffic concerns every device of the account, is said once,
	// and is not said again by a hub that has started again.
	spend := func(n int64) {
		r.hub.Mu.Lock()
		r.hub.Usage[2001], r.hub.Owed[2001] = n, true
		r.hub.Mu.Unlock()
		r.hub.Settle(r.relay.Engine(), false)
	}
	spend(quota)
	if v := next("quota_used"); v.Device != nil || v.Detail != time.Now().UTC().Format("2006-01") {
		t.Fatalf("流量用完是整个账号的事：%+v", v)
	}
	r.restart(nil)
	r.hub.Settle(r.relay.Engine(), false)
	next("")
	spend(1)
	next("quota_restored")

	// Whoever runs the hub sees the same, and nobody else does.
	admin := "/api/v1/admin/devices/" + id + "/events"
	if got := kinds(r.happened(captain, admin)); got != seen {
		t.Fatalf("管理员应当看到同样的事件：%s", got)
	}
	if got := r.happened(alice, path+"?limit=2"); kinds(got) != "quota_used quota_restored" {
		t.Fatalf("limit 应当只取最近的：%s", kinds(got))
	}
	if got := kinds(r.happened(r.newKey(alice, "read"), path)); got != seen {
		t.Fatalf("有查看权限的 API 密钥应当能看：%s", got)
	}
	for _, try := range []struct {
		who  any
		path string
		want int
	}{{bob, path, 404}, {bob, admin, 403}, {alice, admin, 403}, {browser(), path, 401}, {browser(), admin, 401}, {key, path, 403}, {captain, "/api/v1/admin/devices/d-000000000000/events", 404}} {
		if code := r.do(try.who, "GET", try.path, nil, nil); code != try.want {
			t.Fatalf("%s 应当返回 %d，得到 %d", try.path, try.want, code)
		}
	}

	// Removed by the device itself. What it was is still known.
	must(t, second.Call(context.Background(), "/api/v1/device/leave", nil, nil))
	own := "enrolled online version renewed offline replaced revoked enrolled removed"
	for who, at := range map[*http.Client]string{alice: path, captain: admin} {
		list := r.happened(who, at)
		if kinds(list) != own || list[0].Device.Name != "home" || !strings.Contains(list[0].Detail, "自己") {
			t.Fatalf("移除之后应当还能查到：%s %+v", kinds(list), list[0])
		}
	}
	if code := r.do(bob, "GET", path, nil, nil); code != 404 {
		t.Fatalf("别人移除的设备应当返回 404，得到 %d", code)
	}
}

// TestAddressEvents: a device that comes from elsewhere is noted. One that
// goes to the relay over IPv4 and to the API over IPv6 has not moved.
func TestAddressEvents(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.ProxyHeader, c.Proxies = "X-Forwarded-For", []string{"127.0.0.1/32"} })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := home.State.Device.ID
	moves := func() (list []string) {
		for _, e := range slices.Backward(r.happened(alice, "/api/v1/devices/"+id+"/events")) {
			if e.Kind == "address" {
				list = append(list, e.Detail)
			}
		}
		return list
	}
	call := func() {
		_, e := home.Status(context.Background())
		must(t, e)
	}
	for range 3 {
		r.hub.Came(id, "[2001:db8::7]:4000", false)
		call()
	}
	if list := moves(); len(list) != 0 {
		t.Fatalf("两个入口各用一个地址不算换了地址：%q", list)
	}
	r.hub.Came(id, "198.51.100.7:4001", true)
	r.hub.Came(id, "198.51.100.7:4002", false)
	r.hub.Came(id, "127.0.0.1:4003", false)
	if list := moves(); !slices.Equal(list, []string{"2001:db8::7 → 198.51.100.7"}) {
		t.Fatalf("换地址应当正好记一次，写明从哪里到哪里：%q", list)
	}
	// It is compared with what was seen before a restart as well.
	r.restart(nil)
	r.hub.Came(id, "203.0.113.9:4004", false)
	if list := moves(); len(list) != 2 || list[1] != "127.0.0.1 → 203.0.113.9" {
		t.Fatalf("重新启动之后应当还记得上次的地址：%q", list)
	}
}

// TestEventsAreCapped: a device whose connection comes and goes all the time
// cannot fill the table, and does not push out what people did.
func TestEventsAreCapped(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	id := home.State.Device.ID
	const flaps = 2 * hub.EventsPerHour
	for range flaps {
		r.hub.Came(id, "127.0.0.1:4000", false)
		r.hub.Went(id, "对端关闭了连接")
	}
	list := r.happened(alice, "/api/v1/devices/"+id+"/events?limit=500")
	if len(list) != hub.EventsPerHour+2 || list[0].Kind != "dropped" || !strings.Contains(list[0].Detail, strconv.Itoa(2*flaps-hub.EventsPerHour)) {
		t.Fatalf("应当是登记一条、来去 %d 条、合计一条，得到 %d 条：%+v", hub.EventsPerHour, len(list), list[0])
	}
	// The count goes on in the same row.
	r.hub.Went(id, "对端关闭了连接")
	if list = r.happened(alice, "/api/v1/devices/"+id+"/events?limit=500"); len(list) != hub.EventsPerHour+2 || !strings.Contains(list[0].Detail, strconv.Itoa(2*flaps-hub.EventsPerHour+1)) {
		t.Fatalf("没有逐条记下的应当合计在同一条里：%d %+v", len(list), list[0])
	}
	r.hub.Came(laptop.State.Device.ID, "127.0.0.1:4000", false)
	if got := kinds(r.happened(alice, "/api/v1/devices/"+laptop.State.Device.ID+"/events")); got != "enrolled online" {
		t.Fatalf("一台设备太频繁不应影响另一台：%s", got)
	}
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id, nil, nil); code != 204 {
		t.Fatalf("移除返回 %d", code)
	}
	if list = r.happened(alice, "/api/v1/devices/"+id+"/events"); list[0].Kind != "removed" {
		t.Fatalf("人做的事始终要记下：%+v", list[0])
	}
}

// TestEventsWaitForTheDatabase: what happens while the database cannot be
// written is written down when it can be, with the time it happened. Old
// events go.
func TestEventsWaitForTheDatabase(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		t.Skip("写不进去的数据库是用 SQLite 的只读开关模拟的")
	}
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := home.State.Device.ID
	path := "/api/v1/devices/" + id + "/events"
	r.happened(alice, path)
	must(t, r.hub.Store.Exec("PRAGMA query_only = ON"))
	r.hub.Came(id, "127.0.0.1:4000", false)
	r.hub.Went(id, "心跳应答超时")
	r.hub.Settle(r.relay.Engine(), false)
	if got := kinds(r.happened(alice, path)); got != "enrolled" {
		t.Fatalf("写不进去的时候不应有新的：%s", got)
	}
	back := time.Now()
	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	r.hub.Settle(r.relay.Engine(), false)
	list := r.happened(alice, path)
	if kinds(list) != "enrolled online offline" || list[0].Detail != "心跳应答超时" || list[0].At.After(back) {
		t.Fatalf("数据库恢复之后应当补上，时间是当时的：%s %+v", kinds(list), list[0])
	}
	// What is still waiting when the relay stops is written on the way out.
	must(t, r.hub.Store.Exec("PRAGMA query_only = ON"))
	r.hub.Went(id, "停止之前")
	r.hub.Settle(r.relay.Engine(), false)
	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	r.restart(nil)
	if list = r.happened(alice, path); list[0].Detail != "停止之前" {
		t.Fatalf("停止之前的事件应当写下：%+v", list[0])
	}
	now := time.Now()
	for name, at := range map[string]time.Time{"e-old": now.Add(-hub.EventsKeep - time.Hour), "e-kept": now.Add(-hub.EventsKeep + time.Hour)} {
		must(t, r.hub.Store.Exec("INSERT INTO wb_events (id, at, uid, device, name, kind, detail, origin) VALUES (?, ?, 2001, ?, 'home', 'online', '', '')", name, at.UnixMilli(), id))
	}
	r.hub.Sweep(now)
	list = r.happened(alice, path)
	if last := list[len(list)-1]; last.ID != "e-kept" || len(list) != 5 {
		t.Fatalf("应当只清掉超过保留期的：%d 条，最早的是 %+v", len(list), last)
	}
}
