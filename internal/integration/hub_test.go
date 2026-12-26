package integration

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
)

// ownedDevice is a device as the console and API keys see it.
type ownedDevice struct {
	agent.DeviceSeen
	Owner *struct {
		ID    int64
		Login string
	}
}

// devicesOf lists the devices an account sees.
func (r *hubRig) devicesOf(who any) []ownedDevice {
	r.t.Helper()
	var list struct{ Devices []ownedDevice }
	if code := r.do(who, "GET", "/api/v1/devices", nil, &list); code != 200 {
		r.t.Fatalf("读取设备列表返回 %d", code)
	}
	return list.Devices
}

// deviceOf reads one device through the console's API.
func (r *hubRig) deviceOf(who any, id string) (d ownedDevice, code int) {
	r.t.Helper()
	code = r.do(who, "GET", "/api/v1/devices/"+id, nil, &d)
	return d, code
}

// serviceOf reads one service through the console's API.
func (r *hubRig) serviceOf(who any, id string) (s agent.ServiceSeen, code int) {
	r.t.Helper()
	code = r.do(who, "GET", "/api/v1/services/"+id, nil, &s)
	return s, code
}

// newcomer signs a machine in under a name, in a directory that has nothing
// to do with any machine that had the name before.
func (r *hubRig) newcomer(key, dir, name string, replace bool) (*agent.Machine, error) {
	r.t.Helper()
	r.t.Setenv("WHALE_KEY", key)
	return agent.Enlist(context.Background(), filepath.Join(r.root, dir), agent.LoginOptions{Hub: r.base, Name: name, Replace: replace}, nil, func(string, ...any) {})
}

// admitted asks the hub what the relay asks it about a machine: may it be on
// this route, as the device that serves it or as one that reaches it.
func (r *hubRig) admitted(m *agent.Machine, route string, device bool) bool {
	return r.hub.Admits(route, m.State.Device.ID, tunnel.Pin(m.Leaf), tunnel.KeyPin(m.Leaf), device)
}

// refused checks that the hub turned a request down with this status and code.
func refused(t *testing.T, e error, status int, code string) {
	t.Helper()
	var fail *agent.APIError
	if !errors.As(e, &fail) || fail.Status != status || fail.Code != code {
		t.Fatalf("应当被拒绝为 %d %s，得到 %v", status, code, e)
	}
}

