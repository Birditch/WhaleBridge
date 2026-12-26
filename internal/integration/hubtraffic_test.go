package integration

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
)

// movedSeen is what one line of an answer about traffic says.
type movedSeen struct {
	Up, Down, Streams, DirectUp, DirectDown int64
}

type placeSeen struct {
	ID, Name string
	Removed  bool
}

type ownerSeen struct {
	ID    int64
	Login string
}

// trafficSeen is the answer of /api/v1/traffic and /api/v1/admin/traffic.
type trafficSeen struct {
	Span                  string
	From, To, Kept, Since time.Time
	Totals                movedSeen
	Series                []struct {
		At time.Time
		movedSeen
	}
	Devices []struct {
		placeSeen
		Owner *ownerSeen
		movedSeen
	}
	Services []struct {
		placeSeen
		Device *placeSeen
		Owner  *ownerSeen
		movedSeen
	}
	Accounts []struct {
		ID          int64
		Login, Name string
		movedSeen
	}
}

// trafficOf asks for traffic with the given pairs of parameters.
func (r *hubRig) trafficOf(who any, path string, pairs ...string) (v trafficSeen) {
	r.t.Helper()
	q := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		q.Set(pairs[i], pairs[i+1])
	}
	if code := r.do(who, "GET", path+"?"+q.Encode(), nil, &v); code != 200 {
		r.t.Fatalf("%s?%s 返回 %d", path, q.Encode(), code)
	}
	return v
}

// written is the sum of what the database holds of an account in one of the
// tables of traffic, and what it has in wb_usage.
func (r *hubRig) written(table string, uid int64) (sum, used int64) {
	r.t.Helper()
	must(r.t, r.hub.Store.Row([]any{&sum}, "SELECT CAST(COALESCE(SUM(up + down), 0) AS BIGINT) FROM "+table+" WHERE uid = ?", uid))
	must(r.t, r.hub.Store.Row([]any{&used}, "SELECT COALESCE(MAX(bytes), 0) FROM wb_usage WHERE uid = ?", uid))
	return sum, used
}

