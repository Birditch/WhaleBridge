package integration

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// knocked goes to the relay with a machine's certificate and asks for a route
// in a role, as a program of its own making would. It returns the connection
// and the relay's first byte, zero when it hung up without one.
func (r *hubRig) knocked(m *agent.Machine, route string, role byte) (*tls.Conn, byte) {
	r.t.Helper()
	secure, e := m.Secure()
	must(r.t, e)
	c, e := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", m.State.Relay, secure)
	must(r.t, e)
	r.t.Cleanup(func() { c.Close() })
	tunnel.Timeout(c, 4*time.Second)
	first := wire.Preface(role, route)
	if role == wire.RoleMonitor || role == wire.RolePresence {
		first = append(first, wire.HelloBytes(wire.LocalHello(0))...)
	}
	_, e = c.Write(first)
	must(r.t, e)
	var b byte
	if role == wire.RoleMonitor || role == wire.RolePresence {
		// The relay's hello comes before its first ping, or a reason instead.
		_, b, e = wire.ReadHello(c)
	}
	if e == nil && b == 0 {
		b, e = tunnel.One(c)
	}
	if isTimeout(e) {
		r.t.Fatalf("中继对 %s 上的 %c 既不回答也不挂断", route, role)
	}
	return c, b
}

// used sets what an account has moved this month, as of now. A byte is counted
// a moment after it has arrived, so what is on its way is waited for.
func (r *hubRig) used(uid, n int64) {
	r.t.Helper()
	moved := func() (n int64) {
		for _, t := range r.relay.Engine().Tunnels() {
			n += t.Up.Load() + t.Down.Load()
		}
		return n
	}
	for last := int64(-1); last != moved(); time.Sleep(50 * time.Millisecond) {
		last = moved()
	}
	r.hub.Mu.Lock()
	r.hub.Usage[uid] = 0 // so that counting what is outstanding does not reach the limit
	r.hub.Mu.Unlock()
	r.hub.Settle(r.relay.Engine(), false)
	r.hub.Mu.Lock()
	defer r.hub.Mu.Unlock()
	r.hub.Usage[uid], r.hub.Owed[uid] = n, true
}

func (r *hubRig) usage(uid int64) int64 {
	r.hub.Mu.RLock()
	defer r.hub.Mu.RUnlock()
	return r.hub.Usage[uid]
}

// reconfigure changes hub.yaml and has the running relay read it again.
func (r *hubRig) reconfigure(change func(*hub.Config)) {
	r.t.Helper()
	path := filepath.Join(r.root, "kit", "relay", "hub.yaml")
	raw, e := os.ReadFile(path)
	must(r.t, e)
	var c hub.Config
	must(r.t, yaml.Unmarshal(raw, &c))
	change(&c)
	raw, e = yaml.Marshal(c)
	must(r.t, e)
	must(r.t, os.WriteFile(path, raw, 0600))
	r.former = len(c.Aliases) > 0
	must(r.t, r.relay.Reload(filepath.Join(r.root, "kit", "relay", "bridge.yaml")))
}

// held opens a stream that stays open, and proves that it carries. It is
// used until the end of a test, which on a slow machine is long after it was
// opened: the limit is there for a test that hangs, not for one that takes
// its time.
func held(t *testing.T, address string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, e := net.DialTimeout("tcp", address, 2*time.Second)
	must(t, e)
	t.Cleanup(func() { c.Close() })
	tunnel.Timeout(c, time.Minute)
	br := bufio.NewReader(c)
	expectEcho(t, c, br, "hold", "hold")
	return c, br
}

