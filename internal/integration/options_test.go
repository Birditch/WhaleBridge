package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"whalebridge/internal/agent"
	"whalebridge/internal/power"
)

// doses counts the power assertions a test's service holds, in place of the
// system's own caffeinate, and says how the pretend computer is powered: on
// mains power until a test says otherwise.
type doses struct {
	mu    sync.Mutex
	held  map[string]int
	state power.State
}

func newDoses(t *testing.T) *doses {
	c := &doses{held: map[string]int{}, state: power.State{Known: true}}
	oldHold, oldNow := power.Hold, power.Now
	t.Cleanup(func() { power.Hold, power.Now = oldHold, oldNow })
	power.Hold = func(kind string) (func(), bool) {
		c.mu.Lock()
		c.held[kind]++
		c.mu.Unlock()
		return func() {
			c.mu.Lock()
			c.held[kind]--
			c.mu.Unlock()
		}, true
	}
	power.Now = func() power.State {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.state
	}
	return c
}

func (c *doses) powered(s power.State) {
	c.mu.Lock()
	c.state = s
	c.mu.Unlock()
}

func (c *doses) of(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.held[kind]
}

// sleepOf reports whether the computer signed in in dir may idle-sleep on
// mains power, as it is written down there.
func sleepOf(t *testing.T, dir string) bool {
	t.Helper()
	s, e := agent.ReadState(dir)
	must(t, e)
	return s.AllowSleep
}

// Whether the computer may sleep on mains power can be changed on a computer
// that is already enrolled, and the running service follows without being
// started again.
func TestSleepCanBeChangedLater(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	held := newDoses(t)

	// The switch itself: nothing is asked for twice, and allowing sleep lets go
	// of everything, what a connection asked for included.
	k := agent.NewKeeper(m, true, d.exe, false)
	k.Power(false)
	k.Power(false)
	if held.of("-s") != 1 || held.of("-i") != 0 || k.Sleep {
		t.Fatalf("不允许睡眠时应当只保持一次唤醒：%v", held.held)
	}
	// On battery it is somebody who is connected that keeps the computer
	// awake, and only while its lid is open: once it is closed nothing is
	// held, whoever is connected.
	later := time.Now().Add(time.Hour)
	held.powered(power.State{Known: true, Battery: true})
	if k.Vigil.Keep(later, false, true, false); held.of("-s") != 0 || held.of("-i") != 1 {
		t.Fatalf("用电池、开着盖子、有人连接时应当保持唤醒：%v", held.held)
	}
	held.powered(power.State{Known: true, Battery: true, Shut: true})
	if note := k.Vigil.Keep(later.Add(time.Hour), false, true, false); held.of("-s") != 0 || held.of("-i") != 0 || !strings.Contains(note, "合上了盖子") {
		t.Fatalf("用电池并且合上盖子时什么都不应当保持：%v %q", held.held, note)
	}
	held.powered(power.State{Known: true, Battery: true})
	k.Vigil.Keep(later.Add(2*time.Hour), false, true, false)
	k.Power(true)
	k.Power(true)
	if mains, awake := k.Vigil.Holding(); held.of("-s") != 0 || held.of("-i") != 0 || !k.Sleep || mains || awake {
		t.Fatalf("允许睡眠后不应再保持任何唤醒：%v", held.held)
	}
	held.powered(power.State{Known: true})

	every := agent.LoopEvery
	t.Cleanup(func() { agent.LoopEvery = every })
	agent.LoopEvery = 50 * time.Millisecond
	d.serve(r)
	online := func() bool { return agent.Survey(ctx, dir).Online }
	eventually(t, online)
	path := filepath.Join(dir, "whale.yaml")
	if held.of("-s") != 0 || !sleepOf(t, dir) {
		t.Fatal("这台电脑一开始是允许睡眠的")
	}

	if runtime.GOOS != "darwin" {
		// Elsewhere there is nothing to switch, and the option says so instead
		// of being dropped.
		before := content(path)
		code, out, said := typed(t, "login", "--no-service", "--allow-sleep=false")
		if code != 0 || said != "" || !strings.Contains(out, "--allow-sleep 只在 macOS 上起作用") || content(path) != before {
			t.Fatalf("macOS 以外应当说明这个选项没有用到：%d %q %q", code, out, said)
		}
		if _, out, _ = typed(t, "status"); strings.Contains(out, "睡眠") {
			t.Fatalf("macOS 以外的状态里不应出现睡眠设置：%q", out)
		}
		// What the service does with the setting is the same everywhere.
		for _, allow := range []bool{false, true} {
			changed, e := agent.Resleep(dir, allow)
			if must(t, e); !changed {
				t.Fatal("设置应当有变化")
			}
			eventually(t, func() bool { return (held.of("-s") == 0) == allow })
			eventually(t, online)
		}
		return
	}

	// Sleep is no longer allowed: the service takes that up by itself, and
	// stays at the relay meanwhile.
	code, out, said := typed(t, "login", "--no-service", "--allow-sleep=false")
	if code != 0 || said != "" || !strings.Contains(out, "已改为：接着电源时不让这台电脑闲置睡眠") || !strings.Contains(out, "几秒内自己换用") || sleepOf(t, dir) {
		t.Fatalf("已登记的电脑上 --allow-sleep=false 应当生效并说明：%d %q %q", code, out, said)
	}
	if !strings.Contains(out, "接着电源时不闲置睡眠") {
		t.Fatalf("状态里应当写明现在的设置：%q", out)
	}
	eventually(t, func() bool { return held.of("-s") == 1 })
	eventually(t, online)
	if now := agent.Survey(ctx, dir); now.Awake != "mains" || !strings.Contains(asText(now), `"awake":"mains"`) {
		t.Fatalf("状态里应当写明现在的设置：%s", asText(now))
	}
	// A login that does not mention sleep leaves the setting alone, and one that
	// asks for what already holds writes nothing.
	before := content(path)
	for _, args := range [][]string{{"login", "--no-service"}, {"login", "--no-service", "--allow-sleep=false"}, {"up", "orca", "--no-service"}} {
		if code, out, said = typed(t, args...); code != 0 || said != "" || strings.Contains(out, "已改为") || content(path) != before {
			t.Fatalf("%v 不应改动睡眠设置：%d %q %q", args, code, out, said)
		}
	}
	time.Sleep(4 * agent.LoopEvery)
	if held.of("-s") != 1 {
		t.Fatalf("没有改动设置时应当照旧保持唤醒：%v", held.held)
	}
	// And allowed again.
	code, out, said = typed(t, "login", "--no-service", "--allow-sleep")
	if code != 0 || said != "" || !strings.Contains(out, "已改为：接着电源时也允许这台电脑闲置睡眠") || !sleepOf(t, dir) {
		t.Fatalf("已登记的电脑上 --allow-sleep 应当生效并说明：%d %q %q", code, out, said)
	}
	eventually(t, func() bool { return held.of("-s") == 0 })
	eventually(t, online)
	if _, out, _ = typed(t, "status"); !strings.Contains(out, "允许闲置睡眠") || !strings.Contains(out, "whale login --allow-sleep=false") {
		t.Fatalf("状态里应当写明现在的设置和怎么改回去：%q", out)
	}
	if now := agent.Survey(ctx, dir); now.Awake != "never" {
		t.Fatalf("状态里应当写明现在的设置：%s", asText(now))
	}
}

