package integration

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/exit"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/power"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// desk is one computer as the command line sees it: its own home directory,
// no real service manager, and a person who answers the browser.
type desk struct {
	t     *testing.T
	home  string
	exe   string
	mu    sync.Mutex
	calls []string // system commands the program wanted to run
	live  bool     // whether the pretend service manager has the service loaded at the screen
	back  bool     // and whether it has it in the domain a user has without a screen
	blind bool     // nobody is signed in at the screen: that domain does not exist
	off   bool     // the person switched the service off in System Settings
	deny  string   // what the service manager says instead of loading the service
	stuck bool     // the service does not go when it is told to
	flap  bool     // the service ends at once and is started again, over and over
	own   string   // "gui" or "user": the domain whose service is the test process itself
	pids  int      // how many processes the pretend service has been so far
	seen  []string // addresses the program opened in the browser
	lines []string // what the program said
	agree func(link string)
}

// sit makes the calling test the computer d. Only one desk is current at a
// time, as only one computer runs a given command.
func sit(t *testing.T, name string) *desk {
	t.Helper()
	d := &desk{t: t}
	var e error
	d.home, e = filepath.EvalSymlinks(t.TempDir())
	must(t, e)
	d.exe = filepath.Join(d.home, "bin", named("whale"))
	must(t, os.MkdirAll(filepath.Dir(d.exe), 0755))
	must(t, os.WriteFile(d.exe, []byte(ordinary()), 0755))
	d.use(name)
	t.Setenv("WHALE_POLL_MS", "20")
	t.Setenv("WHALE_KEY", "")
	t.Setenv("WHALE_HUB", "")
	return d
}

func (d *desk) use(name string) {
	d.t.Helper()
	d.t.Setenv("HOME", d.home)
	d.t.Setenv("USERPROFILE", d.home) // what Windows calls it
	d.t.Setenv("LocalAppData", filepath.Join(d.home, "AppData", "Local"))
	d.t.Setenv("WHALE_HOME", filepath.Join(d.home, "state"))
	// A desk belongs to a person, whatever rights the tests are run with: an
	// administrator's commands on Windows are about the machine otherwise.
	scoped(d.t, "user")
	oldTool, oldBrowse, oldName, oldExe, oldRecheck, oldManager, oldHold, oldPower := platform.Tool, agent.Browse, agent.ComputerName, platform.Executable, agent.Recheck, platform.Manager, power.Hold, power.Now
	d.t.Cleanup(func() {
		platform.Tool, agent.Browse, agent.ComputerName, platform.Executable, agent.Recheck, platform.Manager, power.Hold, power.Now = oldTool, oldBrowse, oldName, oldExe, oldRecheck, oldManager, oldHold, oldPower
	})
	agent.Recheck = 10 * time.Millisecond
	// Nothing a test runs keeps the real computer awake, or asks it how it
	// is powered: every desk is on mains power.
	power.Hold = func(string) (func(), bool) { return func() {}, true }
	power.Now = func() power.State { return power.State{Known: true} }
	// The pretend service manager of every desk is that of a Mac.
	platform.Manager = "darwin"
	quick(d.t)
	agent.ComputerName = func() string { return name }
	platform.Executable = func() (string, error) { return d.exe, nil }
	agent.Browse = func(link string) bool {
		d.mu.Lock()
		d.seen = append(d.seen, link)
		agree := d.agree
		d.mu.Unlock()
		if agree != nil {
			go agree(link)
		}
		return true
	}
	platform.Tool = d.launchd
}

// quick keeps a test from waiting as long for a service manager as a person
// would.
func quick(t *testing.T) {
	a, b, c, e := platform.UnloadWait, platform.StartWait, platform.StartProof, platform.LoadRetry
	t.Cleanup(func() { platform.UnloadWait, platform.StartWait, platform.StartProof, platform.LoadRetry = a, b, c, e })
	platform.UnloadWait, platform.StartWait, platform.StartProof, platform.LoadRetry = 300*time.Millisecond, 300*time.Millisecond, 10*time.Millisecond, 10*time.Millisecond
}

// launchd is the pretend service manager of a Mac: the session at the screen
// and the one without a screen, each of which may have the service loaded.
func (d *desk) launchd(name string, args ...string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, filepath.Base(name)+" "+strings.Join(args, " "))
	if filepath.Base(name) != "launchctl" || len(args) < 2 {
		return "", errors.New("not available in tests")
	}
	kind, _, _ := strings.Cut(args[1], "/")
	service := strings.HasSuffix(args[1], "/"+platform.ServiceLabel)
	here, pid := &d.live, 4242
	if kind == "user" {
		here, pid = &d.back, 4343
	}
	if kind == "gui" && d.blind {
		return "Could not find domain for user gui: " + strconv.Itoa(os.Getuid()), errors.New("exit status 113")
	}
	switch args[0] {
	case "print":
		switch {
		case !service:
			return "com.apple.xpc.launchd.domain." + kind, nil
		case !*here:
			return "Could not find service", errors.New("exit status 113")
		case d.own == kind:
			pid = os.Getpid()
		case d.flap:
			d.pids++
			pid += d.pids
		}
		return "state = running\n\tpid = " + strconv.Itoa(pid), nil
	case "print-disabled":
		state := "enabled"
		if d.off {
			state = "disabled"
		}
		return "disabled services = {\n\t\"com.example.other\" => disabled\n\t\"" + platform.ServiceLabel + "\" => " + state + "\n}", nil
	case "enable":
		d.off = false
	case "bootstrap":
		switch {
		case d.deny != "":
			return d.deny, errors.New("exit status 5")
		case d.off:
			return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
		}
		*here = true
	case "bootout":
		if !*here {
			return "Boot-out failed: 3: No such process", errors.New("exit status 3")
		}
		if !d.stuck {
			*here = false
		}
	}
	return "", nil
}

func (d *desk) say(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lines = append(d.lines, format)
}

func (d *desk) ran(prefix string) (n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// approve is a person confirming, in a signed-in browser, the code the
// command line showed them.
func (r *hubRig) approve(b *http.Client, allow bool, check func(code int, seen map[string]any)) func(link string) {
	return func(link string) {
		u, e := url.Parse(link)
		if e != nil || u.Path != "/link" {
			r.t.Errorf("命令行打开的地址不对：%s", link)
			return
		}
		code := u.Query().Get("code")
		var seen map[string]any
		status := r.do(b, "GET", "/api/v1/cli/request?code="+url.QueryEscape(code), nil, &seen)
		if status == 200 {
			// The person ticks the box when the page asks them to.
			place, _ := seen["place"].(map[string]any)
			status = r.do(b, "POST", "/api/v1/cli/approve", map[string]any{"code": strings.ToLower(strings.ReplaceAll(code, "-", " ")), "allow": allow, "confirm": place["kind"] != "new"}, &seen)
		}
		if check != nil {
			check(status, seen)
		}
	}
}

// serve runs the background service of the current desk until the test ends.
func (d *desk) serve(r *hubRig) {
	d.t.Helper()
	d.tune()
	d.start()
}

// tune lets the computer at the current desk sleep. The timers of its engines
// are short already: hubStage sees to that.
func (d *desk) tune() {
	d.t.Helper()
	dir, e := platform.StateDir()
	must(d.t, e)
	_, e = agent.Resleep(dir, true)
	must(d.t, e)
}

// shift is a background service a test has running.
type shift struct {
	t      *testing.T
	cancel context.CancelFunc
	ended  chan struct{}
	result error
}

// start runs the background service of the current desk with what is on disk.
// It is stopped when the test ends, unless the test stops it before.
func (d *desk) start() *shift {
	d.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &shift{t: d.t, cancel: cancel, ended: make(chan struct{})}
	home, exe := d.home, d.exe
	go func() {
		// The service is told its place: the test moves on to other computers
		// while this one keeps running.
		s.result = agent.DaemonIn(ctx, filepath.Join(home, "state"), exe, false)
		close(s.ended)
	}()
	d.t.Cleanup(func() { s.stop() })
	return s
}

// away is what the service of a computer has running that the relay does not
// have: engines that never got anywhere.
func away(t *testing.T, m *agent.Machine) *agent.Fleet {
	t.Helper()
	secure := &tls.Config{MinVersion: tls.VersionTLS13}
	cfg, e := m.SettingsFor(secure, "device", tunnel.Route{Name: m.State.Device.ID}, 1)
	must(t, e)
	return &agent.Fleet{Machine: m, Secure: secure, Relay: m.State.Relay, Journal: logs.NewJournal(), Beacon: tunnel.NewEngine(cfg), Served: map[string]*agent.Serving{}, Failed: map[string]string{}}
}

// keeps is the housekeeping of a computer the relay does not have. It does
// not look for new versions by itself.
func keeps(t *testing.T, m *agent.Machine, exe string, brewed bool) *agent.Keeper {
	t.Helper()
	k := agent.NewKeeper(m, true, exe, brewed)
	k.Fleet, k.Update = away(t, m), time.Now().Add(time.Hour)
	return k
}

// roster is what the hub shows an account of its devices.
func (r *hubRig) roster(who any) []agent.DeviceSeen {
	r.t.Helper()
	var list struct{ Devices []agent.DeviceSeen }
	if code := r.do(who, "GET", "/api/v1/devices", nil, &list); code != 200 {
		r.t.Fatalf("列出设备返回 %d", code)
	}
	return list.Devices
}

// switched is a service that changes protocols when it is asked to and then
// sends back whatever it is sent, as a WebSocket server does after its
// handshake.
func switched(t *testing.T) (address string) {
	t.Helper()
	l := listener(t)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				if q, e := http.ReadRequest(br); e != nil || q.Header.Get("Upgrade") != "websocket" {
					return
				}
				io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: kept\r\n\r\n")
				io.Copy(c, br)
			}()
		}
	}()
	return l.Addr().String()
}