// TestQuotaShutsEveryWayIn: an account that has used up its month is shut out
// on every path at once, on all its devices, and nobody else is.
func TestQuotaShutsEveryWayIn(t *testing.T) {
	const quota = 1 << 20
	w := webStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	site := w.target
	address, _ := w.web(w.home, "site", "public")
	socket := newWebTarget(t)
	w.target = socket.l.Addr().String()
	link, e := w.offer(w.home, "orca", "", "")
	must(t, e)
	w.target = w.echo.Addr().String()
	_, e = w.offer(w.home, "tcp", "echo", "")
	must(t, e)
	laptop, e := w.device(w.key, "laptop", false)
	must(t, e)
	_, e = w.offer(laptop, "tcp", "other", "")
	must(t, e)
	bob, captain := browser(), browser()
	w.signIn(bob, 3002, "bob", "")
	w.signIn(captain, 1001, "captain", "")
	bobKey := w.newKey(bob, "enroll")
	bobs, e := w.device(bobKey, "bobs", false)
	must(t, e)
	_, e = w.offer(bobs, "tcp", "echo", "")
	must(t, e)
	bobsToo, e := w.device(bobKey, "bobs-too", false)
	must(t, e)
	w.target = site
	w.run(w.home)
	w.run(laptop)
	w.run(bobs)
	ids := map[string]string{}
	for _, name := range []string{"site", "orca", "echo"} {
		ids[name] = w.ready(w.home, name).ID
	}
	ids["other"] = w.ready(laptop, "other").ID
	w.ready(bobs, "echo")
	echo, e := w.reach(laptop, "home/echo")
	must(t, e)
	other, e := w.reach(w.home, "laptop/other")
	must(t, e)
	theirs, e := w.reach(bobsToo, "bobs/echo")
	must(t, e)

	// One stream of every kind, all open while the account runs out.
	onEcho, readEcho := held(t, echo)
	onOther, readOther := held(t, other)
	onTheirs, readTheirs := held(t, theirs)
	onLink, readLink, status := w.open(link.Seen.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, onLink, readLink, "", "early")
	req, e := http.NewRequest("GET", address+"/stream", nil)
	must(t, e)
	page, e := w.visitor().Do(req)
	must(t, e)
	defer page.Body.Close()
	readPage := bufio.NewReader(page.Body)
	if line, e := readPage.ReadString('\n'); e != nil || line != "one\n" {
		t.Fatalf("网页流没有开始：%q %v", line, e)
	}

	// One byte short of the limit nothing changes.
	settle := func() { w.hub.Settle(w.relay.Engine(), false) }
	w.used(3001, quota-9)
	expectEcho(t, onEcho, readEcho, "four", "four")
	eventually(t, func() bool { settle(); return w.usage(3001) == quota-1 })
	for id := range maps.Values(ids) {
		if why := w.hub.Refusal(id); why != 0 {
			t.Fatalf("还差一个字节就被拒绝了：%c", why)
		}
	}
	expectEcho(t, onOther, readOther, "still", "still")
	if res, _ := w.ask(w.visitor(), "GET", address+"/", nil); res.StatusCode != 200 {
		t.Fatalf("还差一个字节时网页服务应当可用：%d", res.StatusCode)
	}

	// Exactly at the limit everything of the account ends, on both devices.
	w.used(3001, quota-10)
	expectEcho(t, onEcho, readEcho, "five!", "five!")
	eventually(t, func() bool { settle(); return w.usage(3001) == quota })
	expectClosed(t, onEcho, readEcho)
	expectClosed(t, onOther, readOther)
	expectClosed(t, onLink, readLink)
	if _, e = io.ReadAll(readPage); e == nil {
		t.Fatal("进行中的网页应当中断，而不是像正常结束")
	}
	w.said(laptop, ids["echo"], wire.WhyQuota)
	w.said(w.home, ids["other"], wire.WhyQuota)
	if res, body := w.fetch(w.within(link.Seen.Address), "Connection", "Upgrade", "Upgrade", "websocket"); res.StatusCode != 403 || !strings.Contains(body, "额度") {
		t.Fatalf("地址应当说明额度用完：%d %q", res.StatusCode, body)
	}
	reached := w.reached()
	if res, body := w.ask(w.visitor(), "GET", address+"/", nil); res.StatusCode != 403 || !strings.Contains(body, "额度") || w.reached() != reached {
		t.Fatalf("网页服务应当说明额度用完，并且不打扰服务：%d %q", res.StatusCode, body)
	}
	for name, id := range ids {
		if s, _ := w.serviceOf(w.owner, id); s.State != "quota" {
			t.Fatalf("%s 的状态应为 quota：%s", name, s.State)
		}
		var p struct{ State, Error string }
		if code := w.do(w.owner, "POST", "/api/v1/services/"+id+"/probe", nil, &p); code != 200 || p.State != "fail" || !strings.Contains(p.Error, "额度") {
			t.Fatalf("%s 的检查应当说明额度用完：%d %+v", name, code, p)
		}
	}
	// The devices themselves stay signed in, and can see why.
	if v := w.seen(w.home); !v.Device.Online || v.Usage.Bytes != quota || v.Limits.Quota != quota || v.Usage.Period != time.Now().UTC().Format("2006-01") {
		t.Fatalf("设备应当仍然在线并看得到用量：%+v %+v", v.Usage, v.Limits)
	}
	if n := w.relay.Journal.Count("quota_reached"); n != 1 {
		t.Fatalf("额度用完应当记一次，记了 %d 次", n)
	}

	// Bob has moved something too, and has a month of his own.
	expectEcho(t, onTheirs, readTheirs, "mine", "mine")
	must(t, call(theirs, []byte("new")))

	// What an account has used is for itself and for whoever runs the hub.
	var me struct{ Usage struct{ Bytes int64 } }
	settle()
	if code := w.do(bob, "GET", "/api/v1/me", nil, &me); code != 200 || me.Usage.Bytes == 0 || me.Usage.Bytes >= quota {
		t.Fatalf("bob 的用量应当只是他自己的：%d %d", code, me.Usage.Bytes)
	}
	var users struct {
		Quota int64
		Users []struct{ ID, Bytes int64 }
	}
	if code := w.do(captain, "GET", "/api/v1/admin/users", nil, &users); code != 200 || users.Quota != quota || !slices.ContainsFunc(users.Users, func(u struct{ ID, Bytes int64 }) bool { return u.ID == 3001 && u.Bytes == quota }) {
		t.Fatalf("管理员应当看得到各账号的用量：%d %+v", code, users)
	}
	w.publicly()
}