// What is only meant for enrolling is said to be unused on a computer that is
// enrolled already: the name stays with the hub, and nothing is taken over.
// When the computer has to enrol again, the same options count as before.
func TestEnrolOptionsAreNotDroppedSilently(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	nameAtHub := func() string {
		var seen agent.DeviceSeen
		if code := r.do(alice, "GET", "/api/v1/devices/"+m.State.Device.ID, nil, &seen); code != 200 {
			t.Fatalf("门户应当还认识这台电脑：%d", code)
		}
		return seen.Name
	}

	// The name it has is not a change, and is not remarked on.
	code, out, said := typed(t, "login", "--no-service", "--name", "mini")
	if code != 0 || said != "" || strings.Contains(out, "--name") {
		t.Fatalf("名字没变时不必说明：%d %q %q", code, out, said)
	}
	// Another one is not taken, and the person is told where names are changed.
	for _, name := range []string{"书房的电脑", strings.Repeat("长", 49)} {
		code, out, said = typed(t, "login", "--no-service", "--name", name)
		if code != 0 || said != "" || !strings.Contains(out, "已经登录为“mini”") || !strings.Contains(out, "--name 这次没有用到") || !strings.Contains(out, "whale device rename") {
			t.Fatalf("已登记的电脑上 --name 应当说明没有用到：%d %q %q", code, out, said)
		}
		if nameAtHub() != "mini" || mustOpen(t, dir).State.Device.Name != "mini" {
			t.Fatal("名字不应改动")
		}
	}
	// Renamed in the panel: that is the name the computer goes by from then on.
	if code := r.do(alice, "PATCH", "/api/v1/devices/"+m.State.Device.ID, map[string]any{"name": "书房的电脑"}, nil); code != 200 {
		t.Fatalf("面板里改名返回 %d", code)
	}
	if code, out, said = typed(t, "login", "--no-service", "--name", "书房的电脑"); code != 0 || said != "" || strings.Contains(out, "--name") {
		t.Fatalf("和面板里的名字一样时不必说明：%d %q %q", code, out, said)
	}
	if code, out, said = typed(t, "login", "--no-service", "--name", "mini"); code != 0 || !strings.Contains(out, "已经登录为“书房的电脑”") {
		t.Fatalf("说明里应当是面板里现在的名字：%d %q %q", code, out, said)
	}

	// Taking over is for enrolling. Here nothing is taken over, and that is said.
	code, out, said = typed(t, "login", "--no-service", "--replace")
	if code != 0 || said != "" || !strings.Contains(out, "--replace 只在登录时") || !strings.Contains(out, "这次没有用到") {
		t.Fatalf("已登记的电脑上 --replace 应当说明没有用到：%d %q %q", code, out, said)
	}
	if now := mustOpen(t, dir); now.State.Device.ID != m.State.Device.ID || !now.Key.Equal(m.Key) || nameAtHub() != "书房的电脑" {
		t.Fatal("已登记的电脑不应因为 --replace 而重新登记")
	}
	// Neither option given: nothing about them is said.
	if code, out, said = typed(t, "login", "--no-service"); code != 0 || said != "" || strings.Contains(out, "没有用到") {
		t.Fatalf("没有给出的选项不应被提到：%d %q %q", code, out, said)
	}

	// Removed in the panel, the computer enrols again, and then the options
	// are what they are for: nothing is said about leaving them out.
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+m.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	t.Setenv("WHALE_KEY", r.newKey(alice))
	code, out, said = typed(t, "login", "--no-service", "--name", "客厅的电脑", "--allow-sleep")
	if code != 0 || said != "" || !strings.Contains(out, "重新登录") || strings.Contains(out, "--name") || strings.Contains(out, "已改为") {
		t.Fatalf("重新登记时这些选项照常使用：%d %q %q", code, out, said)
	}
	if now := mustOpen(t, dir); now.State.Device.Name != "客厅的电脑" || now.State.Device.ID == m.State.Device.ID || !sleepOf(t, dir) {
		t.Fatalf("重新登记应当用上给出的名字和睡眠设置：%+v", now.State)
	}
}