func jsonText(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestHubEndToEnd(t *testing.T) {
	r := hubStage(t, nil)
	// The rig names its administrator by login, which a hub points out as it starts.
	if n := r.relay.Journal.Count("admin_by_name"); n != 1 {
		t.Fatalf("按用户名写的管理员在启动时应有一条提醒，记了 %d 条", n)
	}
	var sum map[string]any
	if code := r.do(nil, "GET", "/api/v1/public/summary", nil, &sum); code != 200 || sum["signup"] != "open" || sum["signedIn"] != false || sum["login"] != true {
		t.Fatalf("匿名汇总不对：%d %+v", code, sum)
	}
	for _, hidden := range []string{"devices", "devicesOnline", "services", "servicesReady", "streamsActive", "streamsTotal", "bytesTotal", "since", "version", "region"} {
		if _, leaked := sum[hidden]; leaked {
			t.Fatalf("公开汇总不应暴露 %q：%+v", hidden, sum)
		}
	}
	if code := r.do(nil, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("未登录读取 me 应为 401，得到 %d", code)
	}
	b := browser()
	if to := r.signIn(b, 1001, "captain", ""); to != "/app" {
		t.Fatalf("登录后去了 %q", to)
	}
	var me struct {
		ID         int64
		Login, Hub string
		Admin      bool
		Relay      string
		Usage      struct{ Devices, Services, Keys int }
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, &me); code != 200 || me.ID != 1001 || me.Login != "captain" || !me.Admin || me.Hub != r.base || me.Relay == "" {
		t.Fatalf("me 不对：%d %+v", code, me)
	}
	key := r.newKey(b)

	home, e := r.device(key, "东京 Mac mini", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	id := added.Seen.ID
	r.run(home)
	r.run(laptop)
	// The machine holds its own key; the hub's authority is stored apart from
	// the root that verifies the relay.
	for _, m := range []*agent.Machine{home, laptop} {
		root, _ := os.ReadFile(filepath.Join(m.Dir, "ca.crt"))
		issuer, _ := os.ReadFile(filepath.Join(m.Dir, "issuer.crt"))
		if len(root) == 0 || len(issuer) == 0 || bytes.Contains(root, bytes.TrimSpace(issuer)) {
			t.Fatal("登记 CA 不应出现在验证中继用的 ca.crt 里")
		}
		if ok, how := secret(t, filepath.Join(m.Dir, "identity.key")); !ok {
			t.Fatalf("私钥权限不对：%s", how)
		}
	}

	if list := r.devicesOf(b); len(list) != 2 {
		t.Fatalf("设备列表不对：%+v", list)
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, &me); code != 200 || me.Usage.Devices != 2 || me.Usage.Services != 1 || me.Usage.Keys != 1 {
		t.Fatalf("me 的用量不对：%d %+v", code, me)
	}
	eventually(t, func() bool { got, _ := r.serviceOf(b, id); return got.State == "ready" })
	local, e := r.reach(laptop, "东京 Mac mini/echo")
	must(t, e)
	payload := bytes.Repeat([]byte("whale"), 4000)
	eventually(t, func() bool { return call(local, payload) == nil })
	got, _ := r.serviceOf(key, id)
	if got.Name != "echo" || got.Device.ID != home.State.Device.ID || got.Device.Name != "东京 Mac mini" || !got.Online || got.Target != "reachable" ||
		got.Traffic.Streams < 1 || got.Traffic.Up < int64(len(payload)) || got.Traffic.Down < int64(len(payload)) {
		t.Fatalf("服务详情不对：%+v", got)
	}
	for _, m := range []*agent.Machine{home, laptop} {
		eventually(t, func() bool { got, _ := r.deviceOf(b, m.State.Device.ID); return got.Online })
	}

	var probe struct {
		State, Error string
	}
	if code := r.do(b, "POST", "/api/v1/services/"+id+"/probe", nil, &probe); code != 200 || probe.State != "ok" {
		t.Fatalf("端到端检查没有通过：%d %+v", code, probe)
	}
	// The pool is still filling right after start, so readiness may lag the
	// first requests by a moment. Internal summary tracks totals accurately while
	// the public endpoint only reports sign-in capability.
	eventually(t, func() bool {
		r.hub.Brief.Store(nil)
		return r.hub.Summarize(r.hub.Cfg.Load()).Ready == 1
	})
	if brief := r.hub.Summarize(r.hub.Cfg.Load()); brief.Devices != 2 || brief.Online != 2 || brief.Services != 1 || brief.Bytes < int64(2*len(payload)) {
		t.Fatalf("内部汇总不对：%+v", brief)
	}
	if code := r.do(b, "GET", "/api/v1/public/summary", nil, &sum); code != 200 || sum["signedIn"] != true {
		t.Fatalf("已登录公开汇总不对：%d %+v", code, sum)
	}

	// Totals survive what is written down, and keep counting.
	r.hub.Settle(r.relay.Engine(), false)
	must(t, call(local, payload))
	again, _ := r.serviceOf(b, id)
	if again.Traffic.Up < got.Traffic.Up+int64(len(payload)) || again.Traffic.Streams <= got.Traffic.Streams {
		t.Fatalf("流量累计倒退：之前 %+v 之后 %+v", got.Traffic, again.Traffic)
	}

	// Pausing refuses with a reason and resumes cleanly.
	if code := r.do(b, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": true}, &got); code != 200 || got.State != "paused" {
		t.Fatalf("暂停失败：%d %+v", code, got)
	}
	if call(local, []byte("x")) == nil {
		t.Fatal("暂停后仍然可以通过")
	}
	if code := r.do(b, "PATCH", "/api/v1/services/"+id, map[string]any{"paused": false, "name": "renamed"}, &got); code != 200 || got.Name != "renamed" {
		t.Fatalf("恢复失败：%d %+v", code, got)
	}
	var called ownedDevice
	if code := r.do(b, "PATCH", "/api/v1/devices/"+home.State.Device.ID, map[string]any{"name": "改过的名字"}, &called); code != 200 || called.Name != "改过的名字" {
		t.Fatalf("设备改名失败：%d %+v", code, called)
	}
	eventually(t, func() bool { return call(local, payload) == nil })

	// Revoking the key of the connecting device closes it at once and keeps it out.
	stream, e := net.Dial("tcp", local)
	must(t, e)
	defer stream.Close()
	_, e = stream.Write([]byte("hold"))
	must(t, e)
	hold := make([]byte, 4)
	stream.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, e = io.ReadFull(stream, hold)
	must(t, e)
	if code := r.do(b, "DELETE", "/api/v1/devices/"+laptop.State.Device.ID+"/key", nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	stream.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e = stream.Read(hold); e == nil || isTimeout(e) {
		t.Fatalf("吊销后进行中的连接没有断开：%v", e)
	}
	time.Sleep(700 * time.Millisecond)
	if call(local, []byte("x")) == nil {
		t.Fatal("吊销后的设备仍然可以通过")
	}
	if r.admitted(laptop, id, false) || r.admitted(laptop, laptop.State.Device.ID, true) {
		t.Fatal("吊销后的设备仍被接纳")
	}
	_, e = laptop.Status(context.Background())
	refused(t, e, 410, "device_revoked")
	if got, code := r.deviceOf(b, laptop.State.Device.ID); code != 200 || !got.Vacant || got.Online {
		t.Fatalf("吊销后设备的位置应当留着，并且是空的：%d %+v", code, got)
	}

	// Deleting the device disconnects it and forgets its routes, while the site
	// totals keep what they carried.
	before := r.hub.Summarize(r.hub.Cfg.Load()).Bytes
	if code := r.do(b, "DELETE", "/api/v1/devices/"+home.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	if _, code := r.deviceOf(b, home.State.Device.ID); code != 404 {
		t.Fatalf("删除后仍能读到设备：%d", code)
	}
	if _, code := r.serviceOf(b, id); code != 404 {
		t.Fatalf("删除设备后仍能读到它的服务：%d", code)
	}
	forgotten := func() bool {
		return r.relay.Engine().Peek(id) == nil && r.relay.Engine().Peek(home.State.Device.ID) == nil
	}
	if !forgotten() {
		t.Fatal("删除后中继仍保留这台设备的状态")
	}
	r.hub.Brief.Store(nil)
	if after := r.hub.Summarize(r.hub.Cfg.Load()); after.Bytes < before || after.Services != 0 || after.Devices != 1 {
		t.Fatalf("删除设备后全站累计不对：%d → %+v", before, after)
	}
	time.Sleep(500 * time.Millisecond)
	if r.admitted(home, id, true) || r.admitted(home, home.State.Device.ID, true) || !forgotten() {
		t.Fatal("被删除的设备又被重新接纳")
	}
	_, e = home.Status(context.Background())
	refused(t, e, 410, "device_removed")
}

func TestHubIsolation(t *testing.T) {
	r := hubStage(t, nil)
	alice, bob := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 2002, "bob", "")
	aliceKey, bobKey := r.newKey(alice), r.newKey(bob, "enroll", "read", "manage")
	mini, e := r.device(aliceKey, "alice-mini", false)
	must(t, e)
	laptop, e := r.device(aliceKey, "alice-laptop", false)
	must(t, e)
	added, e := r.offer(mini, "tcp", "echo", "")
	must(t, e)
	r.run(mini)
	r.run(laptop)
	id, device := added.Seen.ID, mini.State.Device.ID
	r.ready(mini, "echo")
	local, e := r.reach(laptop, "alice-mini/echo")
	must(t, e)
	eventually(t, func() bool { return call(local, []byte("ok")) == nil })

	// Another account sees nothing of it, through the browser or with a key.
	for _, who := range []any{bob, bobKey} {
		if list := r.devicesOf(who); len(list) != 0 {
			t.Fatalf("bob 看到了别人的设备：%+v", list)
		}
		var services struct{ Services []agent.ServiceSeen }
		if code := r.do(who, "GET", "/api/v1/services", nil, &services); code != 200 || len(services.Services) != 0 {
			t.Fatalf("bob 看到了别人的服务：%d %+v", code, services)
		}
		if _, code := r.deviceOf(who, device); code != 404 {
			t.Fatalf("别的账号读到了设备：%d", code)
		}
		if _, code := r.serviceOf(who, id); code != 404 {
			t.Fatalf("别的账号读到了服务：%d", code)
		}
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"PATCH", "/api/v1/services/" + id, map[string]any{"paused": true}},
			{"DELETE", "/api/v1/services/" + id, nil},
			{"POST", "/api/v1/services/" + id + "/probe", nil},
			{"POST", "/api/v1/services/" + id + "/address", nil},
			{"PATCH", "/api/v1/devices/" + device, map[string]any{"name": "bob 的"}},
			{"DELETE", "/api/v1/devices/" + device + "/key", nil},
			{"DELETE", "/api/v1/devices/" + device, nil},
		} {
			if code := r.do(who, c.method, c.path, c.body, nil); code != 404 {
				t.Fatalf("%s %s 对别的账号应为 404，得到 %d", c.method, c.path, code)
			}
		}
	}
	if code := r.do(bob, "DELETE", "/api/v1/keys/"+aliceKey[4:12], nil, nil); code != 404 {
		t.Fatalf("吊销别人的密钥应为 404，得到 %d", code)
	}
	if code := r.do(bob, "GET", "/api/v1/admin/devices", nil, nil); code != 403 {
		t.Fatalf("普通账号查看全部设备应为 403，得到 %d", code)
	}
	// Passing ?all=1 to the user endpoint never leaks other accounts' devices.
	var bobOnly struct{ Devices []ownedDevice }
	if code := r.do(bob, "GET", "/api/v1/devices?all=1", nil, &bobOnly); code != 200 || len(bobOnly.Devices) != 0 {
		t.Fatalf("/api/v1/devices?all=1 不应泄露别人设备：%d %+v", code, bobOnly)
	}
	if code := r.do(bob, "GET", "/api/v1/admin/users", nil, nil); code != 403 {
		t.Fatalf("普通账号读取用户列表应为 403，得到 %d", code)
	}
	// Naming someone else's device by its id only ever makes one of your own,
	// and so does asking to come back as one that waits for its machine.
	theirs, e := r.device(bobKey, device, false)
	must(t, e)
	if theirs.State.Device.ID == device || theirs.State.Device.Name != device {
		t.Fatalf("bob 的登记落到了别处：%+v", theirs.State.Device)
	}
	old, e := r.device(aliceKey, "alice-old", false)
	must(t, e)
	must(t, old.Call(context.Background(), "/api/v1/device/logout", nil, nil))
	var made struct{ Device agent.DeviceSeen }
	if code := r.do(bobKey, "POST", "/api/v1/enroll", map[string]any{"name": "alice-old", "resume": old.State.Device.ID, "replace": true, "csr": requestFor(t)}, &made); code != 201 || made.Device.ID == old.State.Device.ID {
		t.Fatalf("别的账号不应能接着用 alice 空出来的设备：%d %+v", code, made)
	}
	if list := r.devicesOf(bob); len(list) != 2 {
		t.Fatalf("bob 应有 2 台自己的设备：%+v", list)
	}
	if got, _ := r.deviceOf(alice, old.State.Device.ID); !got.Vacant {
		t.Fatalf("alice 空出来的设备被别人占了：%+v", got)
	}
	if got, _ := r.deviceOf(alice, device); got.Name != "alice-mini" || got.Vacant || !got.Online {
		t.Fatalf("alice 的设备被动过：%+v", got)
	}

	// A valid certificate for one account opens nothing of another: bob's
	// machine, pointed at alice's routes, is turned away without an answer.
	intruder := r.run(theirs)
	intruder.Apply([]agent.LocalService{{ID: id, Target: r.echo.Addr().String()}, {ID: device, Target: r.echo.Addr().String()}}, nil)
	if len(intruder.Served) != 2 {
		t.Fatalf("冒名的线路没有开起来，这个测试什么也没证明：%v", intruder.Failed)
	}
	eventually(t, intruder.Online)
	time.Sleep(600 * time.Millisecond)
	for route, s := range intruder.Served {
		if st := s.Engine.ByRoute[route].Snapshot(); st.Online || st.Spare != 0 {
			t.Fatalf("别的账号的设备接上了 %s：%+v", route, st)
		}
	}
	if r.admitted(theirs, id, true) || r.admitted(theirs, id, false) || r.admitted(theirs, device, true) {
		t.Fatal("别的账号的设备不应被接纳")
	}
	cfg, e := cli.AccessTo(theirs, id, "")
	must(t, e)
	if _, e = cli.ProbeRoute(context.Background(), cfg); e == nil {
		t.Fatal("别的账号的设备不应能访问这个服务")
	}
	if got, _ := r.serviceOf(alice, id); got.Device.Name != "alice-mini" || !got.Online || got.State != "ready" {
		t.Fatalf("alice 的服务被顶替：%+v", got)
	}
	must(t, call(local, []byte("still mine")))

	// The administrator sees every device with its owner via the dedicated
	// /api/v1/admin/devices endpoint, and can switch an account off.
	captain := browser()
	r.signIn(captain, 1001, "captain", "")
	var all struct{ Devices []ownedDevice }
	if code := r.do(captain, "GET", "/api/v1/admin/devices", nil, &all); code != 200 || len(all.Devices) != 5 || slices.ContainsFunc(all.Devices, func(d ownedDevice) bool { return d.Owner == nil }) {
		t.Fatalf("管理员应看到 5 台带所有者的设备：%d %+v", code, all)
	}
	// Admin overview exposes relay operational metrics only, never host OS/Go/RAM/CPU/FD internals.
	var ov map[string]any
	if code := r.do(captain, "GET", "/api/v1/admin/overview", nil, &ov); code != 200 {
		t.Fatalf("管理员读取概览失败：%d", code)
	}
	for _, hidden := range []string{"platform", "go", "memoryBytes", "heapBytes", "cpuSeconds", "goroutines", "openFiles", "fileLimit", "version"} {
		if _, leaked := ov[hidden]; leaked {
			t.Fatalf("管理员概览不应暴露宿主机信息 %q：%+v", hidden, ov)
		}
	}
	var user struct {
		Disabled          bool
		Devices, Services int
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": true}, &user); code != 200 || !user.Disabled || user.Devices != 3 || user.Services != 1 {
		t.Fatalf("停用失败：%d %+v", code, user)
	}
	if code := r.do(alice, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("停用后会话应失效，得到 %d", code)
	}
	if _, code := r.serviceOf(aliceKey, id); code != 401 {
		t.Fatalf("停用后密钥应失效，得到 %d", code)
	}
	_, e = mini.Status(context.Background())
	refused(t, e, 403, "account_disabled")
	time.Sleep(600 * time.Millisecond)
	if call(local, []byte("x")) == nil {
		t.Fatal("停用账号后服务仍然可用")
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/1001", map[string]any{"disabled": true}, nil); code != 409 {
		t.Fatalf("管理员不应能停用自己，得到 %d", code)
	}
	if to := r.signIn(alice, 2001, "alice", ""); to != "/?login=denied" {
		t.Fatalf("停用的账号重新登录去了 %q", to)
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": false}, &user); code != 200 || user.Disabled {
		t.Fatalf("恢复失败：%d", code)
	}
	eventually(t, func() bool { return call(local, []byte("back")) == nil })
}

func TestHubSessionRules(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Block = []string{"mallory"} })
	b := browser()
	// The destination after sign-in never leaves the site.
	for next, want := range map[string]string{"https://evil.example/": "/app", "//evil.example": "/app", "/app#/keys": "/app#/keys", "/\\evil": "/app"} {
		if to := r.signIn(browser(), 3001, "carol", next); to != want {
			t.Fatalf("next=%q 去了 %q，应为 %q", next, to, want)
		}
	}
	r.signIn(b, 3001, "carol", "")
	full, readOnly, manage := r.newKey(b), r.newKey(b, "read"), r.newKey(b, "manage")
	enroll := func(who any, name string) (d agent.DeviceSeen, code int) {
		t.Helper()
		var out struct{ Device agent.DeviceSeen }
		code = r.do(who, "POST", "/api/v1/enroll", map[string]any{"name": name, "csr": requestFor(t)}, &out)
		return out.Device, code
	}
	made, code := enroll(full, "  第一台  ")
	if code != 201 || made.Name != "第一台" || made.Vacant || made.Online || len(made.Services) != 0 {
		t.Fatalf("登记设备失败：%d %+v", code, made)
	}
	place := "/api/v1/devices/" + made.ID
	// A page on another site can send the cookie but not the header.
	if code := r.do(bareBrowser{b}, "PATCH", place, map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("缺少请求头的写操作应为 403，得到 %d", code)
	}
	if code := r.do(bareBrowser{b}, "DELETE", place, nil, nil); code != 403 {
		t.Fatalf("缺少请求头的删除应为 403，得到 %d", code)
	}
	if code := r.do(bareBrowser{b}, "POST", "/auth/logout", nil, nil); code != 403 {
		t.Fatalf("缺少请求头的退出应为 403，得到 %d", code)
	}
	second, code := enroll(full, "第二台")
	if code != 201 {
		t.Fatalf("登记第二台返回 %d", code)
	}
	if _, code := enroll(full, "第一台"); code != 409 {
		t.Fatalf("重名应为 409，得到 %d", code)
	}
	if code := r.do(b, "PATCH", "/api/v1/devices/"+second.ID, map[string]any{"name": "第一台"}, nil); code != 409 {
		t.Fatalf("改成重名应为 409，得到 %d", code)
	}
	for _, bad := range []string{"", "   ", "换\n行", strings.Repeat("长", 49), "a\x00b", "a/b"} {
		if _, code := enroll(full, bad); code != 422 {
			t.Fatalf("名称 %q 应为 422，得到 %d", bad, code)
		}
		if code := r.do(b, "PATCH", place, map[string]any{"name": bad}, nil); code != 422 {
			t.Fatalf("改名为 %q 应为 422，得到 %d", bad, code)
		}
	}
	// A key cannot manage keys, does what its scopes say and nothing else, and
	// works without the browser header.
	for _, k := range []string{full, readOnly, manage} {
		if code := r.do(k, "GET", "/api/v1/keys", nil, nil); code != 403 {
			t.Fatalf("密钥读取密钥列表应为 403，得到 %d", code)
		}
		if code := r.do(k, "POST", "/api/v1/keys", map[string]any{"name": "再来一把", "ttl": 0}, nil); code != 403 {
			t.Fatalf("密钥创建密钥应为 403，得到 %d", code)
		}
	}
	for _, k := range []string{full, readOnly} {
		if code := r.do(k, "DELETE", place, nil, nil); code != 403 {
			t.Fatalf("没有 manage 权限的密钥删除设备应为 403，得到 %d", code)
		}
		if code := r.do(k, "DELETE", place+"/key", nil, nil); code != 403 {
			t.Fatalf("没有 manage 权限的密钥吊销设备应为 403，得到 %d", code)
		}
		if code := r.do(k, "PATCH", place, map[string]any{"name": "改名"}, nil); code != 403 {
			t.Fatalf("没有 manage 权限的密钥改名应为 403，得到 %d", code)
		}
	}
	for _, k := range []string{readOnly, manage} {
		if _, code := enroll(k, "没有权限"); code != 403 {
			t.Fatalf("没有 enroll 权限的密钥登记应为 403，得到 %d", code)
		}
	}
	if _, code := enroll(b, "用会话登记"); code != 401 {
		t.Fatalf("会话不能代替密钥登记，得到 %d", code)
	}
	if got, code := r.deviceOf(readOnly, made.ID); code != 200 || got.ID != made.ID {
		t.Fatalf("只读密钥读取失败：%d", code)
	}
	if _, code := r.deviceOf(manage, made.ID); code != 403 {
		t.Fatalf("没有 read 权限的密钥读取应为 403，得到 %d", code)
	}
	if code := r.do(manage, "DELETE", "/api/v1/devices/"+second.ID, nil, nil); code != 204 {
		t.Fatalf("有 manage 权限的密钥应能删除设备，得到 %d", code)
	}
	for _, wrong := range []string{"wbk_" + full[4:12] + "_" + strings.Repeat("A", 43), "wbk_zzzzzzzz_" + full[13:], "nonsense", ""} {
		if code := r.do(wrong, "GET", "/api/v1/devices", nil, nil); code != 401 {
			t.Fatalf("错误的密钥 %q 应为 401，得到 %d", wrong, code)
		}
	}
	// An expired key stops working.
	must(t, r.hub.Store.Exec("UPDATE wb_keys SET expires = ? WHERE id = ?", time.Now().Add(-time.Minute).Unix(), readOnly[4:12]))
	if code := r.do(readOnly, "GET", "/api/v1/devices", nil, nil); code != 401 {
		t.Fatalf("过期密钥应为 401，得到 %d", code)
	}
	// A signing request must be a real one for an Ed25519 key. It is looked at
	// first, so that one which cannot be signed never creates anything.
	for _, csr := range []string{"x", "-----BEGIN CERTIFICATE REQUEST-----\nAAAA\n-----END CERTIFICATE REQUEST-----\n"} {
		if code := r.do(full, "POST", "/api/v1/enroll", map[string]any{"name": "还没有的", "csr": csr}, nil); code != 422 {
			t.Fatalf("无效的签名请求应为 422，得到 %d", code)
		}
	}
	if list := r.devicesOf(full); len(list) != 1 || list[0].ID != made.ID {
		t.Fatalf("签不了的登记请求不应留下空的设备：%+v", list)
	}

	// A sign-in can only be finished by the browser that began it, and once.
	res, e := b.Get(r.base + "/auth/github")
	must(t, e)
	res.Body.Close()
	to, _ := url.Parse(res.Header.Get("Location"))
	state := to.Query().Get("state")
	r.mu.Lock()
	r.challenges[state] = to.Query().Get("code_challenge")
	r.mu.Unlock()
	finish := func(c *http.Client) string {
		res, e := c.Get(r.base + "/auth/github/callback?code=3002:dave&state=" + url.QueryEscape(state))
		must(t, e)
		res.Body.Close()
		return res.Header.Get("Location")
	}
	if to := finish(browser()); to != "/?login=failed" {
		t.Fatalf("别的浏览器完成了登录：%q", to)
	}
	if to := finish(b); to != "/app" {
		t.Fatalf("发起登录的浏览器没能完成：%q", to)
	}
	if to := finish(b); to != "/?login=failed" {
		t.Fatalf("同一个 state 被用了两次：%q", to)
	}
	// A blocked account is turned away.
	if to := r.signIn(browser(), 3003, "Mallory", ""); to != "/?login=denied" {
		t.Fatalf("被封禁的账号登录去了 %q", to)
	}
	// Signing out ends the session on the server.
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 204 {
		t.Fatalf("退出返回 %d", code)
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("退出后应为 401，得到 %d", code)
	}
	// Pages carry the policy headers; unknown paths answer in the API's shape.
	res, e = http.Get(r.base + "/")
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") != stagePolicy() || res.Header.Get("X-Frame-Options") != "DENY" || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("首页响应头不对：%d %v", res.StatusCode, res.Header)
	}
	var fail struct{ Error struct{ Code string } }
	if code := r.do(nil, "GET", "/nothing/here", nil, &fail); code != 404 || fail.Error.Code != "not_found" {
		t.Fatalf("未知地址应为 404：%d %+v", code, fail)
	}
}