// said checks what the relay answers a machine that asks for a route the ways
// a visitor can.
func (r *hubRig) said(m *agent.Machine, route string, want byte) {
	r.t.Helper()
	for _, role := range []byte{wire.RoleVisitor, wire.RoleStandby, wire.RoleProbe} {
		if _, b := r.knocked(m, route, role); b != want {
			r.t.Fatalf("%s 上的 %c 应当得到 %q，得到 %q", route, role, want, b)
		}
	}
}

// publicly checks what a stranger can read: sums over everybody, and nothing
// that tells of one account.
func (w *webRig) publicly() {
	w.t.Helper()
	w.hub.Brief.Store(nil)
	var sum map[string]any
	if code := w.do(nil, "GET", "/api/v1/public/summary", nil, &sum); code != 200 {
		w.t.Fatalf("公开汇总返回 %d", code)
	}
	open := []string{"login", "repo", "signedIn", "signup", "web"}
	if got := slices.Sorted(maps.Keys(sum)); !slices.Equal(got, open) {
		w.t.Fatalf("公开汇总里的内容变了，确认不暴露机器/运行数据：%v", got)
	}
	for _, path := range []string{"/api/v1/me", "/api/v1/admin/users", "/api/v1/admin/devices", "/api/v1/admin/overview", "/api/v1/devices"} {
		if code := w.do(nil, "GET", path, nil, nil); code != 401 {
			w.t.Fatalf("匿名读取 %s 应为 401，得到 %d", path, code)
		}
	}
	// The collector's page is on another port, behind a token.
	cfg := loadTest(w.t, filepath.Join(w.root, "kit", "relay", "bridge.yaml"))
	for _, path := range []string{"/metrics", "/vitals"} {
		if res, _ := w.fetch(path); res.StatusCode != 404 {
			w.t.Fatalf("门户上不应有 %s：%d", path, res.StatusCode)
		}
		req, e := http.NewRequest("GET", "http://"+cfg.Admin+path, nil)
		must(w.t, e)
		for _, token := range []string{"", cfg.Token} {
			if token != "" {
				req.SetBasicAuth("admin", token)
			}
			res, e := http.DefaultClient.Do(req)
			must(w.t, e)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if token == "" && res.StatusCode != 401 || token != "" && res.StatusCode != 200 {
				w.t.Fatalf("%s 的应答不对：%d", path, res.StatusCode)
			}
			// The account's number counts as itself, not as four digits in the
			// middle of a measurement.
			for _, private := range []string{"alice", "bob", `(^|[^0-9.])3001([^0-9.]|$)`, w.home.State.Device.ID, "quota"} {
				if regexp.MustCompile(private).Match(body) {
					w.t.Fatalf("%s 里出现了 %q：\n%s", path, private, body)
				}
			}
		}
	}
}

