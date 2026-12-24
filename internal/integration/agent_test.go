package integration

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
)

// attentive has the service look around, and ask the hub, as often as a test
// can wait for. It is called before the service is started.
func attentive(t *testing.T) {
	t.Helper()
	brisk(t)
	ask, halted, all, trouble := agent.AskEvery, agent.HaltedEvery, agent.SyncEvery, agent.TroubleWait
	t.Cleanup(func() {
		agent.AskEvery, agent.HaltedEvery, agent.SyncEvery, agent.TroubleWait = ask, halted, all, trouble
	})
	agent.AskEvery, agent.HaltedEvery, agent.SyncEvery, agent.TroubleWait = 150*time.Millisecond, 150*time.Millisecond, 150*time.Millisecond, 150*time.Millisecond
}

// visitor is a second computer of the account at the hub, from which the
// services of the first are reached.
func (r *hubRig) visitor(t *testing.T) *agent.Machine {
	t.Helper()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	m, e := r.device(r.newKey(owner, "enroll"), "visitor", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	return m
}

// Signing out gives up the key and nothing else: signing in again takes up
// the same device, and what it offered is served as before.
func TestLogoutKeepsTheDevice(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	office := r.visitor(t)
	attentive(t)
	d.tune()
	d.live = true
	s := d.start()
	r.ready(m, "orca")
	local, e := r.reach(office, "mini/orca")
	must(t, e)
	eventually(t, func() bool { return comesBack(t, local, "before") })
	must(t, agent.Amend(dir, func(s *agent.LocalState) (bool, error) { s.Update = "off"; return true, nil }))
	was, e := agent.ReadState(dir)
	must(t, e)

	code, out, said := typed(t, "logout")
	if code != 0 || said != "" || d.live || !strings.Contains(out, "已经吊销") || !strings.Contains(out, "已删除本机的密钥") {
		t.Fatalf("whale logout：%d %q %q", code, out, said)
	}
	// The one that runs by hand notices as well, and ends by itself.
	eventually(t, func() bool { return !agent.Survey(context.Background(), dir).Online })
	must(t, s.stop())
	if _, e = agent.OpenMachine(dir); !errors.Is(e, agent.ErrLoggedOut) {
		t.Fatalf("退出登录之后应当报告 errLoggedOut：%v", e)
	}
	if platform.Exists(filepath.Join(dir, "identity.key")) || platform.Exists(filepath.Join(dir, "identity.crt")) {
		t.Fatal("退出登录应当删除本机的密钥和证书")
	}
	kept, e := agent.ReadState(dir)
	must(t, e)
	if asText(kept) != asText(was) || len(kept.Services) != 1 || kept.Services[0].Target != r.echo.Addr().String() {
		t.Fatalf("退出登录应当留下服务的设置：%s\n%s", asText(was), asText(kept))
	}
	if _, e = m.Status(context.Background()); !agent.Revoked(e) || agent.Forgotten(e) {
		t.Fatalf("门户应当已经吊销原来的密钥，而设备还在：%v", e)
	}
	var seen agent.DeviceSeen
	if code := r.do(alice, "GET", "/api/v1/devices/"+m.State.Device.ID, nil, &seen); code != 200 || !seen.Vacant || len(seen.Services) != 1 {
		t.Fatalf("设备和服务应当留在账号里等着：%d %+v", code, seen)
	}
	if now := agent.Survey(context.Background(), dir); !now.SignedOut || !now.Enrolled || len(now.Services) != 1 {
		t.Fatalf("状态里应当写明已经退出登录：%s", asText(now))
	}
	// Again there is nothing left to give up, and a service started now has
	// nothing to run: it goes, and what was kept stays.
	if code, out, said = typed(t, "logout"); code != 0 || said != "" || !strings.Contains(out, "已经是退出登录的状态") {
		t.Fatalf("再退出一次应当无事可做：%d %q %q", code, out, said)
	}
	if e = agent.DaemonIn(context.Background(), dir, d.exe, false); e != nil {
		t.Fatalf("退出登录之后后台服务应当安静地结束：%v", e)
	}
	if again, e := agent.ReadState(dir); e != nil || asText(again) != asText(kept) {
		t.Fatalf("后台服务不应动留下的设置：%v", e)
	}

	// Signed in again: the same device with another key, and the same service,
	// also when it was given another name meanwhile.
	if code := r.do(alice, "PATCH", "/api/v1/devices/"+m.State.Device.ID, map[string]string{"name": "书房的"}, nil); code != 200 {
		t.Fatalf("控制台改名返回 %d", code)
	}
	t.Setenv("WHALE_KEY", key)
	code, out, said = typed(t, "login", "--no-service")
	t.Setenv("WHALE_KEY", "")
	if code != 0 || said != "" || !strings.Contains(out, "原来的 1 个服务接着用") {
		t.Fatalf("重新登录：%d %q %q", code, out, said)
	}
	back := mustOpen(t, dir)
	if back.State.Device != (agent.LocalDevice{ID: m.State.Device.ID, Name: "书房的"}) || back.Key.Equal(m.Key) || back.State.Update != "off" || !back.State.AllowSleep || asText(back.State.Services) != asText(was.Services) {
		t.Fatalf("重新登录应当还是原来的设备和设置，用新的密钥：%s", asText(back.State))
	}
	if list := r.roster(alice); len(list) != 2 {
		t.Fatalf("重新登录不应多出一台设备：%+v", list)
	}
	d.start()
	r.ready(back, "orca")
	eventually(t, func() bool { return comesBack(t, local, "after") })
}

// Without the hub nothing is given up unless the person insists, and then
// the words the command leaves them with hold true.
func TestLogoutWithoutTheHub(t *testing.T) {
	net := lineOut(t)
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	before := map[string]string{}
	for _, name := range names(t, dir) {
		before[name] = content(filepath.Join(dir, name))
	}
	net.all.Store(true)
	code, _, said := typed(t, "logout")
	if code != exit.Offline || !strings.Contains(said, "什么都没有改动") || !strings.Contains(said, "--force") {
		t.Fatalf("连不上门户时不应退出登录：%d %q", code, said)
	}
	for name, text := range before {
		if content(filepath.Join(dir, name)) != text {
			t.Fatalf("说了什么都没有改动，%s 却变了", name)
		}
	}
	code, out, said := typed(t, "logout", "--force")
	if code != 0 || said != "" || !strings.Contains(out, "没能通知门户") || !strings.Contains(out, "--replace") || strings.Contains(out, "已经吊销") {
		t.Fatalf("whale logout --force 应当如实说明：%d %q %q", code, out, said)
	}
	if _, e := agent.OpenMachine(dir); !errors.Is(e, agent.ErrLoggedOut) {
		t.Fatalf("本机的密钥应当已经删除：%v", e)
	}
	net.all.Store(false)
	kept := content(filepath.Join(dir, "whale.yaml"))
	// In the browser that is said before anything is approved. The computer is
	// not made a second device, with what it kept thrown away.
	answered := make(chan string, 1)
	d.agree = r.approve(alice, true, func(code int, seen map[string]any) { answered <- itoa(int64(code)) + " " + asText(seen) })
	short, cancel := context.WithCancel(context.Background())
	defer cancel()
	failed := make(chan error, 1)
	go func() {
		_, e := agent.Login(short, agent.LoginOptions{Foreground: true, Say: d.say})
		failed <- e
	}()
	if got := <-answered; !strings.HasPrefix(got, "409 ") || !strings.Contains(got, "--replace") {
		t.Fatalf("门户还记着原来的密钥，应当在批准时说明要加 --replace：%s", got)
	}
	cancel()
	if e := <-failed; e == nil || content(filepath.Join(dir, "whale.yaml")) != kept || len(r.roster(alice)) != 1 {
		t.Fatalf("没有批准的登录不应改动任何东西：%v", e)
	}
	t.Setenv("WHALE_KEY", key)
	if code, _, said = typed(t, "login", "--no-service"); code != exit.Conflict || !strings.Contains(said, "--replace") {
		t.Fatalf("门户还记着原来的密钥，不加 --replace 不应接替：%d %q", code, said)
	}
	if _, e := agent.OpenMachine(dir); !errors.Is(e, agent.ErrLoggedOut) {
		t.Fatalf("没有登录成功时本机应当不变：%v", e)
	}
	if code, out, said = typed(t, "login", "--no-service", "--replace"); code != 0 || said != "" {
		t.Fatalf("加了 --replace 应当接回原来的设备：%d %q %q", code, out, said)
	}
	if back := mustOpen(t, dir); back.State.Device.ID != m.State.Device.ID || asText(back.State.Services) != asText(m.State.Services) {
		t.Fatalf("接回来的应当是原来的设备和服务：%s", asText(back.State))
	}
}

// asV1 turns the state of a signed-in computer into what whale 0.3 would
// have left on its disk, and returns those two files as they were written.
func asV1(t *testing.T, dir, update string, sleep bool, target string) (note, bridge string) {
	t.Helper()
	s, e := agent.ReadState(dir)
	must(t, e)
	old := agent.Joined{Hub: s.Hub, Bridge: s.Services[0].ID, Name: s.Device.Name, Identity: s.Device.ID, Role: "device", At: s.At, Update: update}
	must(t, os.WriteFile(filepath.Join(dir, "join.json"), []byte(asText(old)+"\n"), 0600))
	c := tunnel.Defaults()
	c.Role, c.Server, c.BurstPool, c.AllowSleep = "device", s.Relay, 16, sleep
	c.Routes = []tunnel.Route{{Name: s.Services[0].ID, Target: target}}
	text, e := yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(dir, "bridge.yaml"), text, 0600))
	must(t, os.Remove(filepath.Join(dir, "whale.yaml")))
	os.Remove(filepath.Join(dir, "state.lock"))
	return content(filepath.Join(dir, "join.json")), content(filepath.Join(dir, "bridge.yaml"))
}

