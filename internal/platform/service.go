package platform

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The background service keeps this computer connected: a LaunchAgent on
// macOS, a systemd user unit on Linux. It belongs to the signed-in user, so
// nothing here needs administrator rights and nothing is written outside the
// user's own directories. On macOS that is also what makes it appear under
// System Settings → General → Login Items & Extensions.

const (
	ServiceLabel = "net.birditch.whalebridge"
	ServiceUnit  = "whalebridge.service"
)

// SystemBin resolves an elevated system tool from fixed trusted system
// directories rather than $PATH so root elevation can never run a hijacked
// binary from a user-writable PATH entry.
func SystemBin(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	for _, dir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		full := filepath.Join(dir, name)
		if st, e := os.Stat(full); e == nil && !st.IsDir() {
			return full
		}
	}
	return name
}

// Tool runs a system command and returns what it printed. Tests replace it.
var Tool = func(name string, args ...string) (string, error) {
	if Elevate != nil {
		name = SystemBin(name)
	}
	cmd := exec.Command(name, args...) //nolint:gosec // G204: the service manager of the system, by its fixed name, with arguments this program composes; no shell reads them
	if Elevate != nil {
		Elevate(cmd)
	}
	out, e := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), e
}

// Elevate, where set, gives a tool of the system the rights this command was
// started with, after the command itself gave them up. Only the machine's
// service on Linux sets it, see StepDown.
var Elevate func(*exec.Cmd)

// DropPrivilege, where set, permanently strips real/saved UID 0 and
// supplementary groups from non-elevated child processes spawned after StepDown.
var DropPrivilege func(*exec.Cmd)

// Executable is the path of the running program. Tests replace it.
var Executable = os.Executable

// Manager names the system whose service manager this program registers
// with. Tests replace it.
var Manager = runtime.GOOS

// Supervised reports whether this system has a service manager that starts
// the service again when it ends. For a person on Windows it has none: a
// service that ended to make room for a new version would stay ended there.
func Supervised() bool { return Manager != "windows" || SystemScope() }

var ErrNoService = errors.New("这个系统上还不能自动安装后台服务")

type Background struct {
	Exe    string // the program the service starts
	Home   string
	Dir    string            // the state directory of the computer it runs
	Env    map[string]string // passed on to the service
	System string            // whose service manager keeps it: darwin for launchd, linux for the user's systemd, and with -system behind the name of the system the machine's own service
}

// Machine reports whether this is the machine's service and not a person's.
func (b *Background) Machine() bool { return strings.HasSuffix(b.System, "-system") }