// TestQuotaOutlivesARestart: what was used is still used after a restart. It
// ends with the month, and with a hub.yaml that allows more.
func TestQuotaOutlivesARestart(t *testing.T) {
	const quota = 1 << 20
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	r.run(home)
	id := r.ready(home, "echo").ID
	local, e := r.reach(laptop, "home/echo")
	must(t, e)

	// Counted without anybody asking: the relay writes down the rest as it stops.
	payload := bytes.Repeat([]byte("w"), 5000)
	must(t, call(local, payload))
	r.restart(nil)
	if n := r.usage(2001); n != 10000 {
		t.Fatalf("重新启动后应当记得用了 10000 字节，得到 %d", n)
	}
	r.used(2001, quota+1)
	r.restart(nil)
	r.said(laptop, id, wire.WhyQuota)
	if call(local, []byte("x")) == nil {
		t.Fatal("额度用完之后重新启动不应又放行")
	}

	// A larger allowance lets the account in at once, a smaller one shuts it out.
	r.reconfigure(func(c *hub.Config) { c.Limits.Quota = 2 * quota })
	eventually(t, func() bool { return call(local, []byte("more")) == nil })
	r.reconfigure(func(c *hub.Config) { c.Limits.Quota = quota })
	r.said(laptop, id, wire.WhyQuota)
	r.reconfigure(func(c *hub.Config) { c.Limits.Quota = 0 })
	eventually(t, func() bool { return call(local, []byte("no limit")) == nil })
	r.reconfigure(func(c *hub.Config) { c.Limits.Quota = quota })
	r.said(laptop, id, wire.WhyQuota)

	// The month ends while the relay runs. The clock cannot be set from here;
	// what was counted is dated back instead.
	r.hub.Settle(r.relay.Engine(), false)
	r.hub.Mu.Lock()
	r.hub.Period = "2001-01"
	r.hub.Mu.Unlock()
	r.hub.Settle(r.relay.Engine(), false)
	if n := r.usage(2001); n != 0 {
		t.Fatalf("新的一月应当从零开始，得到 %d", n)
	}
	eventually(t, func() bool { return call(local, []byte("new month")) == nil })
	if v := r.seen(home); v.Usage.Period != time.Now().UTC().Format("2006-01") {
		t.Fatalf("用量的月份不对：%+v", v.Usage)
	}

	// And while it is stopped: last month's row is kept and not counted.
	r.used(2001, quota+7)
	r.hub.Settle(r.relay.Engine(), false)
	last := time.Now().UTC().AddDate(0, 0, -time.Now().UTC().Day()).Format("2006-01")
	must(t, r.hub.Store.Exec("UPDATE wb_usage SET period = ? WHERE uid = 2001", last))
	r.restart(nil)
	if n := r.usage(2001); n != 0 {
		t.Fatalf("上个月的用量算进了这个月：%d", n)
	}
	var kept int64
	must(t, r.hub.Store.Row([]any{&kept}, "SELECT bytes FROM wb_usage WHERE uid = 2001 AND period = ?", last))
	if kept != quota+7 {
		t.Fatalf("上个月的记录应当留着：%d", kept)
	}
	eventually(t, func() bool { return call(local, []byte("open")) == nil })
}