// TestTrafficAddsUpToUsage: traffic by the hour and by the day is the same
// traffic the month's usage counts, over restarts and over the removal of the
// service and of the device, whose names stay readable.
func TestTrafficAddsUpToUsage(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	for _, name := range []string{"echo", "other"} {
		_, e = r.offer(home, "tcp", name, "")
		must(t, e)
	}
	r.run(home)
	echo, other := r.ready(home, "echo").ID, r.ready(home, "other").ID
	agree := func(when string, want int64) {
		t.Helper()
		for _, table := range []string{"wb_traffic_hours", "wb_traffic_days"} {
			if sum, used := r.written(table, 2001); sum != used || sum != want {
				t.Fatalf("%s：%s 合计 %d 字节，wb_usage 记了 %d，应当都是 %d", when, table, sum, used, want)
			}
		}
	}
	toEcho, e := r.reach(laptop, "home/echo")
	must(t, e)
	toOther, e := r.reach(laptop, "home/other")
	must(t, e)
	payload := bytes.Repeat([]byte("w"), 5000)
	settled := func(want int64) {
		t.Helper()
		eventually(t, func() bool { r.hub.Settle(r.relay.Engine(), false); return r.usage(2001) == want })
	}
	must(t, call(toEcho, payload))
	settled(10000)
	agree("第一轮之后", 10000)
	must(t, call(toOther, payload))
	settled(20000)
	agree("第二轮之后", 20000)

	// Nobody asks for the last of it: the relay writes it down as it stops,
	// and what comes after the start is added to the same hour and day.
	must(t, call(toEcho, payload))
	r.restart(nil)
	agree("重新启动之后", 30000)
	eventually(t, func() bool { return call(toEcho, payload) == nil })
	eventually(t, func() bool { r.hub.Settle(r.relay.Engine(), false); return r.usage(2001) >= 40000 })
	now := r.usage(2001)
	agree("重新启动又传了数据之后", now)
	v := r.trafficOf(alice, "/api/v1/traffic")
	if v.Totals.Up+v.Totals.Down != now || v.Totals.Streams < 4 || v.Totals.DirectUp != 0 || len(v.Devices) != 1 || len(v.Services) != 2 {
		t.Fatalf("查到的流量不对：%+v %+v %+v，应当共 %d 字节", v.Totals, v.Devices, v.Services, now)
	}
	// The larger one first.
	if s := v.Services[0]; s.ID != echo || s.Name != "echo" || s.Removed || s.Device == nil || s.Device.Name != "home" || s.Owner != nil || v.Services[1].ID != other {
		t.Fatalf("按服务的明细不对：%+v", v.Services)
	}

	// The service and then the device go, and what they moved last is counted.
	must(t, call(toOther, payload))
	if code := r.do(alice, "DELETE", "/api/v1/services/"+other, nil, nil); code != 204 {
		t.Fatalf("移除服务返回 %d", code)
	}
	must(t, call(toEcho, payload))
	if code := r.do(alice, "PATCH", "/api/v1/devices/"+home.State.Device.ID, map[string]any{"name": "旧电脑"}, nil); code != 200 {
		t.Fatalf("改名返回 %d", code)
	}
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+home.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("移除设备返回 %d", code)
	}
	r.hub.Settle(r.relay.Engine(), false)
	agree("移除服务和设备之后", now+20000)
	// Also where it had another name: no row is left with an older one.
	var older int
	must(t, r.hub.Store.Row([]any{&older}, "SELECT COUNT(*) FROM wb_traffic_days WHERE device_name <> '旧电脑'"))
	if older != 0 {
		t.Fatalf("移除时应当把最后的名字写到所有记录上，还有 %d 行是旧名字", older)
	}
	r.restart(nil)
	agree("移除并重新启动之后", now+20000)
	for _, span := range []string{"hour", "day"} {
		v = r.trafficOf(alice, "/api/v1/traffic", "span", span)
		if v.Totals.Up+v.Totals.Down != now+20000 || len(v.Devices) != 1 || !v.Devices[0].Removed || v.Devices[0].Name != "旧电脑" || v.Devices[0].ID != home.State.Device.ID {
			t.Fatalf("移除之后按 %s 应当仍查得到历史和最后的名字：%+v %+v", span, v.Totals, v.Devices)
		}
		for _, s := range v.Services {
			if !s.Removed || s.Name != map[string]string{echo: "echo", other: "other"}[s.ID] || s.Device == nil || !s.Device.Removed {
				t.Fatalf("移除的服务应当标明，并留着名字：%+v", s)
			}
		}
	}
}

// TestTrafficWriteIsMadeUpFor: what could not be written down is written with
// the next round, once.
func TestTrafficWriteIsMadeUpFor(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		t.Skip("写不进去的数据库是用 SQLite 的只读开关模拟的")
	}
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	a, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	carry := func(n int64) {
		g := r.relay.Engine()
		g.Adopt(a.Seen.ID, false).Up.Add(n)
		r.hub.Settle(g, false)
	}
	stored := func(want int64, when string) {
		t.Helper()
		for _, table := range []string{"wb_traffic_hours", "wb_traffic_days"} {
			if sum, _ := r.written(table, 2001); sum != want {
				t.Fatalf("%s：%s 应当是 %d 字节，得到 %d", when, table, want, sum)
			}
		}
	}
	carry(100)
	stored(100, "写得进去时")
	must(t, r.hub.Store.Exec("PRAGMA query_only = ON"))
	carry(20)
	carry(3)
	stored(100, "写不进去时")
	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	carry(0)
	stored(123, "数据库恢复之后")
	carry(0)
	stored(123, "再过一轮")
	if v := r.trafficOf(alice, "/api/v1/traffic"); v.Totals.Up != 123 || v.Totals.Down != 0 {
		t.Fatalf("补写之后查到的流量不对：%+v", v.Totals)
	}
}