// Program is the path a service should start, and whether a package manager
// owns it: Homebrew, or the one whose package left its name beside it. A
// Homebrew installation is referred to through its opt link, which survives
// an upgrade and disappears only when the formula is uninstalled.
func Program() (path string, packaged bool, err error) {
	exe, e := Executable()
	if e != nil {
		return "", false, errors.New("找不到本程序的路径")
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	if prefix, formula, cellar := brewCut(exe, "/Cellar/"); cellar {
		link := filepath.Join(prefix, "opt", formula, "bin", filepath.Base(exe))
		if target, e := filepath.EvalSymlinks(link); e == nil && target == exe {
			return link, true, nil
		}
		return exe, true, nil
	}
	return exe, PackagerOf(exe) != "", nil
}

// brewCut splits a path at the last place it has mark in it, into what is in
// front and the first name behind. The last one counts: on Apple silicon
// Homebrew lives in /opt/homebrew, so that the opt link of a formula,
// /opt/homebrew/opt/<formula>, has an "opt" in front of the one that is meant.
func brewCut(path, mark string) (prefix, formula string, ok bool) {
	i := strings.LastIndex(path, mark)
	if i <= 0 {
		return "", "", false
	}
	formula, _, _ = strings.Cut(path[i+len(mark):], "/")
	return path[:i], formula, formula != ""
}

// BrewPlace tells, from the path of a program Homebrew installed, where
// Homebrew keeps its things and what the formula is called. The path is
// either inside the keg, <prefix>/Cellar/<formula>/<version>/bin/whale, or
// the opt link to it, <prefix>/opt/<formula>/bin/whale.
func BrewPlace(exe string) (prefix, formula string, ok bool) {
	if strings.LastIndex(exe, "/Cellar/") > strings.LastIndex(exe, "/opt/") {
		return brewCut(exe, "/Cellar/")
	}
	return brewCut(exe, "/opt/")
}

func NewBackground() (*Background, error) {
	exe, _, e := Program()
	if e != nil {
		return nil, e
	}
	dir, e := StateDir()
	if e != nil {
		return nil, e
	}
	if SystemScope() {
		// The machine's service has no home directory to look into, and is
		// told where its state is by whoever installed it.
		return &Background{Exe: exe, Dir: dir, System: runtime.GOOS + "-system"}, nil
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, errors.New("找不到用户主目录")
	}
	// The service is always told where its state is. Left to work it out, it
	// might arrive somewhere else than the command that installed it: a
	// service manager does not pass on XDG_DATA_HOME or WHALE_HOME.
	return &Background{Exe: exe, Home: home, Dir: dir, Env: map[string]string{"WHALE_HOME": dir}, System: Manager}, nil
}

func (b *Background) Plist() string {
	return filepath.Join(b.Home, "Library", "LaunchAgents", ServiceLabel+".plist")
}

// Units are the places a unit of this user is looked for by systemd, the one
// this program writes to first.
func (b *Background) Units() []string {
	list := []string{filepath.Join(b.Home, ".config", "systemd", "user", ServiceUnit)}
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) && filepath.Clean(d) != filepath.Join(b.Home, ".config") {
		list = slices.Insert(list, 0, filepath.Join(d, "systemd", "user", ServiceUnit))
	}
	return list
}

func (b *Background) Unit() string { return b.Units()[0] }

func escape(s string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}

// LaunchAgent is the property list of the macOS service. It starts at login
// and is restarted whenever it exits. Interactive keeps the system from
// throttling its timers and network the way it does for background jobs: the
// process forwards terminal traffic a person is waiting for. The two session
// types let it be loaded where somebody sits at the screen and where the
// computer is only reached over SSH. Where both sessions exist the system
// starts it in each, and the lock on the state directory lets one of the two
// do the work.
func (b *Background) LaunchAgent() string {
	env := ""
	if len(b.Env) > 0 {
		env = "  <key>EnvironmentVariables</key>\n  <dict>\n"
		for _, k := range sortedKeys(b.Env) {
			env += "    <key>" + escape(k) + "</key><string>" + escape(b.Env[k]) + "</string>\n"
		}
		env += "  </dict>\n"
	}
	log := escape(LogPathFor(b.Dir))
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + ServiceLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + escape(b.Exe) + `</string>
    <string>daemon</string>
  </array>
` + env + `  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>5</integer>
  <key>ProcessType</key><string>Interactive</string>
  <key>ExitTimeOut</key><integer>15</integer>
  <key>LimitLoadToSessionType</key>
  <array>
    <string>Aqua</string>
    <string>Background</string>
  </array>
  <key>StandardOutPath</key><string>` + log + `</string>
  <key>StandardErrorPath</key><string>` + log + `</string>
</dict>
</plist>
`
}

// SystemdUnit is the Linux counterpart. Paths are quoted the way systemd
// expects.
func (b *Background) SystemdUnit() string {
	q := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
	}
	env := ""
	for _, k := range sortedKeys(b.Env) {
		env += "Environment=" + q(k+"="+b.Env[k]) + "\n"
	}
	return `[Unit]
Description=WhaleBridge

[Service]
ExecStart=` + q(b.Exe) + ` daemon
` + env + `Restart=always
RestartSec=5s
TimeoutStopSec=15s
NoNewPrivileges=yes
UMask=0077

[Install]
WantedBy=default.target
`
}