// What whale 0.3 kept is read as what it amounts to today. Only the service
// writes it down in the new layout, and the old files stay for the day
// somebody puts that version back.
func TestStateOfTheVersionBefore(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	office := r.visitor(t)
	target := r.echo.Addr().String()
	note, bridge := asV1(t, dir, "off", true, target)
	untouched := func(when string) {
		t.Helper()
		if content(filepath.Join(dir, "join.json")) != note || content(filepath.Join(dir, "bridge.yaml")) != bridge {
			t.Fatalf("%s：0.3 的文件应当一个字节都不变", when)
		}
	}
	before := names(t, dir)
	s, e := agent.ReadState(dir)
	must(t, e)
	if !s.Legacy || s.Schema != agent.StateSchema || s.Hub != r.base || s.Relay != m.State.Relay || s.Device != m.State.Device || s.Update != "off" || !s.AllowSleep || s.Remark != "" {
		t.Fatalf("0.3 的登记读出来不对：%+v", s)
	}
	if len(s.Services) != 1 || s.Services[0].ID != m.State.Services[0].ID || s.Services[0].Target != target || s.Services[0].Template != "orca" || s.Services[0].Proto != "ws" || s.Services[0].LAN {
		t.Fatalf("0.3 的那条隧道应当读成一个 orca 服务：%+v", s.Services)
	}
	// Opening it, asking after it and checking a new program against it are
	// all reading.
	if again := mustOpen(t, dir); !again.Key.Equal(m.Key) {
		t.Fatal("密钥应当还是原来那把")
	}
	if now := agent.Survey(context.Background(), dir); now.Problem != "" || len(now.Services) != 1 || now.Services[0].Target != target {
		t.Fatalf("状态应当读得出来：%s", asText(now))
	}
	if code, out, _ := typed(t, "daemon", "--check"); code != 0 || !strings.HasSuffix(out, "whale-check: ok\n") {
		t.Fatalf("0.3 的登记应当通过检查：%d %q", code, out)
	}
	if after := names(t, dir); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Fatalf("只是读取不应写下任何东西：%v → %v", before, after)
	}
	untouched("读取之后")

	// The service writes it down and serves what 0.3 served.
	attentive(t)
	run := d.start()
	r.ready(m, "orca")
	local, e := r.reach(office, "mini/orca")
	must(t, e)
	eventually(t, func() bool { return comesBack(t, local, "carried over") })
	now, e := agent.ReadState(dir)
	must(t, e)
	if now.Legacy || !platform.Exists(filepath.Join(dir, "whale.yaml")) || now.Device != m.State.Device || now.Update != "off" || !now.AllowSleep || len(now.Services) != 1 || now.Services[0].Target != target || now.Services[0].ID != m.State.Services[0].ID {
		t.Fatalf("后台服务应当把 0.3 的登记写成新的格式：%s", asText(now))
	}
	untouched("后台服务启动之后")
	must(t, run.stop())
	untouched("后台服务停下之后")

	// A target 0.3 let somebody set and this version does not: it is not
	// carried over, that is said, and everything else is. One in the private
	// network was meant, and stays.
	for old, want := range map[string]agent.LocalService{"93.184.216.34:80": {}, "192.168.7.7:6768": {Target: "192.168.7.7:6768", LAN: true}} {
		note, bridge = asV1(t, dir, "", false, old)
		s, e = agent.ReadState(dir)
		must(t, e)
		if len(s.Services) != 1 || s.Services[0].Target != want.Target || s.Services[0].LAN != want.LAN || (s.Remark != "") != (want.Target == "") {
			t.Fatalf("0.3 的目标 %s 应当读成 %+v：%+v %q", old, want, s.Services, s.Remark)
		}
		must(t, agent.Amend(dir, func(*agent.LocalState) (bool, error) { return false, nil }))
		if now, e = agent.ReadState(dir); e != nil || now.Legacy || now.Services[0].Target != want.Target || now.Services[0].LAN != want.LAN {
			t.Fatalf("写下来的应当和读到的一样：%v %+v", e, now)
		}
		untouched("改写之后")
	}
}

