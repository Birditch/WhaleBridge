package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

type eventSeen struct {
	ID, Kind, Code, Detail, Origin string
	Args                           map[string]any
	At                             time.Time
	Device                         *struct{ ID, Name string }
	Owner                          *ownerSeen
}

// happened reads the events of a device, newest first.
func (r *hubRig) happened(who any, path string) (list []eventSeen) {
	r.t.Helper()
	var v struct{ Events []eventSeen }
	if code := r.do(who, "GET", path, nil, &v); code != 200 {
		r.t.Fatalf("%s 返回 %d", path, code)
	}
	for i, e := range v.Events {
		if !strings.HasPrefix(e.Code, e.Kind) || e.Args == nil {
			r.t.Fatalf("每个事件都应有代码和参数：%+v", e)
		}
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

// codes tells what the events of a list say to a program, oldest first. Of an
// argument that depends on the day only the name is left.
func codes(list []eventSeen) string {
	words := []string{}
	for _, e := range slices.Backward(list) {
		word := e.Code
		for _, name := range slices.Sorted(maps.Keys(e.Args)) {
			switch v := e.Args[name]; name {
			case "until", "period":
				word += fmt.Sprintf(" %s", name)
			default:
				word += fmt.Sprintf(" %s=%v", name, v)
			}
		}
		words = append(words, word)
	}
	return strings.Join(words, "\n")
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
	if v := next("version"); v.Detail != "0.0.1 → "+version.Current || v.Args["from"] != "0.0.1" || v.Args["to"] != version.Current {
		t.Fatalf("换版本的事件应当写明从哪个到哪个：%+v", v)
	}
	r.hub.Settle(r.relay.Engine(), false)
	time.Sleep(1100 * time.Millisecond) // a certificate of a later second, or it is not a newer one
	must(t, home.Renew(context.Background()))
	r.hub.Mu.RLock()
	until := r.hub.Devices[id].Expires
	r.hub.Mu.RUnlock()
	if v := next("renewed"); v.Origin != "127.0.0.1" || v.Args["until"] != until.Format(time.RFC3339) || !strings.Contains(v.Detail, until.Format("2006-01-02")) {
		t.Fatalf("更换证书的事件不对：%+v", v)
	}
	r.fleets[0].Close()
	if v := next("offline"); v.Detail == "" {
		t.Fatalf("下线的事件应当有原因：%+v", v)
	}

	// Another machine takes over, is thrown out, and comes back.
	_, e = r.newcomer(key, "second", "home", true)
	must(t, e)
	next("replaced")
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id+"/key", nil, nil); code != 204 {
		t.Fatalf("撤销返回 %d", code)
	}
	if v := next("revoked"); !strings.Contains(v.Detail, "控制台") {
		t.Fatalf("撤销的事件应当说明是怎么撤销的：%+v", v)
	}
	third, e := r.newcomer(key, "third", "home", false)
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
	if v := next("quota_used"); v.Device != nil || v.Detail != time.Now().UTC().Format("2006-01") || v.Args["period"] != v.Detail {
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
	must(t, third.Call(context.Background(), "/api/v1/device/leave", nil, nil))
	own := "enrolled online version renewed offline replaced revoked enrolled removed"
	for who, at := range map[*http.Client]string{alice: path, captain: admin} {
		list := r.happened(who, at)
		if kinds(list) != own || list[0].Device.Name != "home" || !strings.Contains(list[0].Detail, "自己") {
			t.Fatalf("移除之后应当还能查到：%s %+v", kinds(list), list[0])
		}
		said := strings.Join([]string{"enrolled.new", "online", "version from=0.0.1 to=" + version.Current, "renewed until", "offline.closed",
			"replaced", "revoked.console", "enrolled.back", "removed.device"}, "\n")
		if got := codes(list); got != said {
			t.Fatalf("事件的代码和参数应当是\n%s\n得到\n%s", said, got)
		}
		// The device is not there to ask whose it was. Its owner is not told
		// what they know.
		for _, e := range list {
			if who == alice && e.Owner != nil || who == captain && (e.Owner == nil || *e.Owner != ownerSeen{2001, "alice"}) {
				t.Fatalf("管理员看到的每个事件应当写明是哪个账号的，自己看时不写：%+v", e)
			}
		}
	}
	if code := r.do(bob, "GET", path, nil, nil); code != 404 {
		t.Fatalf("别人移除的设备应当返回 404，得到 %d", code)
	}
}

// TestReplacedComesBeforeOffline: a machine whose place is taken while it is
// connected goes offline because of that, and the list says so in this order.
// Its hub counts all the while, and nothing of the device is read unguarded
// (which only a run with -race can tell).
func TestReplacedComesBeforeOffline(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	id := home.State.Device.ID
	r.run(home)
	path := "/api/v1/devices/" + id + "/events"
	eventually(t, func() bool { return kinds(r.happened(alice, path)) == "enrolled online" })
	stop, counted := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(counted)
		for {
			select {
			case <-stop:
				return
			default:
				r.hub.Mu.Lock()
				r.hub.Devices[id].Platform, r.hub.Devices[id].Version = "test", version.Current
				r.hub.Mu.Unlock()
			}
		}
	}()
	_, e = r.newcomer(key, "second", "home", true)
	close(stop)
	<-counted
	must(t, e)
	var list []eventSeen
	eventually(t, func() bool { list = r.happened(alice, path); return len(list) >= 4 })
	if got := codes(list); got != "enrolled.new\nonline\nreplaced\noffline.cut" {
		t.Fatalf("应当先记下被顶替，再记下因此断开：\n%s", got)
	}
}

// TestAccountSeesItsEvents: an account finds everything that is kept of it in
// one list, also of a device it removed and does not know the number of any
// more, and what concerned the account alone. Nobody finds anything of
// another account there.
func TestAccountSeesItsEvents(t *testing.T) {
	const quota, path = 1 << 20, "/api/v1/events"
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	alice, bob, captain := browser(), browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 3002, "bob", "")
	r.signIn(captain, 1001, "captain", "")
	key := r.newKey(alice, "enroll")
	old, e := r.device(key, "old", false)
	must(t, e)
	must(t, old.Call(context.Background(), "/api/v1/device/leave", nil, nil))
	r.hub.Mu.Lock()
	r.hub.Usage[2001], r.hub.Owed[2001] = quota, true
	r.hub.Mu.Unlock()
	r.hub.Settle(r.relay.Engine(), false)
	_, e = r.device(key, "home", false)
	must(t, e)
	_, e = r.device(r.newKey(bob, "enroll"), "bobs", false)
	must(t, e)

	const all = "enrolled removed quota_used enrolled"
	list := r.happened(alice, path)
	if kinds(list) != all || list[3].Device == nil || list[3].Device.Name != "old" || list[1].Device != nil || list[1].Args["period"] != time.Now().UTC().Format("2006-01") || list[0].Owner != nil {
		t.Fatalf("自己的事件应当都在，包括移除了的设备和整个账号的：%s %+v", kinds(list), list)
	}
	if got := r.happened(alice, path+"?scope=account"); kinds(got) != "quota_used" {
		t.Fatalf("scope=account 应当只有整个账号的：%s", kinds(got))
	}
	if got := r.happened(alice, path+"?limit=2"); kinds(got) != "quota_used enrolled" {
		t.Fatalf("limit 应当只取最近的：%s", kinds(got))
	}
	if got := r.happened(r.newKey(alice, "read"), path); kinds(got) != all {
		t.Fatalf("有查看权限的 API 密钥应当能看：%s", kinds(got))
	}
	// Whoever runs the hub sees their own here like everybody else, and
	// naming another account changes nothing.
	for who, want := range map[*http.Client]string{bob: "bobs", captain: ""} {
		for _, q := range []string{"", "?user=2001", "?account=2001", "?uid=2001"} {
			names := ""
			for _, e := range r.happened(who, path+q) {
				names += e.Device.Name
			}
			if names != want {
				t.Fatalf("只应看到自己的事件 %q，%s 得到 %q", want, q, names)
			}
		}
	}
	for _, try := range []struct {
		who  any
		path string
		want int
	}{{browser(), path, 401}, {key, path, 403}, {alice, path + "?scope=device", 422}} {
		if code := r.do(try.who, "GET", try.path, nil, nil); code != try.want {
			t.Fatalf("%s 应当返回 %d，得到 %d", try.path, try.want, code)
		}
	}
}