// throughAddress opens an address the way a WebSocket client does, and
// reports whether what is sent through it comes back from behind it.
func throughAddress(t *testing.T, address, text string) error {
	t.Helper()
	u, e := url.Parse(address)
	must(t, e)
	c, e := net.DialTimeout("tcp", u.Host, 2*time.Second)
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "GET "+u.Path+"/socket?x=1 HTTP/1.1\r\nHost: orca.example\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGVzdA==\r\n\r\nearly")
	br := bufio.NewReader(c)
	res, e := http.ReadResponse(br, nil)
	if e != nil {
		return e
	}
	if res.StatusCode != 101 {
		return errors.New(res.Status)
	}
	// What was sent before the answer had come is not lost either.
	io.WriteString(c, text)
	got := make([]byte, len("early"+text))
	if _, e = io.ReadFull(br, got); e == nil && string(got) != "early"+text {
		e = errors.New("回显不对：" + string(got))
	}
	return e
}

// exited reports whether the service has ended by itself.
func (s *shift) exited() bool {
	select {
	case <-s.ended:
		return true
	default:
		return false
	}
}

// stop ends the service and returns what it ended with.
func (s *shift) stop() error {
	s.t.Helper()
	s.cancel()
	select {
	case <-s.ended:
		return s.result
	case <-time.After(10 * time.Second):
		s.t.Error("后台服务没有按时停下")
		return nil
	}
}

// ownPrivateAddress is an address in a private network that belongs to this
// computer, with a port nothing listens on: somewhere a service may lead only
// when that was allowed, and that a test can name without anything being sent
// to another machine. It is empty on a computer that has no such address.
func ownPrivateAddress(t *testing.T) string {
	t.Helper()
	found, _ := net.InterfaceAddrs()
	for _, a := range found {
		ip, ok := a.(*net.IPNet)
		if !ok || ip.IP.To4() == nil || !ip.IP.IsPrivate() {
			continue
		}
		l, e := net.Listen("tcp4", net.JoinHostPort(ip.IP.String(), "0"))
		if e != nil {
			continue
		}
		at := l.Addr().String()
		_ = l.Close()
		return at
	}
	return ""
}