// seedTraffic writes rows the way the hub does, for hours and days long past.
func (r *hubRig) seedTraffic(table string, at time.Time, uid int64, device, service string, up int64) {
	r.t.Helper()
	must(r.t, r.hub.Store.Exec("INSERT INTO "+table+" (service, at, uid, device, device_name, service_name, up, down, streams, direct_up, direct_down) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 2, 3, 4)",
		service, at.Unix(), uid, device, device+"-name", service+"-name", up))
}

// TestTrafficSeries: a range comes back whole, with zeros where nothing moved,
// and a question that makes no sense or is too large is refused with a reason.
func TestTrafficSeries(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	hour := time.Now().UTC().Truncate(time.Hour)
	day := time.Now().UTC().Truncate(24 * time.Hour)
	r.seedTraffic("wb_traffic_hours", hour.Add(-3*time.Hour), 2001, "d-a", "s-a", 10)
	r.seedTraffic("wb_traffic_hours", hour.Add(-3*time.Hour), 2001, "d-b", "s-b", 20)
	r.seedTraffic("wb_traffic_hours", hour.Add(-time.Hour), 2001, "d-a", "s-a", 40)
	r.seedTraffic("wb_traffic_hours", hour.Add(-10*time.Hour), 2001, "d-a", "s-a", 80)
	r.seedTraffic("wb_traffic_days", day.AddDate(0, 0, -2), 2001, "d-a", "s-a", 160)

	stamp := func(at time.Time) string { return at.Format(time.RFC3339) }
	// From the middle of an hour to the middle of another: whole hours.
	v := r.trafficOf(alice, "/api/v1/traffic", "from", stamp(hour.Add(-4*time.Hour+10*time.Minute)), "to", stamp(hour.Add(-time.Hour+time.Minute)))
	var ups []int64
	for i, p := range v.Series {
		if !p.At.Equal(hour.Add(time.Duration(i-4) * time.Hour)) {
			t.Fatalf("第 %d 段的时间不对：%v", i, p.At)
		}
		ups = append(ups, p.Up)
	}
	if fmt.Sprint(ups) != "[0 30 0 40]" || !v.From.Equal(hour.Add(-4*time.Hour)) || !v.To.Equal(hour) || v.Span != "hour" {
		t.Fatalf("序列应当补齐没有流量的小时：%v，%v 到 %v", ups, v.From, v.To)
	}
	if v.Totals != (movedSeen{70, 3, 6, 9, 12}) {
		t.Fatalf("合计不对，直连的流量应当单列：%+v", v.Totals)
	}
	if len(v.Services) != 2 || v.Services[0].ID != "s-a" || v.Services[0].Up != 50 || v.Services[0].Name != "s-a-name" || !v.Services[0].Removed || len(v.Devices) != 2 || v.Devices[1].Name != "d-b-name" {
		t.Fatalf("明细不对：%+v %+v", v.Services, v.Devices)
	}
	// One device, one service, and the usual ranges.
	if v = r.trafficOf(alice, "/api/v1/traffic", "device", "d-b"); len(v.Series) != 24 || v.Totals.Up != 20 || len(v.Services) != 1 || !v.To.Equal(hour.Add(time.Hour)) {
		t.Fatalf("只看一台设备时不对：%d 段 %+v", len(v.Series), v.Totals)
	}
	if v = r.trafficOf(alice, "/api/v1/traffic", "service", "s-a"); v.Totals.Up != 130 || len(v.Devices) != 1 {
		t.Fatalf("只看一个服务时不对：%+v", v.Totals)
	}
	if v = r.trafficOf(alice, "/api/v1/traffic", "span", "day"); len(v.Series) != 30 || v.Totals.Up != 160 || v.Series[27].Up != 160 || !v.To.Equal(day.AddDate(0, 0, 1)) {
		t.Fatalf("按天查时不对：%d 段 %+v", len(v.Series), v.Totals)
	}
	// All that is kept fits in one answer, and time to come is left out.
	if v = r.trafficOf(alice, "/api/v1/traffic", "from", stamp(hour.Add(-hub.TrafficHoursKeep)), "to", stamp(hour.AddDate(1, 0, 0))); len(v.Series) != 35*24+1 {
		t.Fatalf("保留着的小时应当一次查得完，得到 %d 段", len(v.Series))
	}
	if v = r.trafficOf(alice, "/api/v1/traffic", "span", "day", "from", stamp(day.Add(-hub.TrafficDaysKeep))); len(v.Series) != 401 {
		t.Fatalf("保留着的日子应当一次查得完，得到 %d 段", len(v.Series))
	}
	for _, bad := range []string{"span=week", "from=yesterday", "limit=0", "limit=101", "limit=x",
		"from=" + stamp(hour.Add(-901*time.Hour)), "from=" + stamp(hour.Add(2*time.Hour)),
		"from=" + stamp(hour) + "&to=" + stamp(hour.Add(-time.Hour)), "from=0001-01-01T00:00:00Z"} {
		var out struct {
			Error struct{ Code, Message string }
		}
		if code := r.do(alice, "GET", "/api/v1/traffic?"+bad, nil, &out); code != 422 || out.Error.Code != "invalid" || out.Error.Message == "" {
			t.Fatalf("%s 应当被拒绝并说明原因：%d %+v", bad, code, out)
		}
	}
}