// TestEventsTellByWhatMeans: the same thing done in the console, with an API
// key or by the computer itself has a code for each, and a connection that
// ended because the relay stopped is not one the device lost.
func TestEventsTellByWhatMeans(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key, manage := r.newKey(alice, "enroll"), r.newKey(alice, "manage")
	home, e := r.device(key, "home", false)
	must(t, e)
	id := home.State.Device.ID
	path := "/api/v1/devices/" + id + "/events"
	until := func(want ...string) {
		t.Helper()
		all := strings.Join(want, "\n")
		var got string
		eventually(t, func() bool { got = codes(r.happened(alice, path)); return len(got) >= len(all) })
		if got != all {
			t.Fatalf("事件的代码应当是\n%s\n得到\n%s", all, got)
		}
	}
	r.run(home)
	until("enrolled.new", "online")
	r.restart(nil)
	until("enrolled.new", "online", "offline.relay", "online")
	if code := r.do(manage, "DELETE", "/api/v1/devices/"+id+"/key", nil, nil); code != 204 {
		t.Fatalf("用密钥撤销返回 %d", code)
	}
	until("enrolled.new", "online", "offline.relay", "online", "revoked.key", "offline.cut")
	r.fleets[0].Close()
	again, e := r.newcomer(key, "again", "home", false)
	must(t, e)
	must(t, again.Call(context.Background(), "/api/v1/device/logout", nil, nil))
	if code := r.do(manage, "DELETE", "/api/v1/devices/"+id, nil, nil); code != 204 {
		t.Fatalf("用密钥移除返回 %d", code)
	}
	until("enrolled.new", "online", "offline.relay", "online", "revoked.key", "offline.cut", "enrolled.back", "revoked.device", "removed.key")
	last, e := r.device(key, "last", false)
	must(t, e)
	id = last.State.Device.ID
	path = "/api/v1/devices/" + id + "/events"
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+id, nil, nil); code != 204 {
		t.Fatalf("在控制台里移除返回 %d", code)
	}
	until("enrolled.new", "removed.console")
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
	if got := codes(r.happened(alice, "/api/v1/devices/"+id+"/events")); !strings.HasSuffix(got, "\nonline.reconnected\naddress from=2001:db8::7 to=198.51.100.7\nonline\nonline") {
		t.Fatalf("接替旧连接和换地址应当有自己的代码：\n%s", got)
	}
	// It is compared with what was seen before a restart as well.
	r.restart(nil)
	r.hub.Came(id, "203.0.113.9:4004", false)
	if list := moves(); len(list) != 2 || list[1] != "127.0.0.1 → 203.0.113.9" {
		t.Fatalf("重新启动之后应当还记得上次的地址：%q", list)
	}
}