func TestHubQuotaAndReplace(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits = hub.Limits{Devices: 2, Services: 2, Keys: 2, Streams: 1} })
	b := browser()
	r.signIn(b, 4001, "erin", "")
	key := r.newKey(b)
	r.newKey(b)
	if code := r.do(b, "POST", "/api/v1/keys", map[string]any{"name": "第三把", "ttl": 0}, nil); code != 409 {
		t.Fatalf("超出密钥配额应为 409，得到 %d", code)
	}
	first, e := r.device(key, "书房", false)
	must(t, e)
	added, e := r.offer(first, "tcp", "echo", "")
	must(t, e)
	_, e = r.offer(first, "tcp", "spare", "")
	must(t, e)
	_, e = r.offer(first, "tcp", "extra", "")
	refused(t, e, 409, "quota")
	if !strings.Contains(e.Error(), "最多 2 个服务") {
		t.Fatalf("超出服务配额应说明上限：%v", e)
	}
	id, place := added.Seen.ID, first.State.Device.ID
	gone := r.run(first)
	r.ready(first, "echo")

	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	if _, e = r.device(key, "第三台", false); e == nil || !strings.Contains(e.Error(), "最多 2 台设备") {
		t.Fatalf("超出设备配额应被拒绝：%v", e)
	}

	// Another machine of the same name is refused unless it is told to take
	// over, and taking over cuts the old one off.
	if _, e := r.newcomer(key, "second", "书房", false); e == nil || !strings.Contains(e.Error(), "--replace") {
		t.Fatalf("重名的登记应被拒绝并提示 --replace：%v", e)
	}
	if platform.Exists(filepath.Join(r.root, "second")) {
		t.Fatal("登记失败后留下了配置目录")
	}
	second, e := r.newcomer(key, "second", "书房", true)
	must(t, e)
	if second.State.Device.ID != place {
		t.Fatalf("接替之后应当还是同一台设备：%s → %s", place, second.State.Device.ID)
	}
	if r.admitted(first, id, true) || r.admitted(first, place, true) {
		t.Fatal("被替换的机器仍被接纳")
	}
	_, e = first.Status(context.Background())
	refused(t, e, 410, "device_revoked")
	eventually(t, func() bool { return !gone.Online() && len(gone.Lagging()) == 2 })
	// The machine that took the place serves what the place offers, once it
	// has been told where that leads.
	second.State.Services = []agent.LocalService{{ID: id, Name: "echo", Proto: "tcp", Target: r.echo.Addr().String()}}
	r.run(second)
	if s := r.ready(second, "echo"); s.ID != id {
		t.Fatalf("接替之后服务应当还是原来那个：%+v", s)
	}
	if !r.admitted(second, id, true) || gone.Online() {
		t.Fatal("接替的机器应当在线，被接替的不应回来")
	}

	// Signing in again on a machine that is signed in already changes nothing.
	t.Setenv("WHALE_HOME", laptop.Dir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WHALE_KEY", key)
	real := platform.Tool
	t.Cleanup(func() { platform.Tool = real })
	platform.Tool = func(string, ...string) (string, error) { return "", errors.New("not available in tests") }
	before, e := os.ReadFile(filepath.Join(laptop.Dir, "identity.crt"))
	must(t, e)
	_, e = agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true})
	must(t, e)
	if after, _ := os.ReadFile(filepath.Join(laptop.Dir, "identity.crt")); !bytes.Equal(before, after) {
		t.Fatal("重复登录改动了已有的证书")
	}
	if list := r.devicesOf(b); len(list) != 2 {
		t.Fatalf("重复登录多占了名额：%+v", list)
	}

	// The hub's cap on simultaneous requests holds for its routes.
	local, e := r.reach(laptop, "书房/echo")
	must(t, e)
	eventually(t, func() bool { return call(local, []byte("warm")) == nil })
	// The one before counts until the relay has seen it end, which may be a
	// moment after whoever made it has its answer.
	var hold net.Conn
	eventually(t, func() bool {
		if hold, e = net.Dial("tcp", local); e != nil {
			return false
		}
		_, e = hold.Write([]byte("hold"))
		if e == nil {
			hold.SetReadDeadline(time.Now().Add(3 * time.Second))
			_, e = io.ReadFull(hold, make([]byte, 4))
		}
		if e != nil {
			hold.Close()
		}
		return e == nil
	})
	defer hold.Close()
	if call(local, []byte("second")) == nil {
		t.Fatal("超过并发上限的请求没有被拒绝")
	}
	hold.Close()
	eventually(t, func() bool { return call(local, []byte("again")) == nil })
}