// The service keeps this computer in step with the hub: what was removed
// there goes here, and what was paused there rests until it is resumed.
// Everything else goes on meanwhile.
func TestServiceFollowsTheHub(t *testing.T) {
	journal := overhear(t)
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	office := r.visitor(t)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	id, reach := map[string]string{}, map[string]func(string) bool{}
	for _, name := range []string{"stays", "rests", "goes"} {
		added, e := r.offer(m, "tcp", name, "")
		must(t, e)
		id[name] = added.Seen.ID
	}
	attentive(t)
	d.tune()
	s := d.start()
	for name := range id {
		r.ready(m, name)
		local, e := r.reach(office, "mini/"+name)
		must(t, e)
		reach[name] = func(text string) bool { return comesBack(t, local, text) }
		eventually(t, func() bool { return reach[name]("hello") })
	}
	stands := func(name string) agent.ServiceSeen {
		t.Helper()
		for _, v := range r.seen(m).Device.Services {
			if v.Name == name {
				return v
			}
		}
		return agent.ServiceSeen{}
	}
	stopped := func(name string) int { return journal.count("不再接出服务 " + name + "\n") }

	// Removed: it goes from whale.yaml, and its engine stops.
	if code := r.do(alice, "DELETE", "/api/v1/services/"+id["goes"], nil, nil); code != 204 {
		t.Fatalf("控制台移除服务返回 %d", code)
	}
	eventually(t, func() bool {
		now, e := agent.ReadState(dir)
		return e == nil && now.Find("goes") == nil && stopped("goes") == 1
	})
	now, e := agent.ReadState(dir)
	must(t, e)
	if len(now.Services) != 3 || now.Find(id["stays"]) == nil || now.Find(id["rests"]) == nil || now.Find("orca") == nil {
		t.Fatalf("只有被移除的那个服务应当从本机消失：%+v", now.Services)
	}
	if reach["goes"]("gone") {
		t.Fatal("移除后的服务不应还连得上")
	}

	// Paused: its engine stops, and what is written down here stays.
	pause := func(paused bool) {
		t.Helper()
		if code := r.do(alice, "PATCH", "/api/v1/services/"+id["rests"], map[string]bool{"paused": paused}, nil); code != 200 {
			t.Fatalf("控制台暂停或恢复服务返回 %d", code)
		}
	}
	pause(true)
	eventually(t, func() bool { return stopped("rests") == 1 })
	if v := stands("rests"); v.State != "paused" || v.Online || reach["rests"]("paused") {
		t.Fatalf("暂停的服务不应再接出：%+v", v)
	}
	if now, e = agent.ReadState(dir); e != nil || now.Find("rests") == nil || now.Find("rests").Target != r.echo.Addr().String() {
		t.Fatalf("暂停不应动本机记着的目标：%v", e)
	}
	pause(false)
	r.ready(m, "rests")
	eventually(t, func() bool { return reach["rests"]("resumed") })

	// Renamed: it is called here what it is called there.
	if code := r.do(alice, "PATCH", "/api/v1/services/"+id["rests"], map[string]string{"name": "renamed"}, nil); code != 200 {
		t.Fatalf("控制台改名返回 %d", code)
	}
	eventually(t, func() bool {
		now, e := agent.ReadState(dir)
		return e == nil && now.Find(id["rests"]) != nil && now.Find(id["rests"]).Name == "renamed"
	})
	// None of this has touched the others.
	if !reach["stays"]("still here") || stopped("stays") != 0 || stopped("orca") != 0 || s.exited() {
		t.Fatal("别的服务不应受影响")
	}
}

