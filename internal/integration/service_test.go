package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// typed is one command typed at the current desk: its exit status, what it
// printed and what it complained about.
func typed(t *testing.T, args ...string) (code int, out, said string) {
	t.Helper()
	var complaint bytes.Buffer
	code = -1
	out = printed(t, func() { code = cli.Finish(cli.Execute(args), &complaint) })
	return code, out, complaint.String()
}

// bootouts lists, in order, where the service was taken out of launchd.
func (d *desk) bootouts() (where []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.calls {
		if rest, ok := strings.CutPrefix(c, "launchctl bootout "); ok {
			kind, _, _ := strings.Cut(rest, "/")
			where = append(where, kind)
		}
	}
	return where
}

// The service is loaded where somebody is: at the screen, or in the domain a
// user has without one. Which of the two is asked, not found by trying, and
// what the system says about the one is not covered by the other.
func TestServiceIsLoadedWhereItBelongs(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	ctx := context.Background()

	// Nobody at the screen: the user's own domain, and no attempt at the other.
	d := sit(t, "只用 SSH 的")
	d.blind = true
	b, e := platform.NewBackground()
	must(t, e)
	must(t, b.Ensure())
	if !d.back || d.live || d.ran("launchctl bootstrap gui/") != 0 || d.ran("launchctl bootstrap user/"+uid) != 1 || d.ran("launchctl enable") != 0 {
		t.Fatalf("没有人在屏幕前登录时，服务应当装进用户自己的域：%v", d.calls)
	}
	if installed, running, pid := b.State(); !installed || !running || pid != 4343 {
		t.Fatal("装在用户域里的服务也应当显示为运行中")
	}
	// Somebody signs in at the screen, and the system starts the service there
	// as well. Nothing is loaded a second time, and both go when it is removed.
	d.blind, d.live = false, true
	must(t, b.Ensure())
	if _, running, pid := b.State(); !running || pid != 4242 || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("两个域里都有时不应再加载一次：%v", d.calls)
	}
	gone, e := b.Remove(false)
	must(t, e)
	if d.live || d.back || len(gone) != 1 || platform.Exists(b.Plist()) || d.ran("launchctl bootout gui/") != 1 || d.ran("launchctl bootout user/") != 1 {
		t.Fatalf("两个域里的服务都应当停掉：%v", d.calls)
	}
	if installed, running, _ := b.State(); installed || running {
		t.Fatal("移除后应当显示为未安装")
	}

	// A refusal at the screen is reported as that. The other domain is not
	// tried in its place, and nothing is switched on there.
	d = sit(t, "被系统拒绝的")
	d.deny = "Bootstrap failed: 5: Input/output error"
	b, e = platform.NewBackground()
	must(t, e)
	e = b.Ensure()
	if e == nil || !strings.Contains(e.Error(), "gui/"+uid) || !strings.Contains(e.Error(), "Bootstrap failed: 5") || !strings.Contains(e.Error(), "登录项与扩展") {
		t.Fatalf("屏幕前的域拒绝时应当原样报告：%v", e)
	}
	if d.ran("launchctl bootstrap gui/") != 3 || d.ran("launchctl bootstrap user/") != 0 || d.ran("launchctl enable gui/") != 1 || d.ran("launchctl enable user/") != 0 {
		t.Fatalf("不应改到另一个域里去试：%v", d.calls)
	}

	// Switched off in System Settings while it runs: status says so, in words
	// and in a field, and start switches it on again without a restart.
	d = sit(t, "被关掉过的")
	b, e = platform.NewBackground()
	must(t, e)
	must(t, b.Ensure())
	dir, _ := platform.StateDir()
	if now := agent.Survey(ctx, dir); now.Agent.Disabled || strings.Contains(asText(now), "disabled") {
		t.Fatalf("没有被关闭时不应这样报告：%s", asText(now))
	}
	d.off = true
	now := agent.Survey(ctx, dir)
	now.Enrolled, now.Certificate = true, "2027-01-01"
	told := &bytes.Buffer{}
	if now.Print(told); !now.Agent.Disabled || !now.Agent.Running || !strings.Contains(asText(now), `"disabled":true`) ||
		!strings.Contains(told.String(), "登录项与扩展") || !strings.Contains(told.String(), "下次登录不会自动启动") || !strings.Contains(told.String(), "whale start") {
		t.Fatalf("被系统设置关闭时状态里应当说明：%s\n%s", asText(now), told)
	}
	must(t, b.Ensure())
	if d.off || d.ran("launchctl enable gui/") != 1 || d.ran("launchctl enable user/") != 0 || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("whale start 应当只在所用的域里重新打开，不必重启：%v", d.calls)
	}
	// After the next login it is not running at all.
	d.off, d.live = true, false
	now = agent.Survey(ctx, dir)
	now.Enrolled, now.Certificate = true, "2027-01-01"
	told.Reset()
	if now.Print(told); !now.Agent.Disabled || now.Agent.Running || !strings.Contains(told.String(), "所以没有运行") {
		t.Fatalf("被关闭而没有运行时应当说明原因：%s\n%s", asText(now), told)
	}
	must(t, b.Ensure())
	if now = agent.Survey(ctx, dir); d.off || !d.live || now.Agent.Disabled || !now.Agent.Running || d.ran("launchctl enable gui/") != 2 || d.ran("launchctl enable user/") != 0 {
		t.Fatalf("whale start 应当把被关闭的服务重新打开并启动：%v", d.calls)
	}

	// A service that ends as soon as it starts is not reported as started.
	d = sit(t, "一启动就退出的")
	d.flap = true
	b, e = platform.NewBackground()
	must(t, e)
	if e = b.Ensure(); e == nil || !strings.Contains(e.Error(), "退出") || !strings.Contains(e.Error(), "whale.log") {
		t.Fatalf("启动后立刻退出的服务不应算作已启动：%v", e)
	}

	// The service removing itself leaves its own domain last, because that
	// ends it.
	for own, want := range map[string][]string{"gui": {"user", "gui"}, "user": {"gui", "user"}} {
		d = sit(t, "自己退场的")
		d.live, d.back, d.own = true, true, own
		b, e = platform.NewBackground()
		must(t, e)
		must(t, os.MkdirAll(filepath.Dir(b.Plist()), 0755))
		must(t, os.WriteFile(b.Plist(), []byte(b.LaunchAgent()), 0644))
		gone, e = b.Remove(true)
		if e != nil || len(gone) != 1 || platform.Exists(b.Plist()) || !slices.Equal(d.bootouts(), want) {
			t.Fatalf("自己所在的域（%s）应当最后退出：%v %v", own, d.bootouts(), e)
		}
	}
}