// The enrolment authority can be held by the relay's own process, so it must
// be useless for impersonating the relay: its certificate is limited to
// vouching for clients, and a relay certificate signed by it is rejected even
// by a peer that was wrongly made to trust it.
func TestHubAuthorityCannotVouchForRelay(t *testing.T) {
	ca, _, e := hub.OpenCA(t.TempDir())
	must(t, e)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	fake := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "relay"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true}
	der, e := x509.CreateCertificate(rand.Reader, fake, ca.Cert, pub, ca.Key)
	must(t, e)
	leaf, e := x509.ParseCertificate(der)
	must(t, e)
	trusted := x509.NewCertPool()
	trusted.AddCert(ca.Cert)
	if _, e := leaf.Verify(x509.VerifyOptions{Roots: trusted, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); e == nil {
		t.Fatal("登记 CA 签出的服务端证书被接受了")
	}
	if !ca.Cert.MaxPathLenZero || len(ca.Cert.ExtKeyUsage) != 1 || ca.Cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		t.Fatalf("登记 CA 的用途限制不对：%+v", ca.Cert.ExtKeyUsage)
	}
	// The same directory yields the same authority again.
	dir := t.TempDir()
	first, pem1, e := hub.OpenCA(dir)
	must(t, e)
	second, pem2, e := hub.OpenCA(dir)
	must(t, e)
	if !first.Cert.Equal(second.Cert) || !bytes.Equal(pem1, pem2) {
		t.Fatal("重新打开得到了不同的登记 CA")
	}
	if block, _ := pem.Decode(pem1); block == nil {
		t.Fatal("登记 CA 不是 PEM")
	}
}