// TestMonthsOnlyGoForward: a clock that is set back, or was read before the
// month ended and used after it, does not bring the old month back with
// nothing counted in it.
func TestMonthsOnlyGoForward(t *testing.T) {
	const later = "9999-12"
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	a, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	g := r.relay.Engine()
	r.hub.Mu.Lock()
	r.hub.Period, r.hub.Usage[2001] = later, 500
	r.hub.Mu.Unlock()
	expect := func(when string, want int64) {
		t.Helper()
		r.hub.Settle(g, false)
		var stored int64
		must(t, r.hub.Store.Row([]any{&stored}, "SELECT bytes FROM wb_usage WHERE uid = 2001 AND period = ?", later))
		if n := r.usage(2001); n != want || stored != want {
			t.Fatalf("%s：月份不应倒退，用量应为 %d，得到 %d，记下的是 %d", when, want, n, stored)
		}
	}
	g.Adopt(a.Seen.ID, false).Up.Add(10)
	expect("一轮统计", 510)
	g.Adopt(a.Seen.ID, false).Up.Add(20)
	if code := r.do(alice, "DELETE", "/api/v1/services/"+a.Seen.ID, nil, nil); code != 204 {
		t.Fatalf("移除服务返回 %d", code)
	}
	expect("移除服务", 530)
}

// TestQuotaCountsWhatIsRemoved: removing a service or a device does not take
// back what it moved since the last count, which would be a way around the
// limit.
func TestQuotaCountsWhatIsRemoved(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = 1 << 20 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	payload := bytes.Repeat([]byte("w"), 5000)
	for i, what := range []string{"service", "device"} {
		home, e := r.device(key, "home-"+what, false)
		must(t, e)
		added, e := r.offer(home, "tcp", "echo", "")
		must(t, e)
		r.run(home)
		r.ready(home, "echo")
		local, e := r.reach(laptop, "home-"+what+"/echo")
		must(t, e)
		must(t, call(local, payload))
		path := "/api/v1/services/" + added.Seen.ID
		if what == "device" {
			path = "/api/v1/devices/" + home.State.Device.ID
		}
		if code := r.do(alice, "DELETE", path, nil, nil); code != 204 {
			t.Fatalf("移除返回 %d", code)
		}
		if n, want := r.usage(2001), int64(10000*(i+1)); n != want {
			t.Fatalf("移除 %s 之后用量应为 %d，得到 %d", what, want, n)
		}
	}
	r.restart(nil)
	if n := r.usage(2001); n != 20000 {
		t.Fatalf("重新启动后用量应为 20000，得到 %d", n)
	}
}

// TestQuotaReachedOnReload: a relay that takes over a changed configuration
// counts what the engine it replaces carried last. When that uses up the
// month, streams the new engine already has are closed like any other.
func TestQuotaReachedOnReload(t *testing.T) {
	const quota = 1 << 20
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	r.run(home)
	id := r.ready(home, "echo").ID
	local, e := r.reach(laptop, "home/echo")
	must(t, e)
	c, br := held(t, local)
	r.used(2001, quota-10)
	// The engine that was replaced, with ten bytes it has not told of.
	old := tunnel.NewEngine(loadTest(t, filepath.Join(r.root, "kit", "relay", "bridge.yaml")))
	defer old.Stop(false)
	old.Adopt(id, false).Up.Add(10)
	r.hub.Settle(old, true)
	expectClosed(t, c, br)
	r.said(laptop, id, wire.WhyQuota)
}

