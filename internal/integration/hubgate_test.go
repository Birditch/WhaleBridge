package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
	"whalebridge/internal/wire"
)

// as posts JSON the way a program with this User-Agent does.
func (r *hubRig) as(client, bearer, path string, body any, out any) error {
	r.t.Helper()
	p, e := agent.NewPortal(r.base)
	must(r.t, e)
	raw, e := json.Marshal(body)
	must(r.t, e)
	head := map[string]string{"User-Agent": client}
	if bearer != "" {
		head["Authorization"] = "Bearer " + bearer
	}
	return p.Ask(context.Background(), path, head, raw, out)
}

// TestGateTurnsOldProgramsAway: a whale from before 0.4 is told to upgrade
// before anything is written down for it, by its request to sign in and by its
// request to enrol. The gate goes by what a program says it is and is there to
// help: one that says nothing passes, as scripts do.
func TestGateTurnsOldProgramsAway(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	if version.Newer(hub.MinimumClient, version.Current) {
		t.Fatalf("这个版本（%s）过不了自己的门槛（%s）", version.Current, hub.MinimumClient)
	}
	start := map[string]any{"name": "mini", "platform": "darwin/arm64", "version": "0.3.0", "replace": false, "named": true, "resume": ""}
	// What 0.3 sends to enrol: it calls things by other names.
	enrol03 := func() map[string]any {
		return map[string]any{"bridge": "mini", "label": "mini", "role": "device", "create": true, "replace": true, "unique": false, "resume": "b-aaaaaaaaaaaa", "csr": requestFor(t)}
	}
	for _, client := range []string{"whale/0.3.0", "whale/0.3.99", "whale/0.1.0", "whale/0.3.99-rc.1"} {
		for _, e := range []error{r.as(client, "", "/api/v1/cli/start", start, nil), r.as(client, key, "/api/v1/enroll", enrol03(), nil)} {
			refused(t, e, 426, "upgrade_required")
			if !strings.Contains(e.Error(), hub.MinimumClient) || !strings.Contains(e.Error(), "whale update") {
				t.Fatalf("应当说明最低版本和怎么升级：%v", e)
			}
		}
	}
	r.hub.Fmu.Lock()
	waiting := len(r.hub.Grants)
	r.hub.Fmu.Unlock()
	if list := r.devicesOf(alice); len(list) != 0 || waiting != 0 {
		t.Fatalf("被挡下的请求不应留下什么：%d 台设备，%d 个登录", len(list), waiting)
	}
	// A stranger learns nothing more by being old.
	refused(t, r.as("whale/0.3.0", "wbk_00000000_"+strings.Repeat("x", 43), "/api/v1/enroll", enrol03(), nil), 401, "unauthenticated")

	// An approval is not used up by an old program that turns up with it.
	s := r.begin("mini")
	r.agree(alice, s)
	_, state, ticket := r.ask(s)
	if state != "approved" {
		t.Fatalf("登录没有批准：%q", state)
	}
	refused(t, r.as("whale/0.3.0", ticket, "/api/v1/enroll", enrol03(), nil), 426, "upgrade_required")
	must(t, r.as("whale/"+version.Current, ticket, "/api/v1/enroll", map[string]any{"csr": requestFor(t)}, nil))

	for i, client := range []string{"whale/" + version.Current, "whale/" + hub.MinimumClient, "whale/0.10.0", "whale/1.0.0", "whale/dev", "curl/8.0", "Go-http-client/1.1"} {
		must(t, r.as(client, "", "/api/v1/cli/start", start, nil))
		if i < 4 {
			must(t, r.as(client, key, "/api/v1/enroll", map[string]any{"name": "mini-" + itoa(int64(i)), "csr": requestFor(t)}, nil))
		}
	}

	// A candidate for the lowest version speaks what that version speaks. The
	// hub shows it under its own name, and keeps nothing that it cannot read
	// as a version.
	bob := browser()
	r.signIn(bob, 2002, "bob", "")
	key = r.newKey(bob, "enroll")
	candidate := hub.MinimumClient + "-rc.1"
	must(t, r.as("whale/"+candidate, "", "/api/v1/cli/start", start, nil))
	for name, said := range map[string]string{"tried": candidate, "released": hub.MinimumClient, "odd": candidate + "+build"} {
		must(t, r.as("whale/"+candidate, key, "/api/v1/enroll", map[string]any{"name": name, "version": said, "csr": requestFor(t)}, nil))
	}
	seen := map[string]string{}
	for _, d := range r.devicesOf(bob) {
		seen[d.Name] = d.Version
	}
	if len(seen) != 3 || seen["tried"] != candidate || seen["released"] != hub.MinimumClient || seen["odd"] != "" {
		t.Fatalf("设备的版本应当照候选版本的原样记下：%v", seen)
	}
	// So does the page on which a person approves a sign-in.
	code, pending := r.beginFrom("", map[string]any{"name": "desk", "platform": "darwin/arm64", "version": candidate})
	var asked struct{ Version string }
	if code != 201 || r.do(bob, "GET", "/api/v1/cli/request?code="+url.QueryEscape(pending.Code), nil, &asked) != 200 || asked.Version != candidate {
		t.Fatalf("批准页应当看到候选版本的版本号：%d %+v", code, asked)
	}
}