func TestWhaleUp(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Devices = 3 })
	orca := switched(t)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	ctx := context.Background()

	// A computer signs in through its owner's browser.
	mini := sit(t, "书房的 Mac mini")
	looked := make(chan map[string]any, 1)
	mini.agree = r.approve(alice, true, func(code int, seen map[string]any) {
		if code != 204 {
			t.Errorf("批准返回 %d：%v", code, seen)
		}
		looked <- seen
	})
	now, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: mini.say})
	must(t, e)
	shown := <-looked
	if len(mini.seen) != 1 || !strings.HasPrefix(mini.seen[0], r.base+"/link?code=") {
		t.Fatalf("应当恰好打开一次批准页：%v", mini.seen)
	}
	if shown["name"] != "书房的 Mac mini" || shown["platform"] != runtime.GOOS+"/"+runtime.GOARCH || shown["version"] != version.Current || shown["replace"] != false {
		t.Fatalf("批准页看到的内容不对：%v", shown)
	}
	// Signing in makes a device, and nothing of the computer is offered by it.
	if !now.Enrolled || now.Name != "书房的 Mac mini" || now.Account != "alice" || now.Online || len(now.Services) != 0 {
		t.Fatalf("登录后的状态不对：%+v", now)
	}
	if list := r.roster(alice); len(list) != 1 || list[0].ID != now.ID || len(list[0].Services) != 0 {
		t.Fatalf("登录只应登记这台设备，不应接出任何服务：%+v", list)
	}
	if mini.ran("launchctl bootstrap") != 0 {
		t.Fatal("加了 no-service 就不应安装后台服务")
	}
	said := &bytes.Buffer{}
	if now.Print(said); !strings.Contains(said.String(), "等你运行 whale daemon") || strings.Contains(said.String(), "whale start 会安装") {
		t.Fatalf("没装后台服务时应当说清楚接下来由谁运行：\n%s", said)
	}

	// Its service is added, the way "whale up orca" does on a computer that is
	// signed in already. The address belongs to the service.
	code, out, complaint := typed(t, "up", "orca", orca, "--no-service")
	if code != 0 || complaint != "" || len(mini.seen) != 1 || !strings.Contains(out, "已接出服务 orca") {
		t.Fatalf("whale up orca 应当接出 Orca 而不再登录：%d %q %q", code, out, complaint)
	}
	dir, _ := platform.StateDir()
	now = agent.Survey(ctx, dir)
	if len(now.Services) != 1 {
		t.Fatalf("应当恰好有一个服务：%+v", now.Services)
	}
	first := now.Services[0]
	if first.Name != "orca" || first.Template != "orca" || first.Proto != "ws" || first.Mode != "link" || !strings.Contains(first.Address, "/t/") || !strings.Contains(out, first.Address) || first.Target != orca {
		t.Fatalf("接出的服务不对：%+v\n%s", first, out)
	}
	for _, name := range []string{"identity.key", "identity.crt", "ca.crt", "issuer.crt", "whale.yaml"} {
		if ok, how := secret(t, filepath.Join(dir, name)); !ok {
			t.Fatalf("%s 应当存在且只有本人可读：%s", name, how)
		}
	}
	for _, name := range names(t, dir) {
		if text := content(filepath.Join(dir, name)); strings.Contains(text, "wbt_") || strings.Contains(text, "wbk_") {
			t.Fatalf("本机不应保存任何账号凭据：%s", name)
		}
	}
	// Where the service leads is known on this computer and nowhere else.
	var told map[string]any
	if r.do(alice, "GET", "/api/v1/devices", nil, &told); strings.Contains(asText(told), orca) {
		t.Fatalf("服务接到哪里不应告诉门户：%s", asText(told))
	}

	// Its service connects, and the address reaches the service behind it.
	mini.serve(r)
	eventually(t, func() bool {
		s := agent.Survey(ctx, dir)
		return s.Online && len(s.Services) == 1 && s.Services[0].Local == "reachable" && s.Services[0].State == "ready"
	})
	if e := throughAddress(t, first.Address, "你好"); e != nil {
		t.Fatalf("经地址握手和回显失败：%v", e)
	}

	// Running up again changes nothing and asks nobody.
	code, out, complaint = typed(t, "up", "orca", "--no-service")
	again := agent.Survey(ctx, dir)
	if code != 0 || complaint != "" || strings.Contains(out, "已接出服务") || len(again.Services) != 1 || again.Services[0].Address != first.Address || again.ID != now.ID || len(mini.seen) != 1 || !again.Online {
		t.Fatalf("重复运行不应重新登记，也不应重复添加服务：%d %q %q %+v", code, out, complaint, again)
	}
	// Written out with the target the service has, it is the same thing said
	// twice.
	if code, out, complaint = typed(t, "up", "orca", orca, "--no-service"); code != 0 || complaint != "" || strings.Contains(out, "已接出服务") {
		t.Fatalf("目标和已有的服务一样时不应有任何提示：%d %q %q", code, out, complaint)
	}
	// With another target it is not done, and the command says so: nothing is
	// changed, and it does not end as if it had been.
	elsewhere := func(code int, complaint string) {
		t.Helper()
		after := agent.Survey(ctx, dir)
		if code != exit.Conflict || !strings.Contains(complaint, "没有按 127.0.0.1:9 接出") || !strings.Contains(complaint, "通向 "+orca) ||
			!strings.Contains(complaint, "service update orca --target 127.0.0.1:9") || !strings.Contains(complaint, "service add orca 127.0.0.1:9 --name") {
			t.Fatalf("写了别的目标应当说明没有采用，并以 %d 结束：%d %q", exit.Conflict, code, complaint)
		}
		if len(after.Services) != 1 || after.Services[0].Target != orca || after.Services[0].Address != first.Address || len(mini.seen) != 1 {
			t.Fatalf("写了别的目标不应改动已有的服务：%+v", after.Services)
		}
	}
	code, out, complaint = typed(t, "up", "orca", "127.0.0.1:9", "--no-service")
	if elsewhere(code, complaint); !strings.Contains(out, "已连上中继") || strings.Contains(out, "已接出服务") {
		t.Fatalf("状态照常显示，只是不说接出了什么：%q", out)
	}
	// Asked for as JSON, what is printed is still the whole state and nothing
	// else. The explanation goes where a script does not read it as data.
	code, out, complaint = typed(t, "up", "orca", "9", "--no-service", "--json")
	var shownAs agent.Standing
	if elsewhere(code, complaint); json.Unmarshal([]byte(out), &shownAs) != nil || len(shownAs.Services) != 1 || shownAs.Services[0].Target != orca {
		t.Fatalf("--json 的输出应当还是完整的状态：%q", out)
	}
	// A target that could not be one is turned down before anything is asked
	// of the hub or of this computer.
	for bad, why := range map[string]string{"0": "1 到 65535", "70000": "1 到 65535", "example.com:80": "请写 IP 地址", "192.168.1.9:80": "service add orca 192.168.1.9:80 --allow-lan", "8.8.8.8:53": "不会把服务接到公网地址"} {
		for _, template := range []string{"orca", "web"} {
			want := strings.ReplaceAll(why, "add orca", "add "+template)
			if code, out, complaint = typed(t, "up", template, bad, "--no-service"); code != exit.Usage || out != "" || !strings.Contains(complaint, want) {
				t.Fatalf("whale up %s %s 应当是用法错误并说明原因（%s）：%d %q %q", template, bad, want, code, out, complaint)
			}
		}
	}
	if after := agent.Survey(ctx, dir); len(after.Services) != 1 || len(mini.seen) != 1 {
		t.Fatalf("写错的命令不应改动什么：%+v", after.Services)
	}
	// A service that was allowed to lead beyond this computer is there
	// already: naming it once more is the same thing said twice here too. The
	// address is one of this computer's own, so that nothing leaves it.
	if beyond := ownPrivateAddress(t); beyond != "" {
		_, e = cli.AddService(ctx, mustOpen(t, dir), cli.AddOptions{Template: "web", Target: beyond, LAN: true, Mode: "private"})
		must(t, e)
		if code, out, complaint = typed(t, "up", "web", beyond, "--no-service"); code != 0 || complaint != "" || strings.Contains(out, "已接出服务") {
			t.Fatalf("已经接到本机之外的服务，再写一遍不应报错：%d %q %q", code, out, complaint)
		}
		if code, _, complaint = typed(t, "up", "web", "192.168.1.10:80", "--no-service"); code != exit.Usage || !strings.Contains(complaint, "--allow-lan") {
			t.Fatalf("换成局域网里另一台设备应当先说明要用 service add：%d %q", code, complaint)
		}
		if code, _, complaint = typed(t, "service", "remove", "web", "--yes"); code != 0 {
			t.Fatalf("移除服务：%d %q", code, complaint)
		}
	}
	if _, e = agent.Login(ctx, agent.LoginOptions{Hub: "https://other.example", Foreground: true}); e == nil || !strings.Contains(e.Error(), "whale uninstall") {
		t.Fatalf("换门户应当先卸载：%v", e)
	}

	// A second computer of the same name gets a name of its own.
	twin := sit(t, "书房的 Mac mini")
	twin.agree = r.approve(alice, true, nil)
	second, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: twin.say})
	must(t, e)
	place, _ := platform.StateDir()
	added, e := cli.AddService(ctx, mustOpen(t, place), cli.AddOptions{Template: "orca", Target: orca})
	must(t, e)
	if second.Name != "书房的 Mac mini-2" || second.ID == now.ID || added.Seen.Address == first.Address || added.Seen.Address == "" {
		t.Fatalf("同名的另一台电脑应当另起名字、另有地址：%+v %+v", second, added.Seen)
	}

	// Its key is taken away in the panel after it was renamed there. The
	// computer signs in again and gets its old place back: the same address,
	// under the name its owner gave it, leading where it led.
	if _, e = agent.Login(ctx, agent.LoginOptions{Foreground: true, Say: twin.say}); e != nil || len(twin.seen) != 1 {
		t.Fatalf("登记还在时不应再次登录：%v %v", e, twin.seen)
	}
	if code := r.do(alice, "PATCH", "/api/v1/devices/"+second.ID, map[string]string{"name": "客厅的"}, nil); code != 200 {
		t.Fatalf("改名返回 %d", code)
	}
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+second.ID+"/key", nil, nil); code/100 != 2 {
		t.Fatalf("吊销返回 %d", code)
	}
	back, e := agent.Login(ctx, agent.LoginOptions{Foreground: true, Say: twin.say})
	must(t, e)
	if len(twin.seen) != 2 || back.Name != "客厅的" || back.ID != second.ID || len(back.Services) != 1 || back.Services[0].Address != added.Seen.Address || back.Services[0].Target != orca {
		t.Fatalf("被吊销后重新登录应当回到原来的位置：%+v（打开浏览器 %d 次）", back, len(twin.seen))
	}

	// The page a person confirms on is served like the others.
	if res, body := r.fetch("/link?code=ABCD-EFGH"); res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") != stagePolicy() || !strings.Contains(body, "批准设备登录") {
		t.Fatalf("批准页不对：%d", res.StatusCode)
	}

	// A name given on purpose is not silently changed, and the person is told
	// in the browser, before anything is enrolled.
	third := sit(t, "别的名字")
	type reply struct {
		code int
		seen map[string]any
	}
	answered := make(chan reply, 1)
	tell := func(code int, seen map[string]any) { answered <- reply{code, seen} }
	third.agree = r.approve(alice, true, tell)
	short, cancel := context.WithCancel(ctx)
	failed := make(chan error, 1)
	go func() {
		_, e := agent.Login(short, agent.LoginOptions{Hub: r.base, Name: "书房的 Mac mini", Foreground: true, Say: third.say})
		failed <- e
	}()
	if got := <-answered; got.code != 409 || !strings.Contains(asText(got.seen), "--replace") {
		t.Fatalf("同名冲突应在批准时说明：%d %v", got.code, got.seen)
	}
	cancel()
	if e := <-failed; e == nil {
		t.Fatal("没有批准就不应登记成功")
	}

	// Taking over keeps the address: the reinstalled computer is the same one.
	// Where the service led was known to the old computer only, and is said to
	// be missing.
	third.agree = r.approve(alice, true, func(code int, seen map[string]any) {
		if code != 204 {
			t.Errorf("接管的批准返回 %d：%v", code, seen)
		}
	})
	taken, e := agent.Login(ctx, agent.LoginOptions{Hub: r.base, Name: "书房的 Mac mini", Replace: true, Foreground: true, Say: third.say})
	must(t, e)
	if taken.ID != now.ID || taken.Name != "书房的 Mac mini" || len(taken.Services) != 1 || taken.Services[0].Address != first.Address || taken.Services[0].Target != "" {
		t.Fatalf("接管后设备和地址应当不变：%+v", taken)
	}
	if code, out, complaint = typed(t, "service", "update", "orca", "--target", orca); code != 0 || complaint != "" {
		t.Fatalf("接管后应当能重新说明服务接到哪里：%d %q %q", code, out, complaint)
	}
	third.serve(r)
	taker, _ := platform.StateDir()
	eventually(t, func() bool {
		s := agent.Survey(ctx, taker)
		return s.Online && len(s.Services) == 1 && s.Services[0].State == "ready"
	})
	if e := throughAddress(t, first.Address, "接手之后"); e != nil {
		t.Fatalf("接管之后原来的地址应当通到新的电脑：%v", e)
	}
	mini.use("书房的 Mac mini")
	if _, e = mustOpen(t, dir).Status(ctx); !agent.Revoked(e) || agent.Forgotten(e) {
		t.Fatalf("被接管的那台，密钥应当失效而设备还在：%v", e)
	}

	// The account is full now: said in the browser as well.
	t.Setenv("WHALE_KEY", r.newKey(alice, "enroll"))
	_, e = agent.Enlist(ctx, filepath.Join(r.root, "占位"), agent.LoginOptions{Hub: r.base, Name: "占位"}, nil, mini.say)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	full := sit(t, "第四台")
	full.agree = r.approve(alice, true, tell)
	short, cancel = context.WithCancel(ctx)
	go func() {
		_, e := agent.Login(short, agent.LoginOptions{Hub: r.base, Foreground: true, Say: full.say})
		failed <- e
	}()
	if got := <-answered; got.code != 409 || !strings.Contains(asText(got.seen), "最多 3 台") {
		t.Fatalf("配额应在批准时说明：%d %v", got.code, got.seen)
	}
	cancel()
	if e := <-failed; e == nil {
		t.Fatal("账号已满时不应登记成功")
	}

	// Saying no in the browser ends it.
	full.agree = r.approve(alice, false, nil)
	if _, e = agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: full.say}); e == nil || !strings.Contains(e.Error(), "拒绝") {
		t.Fatalf("拒绝后应当报告：%v", e)
	}
	if list := r.roster(alice); len(list) != 3 {
		t.Fatalf("没有批准的电脑不应留下登记：%+v", list)
	}
}