func TestHubConfig(t *testing.T) {
	dir := t.TempDir()
	if s, e := hub.Load(dir); s != nil || e != nil {
		t.Fatalf("没有 hub.yaml 时应返回空：%v %v", s, e)
	}
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), []byte(text), 0600))
	}
	good := "url: https://bridge.example.com\nlisten: 127.0.0.1:19480\nrelay: relay.example.com:24443\n"
	write(good)
	s, e := hub.Load(dir)
	must(t, e)
	if s.Origin != "https://bridge.example.com" || !s.Secure || s.Secret != "" || s.Limits.Devices != 5 || s.Limits.Services != 8 || s.DSN != "" || !s.Welcome("anyone", 1) {
		t.Fatalf("默认值不对：%+v", s)
	}
	for name, text := range map[string]string{
		"明文公网地址":      strings.Replace(good, "https://", "http://", 1),
		"带路径的地址":      strings.Replace(good, "example.com\nlisten", "example.com/x\nlisten", 1),
		"公网监听":        strings.Replace(good, "127.0.0.1:19480", "0.0.0.0:19480", 1),
		"未知字段":        good + "signup: open\n",
		"数据库里写了口令":    good + "database: postgres://u:secret@127.0.0.1:5432/db\n",
		"不是 postgres": good + "database: mysql://u@127.0.0.1/db\n",
		"缺少 secret":   good + "github:\n  client_id: Iv1.abcdefgh\n",
		"设备配额越界":      good + "limits:\n  devices: 1001\n",
		"设备配额为负":      good + "limits:\n  devices: -1\n",
		"服务配额越界":      good + "limits:\n  services: 65\n",
		"密钥配额为零":      good + "limits:\n  keys: 0\n",
		"并发配额为零":      good + "limits:\n  streams: 0\n",
		"流量额度为负":      good + "limits:\n  quota: -1\n",
		"速率太低":        good + "limits:\n  rate: 100\n",
		"隧道域名是门户自己":   good + "tunnel:\n  domain: bridge.example.com\n",
		"隧道域名是门户的上级":  good + "tunnel:\n  domain: example.com\n",
		"代理网段无效":      good + "proxies: [not-an-ip]\n",
	} {
		write(text)
		if _, e := hub.Load(dir); e == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
	// A file from before 0.4 says bridges where this one says devices.
	write(good + "limits:\n  bridges: 3\n  access: 8\n  keys: 10\n  streams: 32\n")
	s, e = hub.Load(dir)
	must(t, e)
	if s.Limits.Devices != 3 || s.Limits.Services != 8 {
		t.Fatalf("旧的 limits.bridges 应当读作设备数：%+v", s.Limits)
	}
	write(good + "database: postgres://bridge@127.0.0.1:5432/bridge?sslmode=disable\nallow: [Alice, \"42\"]\nadmins: [root]\nproxies: [127.0.0.1, 10.0.0.0/8]\nproxy_header: X-Real-IP\n")
	must(t, os.WriteFile(filepath.Join(dir, "database.secret"), []byte("p@ss/word\n"), 0600))
	s, e = hub.Load(dir)
	must(t, e)
	u, e := url.Parse(s.DSN)
	must(t, e)
	if pass, _ := u.User.Password(); pass != "p@ss/word" || u.Query().Get("sslmode") != "disable" || u.Query().Get("connect_timeout") == "" {
		t.Fatalf("数据库地址拼装不对：%s", u.Redacted())
	}
	if !s.Welcome("alice", 7) || !s.Welcome("renamed", 42) || !s.Welcome("root", 9) || s.Welcome("stranger", 8) {
		t.Fatal("准入名单判断不对")
	}
	// Only a configured proxy is believed about who the caller is.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Real-IP", "203.0.113.9")
	req.RemoteAddr = "127.0.0.1:5000"
	if got := s.Caller(req); got != "203.0.113.9" {
		t.Fatalf("代理转发的来访地址没有被采用：%s", got)
	}
	req.RemoteAddr = "198.51.100.7:5000"
	if got := s.Caller(req); got != "198.51.100.7" {
		t.Fatalf("非代理来源伪造的请求头被采用了：%s", got)
	}
}

