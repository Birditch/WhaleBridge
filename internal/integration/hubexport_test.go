package integration

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
)

// exportSeen is the file about one account.
type exportSeen struct {
	Exported     time.Time
	Hub, Version string
	Account      struct {
		personSeen
		Bytes  int64
		Note   string
		Limits struct{ Devices int }
		Plan   *struct{ ID string }
		Packs  []struct{ Bytes int64 }
	}
	Orders []struct {
		ID, Product, Status, Trade string
	}
	Devices []struct {
		profileSeen
		Services []map[string]any
		Events   []eventSeen
	}
	Events  []eventSeen
	Traffic struct {
		Months []struct {
			Period string
			Bytes  int64
		}
		Since time.Time
		Days  []struct {
			At time.Time
			movedSeen
		}
	}
	Audit []recordSeen
}

// TestExportHoldsEverythingButSecrets: the file has all there is about one
// account, nothing of another, and nothing that lets anybody in.
func TestExportHoldsEverythingButSecrets(t *testing.T) {
	s := shopStage(t, func(c *hub.Config) { c.Limits.Devices, c.Limits.Quota = 3, 0 })
	alice, bob, captain := browser(), browser(), browser()
	s.signIn(alice, 2001, "alice", "")
	s.signIn(bob, 3002, "bob", "")
	s.signIn(captain, 1001, "captain", "")
	key, bobKey := s.newKey(alice, "enroll"), s.newKey(bob, "enroll")
	home, e := s.device(key, "home", false)
	must(t, e)
	gone, e := s.device(key, "gone-laptop", false)
	must(t, e)
	_, e = s.device(bobKey, "bobs-computer", false)
	must(t, e)
	socket := newWebTarget(t)
	s.target = socket.l.Addr().String()
	link, e := s.offer(home, "orca", "", "")
	must(t, e)
	s.target = ""
	echo, e := s.offer(home, "tcp", "echo", "")
	must(t, e)

	g := s.relay.Engine()
	g.Adopt(echo.Seen.ID, false).Up.Add(700)
	g.Adopt(echo.Seen.ID, false).Down.Add(77)
	s.hub.Settle(g, false)
	s.hub.Came(home.State.Device.ID, "198.51.100.7:4000", false)
	id, _ := s.order(alice, "plus", 2)
	if code, body := s.reports(s.platform, paid(id, "19.80")); code != 200 {
		t.Fatalf("付款通知返回 %d %s", code, body)
	}
	s.order(bob, "p2", 0)
	if code := s.do(alice, "DELETE", "/api/v1/devices/"+gone.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("移除返回 %d", code)
	}
	if code := s.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"note": "常客"}, nil); code != 200 {
		t.Fatalf("改备注返回 %d", code)
	}

	path := "/api/v1/admin/users/2001/export"
	for who, want := range map[*http.Client]int{alice: 403, bob: 403, browser(): 401} {
		if code := s.do(who, "GET", path, nil, nil); code != want {
			t.Fatalf("不是管理员的导出应当返回 %d，得到 %d", want, code)
		}
	}
	if code := s.do(captain, "GET", "/api/v1/admin/users/4004/export", nil, nil); code != 404 {
		t.Fatalf("没有的账号应当返回 404，得到 %d", code)
	}
	res, e := captain.Get(s.base + path)
	must(t, e)
	raw, e := io.ReadAll(res.Body)
	must(t, e)
	res.Body.Close()
	if d := res.Header.Get("Content-Disposition"); res.StatusCode != 200 || !strings.HasPrefix(d, `attachment; filename="whale-account-2001-`) || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("导出应当是一个下载的文件：%d %q %q", res.StatusCode, d, res.Header.Get("Cache-Control"))
	}
	var v exportSeen
	must(t, json.Unmarshal(raw, &v))
	if a := v.Account; a.Login != "alice" || a.Logins == nil || a.Github == nil || a.Bytes != 777 || a.Note != "常客" || a.Plan == nil || a.Plan.ID != "plus" || a.Limits.Devices != 3 || a.Packs == nil {
		t.Fatalf("账号的情况不全：%+v", a)
	}
	if len(v.Orders) != 1 || v.Orders[0].ID != id || v.Orders[0].Status != "paid" || v.Orders[0].Trade != "T"+id {
		t.Fatalf("订单不对：%+v", v.Orders)
	}
	if len(v.Devices) != 1 || v.Devices[0].Facts == nil || v.Devices[0].First == nil || v.Devices[0].Enrolled == nil || v.Devices[0].Linked == nil || v.Devices[0].Linked.Origin != "198.51.100.7" || len(v.Devices[0].Services) != 2 || kinds(v.Devices[0].Events) != "enrolled online" {
		t.Fatalf("设备的情况不全：%+v", v.Devices)
	}
	if kinds(v.Events) != "enrolled removed" || v.Events[0].Device.Name != "gone-laptop" {
		t.Fatalf("移除了的设备的事件应当在外面：%+v", v.Events)
	}
	if m := v.Traffic.Months; len(m) != 1 || m[0].Bytes != 777 || m[0].Period != time.Now().UTC().Format("2006-01") {
		t.Fatalf("按月的流量不对：%+v", m)
	}
	if d := v.Traffic.Days; len(d) != 35 || d[34].Up != 700 || d[34].Down != 77 || d[33].Up != 0 || !d[34].At.Equal(time.Now().UTC().Truncate(24*time.Hour)) {
		t.Fatalf("按天的流量不对：%d %+v", len(d), d[max(0, len(d)-2):])
	}
	if since := v.Traffic.Since; time.Since(since) > time.Hour || since.After(time.Now()) {
		t.Fatalf("应当说明按天的流量从什么时候起才有记录：%v", since)
	}
	did := entitled(v.Audit)
	for _, want := range []string{"login=", "key.create=测试", "device.enrol=home", "service.add=home/echo", "order.create=进阶版 2 个月", "order.paid=进阶版 2 个月", "device.delete=gone-laptop", "user.note=alice"} {
		if !slices.Contains(did, want) {
			t.Fatalf("操作记录里缺 %s：%v", want, did)
		}
	}

	// Everything that lets somebody in, as it is and as the hub keeps it.
	secrets := map[string]string{"GitHub 的密钥": hubTestSecret, "API 密钥": key, "API 密钥的摘要": hub.Digest(key), "另一个账号的密钥": bobKey, "另一个账号": "bob"}
	s.hub.Mu.RLock()
	secrets["带密码的地址"] = s.hub.Services[link.Seen.ID].Link
	secrets["设备密钥的指纹"] = s.hub.Devices[home.State.Device.ID].Fingerprint
	s.hub.Mu.RUnlock()
	at, e := url.Parse(s.base)
	must(t, e)
	for _, c := range slices.Concat(alice.Jar.Cookies(at), captain.Jar.Cookies(at)) {
		if len(c.Value) >= 40 {
			secrets["会话 "+c.Value[:4]], secrets["会话的摘要 "+c.Value[:4]] = c.Value, hub.Digest(c.Value)
		}
	}
	merchant, e := os.ReadFile(filepath.Join(s.root, "kit", "relay", "epay.key"))
	must(t, e)
	secrets["商户私钥"] = strings.Split(string(merchant), "\n")[2]
	if len(secrets) < 12 {
		t.Fatalf("要找的东西没有备齐：%v", slices.Sorted(maps.Keys(secrets)))
	}
	for what, secret := range secrets {
		if len(secret) < 3 || strings.Contains(string(raw), secret) {
			t.Fatalf("导出的文件里有%s（%q）：%s", what, secret, raw)
		}
	}
	for _, word := range []string{`"address"`, `"link"`, `"hash"`, `"fingerprint"`, `"secret"`} {
		if strings.Contains(string(raw), word+":") {
			t.Fatalf("导出的文件里不应有 %s", word)
		}
	}
	if link.Seen.Address == "" || !hubapi.ValidKey.MatchString(key) {
		t.Fatal("这个测试要有一个带密码的地址才有意义")
	}

	// That it was taken is on record, and in the file itself.
	if !slices.Contains(did, "user.export=alice") {
		t.Fatalf("文件里应当写着它自己是什么时候导出的：%v", did)
	}
	var audit struct {
		Entries []struct {
			User            int64
			Action, Subject string
		}
	}
	if code := s.do(captain, "GET", "/api/v1/admin/audit?limit=1", nil, &audit); code != 200 || audit.Entries[0].Action != "user.export" || audit.Entries[0].Subject != "2001" || audit.Entries[0].User != 1001 {
		t.Fatalf("导出应当记进操作记录：%+v", audit)
	}
}