func asText(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// A computer speaks for itself with the key it was enrolled with: status,
// renewal and leaving need no account credential.
func TestMachineSpeaksForItself(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	t.Setenv("WHALE_KEY", r.newKey(alice))
	now, e := agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
	must(t, e)
	if len(d.seen) != 0 || now.Account != "alice" {
		t.Fatalf("有 API 密钥时不应打开浏览器：%v %+v", d.seen, now)
	}
	t.Setenv("WHALE_KEY", "")
	dir, _ := platform.StateDir()
	added, e := cli.AddService(context.Background(), mustOpen(t, dir), cli.AddOptions{Template: "orca", Target: r.echo.Addr().String()})
	must(t, e)
	m := mustOpen(t, dir)

	// A request counts once, and only with the right key and certificate.
	send := func(change func(head map[string]string)) int {
		body := []byte("{}")
		at, nonce := time.Now().Unix(), hubapi.Token(16)
		head := map[string]string{"X-Whale-Machine": m.State.Device.ID, "X-Whale-Time": itoa(at), "X-Whale-Nonce": nonce,
			"X-Whale-Certificate": base64.StdEncoding.EncodeToString(m.Leaf.Raw)}
		head["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(m.Key, hubapi.MachineMessage(r.base, "POST", "/api/v1/device/status", head["X-Whale-Time"], nonce, body)))
		if change != nil {
			change(head)
		}
		e := m.Hub.Send("/api/v1/device/status", head, body, nil)
		var fail *agent.APIError
		switch {
		case e == nil:
			return 200
		case errors.As(e, &fail):
			return fail.Status
		}
		return -1
	}
	var kept map[string]string
	if code := send(func(head map[string]string) { kept = head }); code != 200 {
		t.Fatalf("自证的请求应当被接受：%d", code)
	}
	if code := send(func(head map[string]string) {
		for k, v := range kept {
			head[k] = v
		}
	}); code != 401 {
		t.Fatalf("同一个请求不能用第二次：%d", code)
	}
	// When no more requests can be remembered, none is acted on: one that
	// cannot be told from a repeated one is not let through.
	r.hub.Fmu.Lock()
	seen := r.hub.Replays
	r.hub.Replays = make(map[string]time.Time, hub.ReplayLimit)
	for i := range hub.ReplayLimit {
		r.hub.Replays[strconv.Itoa(i)] = time.Now().Add(time.Minute)
	}
	r.hub.Fmu.Unlock()
	if code := send(nil); code != 503 {
		t.Fatalf("记不下更多请求时应当暂时拒绝：%d", code)
	}
	r.hub.Fmu.Lock()
	r.hub.Replays = seen
	r.hub.Fmu.Unlock()
	if code := send(nil); code != 200 {
		t.Fatalf("腾出地方后应当恢复：%d", code)
	}
	// A request from a clock that runs ahead stays good for longer than one
	// stamped now: until its own time is too far behind. It is remembered for
	// all of that time, or it could be sent again in the minutes between.
	known := map[string]bool{}
	r.hub.Fmu.Lock()
	for mark := range r.hub.Replays {
		known[mark] = true
	}
	r.hub.Fmu.Unlock()
	ahead := time.Now().Add(5 * time.Minute).Unix()
	if code := send(func(head map[string]string) {
		head["X-Whale-Time"] = itoa(ahead)
		head["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(m.Key, hubapi.MachineMessage(r.base, "POST", "/api/v1/device/status", head["X-Whale-Time"], head["X-Whale-Nonce"], []byte("{}"))))
	}); code != 200 {
		t.Fatalf("时钟快几分钟的机器应当被接受：%d", code)
	}
	var until time.Time
	r.hub.Fmu.Lock()
	for mark, end := range r.hub.Replays {
		if !known[mark] {
			until = end
		}
	}
	r.hub.Fmu.Unlock()
	// Ten minutes is how far a machine's clock may be off.
	if good := time.Unix(ahead, 0).Add(10 * time.Minute); until.Before(good) {
		t.Fatalf("这个请求到 %s 之前都会被接受，却只记到 %s", good.Format(time.TimeOnly), until.Format(time.TimeOnly))
	}
	_, stranger, _ := ed25519.GenerateKey(rand.Reader)
	for name, change := range map[string]func(map[string]string){
		"别人的签名": func(h map[string]string) {
			h["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(stranger, hubapi.MachineMessage(r.base, "POST", "/api/v1/device/status", h["X-Whale-Time"], h["X-Whale-Nonce"], []byte("{}"))))
		},
		"签的是别的接口": func(h map[string]string) {
			h["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(m.Key, hubapi.MachineMessage(r.base, "POST", "/api/v1/device/leave", h["X-Whale-Time"], h["X-Whale-Nonce"], []byte("{}"))))
		},
		"签的是别的门户": func(h map[string]string) {
			h["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(m.Key, hubapi.MachineMessage("https://other.example", "POST", "/api/v1/device/status", h["X-Whale-Time"], h["X-Whale-Nonce"], []byte("{}"))))
		},
		"过时的时间": func(h map[string]string) {
			h["X-Whale-Time"] = itoa(time.Now().Add(-time.Hour).Unix())
			h["X-Whale-Signature"] = base64.StdEncoding.EncodeToString(ed25519.Sign(m.Key, hubapi.MachineMessage(r.base, "POST", "/api/v1/device/status", h["X-Whale-Time"], h["X-Whale-Nonce"], []byte("{}"))))
		},
		"没登记过的身份": func(h map[string]string) { h["X-Whale-Machine"] = "h-nosuchmachine" },
		"缺少证书":    func(h map[string]string) { delete(h, "X-Whale-Certificate") },
	} {
		if code := send(change); code != 401 {
			t.Fatalf("%s 应当被拒绝：%d", name, code)
		}
	}

	// Renewal: a later certificate for the same key. Nothing is taken away by
	// it, so an answer that never arrives leaves the computer as it was.
	before := tunnel.Pin(m.Leaf)
	was, e := os.ReadFile(filepath.Join(dir, "identity.crt"))
	must(t, e)
	time.Sleep(1100 * time.Millisecond) // certificates carry whole seconds
	must(t, m.Renew(context.Background()))
	after, e := agent.OpenMachine(dir)
	must(t, e)
	if tunnel.Pin(after.Leaf) == before || tunnel.KeyPin(after.Leaf) != tunnel.KeyPin(m.Leaf) || !after.Leaf.NotAfter.After(time.Now().AddDate(0, 11, 0)) {
		t.Fatal("续期应当为同一把密钥换成一张新证书")
	}
	if _, e = after.Status(context.Background()); e != nil {
		t.Fatalf("新证书应当能自证：%v", e)
	}
	lost := &agent.Machine{Dir: m.Dir, State: m.State, Key: m.Key, Hub: m.Hub}
	lost.Leaf, e = x509.ParseCertificate(mustBlock(t, "CERTIFICATE", was))
	must(t, e)
	if tunnel.Pin(lost.Leaf) != before {
		t.Fatal("测试用的旧证书不对")
	}
	if _, e = lost.Status(context.Background()); e != nil {
		t.Fatalf("没收到续期回应的电脑，手里的证书到期前仍应有效：%v", e)
	}
	self := m.State.Device.ID
	for _, route := range []string{self, added.Seen.ID} {
		if !r.hub.Admits(route, self, before, tunnel.KeyPin(lost.Leaf), true) || !r.hub.Admits(route, self, tunnel.Pin(after.Leaf), tunnel.KeyPin(after.Leaf), true) {
			t.Fatalf("续期前后的证书都应当被中继接受（%s）", route)
		}
	}
	// The register survives a restart of the hub, the old certificate with it.
	r.hub.Mu.Lock()
	record := *r.hub.Devices[self]
	r.hub.Mu.Unlock()
	var pinned string
	must(t, r.hub.Store.Row([]any{&pinned}, "SELECT fingerprint FROM wb_devices WHERE id = ?", self))
	if pinned != tunnel.KeyPin(m.Leaf) || record.Fingerprint != pinned || !record.Holds(before, tunnel.KeyPin(lost.Leaf)) {
		t.Fatalf("登记里记的应当是密钥：%s", pinned)
	}
	// A record from before keys were pinned names one certificate, and still
	// lets that certificate in.
	legacy := hub.Device{Fingerprint: before}
	if !legacy.Holds(before, tunnel.KeyPin(lost.Leaf)) || legacy.Holds(tunnel.Pin(after.Leaf), "") || record.Holds(before, "") {
		t.Fatal("旧登记只认它记下的那张证书，新登记只认密钥")
	}
	// Another key cannot be slipped in by renewing.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	foreign, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, other)
	must(t, e)
	var fail *agent.APIError
	if e = after.Call(context.Background(), "/api/v1/device/renew", map[string]string{"csr": string(tunnel.Encode("CERTIFICATE REQUEST", foreign))}, nil); !errors.As(e, &fail) || fail.Status != 422 {
		t.Fatalf("续期不能换成别的密钥：%v", e)
	}
	// A certificate this hub never issued proves nothing, whatever it says.
	forged := &agent.Machine{Dir: m.Dir, State: m.State, Key: other, Hub: m.Hub}
	forged.Leaf = selfSigned(t, other, m.State.Device.ID)
	if _, e = forged.Status(context.Background()); !errors.As(e, &fail) || fail.Code != "unverified" || agent.Forgotten(e) {
		t.Fatalf("不是门户签发的证书不应被接受：%v", e)
	}

	// An account that is switched off keeps its computers: they are told so
	// and wait, because it can be switched on again.
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": true}, nil); code != 200 {
		t.Fatalf("停用账号返回 %d", code)
	}
	if _, e = after.Status(context.Background()); !errors.As(e, &fail) || fail.Code != "account_disabled" || fail.Status != 403 || agent.Forgotten(e) {
		t.Fatalf("账号被停用时，电脑应当被告知而不是被当作已移除：%v", e)
	}
	barred := agent.Survey(context.Background(), dir)
	told := &bytes.Buffer{}
	if barred.Print(told); barred.Reason != "account_disabled" || !strings.Contains(asText(barred), `"reason":"account_disabled"`) || !strings.Contains(told.String(), "账号已被停用") || !strings.Contains(told.String(), "登记保留") {
		t.Fatalf("状态里应当说明账号被停用：%s\n%s", asText(barred), told)
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": false}, nil); code != 200 {
		t.Fatalf("恢复账号返回 %d", code)
	}
	r.signIn(alice, 2001, "alice", "")
	if _, e = after.Status(context.Background()); e != nil {
		t.Fatalf("账号恢复后电脑应当照常：%v", e)
	}

	// Uninstalling takes the computer off the account and leaves nothing.
	must(t, os.MkdirAll(filepath.Dir(platform.LogPath()), 0700))
	must(t, os.WriteFile(platform.LogPath(), []byte("log\n"), 0600))
	profile := filepath.Join(d.home, ".zshrc")
	must(t, os.WriteFile(profile, []byte("alias ll='ls -l'\n\n"+agent.ProfileBegin+"\nexport PATH=\"$HOME/.local/bin:$PATH\"\n"+agent.ProfileEnd+"\nexport EDITOR=vi\n"), 0644))
	must(t, os.MkdirAll(filepath.Dir((&platform.Background{Home: d.home}).Plist()), 0755))
	must(t, os.WriteFile((&platform.Background{Home: d.home}).Plist(), []byte("x"), 0644))
	d.live = true
	done, trouble, next := agent.Purge(context.Background(), false)
	if len(trouble) != 0 || len(next) != 0 || len(done) < 5 {
		t.Fatalf("卸载应当全部完成：%v / %v / %v", done, trouble, next)
	}
	for _, gone := range []string{dir, filepath.Dir(platform.LogPath()), d.exe, (&platform.Background{Home: d.home}).Plist()} {
		if _, e := os.Lstat(gone); !errors.Is(e, os.ErrNotExist) {
			t.Fatalf("%s 应当已经删除", gone)
		}
	}
	if text, _ := os.ReadFile(profile); string(text) != "alias ll='ls -l'\nexport EDITOR=vi\n" {
		t.Fatalf("shell 配置里只应去掉安装时加的那一段：%q", text)
	}
	if d.live || d.ran("launchctl bootout") != 1 {
		t.Fatal("后台服务应当已经注销")
	}
	if list := r.roster(alice); len(list) != 0 {
		t.Fatalf("账号里不应再有这台电脑：%+v", list)
	}
	link := strings.TrimPrefix(added.Seen.Address, "ws://"+strings.TrimPrefix(r.base, "http://"))
	if res, _ := r.fetch(link, "Connection", "Upgrade", "Upgrade", "websocket"); !strings.HasPrefix(link, "/t/") || res.StatusCode != 404 {
		t.Fatalf("卸载后地址应当失效：%s %d", link, res.StatusCode)
	}
	if done, trouble, next = agent.Purge(context.Background(), false); len(done) != 0 || len(trouble) != 0 || len(next) != 0 {
		t.Fatalf("再卸载一次应当无事可做：%v / %v / %v", done, trouble, next)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// mustBlock returns the contents of the first PEM block of a kind.
func mustBlock(t *testing.T, kind string, text []byte) []byte {
	t.Helper()
	b, _ := pem.Decode(text)
	if b == nil || b.Type != kind {
		t.Fatalf("需要一段 %s", kind)
	}
	return b.Bytes
}

// selfSigned is a certificate anybody can make: the right name, a key of
// their own, and nobody's signature but theirs.
func selfSigned(t *testing.T, key ed25519.PrivateKey, name string) *x509.Certificate {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	must(t, e)
	cert, e := x509.ParseCertificate(der)
	must(t, e)
	return cert
}

// The service registers with the system's own service manager, in the user's
// own directories.
func TestBackgroundService(t *testing.T) {
	d := sit(t, "mini")
	b, e := platform.NewBackground()
	must(t, e)
	if b.Exe != d.exe || b.Env["WHALE_HOME"] != filepath.Join(d.home, "state") {
		t.Fatalf("服务应当启动本程序并沿用状态目录：%+v", b)
	}
	text := b.LaunchAgent()
	for _, want := range []string{"<string>" + platform.ServiceLabel + "</string>", "<string>" + d.exe + "</string>\n    <string>daemon</string>", "<key>RunAtLoad</key><true/>", "<key>KeepAlive</key><true/>",
		"<key>ProcessType</key><string>Interactive</string>", "<key>WHALE_HOME</key>", filepath.Join(d.home, "state", "logs", "whale.log"),
		"<key>ExitTimeOut</key><integer>15</integer>", "<key>LimitLoadToSessionType</key>\n  <array>\n    <string>Aqua</string>\n    <string>Background</string>\n  </array>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("LaunchAgent 里缺少 %s：\n%s", want, text)
		}
	}
	odd := &platform.Background{Exe: `/Users/a&b/"x"/whale`, Home: d.home, Dir: "/tmp/<x>", Env: map[string]string{"WHALE_HOME": "/tmp/<x>"}}
	if s := odd.LaunchAgent(); !strings.Contains(s, "/Users/a&amp;b/&#34;x&#34;/whale") || !strings.Contains(s, "/tmp/&lt;x&gt;") {
		t.Fatalf("路径里的特殊字符应当转义：\n%s", s)
	}
	if s := odd.SystemdUnit(); !strings.Contains(s, `ExecStart="/Users/a&b/\"x\"/whale" daemon`) || !strings.Contains(s, "Restart=always") || !strings.Contains(s, "WantedBy=default.target") {
		t.Fatalf("systemd 单元不对：\n%s", s)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if lint, e := exec.LookPath("plutil"); e == nil {
		file := filepath.Join(d.home, "check.plist")
		for _, s := range []string{text, odd.LaunchAgent()} {
			must(t, os.WriteFile(file, []byte(s), 0644))
			if out, e := exec.Command(lint, "-lint", file).CombinedOutput(); e != nil {
				t.Fatalf("系统不认这份属性列表：%s", out)
			}
		}
	}
	// Installing loads it in the session with a screen; a second run leaves a
	// running service alone; removing it leaves no file.
	must(t, b.Ensure())
	if raw, e := os.ReadFile(b.Plist()); e != nil || string(raw) != text || d.ran("launchctl bootstrap gui/") != 1 || d.ran("launchctl bootstrap user/") != 0 {
		t.Fatalf("服务没有按预期安装：%v %v", e, d.calls)
	}
	if d.ran("launchctl enable") != 0 {
		t.Fatalf("没有被关闭的服务不需要重新打开：%v", d.calls)
	}
	if installed, running, pid := b.State(); !installed || !running || pid != 4242 {
		t.Fatal("安装后应当显示为运行中")
	}
	must(t, b.Ensure())
	if d.ran("launchctl bootstrap") != 1 {
		t.Fatal("已经在运行的服务不应被重新加载")
	}
	b.Exe = filepath.Join(d.home, "elsewhere", "whale")
	must(t, b.Ensure())
	if d.ran("launchctl bootstrap") != 2 || d.ran("launchctl bootout") != 1 {
		t.Fatalf("程序换了位置，服务应当重新登记：%v", d.calls)
	}
	gone, e := b.Remove(false)
	must(t, e)
	if _, e := os.Stat(b.Plist()); !errors.Is(e, os.ErrNotExist) || len(gone) != 1 || d.live {
		t.Fatal("移除后不应留下服务文件")
	}
	if installed, running, _ := b.State(); installed || running {
		t.Fatal("移除后应当显示为未安装")
	}
}

// A new version is taken only with a valid signature, a matching digest and
// a program that runs.
func TestSelfUpdate(t *testing.T) {
	r := hubStage(t, nil)
	d := sit(t, "mini")
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	old := agent.ReleaseKeys
	agent.ReleaseKeys = []string{"not base64", base64.StdEncoding.EncodeToString(pub)}
	t.Cleanup(func() { agent.ReleaseKeys = old })
	p, e := agent.NewPortal(r.base)
	must(t, e)
	ctx := context.Background()
	publish := func(v, program string, signer ed25519.PrivateKey) {
		sum := sha256.Sum256([]byte(program))
		text, _ := json.Marshal(hubapi.Manifest{Version: v, Files: map[string]hubapi.ManifestFile{agent.AssetName(): {SHA256: hex.EncodeToString(sum[:]), Size: int64(len(program))}}})
		r.stock(map[string]string{agent.AssetName(): program, "RELEASE.json": string(text), "RELEASE.json.sig": base64.StdEncoding.EncodeToString(ed25519.Sign(signer, text)) + "\n"})
		r.hub.Shelf.Checked = time.Time{}
	}
	current, _ := os.ReadFile(d.exe)

	publish("9.9.9", saying("9.9.9"), key)
	m, e := agent.Latest(ctx, p)
	must(t, e)
	if m.Version != "9.9.9" || !version.Newer(m.Version, version.Current) || version.Newer(version.Current, m.Version) || version.Newer("1.2.3", "1.2.3") || !version.Newer("1.10.0", "1.9.9") || version.Newer("x", "1.0.0") {
		t.Fatalf("版本比较不对：%+v", m)
	}
	// This computer is not enrolled: there is nothing a new program could be
	// checked against, and nothing is kept to go back to.
	dir, _ := platform.StateDir()
	_, e = agent.Upgrade(ctx, p, m, d.exe, dir, false)
	must(t, e)
	if platform.Exists(agent.PreviousOf(d.exe)) || platform.Exists(dir) {
		t.Fatal("没有登记的电脑更新时不应留下上一版程序或任何记录")
	}
	if now, _ := os.ReadFile(d.exe); string(now) != saying("9.9.9") {
		t.Fatal("程序应当已经换成新版本")
	}
	if st, _ := os.Stat(d.exe); !sameMode(st.Mode(), 0755) {
		t.Fatal("新程序应当可以执行")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(d.exe), ".whale-update-*"))
	if len(left) != 0 {
		t.Fatalf("不应留下临时文件：%v", left)
	}
	must(t, os.WriteFile(d.exe, current, 0755))

	// Signed by someone else: not even looked at.
	_, stranger, _ := ed25519.GenerateKey(rand.Reader)
	publish("9.9.9", saying("9.9.9"), stranger)
	if _, e = agent.Latest(ctx, p); e == nil {
		t.Fatal("别人签的清单不应被接受")
	}
	// A file that differs from the signed manifest.
	publish("9.9.9", saying("9.9.9"), key)
	m, e = agent.Latest(ctx, p)
	must(t, e)
	r.stock(map[string]string{agent.AssetName(): saying("6.6.6")})
	if _, e = agent.Upgrade(ctx, p, m, d.exe, dir, false); e == nil {
		t.Fatal("和清单不一致的程序不应被采用")
	}
	// A program that does not run, or is not the version it claims.
	for _, bad := range []string{standIn(act{Code: 3}), saying("1.0.0")} {
		publish("9.9.9", bad, key)
		m, e = agent.Latest(ctx, p)
		must(t, e)
		if _, e = agent.Upgrade(ctx, p, m, d.exe, dir, false); e == nil {
			t.Fatal("不能运行或版本不符的程序不应被采用")
		}
	}
	if now, _ := os.ReadFile(d.exe); string(now) != string(current) {
		t.Fatal("失败的更新不应改动现有程序")
	}
	if left, _ = filepath.Glob(filepath.Join(filepath.Dir(d.exe), ".whale-update-*")); len(left) != 0 {
		t.Fatalf("失败的更新不应留下临时文件：%v", left)
	}
}

// The service notices a replaced program and a deleted one.
func TestKeeper(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e := agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
	must(t, e)
	dir, _ := platform.StateDir()
	_, e = cli.AddService(context.Background(), mustOpen(t, dir), cli.AddOptions{Template: "orca", Target: r.echo.Addr().String()})
	must(t, e)
	m := mustOpen(t, dir)
	ctx := context.Background()
	k := keeps(t, m, d.exe, false)
	start := time.Now()
	if k.Exe != d.exe || k.Tick(ctx, start) {
		t.Fatal("没有变化时不应重启")
	}
	// Replaced: restart, but only after a quiet minute.
	must(t, os.WriteFile(d.exe+".next", []byte(standIn(act{Say: "new\n"})), 0755))
	must(t, os.Rename(d.exe+".next", d.exe))
	if k.Tick(ctx, start.Add(21*time.Second)) || k.Wanted.IsZero() {
		t.Fatal("程序被替换后应当等待空闲再重启")
	}
	if !k.Tick(ctx, start.Add(62*time.Second)) {
		t.Fatal("空闲满一分钟后应当重启")
	}
	// Deleted by hand: after a few minutes the service takes itself out of the
	// system and ends. The enrolment stays. Installing the program again and
	// signing in brings the computer back as it was.
	k = keeps(t, m, d.exe, false)
	b, e := platform.NewBackground()
	must(t, e)
	must(t, os.MkdirAll(filepath.Dir(b.Plist()), 0755))
	must(t, os.WriteFile(b.Plist(), []byte(b.LaunchAgent()), 0644))
	d.live = true
	must(t, os.Remove(d.exe))
	if k.Tick(ctx, start) || k.Tick(ctx, start.Add(2*time.Minute)) {
		t.Fatal("程序刚消失时不应有动作：可能只是在升级")
	}
	if !d.live || !platform.Exists(b.Plist()) {
		t.Fatal("后台服务不应被过早移除")
	}
	if !k.Tick(ctx, start.Add(4*time.Minute)) {
		t.Fatal("程序消失几分钟后，后台服务应当自行移除并退出")
	}
	if d.live || platform.Exists(b.Plist()) {
		t.Fatal("程序没有了，后台服务的登记不应留着")
	}
	for _, name := range []string{"whale.yaml", "identity.key", "identity.crt"} {
		if !platform.Exists(filepath.Join(dir, name)) {
			t.Fatalf("手动删除程序不算卸载，%s 应当留着", name)
		}
	}
	if list := r.roster(alice); len(list) != 1 || len(list[0].Services) != 1 {
		t.Fatal("手动删除程序不应把电脑从账号里注销")
	}
	must(t, os.WriteFile(d.exe, []byte(ordinary()), 0755))
	t.Setenv("WHALE_KEY", "")
	if back, e := agent.Login(ctx, agent.LoginOptions{Foreground: true, Say: d.say}); e != nil || back.Name != "mini" || back.Reason != "" || len(d.seen) != 0 || len(back.Services) != 1 || back.Services[0].Target != r.echo.Addr().String() {
		t.Fatalf("重新装上程序后 whale login 应当原样恢复，不必重新登录：%+v %v", back, e)
	}
	if again, e := agent.OpenMachine(dir); e != nil || again.State.Device.ID != m.State.Device.ID || !again.Key.Equal(m.Key) {
		t.Fatalf("恢复后应当还是原来那份登记：%v", e)
	}

	// Removed from the account in the panel: the computer notices that the
	// relay no longer takes it and asks the hub. One answer is not enough. The
	// hub has to say so three times over ten minutes, and whatever else
	// happens in between starts the count again. The program itself stays.
	gone := sit(t, "在面板里被移除的")
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e = agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: gone.say})
	must(t, e)
	dir, _ = platform.StateDir()
	m, e = agent.OpenMachine(dir)
	must(t, e)
	k = keeps(t, m, gone.exe, false)
	if k.Tick(ctx, start) || k.Tick(ctx, start.Add(2*time.Minute)) || k.Tick(ctx, start.Add(4*time.Minute)) || k.Denied != 0 {
		t.Fatal("门户还认识这台电脑时不应清理")
	}
	// An account that is switched off is not a removed computer, however
	// long it lasts.
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": true}, nil); code != 200 {
		t.Fatalf("停用账号返回 %d", code)
	}
	for minute := 10; minute <= 60; minute += 5 {
		if k.Tick(ctx, start.Add(time.Duration(minute)*time.Minute)) || k.Denied != 0 {
			t.Fatalf("账号被停用不应让电脑清理登记（第 %d 分钟）", minute)
		}
	}
	if k.Told != "account_disabled" {
		t.Fatalf("账号被停用应当记进日志一次：%q", k.Told)
	}
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": false}, nil); code != 200 {
		t.Fatalf("恢复账号返回 %d", code)
	}
	r.signIn(alice, 2001, "alice", "")
	start = start.Add(time.Hour)

	if code := r.do(alice, "DELETE", "/api/v1/devices/"+m.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	if k.Tick(ctx, start.Add(10*time.Minute)) || k.Denied != 1 {
		t.Fatal("第一次被告知已移除时只是记下来")
	}
	if k.Tick(ctx, start.Add(12*time.Minute)) || k.Denied != 1 {
		t.Fatal("还没到再问的时候")
	}
	if k.Tick(ctx, start.Add(15*time.Minute)) || k.Denied != 2 {
		t.Fatal("第二次确认后仍然不清理")
	}
	// The hub cannot be reached for a while: that is no confirmation, and the
	// count starts again.
	hub := k.Machine.Hub
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	k.Machine.Hub, e = agent.NewPortal(dead.URL)
	must(t, e)
	if k.Tick(ctx, start.Add(20*time.Minute)) || k.Denied != 0 {
		t.Fatal("连不上门户不算确认，计数应当清零")
	}
	k.Machine.Hub = hub
	if k.Tick(ctx, start.Add(25*time.Minute)) || k.Tick(ctx, start.Add(30*time.Minute)) || k.Denied != 2 {
		t.Fatal("两次确认、相隔五分钟还不够")
	}
	if k.Tick(ctx, start.Add(34*time.Minute)) {
		t.Fatal("没到再问的时候不应清理")
	}
	if _, e := os.Stat(filepath.Join(dir, "whale.yaml")); e != nil {
		t.Fatal("确认够数之前登记应当还在")
	}
	if !k.Tick(ctx, start.Add(35*time.Minute)) {
		t.Fatal("三次确认、前后相隔十分钟后应当停止并清理登记")
	}
	if _, e := os.Lstat(dir); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("被移除后不应留下登记")
	}
	if _, e := os.Stat(gone.exe); e != nil {
		t.Fatal("程序本身应当留着，方便重新 whale login")
	}

	// The enrolment on disk is no longer the one the service started with:
	// somebody signed in again. The service starts over and clears nothing,
	// even when the hub says the old one was removed.
	redo := sit(t, "重新登记过的")
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e = agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: redo.say})
	must(t, e)
	dir, _ = platform.StateDir()
	m, e = agent.OpenMachine(dir)
	must(t, e)
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+m.State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	changed, e := agent.ReadState(dir)
	must(t, e)
	changed.Device.ID = "d-somebodyelse"
	must(t, changed.Save(dir))
	k = keeps(t, m, redo.exe, false)
	k.Look = start.Add(24 * time.Hour)
	for minute := 0; minute < 12; minute += 5 {
		if k.Tick(ctx, start.Add(time.Duration(minute)*time.Minute)) {
			t.Fatalf("确认够数之前不应有动作（第 %d 分钟）", minute)
		}
	}
	if !k.Tick(ctx, start.Add(15*time.Minute)) {
		t.Fatal("磁盘上的登记换了，服务应当重新启动")
	}
	if raw, e := os.ReadFile(filepath.Join(dir, "whale.yaml")); e != nil || !strings.Contains(string(raw), "d-somebodyelse") {
		t.Fatal("不是本进程的那份登记不应被清理")
	}
	k = keeps(t, m, redo.exe, false)
	if !k.Tick(ctx, start) {
		t.Fatal("发现登记换了就应当重新启动")
	}

	// A place that vanished altogether is a disk that is not mounted.
	other := sit(t, "移动硬盘上的")
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e = agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: other.say})
	must(t, e)
	dir, _ = platform.StateDir()
	m, e = agent.OpenMachine(dir)
	must(t, e)
	k = keeps(t, m, other.exe, false)
	must(t, os.RemoveAll(filepath.Dir(other.exe)))
	if k.Tick(ctx, start) || k.Tick(ctx, start.Add(10*time.Minute)) {
		t.Fatal("整个目录不见了不算卸载")
	}
	if _, e := os.Stat(filepath.Join(dir, "whale.yaml")); e != nil {
		t.Fatal("这时不应清理")
	}
}