// TestGateLeavesEnrolledMachinesAlone: a machine that is enrolled already is
// never turned away for its version, or it could not find the new one.
func TestGateLeavesEnrolledMachinesAlone(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	for _, path := range []string{"/api/v1/machine/status", "/api/v1/device/status"} {
		head := head03(home, path, time.Now(), []byte("{}"))
		must(t, home.Hub.Ask(context.Background(), path, head, []byte("{}"), nil))
	}
}

// TestDaemonHeedsTheGate: a hub that turns the background service away for its
// version is no reason to give anything up. It is said once, and again only
// after the hub had stopped saying it.
func TestDaemonHeedsTheGate(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	var strict atomic.Bool
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strict.Load() {
			w.WriteHeader(hub.ErrOutdated.Status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": hub.ErrOutdated.Code, "message": hub.ErrOutdated.Text}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"device": map[string]any{"id": home.State.Device.ID, "name": "home"}, "account": "alice", "hub": r.base, "relay": home.State.Relay})
	}))
	defer front.Close()
	home.Hub, e = agent.NewPortal(front.URL)
	must(t, e)
	k := agent.NewKeeper(home, true, filepath.Join(r.root, "whale"), false)
	said, now := overhear(t), time.Now()
	for round := 1; round <= 2; round++ {
		strict.Store(true)
		for range agent.RemovedAsks + 2 {
			if vouched, stop := k.Consult(context.Background(), now, false); vouched || stop {
				t.Fatalf("因为版本被挡下时：vouched=%v stop=%v", vouched, stop)
			}
			now = now.Add(agent.RemovedSpan)
		}
		if n := said.count("这个版本的 whale 太旧"); n != round || said.count("whale update") < round {
			t.Fatalf("第 %d 轮之后应当说过 %d 次，说了 %d 次", round, round, n)
		}
		strict.Store(false)
		if vouched, stop := k.Consult(context.Background(), now, false); !vouched || stop {
			t.Fatalf("门户恢复之后：vouched=%v stop=%v", vouched, stop)
		}
	}
	if m, e := agent.OpenMachine(home.Dir); e != nil || m.State.Device.ID != home.State.Device.ID {
		t.Fatalf("登记应当原样保留：%v", e)
	}
}

// TestCheckInRouteCarriesNothing: the route named after a device takes that
// device's presence and nothing else, from nobody. Everything else is hung up
// on without a word, as it is for a route that does not exist.
func TestCheckInRouteCarriesNothing(t *testing.T) {
	r := hubStage(t, nil)
	alice, bob := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 2002, "bob", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	theirs, e := r.device(r.newKey(bob, "enroll"), "theirs", false)
	must(t, e)
	added, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	route := home.State.Device.ID
	roles := []byte{wire.RoleWorker, wire.RoleBurst, wire.RoleVisitor, wire.RoleStandby, wire.RoleProbe, wire.RolePresence, wire.RoleMonitor, 'Z'}
	silent := func(when string) {
		t.Helper()
		for who, m := range map[string]*agent.Machine{"设备自己": home, "同账号的设备": laptop, "别的账号的设备": theirs} {
			for _, role := range roles {
				if role == wire.RoleMonitor && m == home {
					continue // the one thing it is for
				}
				if _, b := r.knocked(m, route, role); b != 0 {
					t.Errorf("%s：%s以 %c 接 %s 应当被直接挂断，得到 %q", when, who, role, route, b)
				}
			}
		}
	}
	silent("设备没有连上")
	if r.relay.Engine().Peek(route) != nil {
		t.Fatal("被挂断的连接不应在中继里留下状态")
	}
	r.run(home)
	r.ready(home, "echo")
	eventually(t, func() bool { return r.seen(home).Device.Online })
	silent("设备在线")
	if _, b := r.knocked(home, route, wire.RoleMonitor); b != wire.CtlPing {
		t.Fatalf("设备自己的在线连接应当被接受，得到 %q", b)
	}
	at := r.relay.Engine().Peek(route)
	if at == nil || !at.Beacon {
		t.Fatal("设备自己的线路应当标明不承载数据")
	}
	if st := at.Snapshot(); st.Spare+st.Unverified+st.Active+st.Waiting+st.Warm != 0 || st.Streams+st.Up+st.Down != 0 {
		t.Fatalf("设备自己的线路上不应有通道或流量：%+v", st)
	}

	// Nor from inside the hub, which is where addresses lead in from.
	near, far := net.Pipe()
	defer near.Close()
	if why := r.relay.Engine().Carry(at, far, 8, nil, nil); why != wire.WhyPaused {
		t.Fatalf("门户也不应能在这条线路上开流，得到 %q", why)
	}
	far.Close()
	for _, m := range []*agent.Machine{home, laptop, theirs} {
		_, e = cli.Resolved(context.Background(), m, route)
		refused(t, e, 404, "not_found")
	}
	if code := r.do(alice, "POST", "/api/v1/services/"+route+"/probe", nil, nil); code != 404 {
		t.Fatalf("设备不是服务，检查它应为 404，得到 %d", code)
	}

	// The same knocks on a service, to show that they are answered where they
	// should be, and that the account's other devices cannot serve it. The slot
	// that is taken comes last: nobody here would answer a request given to it.
	for _, c := range []struct {
		m    *agent.Machine
		role byte
		want byte
	}{{laptop, wire.RoleWorker, 0}, {laptop, wire.RoleMonitor, 0}, {laptop, wire.RoleProbe, wire.CtlReady}, {theirs, wire.RoleProbe, 0}, {theirs, wire.RoleWorker, 0}, {home, wire.RoleWorker, wire.CtlReady}} {
		if _, b := r.knocked(c.m, added.Seen.ID, c.role); b != c.want {
			t.Errorf("%s 以 %c 接服务应当得到 %q，得到 %q", c.m.State.Device.Name, c.role, c.want, b)
		}
	}
}