// exportOf takes the file about an account, as its bytes and as what is in it.
func (r *hubRig) exportOf(who *http.Client, uid string) (raw []byte, v exportSeen) {
	r.t.Helper()
	res, e := who.Get(r.base + "/api/v1/admin/users/" + uid + "/export")
	must(r.t, e)
	defer res.Body.Close()
	raw, e = io.ReadAll(res.Body)
	must(r.t, e)
	if res.StatusCode != 200 {
		r.t.Fatalf("导出返回 %d：%s", res.StatusCode, raw)
	}
	must(r.t, json.Unmarshal(raw, &v))
	return raw, v
}

// TestExportIsComplete: everything that is kept is in the file, however much
// it is and however many of it happened in the same moment, each once, the
// latest first, and in the same order every time.
func TestExportIsComplete(t *testing.T) {
	const many = 1203 // more than two pages
	r := hubStage(t, nil)
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	id := home.State.Device.ID
	r.happened(alice, "/api/v1/devices/"+id+"/events")
	start := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	var events, audit, orders [][]any
	for i := range many {
		// Seven at a time, so that a page ends in the middle of a moment.
		at := start.Add(time.Duration(i/7) * time.Second)
		for _, device := range []string{id, "d-gone1", "d-gone2", ""} {
			if device == "d-gone2" && i%2 == 0 {
				continue
			}
			events = append(events, []any{"e-" + device + strconv.Itoa(i), at.UnixMilli(), device})
		}
		audit = append(audit, []any{at.UnixMilli(), strconv.Itoa(i)})
		orders = append(orders, []any{"O" + strconv.Itoa(i), at.Unix()})
	}
	// Many rows to a statement: one by one, a disk that takes its time over
	// each of them, as that of a Windows machine does, needs minutes.
	put := func(into, row string, rows [][]any) {
		t.Helper()
		for part := range slices.Chunk(rows, 200) {
			var cells []any
			for _, line := range part {
				cells = append(cells, line...)
			}
			must(t, r.hub.Store.Exec("INSERT INTO "+into+" VALUES "+row+strings.Repeat(", "+row, len(part)-1), cells...))
		}
	}
	put("wb_events (id, at, uid, device, name, kind, code, detail, args, origin)", "(?, ?, 2001, ?, '', 'online', 'online', '', '', '')", events)
	put("wb_audit (at, uid, action, subject, name, origin)", "(?, 2001, 'test', ?, '', '')", audit)
	put("wb_orders (id, uid, kind, product, title, months, amount, channel, status, created)", "(?, 2001, 'plan', 'plus', '', 1, 990, 'alipay', 'pending', ?)", orders)
	_, v := r.exportOf(captain, "2001")
	if len(v.Devices) != 1 {
		t.Fatalf("应当只有一台设备：%d", len(v.Devices))
	}
	for what, c := range map[string]struct {
		got  []string
		want int
	}{
		"一台设备的事件":       {eventIDs(v.Devices[0].Events), many + 1}, // and its enrolment
		"整个账号和已移除设备的事件": {eventIDs(v.Events), 2*many + many/2},
		"订单": {orderIDs(v), many},
	} {
		slices.Sort(c.got)
		if n := len(slices.Compact(slices.Clone(c.got))); n != len(c.got) || n != c.want {
			t.Fatalf("%s应当有 %d 条，每条一次，得到 %d 条，其中不同的 %d 条", what, c.want, len(c.got), n)
		}
	}
	tested := map[string]bool{}
	for _, a := range v.Audit {
		if a.Action == "test" {
			if tested[a.Subject] {
				t.Fatalf("操作记录 %s 出现了两次", a.Subject)
			}
			tested[a.Subject] = true
		}
	}
	if len(tested) != many {
		t.Fatalf("操作记录应当有 %d 条，得到 %d 条", many, len(tested))
	}
	for what, list := range map[string][]eventSeen{"设备": v.Devices[0].Events, "其余": v.Events} {
		if !slices.IsSortedFunc(list, func(a, b eventSeen) int { return b.At.Compare(a.At) }) {
			t.Fatalf("%s的事件应当从新到旧", what)
		}
	}
	_, again := r.exportOf(captain, "2001")
	if !slices.Equal(eventIDs(v.Events), eventIDs(again.Events)) || !slices.Equal(eventIDs(v.Devices[0].Events), eventIDs(again.Devices[0].Events)) || !slices.Equal(orderIDs(v), orderIDs(again)) || !slices.Equal(v.Audit, again.Audit[1:]) {
		t.Fatal("再导出一次，顺序应当一样，只多出上一次导出的记录")
	}

	// What cannot be finished does not look finished.
	must(t, r.hub.Store.Exec("ALTER TABLE wb_orders RENAME TO wb_orders_away"))
	res, e := captain.Get(r.base + "/api/v1/admin/users/2001/export")
	if e == nil {
		_, e = io.ReadAll(res.Body)
		res.Body.Close()
	}
	must(t, r.hub.Store.Exec("ALTER TABLE wb_orders_away RENAME TO wb_orders"))
	if e == nil {
		t.Fatal("半途读不出来的导出应当断开，不能像是完整的")
	}
}