// interlude lets a test do something after the hub has answered a request
// and before whoever asked has the answer.
type interlude struct {
	inner http.RoundTripper
	mu    sync.Mutex
	path  string
	do    func()
}

func (i *interlude) RoundTrip(q *http.Request) (*http.Response, error) {
	res, e := i.inner.RoundTrip(q)
	i.mu.Lock()
	do := i.do
	if q.URL.Path != i.path {
		do = nil
	}
	if do != nil {
		i.do = nil
	}
	i.mu.Unlock()
	if do != nil {
		do()
	}
	return res, e
}

// A command that has added a service comes back once the service at work on
// this computer has taken it up: what it prints can be tried straight away.
// The service at work looks at what was changed every few seconds, and until
// it has, the hub says of the new service that nobody offers it.
func TestAddedServiceIsTakenUpBeforeTheCommandReturns(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	was := cli.ServeWait
	t.Cleanup(func() { cli.ServeWait = was })
	add := func(name, target string) *cli.Addition {
		a, e := cli.AddService(ctx, mustOpen(t, dir), cli.AddOptions{Template: "tcp", Name: name, Target: target})
		must(t, e)
		return a
	}

	// Nothing is at work here: there is nothing to wait for, and that is said.
	a := add("idle", r.echo.Addr().String())
	if start := time.Now(); a.Await(ctx, m) || a.State != "" || time.Since(start) > 2*time.Second {
		t.Fatalf("没有后台服务时不应等待：%q", a.State)
	}

	// The service at work, as far as this is about it: it holds the lock, and
	// takes up what whale.yaml says a moment after it was written.
	release, e := agent.Alone(ctx, dir)
	must(t, e)
	defer release()
	f := r.run(m)
	later := func() {
		time.Sleep(300 * time.Millisecond)
		s, e := agent.ReadState(dir)
		if e != nil {
			t.Error(e)
			return
		}
		f.Apply(s.Services, nil)
	}
	a = add("db", r.echo.Addr().String())
	// The computer may still be on its way to the relay, and until it is
	// there the hub says it is offline. Once it is, and for as long as the
	// service at work has not looked, nobody offers the new service.
	var got []agent.ServiceSeen
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got = r.seen(m).Device.Services
		if slices.ContainsFunc(got, func(s agent.ServiceSeen) bool { return s.ID == a.Seen.ID && s.State == "not_served" }) {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("刚添加、还没有接上的服务应当是 not_served：%+v", got)
		}
	}
	go later()
	start := time.Now()
	if !a.Await(ctx, m) || a.State != "ready" || time.Since(start) < 250*time.Millisecond {
		t.Fatalf("应当等到后台服务把它接上：%q，等了 %v", a.State, time.Since(start))
	}
	// It can be used at once.
	if local, e := r.reach(m, "db"); e != nil || !comesBack(t, local, "at once") {
		t.Fatalf("命令返回之后应当立刻能用：%v", e)
	}

	// Where it leads nothing is listening: that is what the command comes
	// back with, and it does not wait for it to change.
	gone := listener(t)
	nowhere := gone.Addr().String()
	gone.Close()
	a = add("down", nowhere)
	go later()
	if !a.Await(ctx, m) || a.State != "target_down" {
		t.Fatalf("目标没有在运行时应当这样报告：%q", a.State)
	}

	// The service at work does not get to it: the command comes back all the
	// same, and says so.
	cli.ServeWait = 600 * time.Millisecond
	a = add("slow", r.echo.Addr().String())
	start = time.Now()
	if !a.Await(ctx, m) || a.State != "not_served" || time.Since(start) < 500*time.Millisecond || time.Since(start) > 5*time.Second {
		t.Fatalf("等不到时应当照实报告并返回：%q，等了 %v", a.State, time.Since(start))
	}
}