// The program of a Homebrew installation is Homebrew's to replace and to
// delete, and the service tells the one from the other.
func TestKeeperOfAHomebrewInstallation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上没有 Homebrew")
	}
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	ctx, start := context.Background(), time.Now()

	// Installed by Homebrew, on Apple silicon: the prefix has an "opt" of its
	// own in front of the one that holds the link to the formula.
	brew := sit(t, "用 Homebrew 装的")
	prefix := filepath.Join(brew.home, "opt", "homebrew")
	keg := filepath.Join(prefix, "Cellar", "whalebridge", version.Current)
	link := filepath.Join(prefix, "opt", "whalebridge")
	brew.exe = filepath.Join(keg, "bin", "whale")
	must(t, os.MkdirAll(filepath.Dir(brew.exe), 0755))
	must(t, os.MkdirAll(filepath.Dir(link), 0755))
	must(t, os.WriteFile(brew.exe, []byte(ordinary()), 0755))
	must(t, os.Symlink(keg, link))
	path, brewed, e := platform.Program()
	if e != nil || !brewed || path != filepath.Join(link, "bin", "whale") {
		t.Fatalf("Homebrew 安装的程序应当经由 opt 链接启动：%s %v", path, brewed)
	}
	for where, want := range map[string][2]string{
		"/opt/homebrew/opt/whalebridge/bin/whale":                  {"/opt/homebrew", "whalebridge"},
		"/opt/homebrew/Cellar/whalebridge/0.3.0/bin/whale":         {"/opt/homebrew", "whalebridge"},
		"/usr/local/opt/whalebridge/bin/whale":                     {"/usr/local", "whalebridge"},
		"/home/linuxbrew/.linuxbrew/Cellar/whale/1.0/bin/whale":    {"/home/linuxbrew/.linuxbrew", "whale"},
		"/Volumes/opt/Cellar/x/opt/homebrew/opt/whalebridge/bin/w": {"/Volumes/opt/Cellar/x/opt/homebrew", "whalebridge"},
	} {
		if at, formula, ok := platform.BrewPlace(where); !ok || at != want[0] || formula != want[1] {
			t.Fatalf("%s 应当拆成 %v，得到 %s %s", where, want, at, formula)
		}
	}
	for _, where := range []string{"/opt/whale", "/usr/local/bin/whale", "/opt/", "whale"} {
		if at, formula, ok := platform.BrewPlace(where); ok {
			t.Fatalf("%s 不是 Homebrew 的位置：%s %s", where, at, formula)
		}
	}
	t.Setenv("WHALE_KEY", r.newKey(alice))
	_, e = agent.Login(ctx, agent.LoginOptions{Hub: r.base, Foreground: true, Say: brew.say})
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	mine, _ := platform.StateDir()
	held, e := agent.OpenMachine(mine)
	must(t, e)
	listed := func() (n int) {
		for _, d := range r.roster(alice) {
			if d.ID == held.State.Device.ID {
				n++
			}
		}
		return n
	}
	// An upgrade: the link is gone for a while, the formula still has a keg.
	// However long that takes, nothing is concluded from it.
	k := keeps(t, held, path, true)
	must(t, os.Remove(link))
	for _, minute := range []int{0, 2, 4, 30} {
		if k.Tick(ctx, start.Add(time.Duration(minute)*time.Minute)) {
			t.Fatalf("Homebrew 还留着这个程序时不算卸载（第 %d 分钟）", minute)
		}
	}
	if !platform.Exists(filepath.Join(mine, "whale.yaml")) || listed() != 1 {
		t.Fatal("升级途中不应清理登记")
	}
	// The whole prefix is out of sight: a disk that is not mounted.
	must(t, os.Rename(prefix, prefix+".away"))
	if k.Tick(ctx, start.Add(40*time.Minute)) || !platform.Exists(filepath.Join(mine, "whale.yaml")) {
		t.Fatal("Homebrew 的整个目录不见了不算卸载")
	}
	must(t, os.Rename(prefix+".away", prefix))
	// brew uninstall: neither keg nor link. Now everything goes, and the
	// computer leaves its owner's account.
	must(t, os.RemoveAll(filepath.Join(prefix, "Cellar", "whalebridge")))
	brew.live = true
	b, e := platform.NewBackground()
	must(t, e)
	must(t, os.MkdirAll(filepath.Dir(b.Plist()), 0755))
	must(t, os.WriteFile(b.Plist(), []byte("x"), 0644))
	k = keeps(t, held, path, true)
	if k.Tick(ctx, start) || k.Tick(ctx, start.Add(2*time.Minute)) || !platform.Exists(filepath.Join(mine, "whale.yaml")) {
		t.Fatal("刚卸载时不应清理：也许马上又装回来")
	}
	if !k.Tick(ctx, start.Add(4*time.Minute)) {
		t.Fatal("Homebrew 卸载几分钟后应当自行清理并退出")
	}
	if platform.Exists(mine) || platform.Exists(b.Plist()) || brew.live || listed() != 0 {
		t.Fatal("Homebrew 卸载后应当注销这台电脑并清理全部文件")
	}
}