func eventIDs(list []eventSeen) (ids []string) {
	for _, e := range list {
		ids = append(ids, e.ID)
	}
	return ids
}

func orderIDs(v exportSeen) (ids []string) {
	for _, o := range v.Orders {
		ids = append(ids, o.ID)
	}
	return ids
}

// TestExportSaysNothingOfOthers: the file may be handed to the person it is
// about. It names no administrator, and the file of an administrator does not
// name the accounts they looked after.
func TestExportSaysNothingOfOthers(t *testing.T) {
	const office = "203.0.113.9"
	r := hubStage(t, nil)
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(browser(), 3002, "bob-the-other", "")
	r.signIn(captain, 1001, "captain", "")
	// What the captain does, from an address of their own.
	for _, a := range [][2]string{{"user.note", "2001"}, {"user.pack", "2001 1024"}, {"user.disable", "3002"}, {"user.pack.delete", "3002 pk1"}, {"user.export", "3002"}, {"admin.lookup", "3002"}, {"user.note", "1001"}} {
		login := map[string]string{"2001": "alice", "3002": "bob-the-other", "1001": "captain"}[a[1][:4]]
		r.hub.Audit(1001, a[0], a[1], login, office)
	}
	raw, v := r.exportOf(captain, "2001")
	for what, secret := range map[string]string{"管理员的地址": office, "管理员的数字 ID": "1001", "管理员的用户名": "captain", "另一个账号": "3002"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("交给本人的文件里不应有%s：%s", what, raw)
		}
	}
	by := map[string]recordSeen{}
	for _, a := range v.Audit {
		by[a.Action] = a
	}
	for _, action := range []string{"user.note", "user.pack", "user.export"} {
		if a, ok := by[action]; !ok || a.User != 0 || a.Origin != "" || a.Name != "alice" {
			t.Fatalf("管理员对这个账号做的 %s 应当在，但不写是谁、从哪里：%+v", action, a)
		}
	}
	if a := by["login"]; a.User != 2001 || a.Origin != "127.0.0.1" {
		t.Fatalf("自己做的应当照实写：%+v", a)
	}
	raw, v = r.exportOf(captain, "1001")
	if strings.Contains(string(raw), "3002") || strings.Contains(string(raw), "bob-the-other") || strings.Contains(string(raw), "alice") {
		t.Fatalf("管理员自己的文件里不应有别的账号：%s", raw)
	}
	own := entitled(v.Audit)
	if !slices.Contains(own, "user.note=captain") || !slices.Contains(own, "login=") {
		t.Fatalf("管理员对自己做的应当在：%v", own)
	}
	// Whoever runs the hub still sees all of it in the timeline.
	var line struct {
		Entries []struct{ Kind, Origin string }
	}
	if code := r.do(captain, "GET", "/api/v1/admin/users/1001/timeline", nil, &line); code != 200 {
		t.Fatalf("时间线返回 %d", code)
	}
	if !slices.ContainsFunc(line.Entries, func(e struct{ Kind, Origin string }) bool {
		return e.Kind == "admin.lookup" && e.Origin == office
	}) {
		t.Fatalf("管理员的时间线应当照旧：%+v", line.Entries)
	}
}