// TestEventsKeepTheirOrderOverARestart: events that come faster than one a
// millisecond are dated ahead of the clock, and what a hub notes after it has
// started again still comes after them. A date far ahead is one a wrong clock
// left behind, and is not gone on from.
func TestEventsKeepTheirOrderOverARestart(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := home.State.Device.ID
	path := "/api/v1/devices/" + id + "/events"
	// Many more in an instant than it has milliseconds: the last of them is
	// dated seconds from now, whether it is a row of its own or the one that
	// counts what was left out.
	const old, now = "198.51.100.7", "203.0.113.9"
	for range 4000 {
		r.hub.Came(id, old+":4000", false)
	}
	r.restart(nil)
	r.hub.Came(id, now+":4001", false)
	after := r.happened(alice, path)
	if len(after) < 3 || after[0].Origin != now || after[1].Origin != now || after[2].Origin == now {
		t.Fatalf("重新启动之后记下的两条应当排在最前面：\n%s", codes(after[:min(len(after), 4)]))
	}
	// An hour ahead is not a few events that came at once.
	must(t, r.hub.Store.Exec("UPDATE wb_events SET at = at + 3600000 WHERE id = ?", after[0].ID))
	r.restart(nil)
	r.hub.Came(id, old+":4002", false)
	for _, e := range r.happened(alice, path) {
		if e.Origin == old && e.Kind == "address" && time.Until(e.At) > time.Minute {
			t.Fatalf("超前一小时的时间不应当被接着用：%+v", e)
		}
	}
	if list := r.happened(alice, path); list[0].ID != after[0].ID {
		t.Fatalf("那条超前一小时的应当还排在最前面，后来的按时钟记：\n%s", codes(list[:min(len(list), 4)]))
	}
}