// TestRevokedKeyEndsWhatItServes: a key that is taken away ends the streams
// its machine is serving, and the place is filled again as it was left: what
// was paused is, what was not is not, and the old key opens nothing.
func TestRevokedKeyEndsWhatItServes(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	target := newWebTarget(t)
	r.target = target.l.Addr().String()
	home, link := r.linked(key, "home")
	r.target = ""
	_, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	_, e = r.offer(home, "tcp", "resting", "")
	must(t, e)
	r.fleets[0].Apply(home.State.Services, nil)
	echo, resting := r.ready(home, "echo"), r.ready(home, "resting")
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	local, e := r.reach(laptop, "home/echo")
	must(t, e)
	if code := r.do(alice, "PATCH", "/api/v1/services/"+resting.ID, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停返回 %d", code)
	}
	private, readPrivate := held(t, local)
	public, readPublic, status := r.open(link.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, public, readPublic, "", "early")

	if code := r.do(alice, "DELETE", "/api/v1/devices/"+home.State.Device.ID+"/key", nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	expectClosed(t, private, readPrivate)
	expectClosed(t, public, readPublic)
	refused(t, home.Renew(context.Background()), 410, "device_revoked")
	if code := r.status(r.within(link.Address)); code != 503 {
		t.Fatalf("没有机器的地址应为 503，得到 %d", code)
	}

	second, e := r.newcomer(key, "second", "home", false)
	must(t, e)
	if second.State.Device.ID != home.State.Device.ID {
		t.Fatalf("应当接上空出来的位置：%+v", second.State.Device)
	}
	for id, paused := range map[string]bool{link.ID: false, echo.ID: false, resting.ID: true} {
		if s, _ := r.serviceOf(alice, id); s.Paused != paused || id == link.ID && s.Address != link.Address {
			t.Fatalf("%s 应当和空出来时一样：%+v", s.Name, s)
		}
	}
	// The place has a key again, and it is not the old one.
	refused(t, home.Renew(context.Background()), 410, "device_revoked")
	for _, route := range []string{home.State.Device.ID, echo.ID} {
		if _, b := r.knocked(home, route, wire.RoleMonitor); b != 0 {
			t.Fatalf("旧的密钥不应能接上 %s，得到 %q", route, b)
		}
	}
	second.State.Services = []agent.LocalService{{ID: echo.ID, Name: "echo", Proto: "tcp", Target: r.echo.Addr().String()},
		{ID: resting.ID, Name: "resting", Proto: "tcp", Target: r.echo.Addr().String()}}
	r.run(second)
	r.ready(second, "echo")
	eventually(t, func() bool { return call(local, []byte("back")) == nil })
	r.said(laptop, resting.ID, wire.WhyPaused)
	if code := r.do(alice, "PATCH", "/api/v1/services/"+resting.ID, map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复返回 %d", code)
	}
	r.ready(second, "resting")
}

// TestRemovedDeviceTakesItsStreams: removing a device ends what it is serving
// on every path, and its addresses lead nowhere from then on. One that is
// enrolled under the same name afterwards starts afresh.
func TestRemovedDeviceTakesItsStreams(t *testing.T) {
	w := webStage(t, nil)
	address, label := w.web(w.home, "site", "public")
	socket := newWebTarget(t)
	w.target = socket.l.Addr().String()
	link, e := w.offer(w.home, "orca", "", "")
	must(t, e)
	w.target = w.echo.Addr().String()
	echo, e := w.offer(w.home, "tcp", "echo", "")
	must(t, e)
	resting, e := w.offer(w.home, "tcp", "resting", "")
	must(t, e)
	laptop, e := w.device(w.key, "laptop", false)
	must(t, e)
	w.run(w.home)
	for _, name := range []string{"site", "orca", "echo"} {
		w.ready(w.home, name)
	}
	if code := w.do(w.owner, "PATCH", "/api/v1/services/"+resting.Seen.ID, map[string]any{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停返回 %d", code)
	}
	local, e := w.reach(laptop, "home/echo")
	must(t, e)
	private, readPrivate := held(t, local)
	public, readPublic, status := w.open(link.Seen.Address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("握手应答不对：%q", status)
	}
	expectEcho(t, public, readPublic, "", "early")
	code, ws, readWS := w.socket(address)
	if code != 101 {
		t.Fatalf("网页服务的握手返回 %d", code)
	}
	expectEcho(t, ws, readWS, "web", "web")
	page, e := w.visitor().Get(address + "/stream")
	must(t, e)
	defer page.Body.Close()
	readPage := bufio.NewReader(page.Body)
	_, e = readPage.ReadString('\n')
	must(t, e)

	if code := w.do(w.owner, "DELETE", "/api/v1/devices/"+w.home.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("移除返回 %d", code)
	}
	gone := func(when string) {
		t.Helper()
		if code := w.status(w.within(link.Seen.Address)); code != 404 {
			t.Fatalf("%s：地址应为 404，得到 %d", when, code)
		}
		if res, _ := w.ask(w.visitor(), "GET", address+"/", nil); res.StatusCode != 404 {
			t.Fatalf("%s：域名 %s 应为 404，得到 %d", when, label, res.StatusCode)
		}
		_, e := cli.Resolved(context.Background(), laptop, echo.Seen.ID)
		refused(t, e, 404, "not_found")
		if _, b := w.knocked(laptop, echo.Seen.ID, wire.RoleProbe); b != 0 {
			t.Fatalf("%s：没有了的服务应当被直接挂断，得到 %q", when, b)
		}
	}
	gone("移除之后")
	expectClosed(t, private, readPrivate)
	expectClosed(t, public, readPublic)
	expectClosed(t, ws, readWS)
	if _, e = io.ReadAll(readPage); e == nil {
		t.Fatal("进行中的网页应当中断，而不是像正常结束")
	}

	again, e := w.newcomer(w.key, "again", "home", false)
	must(t, e)
	if again.State.Device.ID == w.home.State.Device.ID {
		t.Fatal("移除之后同名的设备应当是新的一台")
	}
	fresh, e := w.offer(again, "tcp", "resting", "")
	must(t, e)
	if fresh.Seen.ID == resting.Seen.ID || fresh.Seen.Paused {
		t.Fatalf("新设备的同名服务不应继承暂停：%+v", fresh.Seen)
	}
	gone("同名的设备登记之后")
	w.restart(nil)
	gone("重新启动之后")
}

// TestRenewalDoesNotUndoARevocation: a key that is taken away, or replaced by
// another machine's, while its renewal is on the way is not handed back by it.
func TestRenewalDoesNotUndoARevocation(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	h, id := r.hub, home.State.Device.ID
	for what, next := range map[string]string{"吊销": "", "接替": strings.Repeat("ab", 32)} {
		h.Mu.Lock()
		h.Devices[id].Fingerprint = tunnel.KeyPin(home.Leaf)
		h.Mu.Unlock()
		seen := func() int { h.Fmu.Lock(); defer h.Fmu.Unlock(); return len(h.Replays) }
		before := seen()
		// Changes wait for this lock. The renewal has been checked by the time
		// its signature is remembered, and then waits like the others.
		h.Wmu.Lock()
		answer := make(chan error, 1)
		go func() { answer <- home.Renew(context.Background()) }()
		for end := time.Now().Add(3 * time.Second); seen() == before && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
		}
		h.Mu.Lock()
		h.Devices[id].Fingerprint = next
		h.Mu.Unlock()
		h.Wmu.Unlock()
		refused(t, <-answer, 410, "device_revoked")
		h.Mu.RLock()
		got := h.Devices[id].Fingerprint
		h.Mu.RUnlock()
		if got != next {
			t.Fatalf("%s 被续期改了回去", what)
		}
	}
}