func sortedKeys(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

// domains are the two places launchd keeps a LaunchAgent of this user in:
// the session at the screen, and the one a user has without a screen, which
// is all there is on a computer reached only over SSH.
func domains() (gui, user string) {
	uid := strconv.Itoa(os.Getuid())
	return "gui/" + uid, "user/" + uid
}

// domain is where this program loads the service: at the screen when somebody
// is signed in there, in the user's own domain otherwise. It is asked for and
// not found by trying one after the other, so that a refusal at the screen is
// reported as what it is, and not covered by what the other domain answers.
func (b *Background) domain() string {
	gui, user := domains()
	if _, e := Tool("/bin/launchctl", "print", gui); e == nil {
		return gui
	}
	return user
}

// loading is the service as launchd has it in one domain.
type loading struct{ domain, report string }

// loaded lists the domains launchd has the service in, the one at the screen
// first.
func (b *Background) loaded() (found []loading) {
	gui, user := domains()
	for _, d := range []string{gui, user} {
		if out, e := Tool("/bin/launchctl", "print", d+"/"+ServiceLabel); e == nil {
			found = append(found, loading{d, out})
		}
	}
	return found
}

// Disabled reports whether the person has switched the service off, in System
// Settings or with launchctl. What is switched off is not started at login
// and cannot be loaded. Newer systems list it as disabled or enabled, older
// ones as true or false.
func (b *Background) Disabled() bool {
	if b.System != "darwin" {
		return false
	}
	gui, user := domains()
	for _, d := range []string{gui, user} {
		out, e := Tool("/bin/launchctl", "print-disabled", d)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), `"`+ServiceLabel+`" => `); ok && (v == "disabled" || v == "true") {
				return true
			}
		}
	}
	return false
}

func field(report, key string) string {
	for _, line := range strings.Split(report, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), " = "); ok && k == key {
			return v
		}
	}
	return ""
}

// State reports whether the service is installed and running, and its pid.
func (b *Background) State() (installed, running bool, pid int) {
	if b.Machine() {
		return b.systemState()
	}
	switch b.System {
	case "darwin":
		installed = Exists(b.Plist())
		for _, l := range b.loaded() {
			installed = true
			if p, _ := strconv.Atoi(field(l.report, "pid")); !running && p > 0 && field(l.report, "state") == "running" {
				running, pid = true, p
			}
		}
	case "linux":
		installed = slices.ContainsFunc(b.Units(), Exists)
		out, _ := Tool("systemctl", "--user", "show", ServiceUnit, "--property=ActiveState,MainPID")
		for _, line := range strings.Split(out, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "MainPID="); ok {
				pid, _ = strconv.Atoi(v)
			}
			if strings.TrimSpace(line) == "ActiveState=active" {
				running = true
			}
		}
	}
	return installed, running, pid
}

// Logs says where what the service writes can be read: a file, or on Linux
// the command that shows it, as the journal keeps it there.
func (b *Background) Logs() string {
	if b.Machine() {
		return b.systemLogs()
	}
	if b.System == "linux" {
		return "journalctl --user -u " + ServiceUnit
	}
	return LogPathFor(b.Dir)
}

// WriteFile replaces a file in one step. What it writes is on the disk before
// it takes the place of what was there, so that a power cut leaves the old
// file or the new one and never an empty one. The copy it writes first has a
// name of its own, which nothing of the person's can have.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	dir, base := filepath.Dir(path), filepath.Base(path)
	f, e := os.CreateTemp(dir, "."+base+".whale-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	if _, e = f.Write(data); e == nil && Lasting() {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e == nil {
		e = os.Chmod(tmp, mode)
	}
	if e == nil {
		e = replace(tmp, path)
	}
	if e != nil {
		_ = os.Remove(tmp)
		return e
	}
	if Lasting() {
		syncDir(dir)
	}
	return nil
}

// Lasting reports whether what this program writes has to last through a
// power cut. It does, except inside a test: what a test writes is gone when
// the test is, and to make it last is to wait for the disk. A hub that starts
// on an empty SQLite database asks for that some hundred times, and the tests
// start a few hundred hubs. On a machine whose disk was busy with somebody
// else's work the tests took three times as long as they do, and one such
// wait lasted more than half a minute: they failed for that and nothing else.
func Lasting() bool { return !testing.Testing() }