// TestKeysAreToldNoAddresses: an API key reads everything about the devices of
// its account but where they are. Whoever signed in still sees that.
func TestKeysAreToldNoAddresses(t *testing.T) {
	// The hub of this test has the first in its own address as well, with a port.
	const here, old, now = `"127.0.0.1"`, "198.51.100.7", "203.0.113.9"
	r := hubStage(t, nil)
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := home.State.Device.ID
	_, e = home.Status(context.Background())
	must(t, e)
	r.hub.Came(id, old+":4000", false)
	r.hub.Came(id, now+":4000", true)
	read := func(who any, path string) string {
		t.Helper()
		var v json.RawMessage
		if code := r.do(who, "GET", path, nil, &v); code != 200 {
			t.Fatalf("%s 返回 %d", path, code)
		}
		return string(v)
	}
	key, manage := r.newKey(alice, "read"), r.newKey(alice, "read", "manage")
	device := "/api/v1/devices/" + id
	for path, addresses := range map[string][]string{"/api/v1/me": {here}, "/api/v1/devices": {here, now}, device: {here, now}, "/api/v1/events": {here, old, now}, device + "/events": {here, old, now}} {
		page, script := read(alice, path), read(key, path)
		for _, address := range addresses {
			if !strings.Contains(page, address) {
				t.Errorf("登录后的网页在 %s 应当看得到 %s：%s", path, address, page)
			}
		}
		for _, word := range []string{here, old, now, `"origin"`} {
			if strings.Contains(script, word) {
				t.Errorf("API 密钥在 %s 不应看到 %s：%s", path, word, script)
			}
		}
	}
	if raw := read(captain, "/api/v1/admin/devices/"+id); !strings.Contains(raw, now) {
		t.Errorf("管理员应当照旧看得到：%s", raw)
	}
	// Everything else is there, that it moved as well.
	var p profileSeen
	if code := r.do(key, "GET", device, nil, &p); code != 200 || p.Facts == nil || p.Enrolled == nil || p.Enrolled.At.IsZero() || p.Called == nil || p.Called.At.IsZero() || p.Linked == nil || p.Linked.At.IsZero() {
		t.Errorf("API 密钥应当看得到其余的：%d %+v", code, p)
	}
	list := r.happened(key, device+"/events")
	if got := kinds(list); got != kinds(r.happened(alice, device+"/events")) {
		t.Errorf("API 密钥看到的事件应当一条不少：%s", got)
	}
	i := slices.IndexFunc(list, func(e eventSeen) bool { return e.Kind == "address" })
	if i < 0 || list[i].Args == nil || len(list[i].Args) != 0 || list[i].Detail != "" || list[i].Code != "address" {
		t.Errorf("换了地址这件事应当在，不说从哪到哪：%+v", list)
	}
	// The answer to a change is the same view.
	var raw json.RawMessage
	if code := r.do(manage, "PATCH", device, map[string]any{"name": "study"}, &raw); code != 200 || strings.Contains(string(raw), now) || strings.Contains(string(raw), `"origin"`) {
		t.Errorf("用 API 密钥改名的回答里不应有地址：%d %s", code, raw)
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
		r.hub.Went(id, tunnel.Cause{Code: "closed", Text: "对端关闭了连接"})
	}
	list := r.happened(alice, "/api/v1/devices/"+id+"/events?limit=500")
	if len(list) != hub.EventsPerHour+2 || list[0].Kind != "dropped" || !strings.Contains(list[0].Detail, strconv.Itoa(2*flaps-hub.EventsPerHour)) || list[0].Args["count"] != float64(2*flaps-hub.EventsPerHour) {
		t.Fatalf("应当是登记一条、来去 %d 条、合计一条，得到 %d 条：%+v", hub.EventsPerHour, len(list), list[0])
	}
	// The count goes on in the same row.
	r.hub.Went(id, tunnel.Cause{Code: "closed", Text: "对端关闭了连接"})
	if list = r.happened(alice, "/api/v1/devices/"+id+"/events?limit=500"); len(list) != hub.EventsPerHour+2 || !strings.Contains(list[0].Detail, strconv.Itoa(2*flaps-hub.EventsPerHour+1)) || list[0].Args["count"] != float64(2*flaps-hub.EventsPerHour+1) {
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
	r.hub.Went(id, tunnel.Cause{Code: "timeout", Text: "心跳应答超时"})
	happened := time.Now()
	r.hub.Settle(r.relay.Engine(), false)
	if got := kinds(r.happened(alice, path)); got != "enrolled" {
		t.Fatalf("写不进去的时候不应有新的：%s", got)
	}
	// The answer gives whole seconds, and an event is dated at least a
	// millisecond after the one before it, which may carry it into a second
	// the clock has not reached yet. So the database stays away for longer
	// than the two together: an event dated when it was written is then two
	// seconds late or more, and one dated when it happened one at the most.
	time.Sleep(2100 * time.Millisecond)
	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	r.hub.Settle(r.relay.Engine(), false)
	list := r.happened(alice, path)
	if late := list[0].At.Unix() - happened.Unix(); kinds(list) != "enrolled online offline" || list[0].Detail != "心跳应答超时" || late > 1 {
		t.Fatalf("数据库恢复之后应当补上，时间是当时的，却晚了 %d 秒：%s %+v", late, kinds(list), list[0])
	}
	// What is still waiting when the relay stops is written on the way out.
	must(t, r.hub.Store.Exec("PRAGMA query_only = ON"))
	r.hub.Went(id, tunnel.Cause{Code: "broken", Text: "停止之前"})
	r.hub.Settle(r.relay.Engine(), false)
	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	r.restart(nil)
	if list = r.happened(alice, path); list[0].Detail != "停止之前" {
		t.Fatalf("停止之前的事件应当写下：%+v", list[0])
	}
	now := time.Now()
	for name, at := range map[string]time.Time{"e-old": now.Add(-hub.EventsKeep - time.Hour), "e-kept": now.Add(-hub.EventsKeep + time.Hour)} {
		must(t, r.hub.Store.Exec("INSERT INTO wb_events (id, at, uid, device, name, kind, code, detail, args, origin) VALUES (?, ?, 2001, ?, 'home', 'online', 'online', '', '', '')", name, at.UnixMilli(), id))
	}
	r.hub.Sweep(now)
	list = r.happened(alice, path)
	if last := list[len(list)-1]; last.ID != "e-kept" || len(list) != 5 {
		t.Fatalf("应当只清掉超过保留期的：%d 条，最早的是 %+v", len(list), last)
	}
}