// TestTrafficSaysSinceWhen: a zero of the time before the hub kept anything
// says nothing, so an answer tells since when there are records: since this
// hub began to keep them, and once that is longer ago than they are kept,
// since the oldest that are left.
func TestTrafficSaysSinceWhen(t *testing.T) {
	begun := time.Now().Truncate(time.Second)
	r := hubStage(t, nil)
	ready := time.Now()
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	check := func(when string, right func(v trafficSeen) bool) {
		t.Helper()
		for _, span := range []string{"hour", "day"} {
			for who, path := range map[*http.Client]string{alice: "/api/v1/traffic", captain: "/api/v1/admin/traffic"} {
				if v := r.trafficOf(who, path, "span", span); !right(v) {
					t.Fatalf("%s，按 %s：从 %v 起有记录，保留到 %v", when, span, v.Since, v.Kept)
				}
			}
		}
	}
	fresh := func(v trafficSeen) bool {
		return !v.Since.Before(begun) && !v.Since.After(ready) && v.Kept.Before(v.Since)
	}
	check("刚装好时", fresh)
	// The moment is that of the first start, not of the latest.
	time.Sleep(time.Until(ready.Truncate(time.Second).Add(1100 * time.Millisecond)))
	r.restart(nil)
	check("重新启动之后", fresh)

	long := time.Now().Add(-hub.TrafficHoursKeep - 48*time.Hour).Truncate(time.Second)
	r.recordingSince(long)
	check("早就开始记之后", func(v trafficSeen) bool {
		if v.Span == "day" { // kept for longer than that
			return v.Since.Equal(long)
		}
		return v.Since.Equal(v.Kept) && v.Since.After(long)
	})
}

// recordingSince makes the hub one that has kept records since a moment.
func (r *hubRig) recordingSince(at time.Time) {
	r.t.Helper()
	must(r.t, r.hub.Store.Exec("UPDATE wb_meta SET v = ? WHERE k = 'recording'", strconv.FormatInt(at.Unix(), 10)))
	r.restart(nil)
}