// syncDir makes a rename in dir last through a power cut, where the system
// lets a directory be flushed.
func syncDir(dir string) {
	if d, e := os.Open(dir); e == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// How long the service manager is waited for. Tests shorten all of them.
var (
	// UnloadWait is how long a service gets to go once it was told to: longer
	// than the ExitTimeOut of its property list and the TimeoutStopSec of its
	// unit, after which the system ends it by force.
	UnloadWait = 20 * time.Second
	// StartWait is how long a service gets to be running once it was loaded.
	StartWait = 5 * time.Second
	// StartProof is how long it then has to stay the same process. A service
	// that ends at once is started again by the system every few seconds, and
	// looks alive at each of those moments.
	StartProof = 1500 * time.Millisecond
	// LoadRetry is the pause before the system is asked again to load a
	// service it has just refused.
	LoadRetry = 500 * time.Millisecond
)

// unload takes the service out of launchd, wherever it is loaded, and waits
// until it is gone, so that a following load does not collide with a service
// still shutting down. It reports a service that would not go.
func (b *Background) unload() error {
	found := b.loaded()
	if len(found) == 0 {
		return nil
	}
	said := map[string]string{}
	for _, l := range found {
		if out, e := Tool("/bin/launchctl", "bootout", l.domain+"/"+ServiceLabel); e != nil {
			said[l.domain] = out
		}
	}
	for end := time.Now().Add(UnloadWait); ; time.Sleep(100 * time.Millisecond) {
		if found = b.loaded(); len(found) == 0 {
			return nil
		}
		if !time.Now().Before(end) {
			break
		}
	}
	d := found[0].domain
	text := "后台服务没有停下来（" + d + "）"
	if said[d] != "" {
		text += "：" + Plain(said[d])
	}
	return errors.New(text + "\n可以手动执行：launchctl bootout " + d + "/" + ServiceLabel)
}

// started waits for the service to run and reports whether it is still the
// same process a moment later.
func (b *Background) started() bool {
	for end := time.Now().Add(StartWait); ; time.Sleep(100 * time.Millisecond) {
		if _, running, pid := b.State(); running {
			time.Sleep(StartProof)
			_, still, now := b.State()
			return still && now == pid
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}

// Ensure installs the service and starts it. A service that is already
// running the same program is left alone.
func (b *Background) Ensure() error {
	if b.Machine() {
		return b.systemEnsure()
	}
	switch b.System {
	case "darwin":
		const reopen = "\n如果你在“系统设置 → 通用 → 登录项与扩展”里关掉过 whale，请在那里重新打开，再运行 whale start"
		want := b.LaunchAgent()
		have, _ := os.ReadFile(b.Plist())
		target, off := b.domain(), b.Disabled()
		enable := func() (string, error) { return Tool("/bin/launchctl", "enable", target+"/"+ServiceLabel) }
		if _, running, _ := b.State(); running && string(have) == want {
			// Running, and switched off for the next login. The person asked for
			// the service by running up, so it is switched on again.
			if off {
				if out, e := enable(); e != nil {
					return errors.New("后台服务在运行，但开机自动启动是关闭的，没能重新打开：" + Plain(out) + reopen)
				}
			}
			return nil
		}
		if os.MkdirAll(filepath.Dir(b.Plist()), 0755) != nil || os.MkdirAll(filepath.Dir(LogPathFor(b.Dir)), 0700) != nil { //nolint:gosec // G301: ~/Library/LaunchAgents is the system's directory, which it makes with 0755 itself
			return errors.New("不能创建 ~/Library/LaunchAgents 或日志目录，请检查权限")
		}
		if e := b.unload(); e != nil {
			return e
		}
		if e := WriteFile(b.Plist(), []byte(want), 0644); e != nil {
			return errors.New("不能写入 " + b.Plist())
		}
		if off {
			_, _ = enable()
		}
		var out string
		var e error
		for attempt := 0; attempt < 3; attempt++ {
			if out, e = Tool("/bin/launchctl", "bootstrap", target, b.Plist()); e == nil {
				break
			}
			// What is switched off cannot be read on every system, and a refusal
			// may be just that. It is switched on in this one domain, once.
			if attempt == 0 && !off {
				_, _ = enable()
			}
			time.Sleep(LoadRetry)
		}
		if e != nil {
			return errors.New("系统没有接受后台服务（" + target + "）：" + Plain(out) + reopen)
		}
		if !b.started() {
			return errors.New("后台服务没有启动起来，或者启动后又退出了。请查看日志 " + LogPathFor(b.Dir) + "\n也请确认“系统设置 → 通用 → 登录项与扩展”里的 whale 是打开的")
		}
		return nil
	case "linux":
		want := b.SystemdUnit()
		if _, running, _ := b.State(); running {
			for _, u := range b.Units() {
				if have, e := os.ReadFile(u); e == nil {
					if string(have) == want {
						return nil
					}
					break
				}
			}
		}
		// Asked before anything is written: where this user has no systemd
		// session, no unit is left behind that nothing would ever read.
		if out, e := Tool("systemctl", "--user", "daemon-reload"); e != nil {
			return fmt.Errorf("%w：这里没有可用的 systemd 用户会话（%s）", ErrNoService, Plain(out))
		}
		// The first place is the one XDG_CONFIG_HOME names for this command.
		// systemd may have been started without it and look in the usual place
		// only: then the unit goes there.
		var failed error
		for _, path := range b.Units() {
			if failed = b.install(path, want); failed == nil {
				// A unit an earlier run left in the other place would only confuse.
				for _, other := range b.Units() {
					if other != path && os.Remove(other) == nil {
						_, _ = Tool("systemctl", "--user", "daemon-reload")
					}
				}
				break
			}
			if errors.Is(failed, ErrNoService) {
				return failed
			}
		}
		if failed != nil {
			return failed
		}
		if out, e := Tool("systemctl", "--user", "restart", ServiceUnit); e != nil {
			return errors.New("后台服务没有启动起来：" + Plain(out) + "\n查看日志：journalctl --user -u " + ServiceUnit)
		}
		if !b.started() {
			return errors.New("后台服务启动后没有保持运行。查看日志：journalctl --user -u " + ServiceUnit)
		}
		return nil
	}
	return ErrNoService
}

// install writes the unit to path and has systemd take note of it. When
// systemd does not, because this user has no session or because it does not
// read that place, everything is put back as it was: nothing half done stays.
func (b *Background) install(path, want string) error {
	had, e := os.ReadFile(path)
	old := e == nil
	var made []string // directories that were not there before, the innermost first
	for d := filepath.Dir(path); !Exists(d) && d != filepath.Dir(d); d = filepath.Dir(d) {
		made = append(made, d)
	}
	undo := func() {
		if old {
			_ = WriteFile(path, had, 0644)
		} else {
			_ = os.Remove(path)
		}
		for _, d := range made {
			_ = os.Remove(d)
		}
		_, _ = Tool("systemctl", "--user", "daemon-reload")
	}
	if os.MkdirAll(filepath.Dir(path), 0755) != nil || WriteFile(path, []byte(want), 0644) != nil { //nolint:gosec // G301: the directory systemd reads units from, made the way systemd and the distributions make it
		undo()
		return errors.New("不能写入 " + path)
	}
	if out, e := Tool("systemctl", "--user", "daemon-reload"); e != nil {
		undo()
		return fmt.Errorf("%w：这里没有可用的 systemd 用户会话（%s）", ErrNoService, Plain(out))
	}
	// A systemd that was started without this command's XDG_CONFIG_HOME reads
	// another place, and would go on running whatever unit it finds there.
	if out, e := Tool("systemctl", "--user", "show", ServiceUnit, "--property=FragmentPath"); e == nil {
		read, _ := strings.CutPrefix(strings.TrimSpace(out), "FragmentPath=")
		theirs, e1 := os.Stat(read)
		ours, e2 := os.Stat(path)
		if e1 != nil || e2 != nil || !os.SameFile(theirs, ours) {
			undo()
			if read == "" {
				return errors.New("后台服务没有登记成功：systemd 不读取 " + filepath.Dir(path) + " 里的单元文件")
			}
			return errors.New("后台服务没有登记成功：systemd 读取的是 " + Plain(read) + "，不是 " + path)
		}
	}
	if out, e := Tool("systemctl", "--user", "enable", ServiceUnit); e != nil {
		undo()
		return errors.New("后台服务没有登记成功：" + Plain(out))
	}
	return nil
}

// Remove stops the service and takes its registration away. It reports what
// it deleted, and a service that would not stop or a file that would not go.
// With last set the caller is the service itself: the service manager is told
// at the very end, because that ends this process.
func (b *Background) Remove(last bool) (gone []string, err error) {
	if b.Machine() {
		return b.systemRemove(last)
	}
	switch b.System {
	case "darwin":
		if !last {
			err = b.unload()
		}
		if e := os.Remove(b.Plist()); e == nil {
			gone = append(gone, b.Plist())
		} else if !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, errors.New("不能删除 "+b.Plist()+"，请手动删除"))
		}
		if last {
			// The domain this very process runs in comes last: leaving it ends
			// the process.
			found, self := b.loaded(), strconv.Itoa(os.Getpid())
			slices.SortStableFunc(found, func(x, y loading) int {
				switch mine, theirs := field(x.report, "pid") == self, field(y.report, "pid") == self; {
				case mine && !theirs:
					return 1
				case theirs && !mine:
					return -1
				}
				return 0
			})
			for _, l := range found {
				_, _ = Tool("/bin/launchctl", "bootout", l.domain+"/"+ServiceLabel)
			}
		}
	case "linux":
		held := slices.DeleteFunc(b.Units(), func(u string) bool { return !Exists(u) })
		if _, running, _ := b.State(); len(held) == 0 && !running {
			return nil, nil
		}
		if last {
			_, _ = Tool("systemctl", "--user", "disable", ServiceUnit)
		} else {
			_, _ = Tool("systemctl", "--user", "disable", "--now", ServiceUnit)
		}
		for _, u := range held {
			if e := os.Remove(u); e == nil {
				gone = append(gone, u)
			} else if !errors.Is(e, os.ErrNotExist) {
				err = errors.Join(err, errors.New("不能删除 "+u+"，请手动删除"))
			}
		}
		_, _ = Tool("systemctl", "--user", "daemon-reload")
		if last {
			_, _ = Tool("systemctl", "--user", "stop", "--no-block", ServiceUnit)
			break
		}
		// A unit whose file was already gone is not stopped by disabling it.
		if _, running, _ := b.State(); running {
			_, _ = Tool("systemctl", "--user", "stop", ServiceUnit)
		}
		for end := time.Now().Add(UnloadWait); ; time.Sleep(100 * time.Millisecond) {
			if _, running, _ := b.State(); !running {
				break
			}
			if !time.Now().Before(end) {
				err = errors.Join(err, errors.New("后台服务没有停下来。可以手动执行：systemctl --user stop "+ServiceUnit))
				break
			}
		}
	}
	return gone, err
}

// Lingering reports whether the Linux user's services keep running without a
// login session. Unknown counts as yes, so nothing is suggested needlessly.
func Lingering() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	out, e := Tool("loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	return e != nil || !strings.Contains(out, "Linger=no")
}

// Restart has the service manager end the service and start it again.
func (b *Background) Restart() error {
	switch b.System {
	case "linux-system", "windows-system":
		if installed, _, _ := b.State(); !installed {
			return b.Ensure()
		}
		if e := b.systemRestart(); e != nil {
			return e
		}
	case "darwin":
		found := b.loaded()
		if len(found) == 0 {
			return b.Ensure()
		}
		for _, l := range found {
			if out, e := Tool("/bin/launchctl", "kickstart", "-k", l.domain+"/"+ServiceLabel); e != nil {
				return errors.New("系统没有重新启动后台服务（" + l.domain + "）：" + Plain(out))
			}
		}
	case "linux":
		if installed, _, _ := b.State(); !installed {
			return b.Ensure()
		}
		if out, e := Tool("systemctl", "--user", "restart", ServiceUnit); e != nil {
			return errors.New("后台服务没有重新启动：" + Plain(out))
		}
	default:
		return ErrNoService
	}
	if !b.started() {
		return errors.New("后台服务重新启动后没有保持运行。查看日志：whale logs")
	}
	return nil
}