// TestHubAdminsByNumber: an administrator is safest named by the number of
// the account. A login made of digits must not pass for that number, and an
// administrator named by login is pointed out to whoever runs the hub.
func TestHubAdminsByNumber(t *testing.T) {
	for _, c := range []struct {
		list  []string
		login string
		id    int64
		want  bool
	}{
		{[]string{"1001"}, "captain", 1001, true},
		{[]string{"1001"}, "renamed", 1001, true},
		{[]string{"1001"}, "1001", 3003, false}, // somebody took the number for a name
		{[]string{"captain"}, "Captain", 1001, true},
		{[]string{"captain"}, "stranger", 1001, false},
		{[]string{"captain", "1001"}, "1001", 3003, false},
		{[]string{""}, "", 0, false},
		{nil, "captain", 1001, false},
	} {
		if got := hub.Listed(c.list, c.login, c.id); got != c.want {
			t.Fatalf("listed(%q, %q, %d) = %v", c.list, c.login, c.id, got)
		}
	}

	r := hubStage(t, func(c *hub.Config) { c.Admins = []string{"1001"} })
	if n := r.relay.Journal.Count("admin_by_name"); n != 0 {
		t.Fatalf("按数字 ID 写的管理员不该有提醒，记了 %d 条", n)
	}
	captain, squatter := browser(), browser()
	r.signIn(captain, 1001, "renamed-captain", "")
	r.signIn(squatter, 3003, "1001", "")
	if code := r.do(captain, "GET", "/api/v1/admin/users", nil, nil); code != 200 {
		t.Fatalf("改了名的管理员应仍是管理员，得到 %d", code)
	}
	if code := r.do(squatter, "GET", "/api/v1/admin/users", nil, nil); code != 403 {
		t.Fatalf("用户名恰好是管理员数字 ID 的人不应成为管理员，得到 %d", code)
	}

	// Naming one by login keeps working, and is pointed out: at the start, which
	// the other tests see, and when hub.yaml changes.
	dir := filepath.Join(r.root, "kit", "relay")
	raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
	must(t, e)
	var c hub.Config
	must(t, yaml.Unmarshal(raw, &c))
	c.Admins = []string{"1001", "captain"}
	raw, e = yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
	next, e := hub.Load(dir)
	must(t, e)
	must(t, r.hub.Apply(next))
	if n := r.relay.Journal.Count("admin_by_name"); n != 1 {
		t.Fatalf("按用户名写的管理员应有一条提醒，记了 %d 条", n)
	}
	events := r.relay.Journal.Recent(logs.JournalSize)
	at := slices.IndexFunc(events, func(e logs.Event) bool { return e.Code == "admin_by_name" })
	if text := events[at].Text; !strings.Contains(text, "captain") || strings.Contains(text, "1001") || !strings.Contains(text, "数字 ID") {
		t.Fatalf("提醒没有说清是谁、该怎么改：%s", text)
	}

	// The file init writes says the same, so that following it leads nobody
	// into what the hub then warns about.
	fresh := filepath.Join(t.TempDir(), "kit")
	must(t, hub.Initialize(tunnel.Options{Dir: fresh, Server: "bridge.example.com:30643", Listen: "0.0.0.0:30643", Admin: "127.0.0.1:29441",
		Hub: "https://bridge.example.com", Web: "127.0.0.1:29480"}))
	hint, e := os.ReadFile(filepath.Join(fresh, "relay", "hub.yaml"))
	must(t, e)
	if text := string(hint); !strings.Contains(text, "admins 填你的 GitHub 数字 ID") || strings.Contains(text, "admins 填你的 GitHub 用户名") || !strings.Contains(text, "quota") {
		t.Fatalf("生成的 hub.yaml 没有说管理员要写数字 ID、对所有人开放时要设额度：\n%s", text)
	}
	if _, e := hub.Load(filepath.Join(fresh, "relay")); e != nil {
		t.Fatalf("生成的 hub.yaml 原样读不进来：%v", e)
	}
}