// Stopping says what really happened: a service that would not go is not
// reported as stopped, and the command fails.
func TestDownIsTruthful(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	d := sit(t, "mini")
	b, e := platform.NewBackground()
	must(t, e)

	// Nothing there.
	if code, out, said := typed(t, "down"); code != 0 || said != "" || !strings.Contains(out, "本来就没有安装") || strings.Contains(out, "已停止") {
		t.Fatalf("没有后台服务时应当照实说：%d %q %q", code, out, said)
	}
	// It stops, and the system is asked again before that is said.
	must(t, b.Ensure())
	if code, out, said := typed(t, "stop"); code != 0 || said != "" || !strings.Contains(out, "已停止后台服务") || d.live || platform.Exists(b.Plist()) {
		t.Fatalf("停止后台服务：%d %q %q", code, out, said)
	}
	// It does not stop. The wait is longer than the service is given to end.
	if platform.UnloadWait = 20 * time.Second; platform.UnloadWait <= 15*time.Second || !strings.Contains(b.LaunchAgent(), "<key>ExitTimeOut</key><integer>15</integer>") {
		t.Fatal("等待服务退出的时间应当比系统给它的时间长")
	}
	platform.UnloadWait = 300 * time.Millisecond
	must(t, b.Ensure())
	d.stuck = true
	began := time.Now()
	gone, e := b.Remove(false)
	if e == nil || !strings.Contains(e.Error(), "没有停下来") || !strings.Contains(e.Error(), "gui/"+uid) || time.Since(began) < platform.UnloadWait {
		t.Fatalf("停不下来的服务应当等够时间后报告：%v", e)
	}
	if len(gone) != 1 || platform.Exists(b.Plist()) {
		t.Fatalf("登录时自动启动仍应取消：%v", gone)
	}
	d.stuck = false
	must(t, b.Ensure())
	d.stuck = true
	code, out, said := typed(t, "stop")
	if code != 1 || !strings.Contains(said, "没有完全停止") || !strings.Contains(said, "没有停下来") || strings.Contains(out, "已停止") || !strings.Contains(out, "已删除 "+b.Plist()) {
		t.Fatalf("没停下来时命令应当失败并说明：%d %q %q", code, out, said)
	}
	// Uninstalling with a service that does not stop fails as well, after
	// doing everything else.
	code, out, said = typed(t, "uninstall", "--yes")
	if code != 1 || said != "" || !strings.Contains(out, "没有完成：") || !strings.Contains(out, "没有停下来") || !strings.Contains(out, "已删除程序 "+d.exe) || platform.Exists(d.exe) {
		t.Fatalf("卸载没有全部完成时应当失败并说明：%d %q %q", code, out, said)
	}
	d.stuck = false

	// What is left for the person to do is not a failure.
	if runtime.GOOS == "windows" {
		return // there is no Homebrew that could be left something
	}
	brew := sit(t, "用 Homebrew 装的")
	brew.exe = filepath.Join(brew.home, "brew", "Cellar", "whalebridge", version.Current, "bin", "whale")
	must(t, os.MkdirAll(filepath.Dir(brew.exe), 0755))
	must(t, os.WriteFile(brew.exe, []byte(ordinary()), 0755))
	code, out, said = typed(t, "uninstall", "--yes")
	if code != 0 || said != "" || !strings.Contains(out, "下一步：") || !strings.Contains(out, "brew uninstall whalebridge") || strings.Contains(out, "没有完成") || !platform.Exists(brew.exe) {
		t.Fatalf("交给 Homebrew 的那一步不算失败：%d %q %q", code, out, said)
	}
}