// A service somebody adds while the hub is being asked is not in the answer.
// That does not make it one that was removed.
func TestServiceAddedMeanwhileIsKept(t *testing.T) {
	between := &interlude{inner: http.DefaultTransport, path: "/api/v1/device/status"}
	http.DefaultTransport = between
	t.Cleanup(func() { http.DefaultTransport = between.inner })
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	old := m.State.Services[0].ID
	// Something is to be taken out in the same go, so that the file is written.
	if code := r.do(alice, "DELETE", "/api/v1/services/"+old, nil, nil); code != 204 {
		t.Fatalf("控制台移除服务返回 %d", code)
	}
	k := agent.NewKeeper(m, true, d.exe, false)
	k.Fleet = r.run(m)
	var added *cli.Addition
	between.mu.Lock()
	between.do = func() {
		var e error
		if added, e = cli.AddService(context.Background(), mustOpen(t, dir), cli.AddOptions{Template: "tcp", Name: "meanwhile", Target: r.echo.Addr().String()}); e != nil {
			t.Errorf("添加服务：%v", e)
		}
	}
	between.mu.Unlock()
	if _, stop := k.Consult(context.Background(), time.Now(), true); stop || added == nil {
		t.Fatalf("问过门户之后应当照常继续：%v %v", stop, added)
	}
	now, e := agent.ReadState(dir)
	must(t, e)
	if len(now.Services) != 1 || now.Services[0].ID != added.Seen.ID || now.Services[0].Target != r.echo.Addr().String() || now.Find(old) != nil {
		t.Fatalf("应当去掉门户上移除的，留下刚刚添加的：%+v", now.Services)
	}
	// And from then on it is one like any other: asked again, the hub has it.
	k.Machine.State = now
	if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
		t.Fatal("再问一次不应结束")
	}
	if now, e = agent.ReadState(dir); e != nil || len(now.Services) != 1 {
		t.Fatalf("门户上有的服务不应被去掉：%v %+v", e, now)
	}
	k.Fleet.Apply(now.Services, k.Halted)
	r.ready(m, "meanwhile")
}

