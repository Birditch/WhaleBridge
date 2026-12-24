//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The machine's service on Linux is a systemd unit that the deb and rpm
// packages install. It runs as the account whalebridge, which the packages
// create and which can do nothing else, with its state in /var/lib/whalebridge.
// This program neither writes that unit nor removes it: it switches it on
// when somebody signs the machine in, and off when asked to.

const (
	serviceAccount = "whalebridge"
	systemState    = "/var/lib/whalebridge"
)

// unitPlaces are where a package, or an administrator, puts the unit.
var unitPlaces = []string{"/usr/lib/systemd/system/" + serviceUnit, "/lib/systemd/system/" + serviceUnit, "/etc/systemd/system/" + serviceUnit}

func packagedUnit() bool { return slices.ContainsFunc(unitPlaces, exists) }

func machineWide() bool { return os.Geteuid() == 0 && packagedUnit() }

func systemHome() string { return systemState }

// enterSystem lets the service's own account and an administrator through,
// and has the administrator act as that account from here on.
func enterSystem(daemon bool) error {
	if !packagedUnit() {
		return errors.New("这台机器上没有系统级的后台服务（" + serviceUnit + "）：它由 deb 或 rpm 包提供。\n请用安装包安装，或者去掉 --system，使用当前用户自己的后台服务")
	}
	account, e := user.Lookup(serviceAccount)
	if e != nil {
		return errors.New("系统里没有 " + serviceAccount + " 账户，它应当由安装包创建。请重新安装 whalebridge 的 deb 或 rpm 包")
	}
	uid, e1 := strconv.Atoi(account.Uid)
	gid, e2 := strconv.Atoi(account.Gid)
	if e1 != nil || e2 != nil || uid == 0 {
		return errors.New("系统里的 " + serviceAccount + " 账户不对（它不应当是 root）。请重新安装 whalebridge 的 deb 或 rpm 包")
	}
	switch euid := os.Geteuid(); {
	case euid == uid:
		return nil
	case euid != 0:
		return &deniedError{"系统级的后台服务由管理员管理，请在命令前加 sudo。\n要用当前用户自己的后台服务，请写 whale --user …"}
	case daemon:
		return errors.New("后台服务不以 root 运行：systemd 用 " + serviceAccount + " 账户启动它（sudo systemctl start " + serviceUnit + "）。\n要在前台调试，请用：sudo -u " + serviceAccount + " whale --system daemon")
	}
	return stepDown(uid, gid)
}

// stepDown has a command that an administrator runs for the machine's service
// act as the service's own account: what it writes then belongs to the
// service, and it opens nothing the service could not. Only the effective
// identity changes. The real one stays, so that the one thing administrator
// rights are needed for, telling systemd, can still be done: see elevate.
func stepDown(uid, gid int) error {
	dir, e := stateDir()
	if e != nil {
		return e
	}
	// systemd makes the place when the service first starts. A machine that is
	// being signed in has not started it yet.
	if os.MkdirAll(dir, 0700) != nil || os.Chown(dir, uid, gid) != nil || os.Chmod(dir, 0700) != nil { //nolint:gosec // G302: a directory, which its owner has to be able to enter
		return errors.New("不能准备状态目录 " + dir)
	}
	if e = syscall.Setegid(gid); e == nil {
		e = syscall.Seteuid(uid)
	}
	if e != nil {
		return errors.New("不能切换到 " + serviceAccount + " 账户：" + e.Error())
	}
	elevate = func(cmd *exec.Cmd) {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 0, Gid: 0, NoSetGroups: true}}
	}
	return nil
}

// unitShow asks systemd about the unit.
func unitShow() (enabled, running bool, pid int) {
	out, _ := tool("systemctl", "show", serviceUnit, "--property=ActiveState,MainPID,UnitFileState")
	for _, line := range strings.Split(out, "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(line), "="); k {
		case "MainPID":
			pid, _ = strconv.Atoi(v)
		case "ActiveState":
			running = v == "active"
		case "UnitFileState":
			enabled = v == "enabled" || v == "enabled-runtime"
		}
	}
	return enabled, running, pid
}

// systemState reports the service as installed when it is switched on for
// the next start of the machine: the unit itself is the package's and always
// there.
func (b *background) systemState() (installed, running bool, pid int) {
	if !packagedUnit() {
		return false, false, 0
	}
	return unitShow()
}

func (b *background) systemEnsure() error {
	const logs = "查看日志：sudo journalctl -u " + serviceUnit
	enabled, running, _ := unitShow()
	if !enabled {
		if out, e := tool("systemctl", "enable", serviceUnit); e != nil {
			return errors.New("没能把后台服务设为开机启动：" + plain(out))
		}
	}
	if running {
		return nil
	}
	if out, e := tool("systemctl", "restart", serviceUnit); e != nil {
		return errors.New("后台服务没有启动起来：" + plain(out) + "\n" + logs)
	}
	if !b.started() {
		return errors.New("后台服务启动后没有保持运行。" + logs)
	}
	return nil
}

// systemRemove switches the service off. Asked by the service itself there
// is nothing to do: it ends with the status that keeps systemd from starting
// it again, and the account it runs as could not tell systemd anything.
func (b *background) systemRemove(last bool) ([]string, error) {
	if last || !packagedUnit() {
		return nil, nil
	}
	if enabled, running, _ := unitShow(); !enabled && !running {
		return nil, nil
	}
	if out, e := tool("systemctl", "disable", "--now", serviceUnit); e != nil {
		return nil, errors.New("后台服务没有停下来：" + plain(out) + "\n可以手动执行：sudo systemctl disable --now " + serviceUnit)
	}
	for end := time.Now().Add(unloadWait); ; time.Sleep(100 * time.Millisecond) {
		if _, running, _ := unitShow(); !running {
			return nil, nil
		}
		if !time.Now().Before(end) {
			return nil, errors.New("后台服务没有停下来。可以手动执行：sudo systemctl stop " + serviceUnit)
		}
	}
}

func (b *background) systemRestart() error {
	if out, e := tool("systemctl", "restart", serviceUnit); e != nil {
		return errors.New("后台服务没有重新启动：" + plain(out))
	}
	return nil
}

func (b *background) systemLogs() string { return "sudo journalctl -u " + serviceUnit }

// underManager runs the service the way this system's service manager wants
// it run. systemd wants nothing special.
func underManager(ctx context.Context, run func(context.Context) error) error { return run(ctx) }