// userd is a pretend systemd of one user. It reads units from one directory,
// and runs what it was told to start.
type userd struct {
	mu      sync.Mutex
	dir     string // where it reads units
	absent  bool   // this user has no session: nothing answers
	reloads int    // how often it was told to read its units again
	breaks  int    // the reload with this number fails
	enabled bool
	active  bool
	pid     int
	dies    bool // what it starts ends at once, and is started again
	stuck   bool // what it runs does not stop
	calls   []string
}

func (s *userd) tool(name string, args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, filepath.Base(name)+" "+strings.Join(args, " "))
	if filepath.Base(name) != "systemctl" || len(args) < 2 || args[0] != "--user" {
		return "", errors.New("not available in tests")
	}
	if s.absent {
		return "Failed to connect to bus: No medium found", errors.New("exit status 1")
	}
	unit := filepath.Join(s.dir, platform.ServiceUnit)
	switch args[1] {
	case "daemon-reload":
		if s.reloads++; s.reloads == s.breaks {
			return "Failed to connect to bus: Connection refused", errors.New("exit status 1")
		}
	case "show":
		switch {
		case slices.Contains(args, "--property=FragmentPath") && platform.Exists(unit):
			return "FragmentPath=" + unit, nil
		case slices.Contains(args, "--property=FragmentPath"):
			return "FragmentPath=", nil
		case !s.active:
			return "MainPID=0\nActiveState=inactive", nil
		case s.dies:
			s.pid++
		}
		return "MainPID=" + strconv.Itoa(s.pid) + "\nActiveState=active", nil
	case "enable":
		if !platform.Exists(unit) {
			return "Failed to enable unit: Unit file " + platform.ServiceUnit + " does not exist.", errors.New("exit status 1")
		}
		s.enabled = true
	case "restart":
		if !platform.Exists(unit) {
			return "Failed to restart " + platform.ServiceUnit + ": Unit " + platform.ServiceUnit + " not found.", errors.New("exit status 5")
		}
		s.active = true
		s.pid++
	case "disable":
		s.enabled = false
		if slices.Contains(args, "--now") && !s.stuck {
			s.active = false
		}
	case "stop":
		if !s.stuck {
			s.active = false
		}
	}
	return "", nil
}