// A service leads to this computer, into its private network where that was
// asked for, and nowhere else.
func TestTargetsStayInScope(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	written := content(filepath.Join(dir, "whale.yaml"))
	for _, c := range []struct {
		target string
		lan    bool
		want   string
	}{
		{"8.8.8.8:80", false, "公网"},
		{"8.8.8.8:80", true, "公网"},
		{"[2001:4860:4860::8888]:80", true, "公网"},
		{"[::ffff:8.8.8.8]:80", true, "公网"},
		{"169.254.169.254:80", false, "链路本地"},
		{"169.254.169.254:80", true, "链路本地"},
		{"[::ffff:169.254.169.254]:80", true, "链路本地"},
		{"[fe80::1]:80", true, "链路本地"},
		{"0.0.0.0:80", true, "广播"},
		{"255.255.255.255:80", true, "广播"},
		{"224.0.0.1:80", true, "广播"},
		{"example.com:80", false, "域名"},
		{"example.com:80", true, "域名"},
		{"localhost.example.com:80", true, "域名"},
		{"192.168.77.5:80", false, "--allow-lan"},
		{"10.0.0.5:80", false, "--allow-lan"},
		{"[fd00::5]:80", false, "--allow-lan"},
		{"100.64.0.5:80", false, "--allow-lan"},
	} {
		_, e := cli.AddService(ctx, m, cli.AddOptions{Template: "web", Mode: "private", Target: c.target, LAN: c.lan})
		var use *exit.UsageError
		if !errors.As(e, &use) || !strings.Contains(e.Error(), c.want) {
			t.Fatalf("目标 %s（allow-lan=%v）应当被拒绝并提到 %q：%v", c.target, c.lan, c.want, e)
		}
	}
	// Refused before the hub was asked for anything.
	if v := r.seen(m); len(v.Device.Services) != 1 || content(filepath.Join(dir, "whale.yaml")) != written {
		t.Fatalf("被拒绝的目标不应留下任何东西：%+v", v.Device.Services)
	}
	for i, c := range []struct {
		target string
		lan    bool
	}{{"192.168.77.5:80", true}, {"[fd00::5]:80", true}, {"100.64.0.5:80", true}, {"127.0.0.1:3000", false}, {"localhost:3000", false}, {"[::1]:3000", false}} {
		added, e := cli.AddService(ctx, m, cli.AddOptions{Template: "web", Mode: "private", Name: "ok-" + itoa(int64(i)), Target: c.target, LAN: c.lan})
		if e != nil {
			t.Fatalf("目标 %s（allow-lan=%v）应当可以：%v", c.target, c.lan, e)
		}
		if s, e := agent.ReadState(dir); e != nil || s.Find(added.Seen.ID) == nil || s.Find(added.Seen.ID).LAN != c.lan {
			t.Fatalf("应当记下目标 %s 和它的范围：%v", c.target, e)
		}
	}
	// A file somebody edited by hand is held to the same.
	s, e := agent.ReadState(dir)
	must(t, e)
	s.Services[0].Target = "8.8.8.8:80"
	text, _ := yaml.Marshal(s)
	other := t.TempDir()
	must(t, os.WriteFile(filepath.Join(other, "whale.yaml"), text, 0600))
	if _, e = agent.ReadState(other); e == nil || !strings.Contains(e.Error(), "8.8.8.8:80") {
		t.Fatalf("状态文件里越界的目标不应被采用：%v", e)
	}
}