// TestHubWebSignInsPerOrigin: one address holds a few unfinished sign-ins and
// no more. A newer one takes the place of its own oldest, never of somebody
// else's.
func TestHubWebSignInsPerOrigin(t *testing.T) {
	r := hubStage(t, nil)
	get := func(b *http.Client, from, path string) *http.Response {
		req, e := http.NewRequest("GET", r.base+path, nil)
		must(t, e)
		req.Header.Set("X-Real-IP", from)
		res, e := b.Do(req)
		must(t, e)
		res.Body.Close()
		return res
	}
	begin := func(b *http.Client, from string) string {
		res := get(b, from, "/auth/github")
		to, e := url.Parse(res.Header.Get("Location"))
		must(t, e)
		state := to.Query().Get("state")
		if res.StatusCode != 302 || state == "" {
			t.Fatalf("登录没有开始：%d %s", res.StatusCode, to)
		}
		r.mu.Lock()
		r.challenges[state] = to.Query().Get("code_challenge")
		r.mu.Unlock()
		return state
	}
	finish := func(b *http.Client, from, state string) string {
		return get(b, from, "/auth/github/callback?code="+url.QueryEscape("2001:alice")+"&state="+url.QueryEscape(state)).Header.Get("Location")
	}
	const here, elsewhere = "198.51.100.1", "198.51.100.2"
	first, other, last := browser(), browser(), browser()
	oldest := begin(first, here)
	// Which of two is the older is told by when they began. The clock of
	// Windows stands still for longer than one takes: see it move first.
	for began := time.Now(); !time.Now().After(began); {
		time.Sleep(time.Millisecond)
	}
	theirs := begin(other, elsewhere)
	for range hub.FlowsPerOrigin - 1 {
		begin(browser(), here)
	}
	held := func() (n int, has bool) {
		r.hub.Fmu.Lock()
		defer r.hub.Fmu.Unlock()
		_, has = r.hub.Flows[oldest]
		return len(r.hub.Flows), has
	}
	if n, has := held(); n != hub.FlowsPerOrigin+1 || !has {
		t.Fatalf("上限以内的登录不该被顶掉：%d 个，最早的还在=%v", n, has)
	}
	newest := begin(last, here)
	if n, has := held(); n != hub.FlowsPerOrigin+1 || has {
		t.Fatalf("同一来源超过上限应顶掉自己最早的一个：%d 个，最早的还在=%v", n, has)
	}
	if to := finish(first, here, oldest); to != "/?login=failed" {
		t.Fatalf("被顶掉的登录不应还能完成：%q", to)
	}
	if to := finish(other, elsewhere, theirs); to != "/app" {
		t.Fatalf("别的来源的登录不应受影响：%q", to)
	}
	if to := finish(last, here, newest); to != "/app" {
		t.Fatalf("最新的登录应能完成：%q", to)
	}
}

// TestHubAuditIsPruned: the record of who did what, and from where, is kept
// for half a year and looked over once an hour.
func TestHubAuditIsPruned(t *testing.T) {
	r := hubStage(t, nil)
	h, now := r.hub, time.Now()
	put := func(action string, age time.Duration) {
		must(t, h.Store.Exec("INSERT INTO wb_audit (at, uid, action, subject, origin) VALUES (?, ?, ?, ?, ?)", now.Add(-age).UnixMilli(), 1, action, "", "192.0.2.1"))
	}
	has := func(action string) bool {
		var n int
		must(t, h.Store.Row([]any{&n}, "SELECT COUNT(*) FROM wb_audit WHERE action = ?", action))
		return n > 0
	}
	put("test.old", hub.AuditKeep+time.Hour)
	put("test.kept", hub.AuditKeep-2*time.Hour)
	h.Sweep(now)
	if has("test.old") || !has("test.kept") {
		t.Fatalf("应只清掉超过保留期的记录：旧的还在=%v 新的还在=%v", has("test.old"), has("test.kept"))
	}
	// Not on every round: the table is large and the answer rarely changes.
	put("test.late", hub.AuditKeep+time.Hour)
	h.Sweep(now.Add(59 * time.Minute))
	if !has("test.late") {
		t.Fatal("一小时内不应再清理一次")
	}
	h.Sweep(now.Add(time.Hour))
	if has("test.late") || !has("test.kept") {
		t.Fatalf("满一小时应再清理一次：旧的还在=%v 新的还在=%v", has("test.late"), has("test.kept"))
	}
}