func (s *userd) ran(prefix string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// On Linux the unit goes where systemd reads it, is confirmed to stay up, and
// leaves nothing behind where it could not be registered.
func TestSystemdService(t *testing.T) {
	quick(t)
	home, e := filepath.EvalSymlinks(t.TempDir())
	must(t, e)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	usual := filepath.Join(home, ".config", "systemd", "user")
	s := &userd{dir: usual, pid: 100}
	old := platform.Tool
	t.Cleanup(func() { platform.Tool = old })
	platform.Tool = s.tool
	state := filepath.Join(home, "state")
	b := &platform.Background{Exe: filepath.Join(home, "bin", "whale"), Home: home, Dir: state, Env: map[string]string{"WHALE_HOME": state}, System: "linux"}
	read := func(path string) string {
		raw, _ := os.ReadFile(path)
		return string(raw)
	}

	// No session of this user's systemd: nothing is written at all.
	s.absent = true
	if e := b.Ensure(); !errors.Is(e, platform.ErrNoService) || platform.Exists(filepath.Join(home, ".config")) {
		t.Fatalf("没有用户会话时不应写下任何东西：%v", e)
	}
	// The session goes away halfway: what was written is taken back, and a
	// unit from before is as it was.
	s.absent, s.breaks = false, 2
	if e := b.Ensure(); !errors.Is(e, platform.ErrNoService) || platform.Exists(filepath.Join(home, ".config")) {
		t.Fatalf("写到一半会话没了，不应留下单元文件：%v", e)
	}
	must(t, os.MkdirAll(usual, 0755))
	must(t, os.WriteFile(b.Unit(), []byte("earlier"), 0644))
	s.reloads = 0
	if e := b.Ensure(); !errors.Is(e, platform.ErrNoService) || read(b.Unit()) != "earlier" {
		t.Fatalf("没装成时原来的单元文件应当原样留着：%v %q", e, read(b.Unit()))
	}
	must(t, os.Remove(b.Unit()))
	s.breaks = 0

	// Installed, started, and seen to stay up. A second run changes nothing.
	must(t, b.Ensure())
	if read(b.Unit()) != b.SystemdUnit() || !s.enabled || !s.active || s.ran("systemctl --user restart") != 1 {
		t.Fatalf("单元没有按预期安装：%v", s.calls)
	}
	if installed, running, pid := b.State(); !installed || !running || pid != s.pid {
		t.Fatal("安装后应当显示为运行中")
	}
	must(t, b.Ensure())
	if s.ran("systemctl --user restart") != 1 {
		t.Fatal("已经在运行的服务不应被重新启动")
	}

	// This command has XDG_CONFIG_HOME, the systemd that was started at login
	// has not: the unit goes where systemd reads, and nothing is left in the
	// other place.
	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	b.Exe = filepath.Join(home, "elsewhere", "whale")
	must(t, b.Ensure())
	if platform.Exists(xdg) || read(filepath.Join(usual, platform.ServiceUnit)) != b.SystemdUnit() || s.ran("systemctl --user restart") != 2 {
		t.Fatalf("单元应当写到 systemd 读取的位置：%v", s.calls)
	}
	// A systemd that does read the place XDG_CONFIG_HOME names gets it there,
	// and the unit an earlier run left in the usual place goes.
	s.dir, s.active, s.enabled = filepath.Join(xdg, "systemd", "user"), false, false
	must(t, b.Ensure())
	if read(filepath.Join(xdg, "systemd", "user", platform.ServiceUnit)) != b.SystemdUnit() || platform.Exists(filepath.Join(usual, platform.ServiceUnit)) || !s.enabled || !s.active {
		t.Fatalf("单元应当写到 XDG_CONFIG_HOME 指的位置：%v", s.calls)
	}

	// A service that ends as soon as it starts is not reported as started.
	s.dies, b.Exe = true, filepath.Join(home, "broken", "whale")
	if e := b.Ensure(); e == nil || !strings.Contains(e.Error(), "没有保持运行") || !strings.Contains(e.Error(), "journalctl --user -u "+platform.ServiceUnit) {
		t.Fatalf("启动后立刻退出的服务不应算作已启动：%v", e)
	}
	s.dies = false

	// Removing takes the unit from every place it may be in, and makes sure
	// the service has stopped.
	must(t, os.WriteFile(filepath.Join(usual, platform.ServiceUnit), []byte("earlier"), 0644))
	gone, e := b.Remove(false)
	must(t, e)
	if len(gone) != 2 || s.active || s.enabled || platform.Exists(b.Unit()) || platform.Exists(filepath.Join(usual, platform.ServiceUnit)) || s.ran("systemctl --user disable --now") != 1 {
		t.Fatalf("两处的单元文件都应当删除：%v %v", gone, s.calls)
	}
	if installed, running, _ := b.State(); installed || running {
		t.Fatal("移除后应当显示为未安装")
	}
	if gone, e = b.Remove(false); e != nil || len(gone) != 0 {
		t.Fatalf("再移除一次应当无事可做：%v %v", gone, e)
	}
	// A service that would not stop is reported.
	must(t, b.Ensure())
	s.stuck = true
	if gone, e = b.Remove(false); e == nil || !strings.Contains(e.Error(), "没有停下来") || len(gone) != 1 {
		t.Fatalf("停不下来的服务应当报告：%v %v", gone, e)
	}
	s.stuck = false

	// The service removing itself tells systemd to stop it at the very end,
	// and does not wait for that.
	must(t, b.Ensure())
	s.mu.Lock()
	s.calls = nil
	s.mu.Unlock()
	gone, e = b.Remove(true)
	if e != nil || len(gone) != 1 || platform.Exists(b.Unit()) || s.ran("systemctl --user disable --now") != 0 || s.ran("systemctl --user disable "+platform.ServiceUnit) != 1 ||
		s.calls[len(s.calls)-1] != "systemctl --user stop --no-block "+platform.ServiceUnit {
		t.Fatalf("自行移除时应当最后才让 systemd 停掉自己：%v %v", s.calls, e)
	}
}