// TestTrafficIsShownToWhomItConcerns: an account sees its own and nothing of
// anybody else's, whoever runs the hub sees everybody's, and nobody else gets
// to ask that.
func TestTrafficIsShownToWhomItConcerns(t *testing.T) {
	r := hubStage(t, nil)
	alice, bob, captain := browser(), browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 3002, "bob", "")
	r.signIn(captain, 1001, "captain", "")
	hour := time.Now().UTC().Truncate(time.Hour)
	r.seedTraffic("wb_traffic_hours", hour, 2001, "d-a", "s-a", 10)
	r.seedTraffic("wb_traffic_hours", hour, 2001, "d-a", "s-b", 15)
	r.seedTraffic("wb_traffic_hours", hour, 3002, "d-c", "s-c", 100)
	r.seedTraffic("wb_traffic_hours", hour, 0, "", "written-by-hand", 5) // a route of the relay's own configuration

	mine := r.trafficOf(alice, "/api/v1/traffic")
	if mine.Totals.Up != 25 || len(mine.Services) != 2 || len(mine.Devices) != 1 || mine.Accounts != nil {
		t.Fatalf("账号应当只看到自己的流量：%+v %+v", mine.Totals, mine.Services)
	}
	// Naming somebody else's does not help, nor does the parameter that
	// belongs to whoever runs the hub.
	for _, q := range [][2]string{{"device", "d-c"}, {"service", "s-c"}} {
		if v := r.trafficOf(alice, "/api/v1/traffic", q[0], q[1]); v.Totals != (movedSeen{}) || len(v.Services) != 0 {
			t.Fatalf("指名别人的 %s 不应看到任何东西：%+v", q[0], v)
		}
	}
	if v := r.trafficOf(alice, "/api/v1/traffic", "user", "3002"); v.Totals.Up != 25 {
		t.Fatalf("普通账号带 user 参数仍应只看到自己的：%+v", v.Totals)
	}
	if v := r.trafficOf(r.newKey(alice, "read"), "/api/v1/traffic"); v.Totals.Up != 25 {
		t.Fatalf("能读取的 API 密钥应当看到同一份：%+v", v.Totals)
	}

	all := r.trafficOf(captain, "/api/v1/admin/traffic")
	if all.Totals.Up != 130 || len(all.Accounts) != 2 || all.Accounts[0].ID != 3002 || all.Accounts[0].Login != "bob" || all.Accounts[1].Up != 25 {
		t.Fatalf("管理员应当看到所有账号，多的在前：%+v %+v", all.Totals, all.Accounts)
	}
	if len(all.Devices) != 2 || all.Devices[0].ID != "d-c" || all.Devices[0].Owner == nil || all.Devices[0].Owner.Login != "bob" || len(all.Services) != 4 {
		t.Fatalf("管理员看到的设备和服务不对：%+v %+v", all.Devices, all.Services)
	}
	if s := all.Services[3]; s.ID != "written-by-hand" || s.Owner != nil || s.Device != nil {
		t.Fatalf("中继自己配置里的线路不属于任何账号：%+v", s)
	}
	if v := r.trafficOf(captain, "/api/v1/admin/traffic", "limit", "1"); len(v.Accounts) != 1 || len(v.Devices) != 1 || len(v.Services) != 1 || v.Totals.Up != 130 {
		t.Fatalf("limit 只应影响排行，不影响合计：%+v", v)
	}
	if v := r.trafficOf(captain, "/api/v1/admin/traffic", "user", "2001"); v.Totals.Up != 25 || v.Accounts != nil || len(v.Services) != 2 {
		t.Fatalf("管理员看一个账号时不对：%+v", v)
	}
	if code := r.do(captain, "GET", "/api/v1/admin/traffic?user=bob", nil, nil); code != 422 {
		t.Fatalf("user 不是数字时应当返回 422，得到 %d", code)
	}
	for name, who := range map[string]any{"普通账号": alice, "API 密钥": r.newKey(captain, "read"), "没有登录的人": browser()} {
		want := map[string]int{"普通账号": 403, "API 密钥": 403, "没有登录的人": 401}[name]
		if code := r.do(who, "GET", "/api/v1/admin/traffic", nil, nil); code != want {
			t.Fatalf("%s看全站流量应当返回 %d，得到 %d", name, want, code)
		}
	}
	if code := r.do(browser(), "GET", "/api/v1/traffic", nil, nil); code != 401 {
		t.Fatalf("没有登录时应当返回 401，得到 %d", code)
	}
}