// TestRateIsPerStream: limits.rate slows a stream down to what it says, each
// by itself: two at once are as fast as one.
func TestRateIsPerStream(t *testing.T) {
	const rate, size = 64 << 10, 96 << 10
	w := webStage(t, func(c *hub.Config) { c.Limits.Rate = rate })
	address, _ := w.web(w.home, "site", "public")
	w.target = w.echo.Addr().String()
	_, e := w.offer(w.home, "tcp", "echo", "")
	must(t, e)
	laptop, e := w.device(w.key, "laptop", false)
	must(t, e)
	w.run(w.home)
	w.ready(w.home, "echo")
	w.ready(w.home, "site")
	local, e := w.reach(laptop, "home/echo")
	must(t, e)
	eventually(t, func() bool { return call(local, []byte("warm")) == nil })
	payload, visitor := bulk(size), w.visitor()
	upload := func() error {
		res, e := visitor.Post(address+"/upload", "application/octet-stream", bytes.NewReader(payload))
		if e != nil {
			return e
		}
		defer res.Body.Close()
		var saw siteSaw
		if e = json.NewDecoder(res.Body).Decode(&saw); e == nil && saw.Bytes != size {
			e = io.ErrUnexpectedEOF
		}
		return e
	}
	took := make([]time.Duration, 3)
	failed := make([]error, 3)
	var wg sync.WaitGroup
	for i, move := range []func() error{func() error { return call(local, payload) }, func() error { return call(local, payload) }, upload} {
		wg.Go(func() {
			begin := time.Now()
			failed[i] = move()
			took[i] = time.Since(begin)
		})
	}
	wg.Wait()
	t.Logf("限速 %d 字节/秒，每条 %d 字节：%v", rate, size, took)
	for i, d := range took {
		must(t, failed[i])
		// 1.5 s at the rate, less the credit of a tenth of a second. Sharing one
		// allowance would take at least twice as long.
		if d < 1200*time.Millisecond || d > 2700*time.Millisecond {
			t.Fatalf("第 %d 条应当用 1.5 秒左右，用了 %v", i+1, d)
		}
	}
}

// TestStreamCapOnAName: the cap on simultaneous requests holds for a web
// service too, for each service by itself, and ends with the request.
func TestStreamCapOnAName(t *testing.T) {
	w := webStage(t, func(c *hub.Config) { c.Limits.Streams = 1 })
	one, _ := w.web(w.home, "one", "public")
	two, _ := w.web(w.home, "two", "public")
	w.run(w.home)
	w.ready(w.home, "one")
	w.ready(w.home, "two")
	res, e := w.visitor().Get(one + "/stream")
	must(t, e)
	defer res.Body.Close()
	if got, body := w.ask(w.visitor(), "GET", one+"/", nil); got.StatusCode != 429 {
		t.Fatalf("超过并发上限应为 429，得到 %d %q", got.StatusCode, body)
	}
	if got, _ := w.ask(w.visitor(), "GET", two+"/", nil); got.StatusCode != 200 {
		t.Fatalf("另一个服务有自己的上限，得到 %d", got.StatusCode)
	}
	close(w.release)
	if body, e := io.ReadAll(res.Body); e != nil || string(body) != "one\ntwo\n" {
		t.Fatalf("进行中的请求应当照常结束：%q %v", body, e)
	}
	eventually(t, func() bool { got, _ := w.ask(w.visitor(), "GET", one+"/", nil); return got.StatusCode == 200 })
}