func TestProfileBlock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rc")
	for text, want := range map[string]string{
		"a\n\n" + agent.ProfileBegin + "\nexport PATH=x\n" + agent.ProfileEnd + "\nb\n": "a\nb\n",
		agent.ProfileBegin + "\nexport PATH=x\n" + agent.ProfileEnd + "\n":              "",
		"a\n" + agent.ProfileBegin + "\nx\n" + agent.ProfileEnd:                         "a\n",
	} {
		must(t, os.WriteFile(file, []byte(text), 0640))
		must(t, os.Chmod(file, 0640))
		if !agent.Unprofile(file) {
			t.Fatalf("应当找到安装时加的那一段：%q", text)
		}
		got, _ := os.ReadFile(file)
		if st, _ := os.Stat(file); string(got) != want || !sameMode(st.Mode(), 0640) {
			t.Fatalf("%q 处理后是 %q", text, got)
		}
	}
	for _, text := range []string{"", "export PATH=x\n", agent.ProfileEnd + "\n" + agent.ProfileBegin + "\n", agent.ProfileBegin + "\nexport PATH=x\n"} {
		must(t, os.WriteFile(file, []byte(text), 0644))
		if agent.Unprofile(file) {
			t.Fatalf("没有完整标记的文件不应改动：%q", text)
		}
		if got, _ := os.ReadFile(file); string(got) != text {
			t.Fatalf("文件被改动了：%q", got)
		}
	}
}