// TestTrafficIsPruned: hours are kept for 35 days and days for 400.
func TestTrafficIsPruned(t *testing.T) {
	r := hubStage(t, nil)
	now := time.Now()
	for table, keep := range map[string]time.Duration{"wb_traffic_hours": hub.TrafficHoursKeep, "wb_traffic_days": hub.TrafficDaysKeep} {
		r.seedTraffic(table, now.Add(-keep-time.Hour), 2001, "d-a", "s-old", 1)
		r.seedTraffic(table, now.Add(-keep+time.Hour), 2001, "d-a", "s-kept", 1)
	}
	r.hub.Sweep(now)
	for _, table := range []string{"wb_traffic_hours", "wb_traffic_days"} {
		var left string
		var n int
		must(t, r.hub.Store.Row([]any{&n, &left}, "SELECT COUNT(*), MAX(service) FROM "+table))
		if n != 1 || left != "s-kept" {
			t.Fatalf("%s 应当只清掉超过保留期的：剩 %d 行（%s）", table, n, left)
		}
	}
}

// TestDirectReportsAreCountedOnce: what a device says it moved directly is a
// count since its process started. The hub adds what is new of it, whatever is
// said twice, late, or by the next process, and keeps it apart from the
// traffic it counted itself and from the quota.
func TestDirectReportsAreCountedOnce(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = 1000 })
	alice, bob := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 3002, "bob", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	a, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	theirs, e := r.device(r.newKey(bob, "enroll"), "theirs", false)
	must(t, e)
	b, e := r.offer(theirs, "tcp", "echo", "")
	must(t, e)
	echo := a.Seen.ID
	first, second := "boot-0123456789ab", "boot-ba9876543210"
	tell := func(boot, service string, up, down int64) {
		t.Helper()
		_, e := home.Report(context.Background(), hubapi.StatusReport{Direct: &hubapi.DirectReport{Boot: boot, Services: []hubapi.DirectBytes{{ID: service, Up: up, Down: down}}}})
		must(t, e)
	}
	expect := func(when string, up, down int64) {
		t.Helper()
		r.hub.Settle(r.relay.Engine(), false)
		for _, span := range []string{"hour", "day"} {
			if v := r.trafficOf(alice, "/api/v1/traffic", "span", span); v.Totals != (movedSeen{DirectUp: up, DirectDown: down}) {
				t.Fatalf("%s：按 %s 查应当只有直连 %d/%d，得到 %+v", when, span, up, down, v.Totals)
			}
		}
	}
	tell(first, echo, 5000, 700)
	expect("第一次报告", 5000, 700)
	tell(first, echo, 5000, 700)
	expect("同样的数再报一次", 5000, 700)
	tell(first, echo, 6000, 700)
	expect("接着数", 6000, 700)
	tell(first, echo, 5500, 600)
	expect("晚到的旧报告", 6000, 700)
	// The hub starts again and still knows how far it had counted.
	r.restart(nil)
	tell(first, echo, 6100, 700)
	expect("门户重新启动之后", 6100, 700)
	// The next process begins at nothing, and the last word of the one before
	// may come after its first.
	tell(second, echo, 10, 20)
	expect("设备重新启动之后", 6110, 720)
	tell(first, echo, 6105, 700)
	expect("上一个进程的最后一次报告", 6115, 720)
	tell(second, echo, 11, 20)
	expect("新的进程接着数", 6116, 720)
	// What makes no sense, and what is not this device's to say, is left out.
	tell(second, echo, -5, math.MinInt64)
	tell("short", echo, 900, 900)
	tell(second, b.Seen.ID, 900, 900)
	tell(second, "s-unknown", 900, 900)
	expect("不对的报告", 6116, 720)
	if v := r.trafficOf(bob, "/api/v1/traffic"); v.Totals != (movedSeen{}) {
		t.Fatalf("一台设备不应能替别人的服务报告：%+v", v.Totals)
	}
	// Six times the quota, and none of it counts.
	if n := r.usage(2001); n != 0 || r.hub.Refusal(echo) != 0 {
		t.Fatalf("直连的流量不应计入额度：用量 %d", n)
	}
	if s, _ := r.serviceOf(alice, echo); s.Traffic.Up != 0 || s.Traffic.Down != 0 {
		t.Fatalf("服务的流量累计里不应有直连的：%+v", s.Traffic)
	}
	// A number nobody can have moved is not believed whole.
	tell(second, echo, math.MaxInt64, math.MaxInt64)
	r.hub.Settle(r.relay.Engine(), false)
	if v := r.trafficOf(alice, "/api/v1/traffic"); v.Totals.DirectUp != 4<<40 || v.Totals.DirectDown != 4<<40 {
		t.Fatalf("一个小时里报告的流量应当有上限：%+v", v.Totals)
	}
}

