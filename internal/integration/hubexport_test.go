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
	Audit []struct{ Action, Subject string }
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
	if len(v.Devices) != 1 || v.Devices[0].Facts == nil || v.Devices[0].First == nil || v.Devices[0].Enrolled == nil || len(v.Devices[0].Services) != 2 || kinds(v.Devices[0].Events) != "enrolled online" {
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
	var did []string
	for _, a := range v.Audit {
		did = append(did, a.Action)
	}
	for _, want := range []string{"login", "key.create", "device.enrol", "service.add", "order.create", "order.paid", "device.delete", "user.note"} {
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

	// That it was taken is on record, for the account too.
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
