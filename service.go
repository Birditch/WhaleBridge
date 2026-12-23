package main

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
	"time"
)

// The background service keeps this computer connected: a LaunchAgent on
// macOS, a systemd user unit on Linux. It belongs to the signed-in user, so
// nothing here needs administrator rights and nothing is written outside the
// user's own directories. On macOS that is also what makes it appear under
// System Settings → General → Login Items & Extensions.

const (
	serviceLabel = "net.birditch.whalebridge"
	serviceUnit  = "whalebridge.service"
)

// tool runs a system command and returns what it printed. Tests replace it.
var tool = func(name string, args ...string) (string, error) {
	out, e := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), e
}

// executable is the path of the running program. Tests replace it.
var executable = os.Executable

var errNoService = errors.New("这个系统上还不能自动安装后台服务")

type background struct {
	exe  string // the program the service starts
	home string
	dir  string            // the state directory of the computer it runs
	env  map[string]string // passed on to the service
}

// program is the path a service should start, and whether Homebrew manages
// it. A Homebrew installation is referred to through its opt link, which
// survives an upgrade and disappears only when the formula is uninstalled.
func program() (path string, brewed bool, err error) {
	exe, e := executable()
	if e != nil {
		return "", false, errors.New("找不到本程序的路径")
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	if prefix, rest, cellar := strings.Cut(exe, "/Cellar/"); cellar {
		formula, _, _ := strings.Cut(rest, "/")
		link := filepath.Join(prefix, "opt", formula, "bin", filepath.Base(exe))
		if target, e := filepath.EvalSymlinks(link); e == nil && target == exe {
			return link, true, nil
		}
		return exe, true, nil
	}
	return exe, false, nil
}

func newBackground() (*background, error) {
	exe, _, e := program()
	if e != nil {
		return nil, e
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, errors.New("找不到用户主目录")
	}
	dir, e := stateDir()
	if e != nil {
		return nil, e
	}
	// The service is always told where its state is. Left to work it out, it
	// might arrive somewhere else than the command that installed it: a
	// service manager does not pass on XDG_DATA_HOME or WHALE_HOME.
	return &background{exe: exe, home: home, dir: dir, env: map[string]string{"WHALE_HOME": dir}}, nil
}

func (b *background) plist() string {
	return filepath.Join(b.home, "Library", "LaunchAgents", serviceLabel+".plist")
}

// units are the places a unit of this user is looked for by systemd, the one
// this program writes to first.
func (b *background) units() []string {
	list := []string{filepath.Join(b.home, ".config", "systemd", "user", serviceUnit)}
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) && filepath.Clean(d) != filepath.Join(b.home, ".config") {
		list = slices.Insert(list, 0, filepath.Join(d, "systemd", "user", serviceUnit))
	}
	return list
}

func (b *background) unit() string { return b.units()[0] }

func escape(s string) string {
	var out bytes.Buffer
	xml.EscapeText(&out, []byte(s))
	return out.String()
}

// launchAgent is the property list of the macOS service. It starts at login
// and is restarted whenever it exits. Interactive keeps the system from
// throttling its timers and network the way it does for background jobs: the
// process forwards terminal traffic a person is waiting for.
func (b *background) launchAgent() string {
	env := ""
	if len(b.env) > 0 {
		env = "  <key>EnvironmentVariables</key>\n  <dict>\n"
		for _, k := range sortedKeys(b.env) {
			env += "    <key>" + escape(k) + "</key><string>" + escape(b.env[k]) + "</string>\n"
		}
		env += "  </dict>\n"
	}
	log := escape(logPathFor(b.dir))
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + serviceLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + escape(b.exe) + `</string>
    <string>daemon</string>
  </array>
` + env + `  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>5</integer>
  <key>ProcessType</key><string>Interactive</string>
  <key>ExitTimeOut</key><integer>15</integer>
  <key>StandardOutPath</key><string>` + log + `</string>
  <key>StandardErrorPath</key><string>` + log + `</string>
</dict>
</plist>
`
}