// What somebody changes on this computer while the service is asking the hub
// about it is taken up like any other change. The service looks at whale.yaml
// again after the hub has answered, since the answer may have changed it, and
// must not take the file for seen without following all of what it says.
func TestSettingsChangedWhileTheHubIsAsked(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	held := newDoses(t)
	brisk(t)
	d.tune()
	// The first thing the service asks is what the hub has of this computer.
	// The setting changes when that has been answered and before the service
	// has the answer.
	line := &interlude{inner: http.DefaultTransport, path: "/api/v1/device/status"}
	var changed atomic.Bool
	line.do = func() {
		_, e := agent.Resleep(dir, false)
		changed.Store(e == nil)
	}
	http.DefaultTransport = line
	t.Cleanup(func() { http.DefaultTransport = line.inner })
	s := d.start()
	eventually(t, changed.Load)
	eventually(t, func() bool { return held.of("-s") == 1 })
	if s.exited() {
		t.Fatal("改一个设置不应让后台服务重新开始")
	}
}

// detour answers for the hub that the relay is somewhere else.
type detour struct {
	inner http.RoundTripper
	to    atomic.Pointer[string]
}

func (o *detour) RoundTrip(q *http.Request) (*http.Response, error) {
	res, e := o.inner.RoundTrip(q)
	to := o.to.Load()
	if e != nil || to == nil || q.URL.Path != "/api/v1/device/status" || res.StatusCode != 200 {
		return res, e
	}
	defer res.Body.Close()
	var v map[string]any
	if e = json.NewDecoder(res.Body).Decode(&v); e != nil {
		return nil, e
	}
	v["relay"] = *to
	raw, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	res.Header.Del("Content-Length")
	return res, nil
}

// A computer the hub hands to another relay goes there by itself, once: the
// service that is running connects to the new one and leaves the old.
func TestHubMovesAComputerToAnotherRelay(t *testing.T) {
	way := &detour{inner: http.DefaultTransport}
	http.DefaultTransport = way
	t.Cleanup(func() { http.DefaultTransport = way.inner })
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	brisk(t)
	was := m.State.Relay

	// The other relay is the same one behind another address.
	other := listener(t)
	var came atomic.Int64
	go func() {
		for {
			c, e := other.Accept()
			if e != nil {
				return
			}
			came.Add(1)
			go func() {
				defer c.Close()
				up, e := net.Dial("tcp", was)
				if e != nil {
					return
				}
				defer up.Close()
				go func() {
					io.Copy(up, c)
					up.Close()
				}()
				io.Copy(c, up)
			}()
		}
	}()
	to := other.Addr().String()
	way.to.Store(&to)

	said := overhear(t)
	s := d.start()
	eventually(t, func() bool { return came.Load() > 0 })
	eventually(t, func() bool { return agent.Survey(context.Background(), dir).Online })
	time.Sleep(10 * agent.LoopEvery)
	if now := mustOpen(t, dir).State.Relay; now != to {
		t.Fatalf("新的中继应当记在本机：%s", now)
	}
	// It started twice, for the old relay and for the new one, and stays.
	if n := said.count("已启动"); n != 2 || s.exited() {
		t.Fatalf("应当只换一次：启动了 %d 次", n)
	}
}