// TestNoMoreKeptReadyThanCarried: a service has no more connections of access
// sides kept ready at the relay than it may carry at once, however many are
// asked for and by however many. What comes to an access side that got fewer
// is carried all the same. A connection that was used, and one whose owner
// went away, give their place back. Another service has places of its own.
func TestNoMoreKeptReadyThanCarried(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Streams = 2 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	one, e := r.offer(home, "tcp", "one", "")
	must(t, e)
	two, e := r.offer(home, "tcp", "two", "")
	must(t, e)
	r.run(home)
	r.ready(home, "one")
	r.ready(home, "two")
	kept := func(id string) int {
		if at := r.relay.Engine().Peek(id); at != nil {
			return at.Snapshot().Warm
		}
		return 0
	}
	// An access side that asks for four, which is what the stage lets it ask.
	open := func(id string) (shut func(), local string) {
		l := listener(t)
		local = l.Addr().String()
		l.Close()
		cfg, e := cli.AccessWith(laptop, tunnel.Route{Name: id, Local: local}, 4)
		must(t, e)
		s, e := tunnel.Serve(cfg, false)
		must(t, e)
		shut = sync.OnceFunc(s.Close)
		t.Cleanup(shut)
		return shut, local
	}
	first, a := open(one.Seen.ID)
	second, b := open(one.Seen.ID)
	eventually(t, func() bool { return kept(one.Seen.ID) == 2 })
	time.Sleep(300 * time.Millisecond)
	if n := kept(one.Seen.ID); n != 2 {
		t.Fatalf("一个同时只能承载 2 条的服务，中继上应当只有 2 条预备连接，实际 %d 条", n)
	}
	// The service carries two at once, and a connection counts until both of
	// its directions are done with. This is about the ones kept ready, so each
	// goes when the one before it has left the relay.
	idle := func() bool { return r.relay.Engine().Peek(one.Seen.ID).Snapshot().Active == 0 }
	for i := range 6 {
		for _, local := range []string{a, b} {
			eventually(t, idle)
			if !comesBack(t, local, "through") {
				t.Fatalf("第 %d 次：拿到的预备连接少了，送到它的连接也应当照常承载", i+1)
			}
		}
		if n := kept(one.Seen.ID); n > 2 {
			t.Fatalf("用过之后中继上有 %d 条预备连接", n)
		}
	}
	// Each one that was used gave its place back, or there would be none now.
	eventually(t, func() bool { return kept(one.Seen.ID) == 2 })
	_, c := open(two.Seen.ID)
	eventually(t, func() bool { return kept(two.Seen.ID) == 2 && kept(one.Seen.ID) == 2 })
	if !comesBack(t, c, "through-c") {
		t.Fatal("另一个服务有自己的名额")
	}
	// So does one whose owner went away.
	first()
	second()
	eventually(t, func() bool { return kept(one.Seen.ID) == 0 })
	_, d := open(one.Seen.ID)
	eventually(t, func() bool { return kept(one.Seen.ID) == 2 })
	if !comesBack(t, d, "through-d") {
		t.Fatal("原来的访问端走了以后，新来的应当接得上")
	}
}

// TestClosedWhileAtTheDoor: a machine that was let past the first question the
// moment before a service was closed is stopped by the second, whatever closed
// it. A pause that has already hung up on everybody does not come back for it.
func TestClosedWhileAtTheDoor(t *testing.T) {
	const quota = 1 << 20
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota = quota })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	r.run(home)
	id := r.ready(home, "echo").ID
	h, m := r.hub, r.relay.Engine().Management
	for _, c := range []struct {
		name string
		why  byte
		flip func(closed bool)
	}{
		{"暂停", wire.WhyPaused, func(closed bool) { h.Services[id].Paused = closed }},
		{"额度", wire.WhyQuota, func(closed bool) {
			h.Usage[2001] = 0
			if closed {
				h.Usage[2001] = quota
			}
		}},
	} {
		for _, role := range []byte{wire.RoleVisitor, wire.RoleStandby, wire.RoleProbe} {
			set := func(closed bool) { h.Mu.Lock(); c.flip(closed); h.Mu.Unlock() }
			secure, e := laptop.Secure()
			must(t, e)
			// Registering waits for this lock, and the first question comes before.
			m.Mu.Lock()
			conn, e := tls.Dial("tcp", laptop.State.Relay, secure)
			if e == nil {
				_, e = conn.Write(wire.Preface(role, id))
			}
			time.Sleep(150 * time.Millisecond)
			set(true)
			m.Mu.Unlock()
			must(t, e)
			tunnel.Timeout(conn, 3*time.Second)
			b, e := tunnel.One(conn)
			conn.Close()
			set(false)
			if e != nil || b != c.why {
				t.Errorf("%s：关上之前刚进门的 %c 应当得到 %q，得到 %q %v", c.name, role, c.why, b, e)
			}
		}
	}
	// Open again, it is let in: the refusals above were for the reason given.
	if _, b := r.knocked(laptop, id, wire.RoleProbe); b != wire.CtlReady {
		t.Fatalf("重新打开之后应当放行，得到 %q", b)
	}
	cfg, e := cli.AccessTo(laptop, id, "")
	must(t, e)
	_, e = cli.ProbeRoute(context.Background(), cfg)
	must(t, e)
}