// TestHubStoreOutage: what the hub cannot write down it must not pretend to
// have done.
func TestHubStoreOutage(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		t.Skip("写不进去的数据库是用 SQLite 的只读开关模拟的")
	}
	r := hubStage(t, nil)
	b := browser()
	r.signIn(b, 2001, "alice", "")
	hubURL, e := url.Parse(r.base)
	must(t, e)
	signedIn := func() bool {
		for _, c := range b.Jar.Cookies(hubURL) {
			if c.Name == "wb_session" && c.Value != "" {
				return true
			}
		}
		return false
	}
	if !signedIn() {
		t.Fatal("登录后应有会话 Cookie")
	}
	// The hub keeps one connection to SQLite, so this holds for all it does:
	// reading goes on, writing fails.
	must(t, r.hub.Store.Exec("PRAGMA query_only = ON"))

	// Signing out ends the session at the hub. When that cannot be done the
	// browser keeps its cookie and is told, instead of looking signed out while
	// the session lives on.
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 503 || !signedIn() {
		t.Fatalf("会话删不掉时退出登录应回答 503 并保留 Cookie，得到 %d，Cookie 还在=%v", code, signedIn())
	}
	if code := r.do(b, "GET", "/api/v1/me", nil, nil); code != 200 {
		t.Fatalf("没能退出的会话应仍然有效，得到 %d", code)
	}
	// A record that could not be written is pointed out.
	lost := r.relay.Journal.Count("audit_lost")
	r.hub.Audit(2001, "test.action", "", "", "192.0.2.1")
	if n := r.relay.Journal.Count("audit_lost"); n != lost+1 {
		t.Fatalf("没写进去的操作记录应有一条提醒，多了 %d 条", n-lost)
	}

	must(t, r.hub.Store.Exec("PRAGMA query_only = OFF"))
	if code := r.do(b, "POST", "/auth/logout", nil, nil); code != 204 || signedIn() {
		t.Fatalf("数据库恢复后应能退出，得到 %d，Cookie 还在=%v", code, signedIn())
	}
	if n := r.relay.Journal.Count("audit_lost"); n != lost+1 {
		t.Fatalf("写得进去的操作记录不应有提醒，多了 %d 条", n-lost-1)
	}
}

// The hub stops taking services while the relay still has connections for
// the ones it took: each needs its idle pool, and as much again while it is
// in use.
func TestHubCapacity(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Services = 10 })
	r.restart(func(c *tunnel.Config) { c.Limit, c.Pool = 24, 4 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	var made []string
	for i := range 3 {
		a, e := r.offer(m, "tcp", "echo-"+strconv.Itoa(i), "")
		if e != nil {
			t.Fatalf("第 %d 个服务应当能添加：%v", i+1, e)
		}
		made = append(made, a.Seen.ID)
	}
	_, e = r.offer(m, "tcp", "one-too-many", "")
	refused(t, e, 409, "quota")
	if !strings.Contains(e.Error(), "容量已满") {
		t.Fatalf("超出中继容量时应当拒绝并说明：%v", e)
	}
	if code := r.do(alice, "DELETE", "/api/v1/services/"+made[0], nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	if _, e = r.offer(m, "tcp", "in-its-place", ""); e != nil {
		t.Fatalf("腾出位置后应当能再添加：%v", e)
	}
}

// The list of accounts keeps its order from one look to the next, also among
// accounts that first signed in within the same second.
func TestAccountListKeepsItsOrder(t *testing.T) {
	r := hubStage(t, nil)
	captain := browser()
	r.signIn(captain, 1001, "captain", "")
	for i, id := range []int64{3007, 3002, 3009, 3001, 3005, 3008, 3003, 3006, 3004} {
		r.signIn(browser(), id, fmt.Sprintf("guest-%d", i), "")
	}
	at := time.Now().UTC().Truncate(time.Second)
	r.hub.Mu.Lock()
	for _, u := range r.hub.Users {
		u.Created = at
	}
	r.hub.Mu.Unlock()
	for round := 0; round < 30; round++ {
		var list struct{ Users []struct{ ID int64 } }
		if code := r.do(captain, "GET", "/api/v1/admin/users", nil, &list); code != 200 || len(list.Users) != 10 {
			t.Fatalf("读取账号列表返回 %d，%d 个账号", code, len(list.Users))
		}
		if !slices.IsSortedFunc(list.Users, func(a, b struct{ ID int64 }) int { return cmp.Compare(a.ID, b.ID) }) {
			t.Fatalf("同一时刻注册的账号应当按编号排列，第 %d 次读到：%+v", round+1, list.Users)
		}
	}
}

// TestHubReloadBarringUserDoesNotDeadlock exercises Service.Reload while
// hub.yaml newly bars an active account (regression test for C-2 deadlock).
func TestHubReloadBarringUserDoesNotDeadlock(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	r.run(m)
	eventually(t, func() bool {
		got, _ := r.deviceOf(alice, m.State.Device.ID)
		return got.Online
	})
	dir := filepath.Join(r.root, "kit", "relay")
	raw, e := os.ReadFile(filepath.Join(dir, "hub.yaml"))
	must(t, e)
	var c hub.Config
	must(t, yaml.Unmarshal(raw, &c))
	c.Block = []string{"2001"}
	raw, e = yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), raw, 0600))
	done := make(chan error, 1)
	go func() { done <- r.relay.Reload(filepath.Join(dir, "bridge.yaml")) }()
	select {
	case e := <-done:
		must(t, e)
	case <-time.After(5 * time.Second):
		t.Fatal("Service.Reload 在封禁活跃账号时发生死锁")
	}
	if code := r.do(alice, "GET", "/api/v1/me", nil, nil); code != 401 {
		t.Fatalf("被封禁账号应当无法访问 API，得到 %d", code)
	}
}

// TestHubAdminCannotDisableAnotherAdmin ensures one admin cannot lock out
// another configured administrator via PATCH /api/v1/admin/users/{id}.
func TestHubAdminCannotDisableAnotherAdmin(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Admins = []string{"1001", "1002"} })
	a1, a2 := browser(), browser()
	r.signIn(a1, 1001, "adm1", "")
	r.signIn(a2, 1002, "adm2", "")
	if code := r.do(a1, "PATCH", "/api/v1/admin/users/1002", map[string]any{"disabled": true}, nil); code != 409 {
		t.Fatalf("管理员不应能停用另一名管理员，得到 %d", code)
	}
}