// What a later version wrote into whale.yaml and this one does not know
// survives being written by this one, and is said. A layout this version
// does not know at all is left alone.
func TestStateOfALaterVersion(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	path := filepath.Join(dir, "whale.yaml")
	var raw map[string]any
	must(t, yaml.Unmarshal([]byte(content(path)), &raw))
	raw["regions"] = map[string]any{"home": "cn", "list": []any{"a", "b"}}
	raw["services"].([]any)[0].(map[string]any)["compress"] = "zstd"
	text, e := yaml.Marshal(raw)
	must(t, e)
	must(t, os.WriteFile(path, text, 0600))
	check := func(when string) {
		t.Helper()
		s, e := agent.ReadState(dir)
		must(t, e)
		if got := strings.Join(s.Unknown(), " "); got != "regions services.compress" {
			t.Fatalf("%s：应当列出不认识的设置：%q", when, got)
		}
		var now map[string]any
		must(t, yaml.Unmarshal([]byte(content(path)), &now))
		if asText(now["regions"]) != asText(raw["regions"]) || now["services"].([]any)[0].(map[string]any)["compress"] != "zstd" {
			t.Fatalf("%s：不认识的设置应当原样留着：\n%s", when, content(path))
		}
	}
	check("读取")
	must(t, agent.Amend(dir, func(s *agent.LocalState) (bool, error) { s.Update = "off"; return true, nil }))
	if mustOpen(t, dir).State.Update != "off" {
		t.Fatal("改动应当写进去了")
	}
	check("amend 之后")
	if code, out, said := typed(t, "service", "update", "orca", "--name", "renamed", "--pool", "3"); code != 0 || said != "" {
		t.Fatalf("whale service update：%d %q %q", code, out, said)
	}
	if v := mustOpen(t, dir).State.Find("renamed"); v == nil || v.Pool != 3 {
		t.Fatal("改动应当写进去了")
	}
	check("whale service update 之后")
	if _, out, _ := typed(t, "doctor"); !strings.Contains(out, "regions、services.compress") {
		t.Fatalf("whale doctor 应当提到不认识的设置：%q", out)
	}

	// Another layout: refused in so many words by everything that would read
	// or write it, and not touched.
	next := ""
	refused := func(what string, e error) {
		t.Helper()
		var newer *agent.NewerState
		if !errors.As(e, &newer) || newer.Schema != 3 || strings.Contains(e.Error(), "whale uninstall") {
			t.Fatalf("%s：更新版本写的状态应当被拒绝并说明：%v", what, e)
		}
		if content(path) != next {
			t.Fatalf("%s：更新版本写的状态不应改动", what)
		}
	}
	for _, next = range []string{"schema: 3\nservices:\n  web: {to: 3000}\n", "device: [a, b]\nschema: 3\n", strings.Replace(content(path), "schema: 2", "schema: 3", 1)} {
		must(t, os.WriteFile(path, []byte(next), 0600))
		_, e = agent.ReadState(dir)
		refused("readState", e)
	}
	_, e = agent.OpenMachine(dir)
	refused("openMachine", e)
	refused("amend", agent.Amend(dir, func(s *agent.LocalState) (bool, error) { s.Update = ""; return true, nil }))
	refused("daemonIn", agent.DaemonIn(context.Background(), dir, d.exe, false))
	_, e = agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
	refused("login", e)
	_, e = agent.Logout(context.Background(), true)
	refused("logout", e)
	if !platform.Exists(filepath.Join(dir, "identity.key")) || len(r.seen(m).Device.Services) != 1 {
		t.Fatal("登记应当原样还在")
	}
}