// systemdUnit is the Linux counterpart. Paths are quoted the way systemd
// expects.
func (b *background) systemdUnit() string {
	q := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
	}
	env := ""
	for _, k := range sortedKeys(b.env) {
		env += "Environment=" + q(k+"="+b.env[k]) + "\n"
	}
	return `[Unit]
Description=WhaleBridge

[Service]
ExecStart=` + q(b.exe) + ` daemon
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

// domains lists where a LaunchAgent of this user can live: the login session
// with a screen, then the plain per-user domain for a machine reached only
// over SSH.
func domains() []string {
	uid := strconv.Itoa(os.Getuid())
	return []string{"gui/" + uid, "user/" + uid}
}

// loaded finds the domain the service is registered in and what launchd says
// about it.
func (b *background) loaded() (domain, report string) {
	for _, d := range domains() {
		if out, e := tool("/bin/launchctl", "print", d+"/"+serviceLabel); e == nil {
			return d, out
		}
	}
	return "", ""
}

func field(report, key string) string {
	for _, line := range strings.Split(report, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), " = "); ok && k == key {
			return v
		}
	}
	return ""
}

// state reports whether the service is installed and running, and its pid.
func (b *background) state() (installed, running bool, pid int) {
	switch runtime.GOOS {
	case "darwin":
		_, report := b.loaded()
		if _, e := os.Stat(b.plist()); e == nil || report != "" {
			installed = true
		}
		pid, _ = strconv.Atoi(field(report, "pid"))
		running = field(report, "state") == "running" && pid > 0
	case "linux":
		installed = slices.ContainsFunc(b.units(), exists)
		out, _ := tool("systemctl", "--user", "show", serviceUnit, "--property=ActiveState,MainPID")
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

// writeFile replaces a file in one step. What it writes is on the disk before
// it takes the place of what was there, so that a power cut leaves the old
// file or the new one and never an empty one. The copy it writes first has a
// name of its own, which nothing of the person's can have.
func writeFile(path string, data []byte, mode os.FileMode) error {
	dir, base := filepath.Dir(path), filepath.Base(path)
	f, e := os.CreateTemp(dir, "."+base+".whale-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e == nil {
		e = os.Chmod(tmp, mode)
	}
	if e == nil {
		e = os.Rename(tmp, path)
	}
	if e != nil {
		os.Remove(tmp)
		return e
	}
	syncDir(dir)
	return nil
}

// syncDir makes a rename in dir last through a power cut, where the system
// lets a directory be flushed.
func syncDir(dir string) {
	if d, e := os.Open(dir); e == nil {
		d.Sync()
		d.Close()
	}
}

// unload takes the service out of launchd and waits until it is gone, so a
// following load does not collide with the one still shutting down.
func (b *background) unload() {
	d, _ := b.loaded()
	if d == "" {
		return
	}
	tool("/bin/launchctl", "bootout", d+"/"+serviceLabel)
	for i := 0; i < 100; i++ {
		if d, _ = b.loaded(); d == "" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ensure installs the service and starts it. A service that is already
// running the same program is left alone.
func (b *background) ensure() error {
	switch runtime.GOOS {
	case "darwin":
		want := b.launchAgent()
		have, _ := os.ReadFile(b.plist())
		if _, running, _ := b.state(); running && string(have) == want {
			return nil
		}
		if os.MkdirAll(filepath.Dir(b.plist()), 0755) != nil || os.MkdirAll(filepath.Dir(logPathFor(b.dir)), 0700) != nil {
			return errors.New("不能创建 ~/Library/LaunchAgents 或日志目录，请检查权限")
		}
		b.unload()
		if e := writeFile(b.plist(), []byte(want), 0644); e != nil {
			return errors.New("不能写入 " + b.plist())
		}
		var out string
		var e error
		for attempt := 0; attempt < 3; attempt++ {
			for _, d := range domains() {
				// Someone who once switched the item off in System Settings gets it back.
				tool("/bin/launchctl", "enable", d+"/"+serviceLabel)
				if out, e = tool("/bin/launchctl", "bootstrap", d, b.plist()); e == nil {
					break
				}
			}
			if e == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if e != nil {
			return errors.New("系统没有接受后台服务：" + plain(out) + "\n如果你在“系统设置 → 通用 → 登录项与扩展”里关掉过 whale，请重新打开它")
		}
		for i := 0; i < 50; i++ {
			if _, running, _ := b.state(); running {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("后台服务没有启动起来，请查看日志 " + logPathFor(b.dir) + "\n也请确认“系统设置 → 通用 → 登录项与扩展”里的 whale 是打开的")
	case "linux":
		want := b.systemdUnit()
		have, _ := os.ReadFile(b.unit())
		if _, running, _ := b.state(); running && string(have) == want {
			return nil
		}
		if os.MkdirAll(filepath.Dir(b.unit()), 0755) != nil || writeFile(b.unit(), []byte(want), 0644) != nil {
			return errors.New("不能写入 " + b.unit())
		}
		if out, e := tool("systemctl", "--user", "daemon-reload"); e != nil {
			return fmt.Errorf("%w：这里没有可用的 systemd 用户会话（%s）", errNoService, plain(out))
		}
		if out, e := tool("systemctl", "--user", "enable", serviceUnit); e != nil {
			return errors.New("后台服务没有登记成功：" + plain(out))
		}
		if out, e := tool("systemctl", "--user", "restart", serviceUnit); e != nil {
			return errors.New("后台服务没有启动起来：" + plain(out) + "\n查看日志：journalctl --user -u " + serviceUnit)
		}
		return nil
	}
	return errNoService
}

// remove stops the service and takes its registration away. It reports what
// it deleted. With last set the caller is the service itself: launchd is told
// at the very end, because that ends this process.
func (b *background) remove(last bool) (gone []string, err error) {
	switch runtime.GOOS {
	case "darwin":
		if !last {
			b.unload()
		}
		if e := os.Remove(b.plist()); e == nil {
			gone = append(gone, b.plist())
		} else if !errors.Is(e, os.ErrNotExist) {
			err = errors.New("不能删除 " + b.plist())
		}
		if last {
			if d, _ := b.loaded(); d != "" {
				tool("/bin/launchctl", "bootout", d+"/"+serviceLabel)
			}
		}
	case "linux":
		if _, e := os.Stat(b.unit()); e == nil {
			if last {
				tool("systemctl", "--user", "disable", serviceUnit)
			} else {
				tool("systemctl", "--user", "disable", "--now", serviceUnit)
			}
			if e := os.Remove(b.unit()); e == nil {
				gone = append(gone, b.unit())
			} else {
				err = errors.New("不能删除 " + b.unit())
			}
			tool("systemctl", "--user", "daemon-reload")
			if last {
				tool("systemctl", "--user", "stop", "--no-block", serviceUnit)
			}
		}
	}
	return gone, err
}

// lingering reports whether the Linux user's services keep running without a
// login session. Unknown counts as yes, so nothing is suggested needlessly.
func lingering() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	out, e := tool("loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	return e != nil || !strings.Contains(out, "Linger=no")
}