// TestDirectBytesAreReported: the service of a computer tells the hub what
// went over direct connections, across engines that come and go, and once
// more as it ends.
func TestDirectBytesAreReported(t *testing.T) {
	r := hubStage(t, nil)
	meets(t)
	ada := browser()
	r.signIn(ada, 7, "ada", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	// serve is one process of the service: a keeper with a count of its own.
	serve := func() *agent.Keeper {
		k := agent.NewKeeper(home, true, filepath.Join(r.root, "whale"), false)
		k.Fleet = r.run(home)
		k.Fleet.Carried = k.Carried
		return k
	}
	k := serve()
	id := r.ready(home, "echo").ID
	r.run(office)
	local, e := r.reach(office, "home/echo")
	must(t, e)
	way := r.way()
	eventually(t, directNow(way))
	payload := bytes.Repeat([]byte("straight-across "), 20000)
	size := int64(len(payload))
	moved := func(when string, least int64) movedSeen {
		t.Helper()
		if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
			t.Fatal("报告流量不应让服务停下")
		}
		r.hub.Settle(r.relay.Engine(), false)
		v := r.trafficOf(ada, "/api/v1/traffic", "service", id)
		if v.Totals.DirectUp < least || v.Totals.DirectUp > least+least/10 || v.Totals.DirectDown < least || v.Totals.Up != 0 || v.Totals.Down != 0 {
			t.Fatalf("%s：直连的流量应当在 %d 字节上下，经中继的应当是 0：%+v", when, least, v.Totals)
		}
		return v.Totals
	}
	must(t, call(local, payload))
	was := moved("第一次", size)
	if again := moved("没有新流量", size); again != was {
		t.Fatalf("没有新流量时再报告一次，数字不应变：%+v 之后 %+v", was, again)
	}
	// Paused and resumed: another engine, and the same count.
	k.Fleet.Apply(home.State.Services, map[string]bool{id: true})
	moved("暂停之后", size)
	k.Fleet.Apply(home.State.Services, nil)
	eventually(t, func() bool { return directNow(way)() && call(local, payload) == nil })
	moved("恢复之后", 2*size)

	// The service ends with something left to say, and the next one begins.
	must(t, call(local, payload))
	k.Fleet.Close()
	k.Farewell(context.Background())
	k = serve()
	r.ready(home, "echo")
	moved("服务重新启动之后", 3*size)
	eventually(t, func() bool { return directNow(way)() && call(local, payload) == nil })
	moved("新的进程接着数", 4*size)
	if n := r.usage(7); n != 0 {
		t.Fatalf("直连的流量不计入额度，却记了 %d 字节", n)
	}
}
