//go:build linux

package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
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
	ServiceAccount = "whalebridge"
	systemState    = "/var/lib/whalebridge"
)

// UnitPlaces are where a package, or an administrator, puts the unit. Tests
// replace them.
var UnitPlaces = []string{"/usr/lib/systemd/system/" + ServiceUnit, "/lib/systemd/system/" + ServiceUnit, "/etc/systemd/system/" + ServiceUnit}

func packagedUnit() bool { return slices.ContainsFunc(UnitPlaces, Exists) }

func machineWide() bool { return os.Geteuid() == 0 && packagedUnit() }

// machineService reports whether the machine has a service of its own: the
// package that brings it is installed, whether or not anybody has signed the
// machine in yet.
func machineService() bool { return packagedUnit() }

const (
	asAdministrator = "在命令前加 sudo，例如 sudo whale status"
	sudoPrefix      = "sudo "
)

// mkState makes the state directory itself, its parent being there.
func mkState(dir string) error { return os.Mkdir(dir, 0700) }

func SystemHome() string { return systemState }

// enterSystem lets the service's own account and an administrator through,
// and has the administrator act as that account from here on.
func enterSystem(daemon bool) error {
	if !packagedUnit() {
		return errors.New("这台机器上没有系统级的后台服务（" + ServiceUnit + "）：它由 deb 或 rpm 包提供。\n请用安装包安装，或者去掉 --system，使用当前用户自己的后台服务")
	}
	account, e := user.Lookup(ServiceAccount)
	if e != nil {
		return errors.New("系统里没有 " + ServiceAccount + " 账户，它应当由安装包创建。请重新安装 whalebridge 的 deb 或 rpm 包")
	}
	uid, e1 := strconv.Atoi(account.Uid)
	gid, e2 := strconv.Atoi(account.Gid)
	if e1 != nil || e2 != nil || uid == 0 {
		return errors.New("系统里的 " + ServiceAccount + " 账户不对（它不应当是 root）。请重新安装 whalebridge 的 deb 或 rpm 包")
	}
	switch euid := os.Geteuid(); {
	case euid == uid:
		return nil
	case euid != 0:
		return &DeniedError{"系统级的后台服务由管理员管理，请在命令前加 sudo。\n要用当前用户自己的后台服务，请写 whale --user …"}
	case daemon:
		return errors.New("后台服务不以 root 运行：systemd 用 " + ServiceAccount + " 账户启动它（sudo systemctl start " + ServiceUnit + "）。\n要在前台调试，请用：sudo -u " + ServiceAccount + " whale --system daemon")
	}
	return StepDown(uid, gid)
}

// StepDown has a command that an administrator runs for the machine's service
// act as the service's own account: what it writes then belongs to the
// service, and it opens nothing the service could not. Only the effective
// identity changes. The real one stays, so that the one thing administrator
// rights are needed for, telling systemd, can still be done: see elevate.
func StepDown(uid, gid int) error {
	dir, e := StateDir()
	if e != nil {
		return e
	}
	if st, e := os.Lstat(dir); e == nil && st.Mode()&os.ModeSymlink != 0 {
		return errors.New("状态目录不能是符号链接：" + dir)
	}
	// systemd makes the place when the service first starts. A machine that is
	// being signed in has not started it yet.
	if os.MkdirAll(dir, 0700) != nil || os.Chown(dir, uid, gid) != nil || os.Chmod(dir, 0700) != nil { //nolint:gosec // G302: a directory, which its owner has to be able to enter
		return errors.New("不能准备状态目录 " + dir)
	}
	prepared = dir
	if e = syscall.Setegid(gid); e == nil {
		e = syscall.Seteuid(uid)
	}
	if e != nil {
		return errors.New("不能切换到 " + ServiceAccount + " 账户：" + e.Error())
	}
	Elevate = func(cmd *exec.Cmd) {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 0, Gid: 0, NoSetGroups: true}}
	}
	// A child cannot shed the real and saved identity this command kept:
	// giving those up takes the rights it no longer acts with, and the kernel
	// refuses. So a program that is to have none of them is started by
	// setpriv, which gets those rights back the way a tool of the system does
	// and gives up every one of them, the extra groups too, before it starts
	// the program. Where there is no setpriv, the program runs as this command
	// does, as it did up to 0.5.
	DropPrivilege = nil
	if tool := SystemBin("setpriv"); filepath.IsAbs(tool) {
		DropPrivilege = func(cmd *exec.Cmd) {
			cmd.Args = append([]string{tool, "--reuid", strconv.Itoa(uid), "--regid", strconv.Itoa(gid), "--clear-groups", "--", cmd.Path}, cmd.Args[1:]...)
			cmd.Path = tool
			Elevate(cmd)
		}
	}
	return nil
}

// prepared is the state directory StepDown made ready for this command.
var prepared string

// DropState takes the machine's state directory away again, for a machine
// that is being uninstalled and once nothing is left in it. The account the
// command acts as cannot: nothing in /var/lib is its to remove. So this takes
// the rights the directory was made with, for a tool that removes a directory
// only when it is empty.
func DropState() {
	if prepared == "" || Elevate == nil {
		return
	}
	_, _ = Tool("rmdir", prepared)
}

// unitShow asks systemd about the unit.
func unitShow() (enabled, running bool, pid int) {
	out, _ := Tool("systemctl", "show", ServiceUnit, "--property=ActiveState,MainPID,UnitFileState")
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
func (b *Background) systemState() (installed, running bool, pid int) {
	if !packagedUnit() {
		return false, false, 0
	}
	return unitShow()
}

func (b *Background) systemEnsure() error {
	const logs = "查看日志：sudo journalctl -u " + ServiceUnit
	enabled, running, _ := unitShow()
	if !enabled {
		if out, e := Tool("systemctl", "enable", ServiceUnit); e != nil {
			return errors.New("没能把后台服务设为开机启动：" + Plain(out))
		}
	}
	if running {
		return nil
	}
	if out, e := Tool("systemctl", "restart", ServiceUnit); e != nil {
		return errors.New("后台服务没有启动起来：" + Plain(out) + "\n" + logs)
	}
	if !b.started() {
		return errors.New("后台服务启动后没有保持运行。" + logs)
	}
	return nil
}

// systemRemove switches the service off. Asked by the service itself there
// is nothing to do: it ends with the status that keeps systemd from starting
// it again, and the account it runs as could not tell systemd anything.
func (b *Background) systemRemove(last bool) ([]string, error) {
	if last || !packagedUnit() {
		return nil, nil
	}
	if enabled, running, _ := unitShow(); !enabled && !running {
		return nil, nil
	}
	if out, e := Tool("systemctl", "disable", "--now", ServiceUnit); e != nil {
		return nil, errors.New("后台服务没有停下来：" + Plain(out) + "\n可以手动执行：sudo systemctl disable --now " + ServiceUnit)
	}
	for end := time.Now().Add(UnloadWait); ; time.Sleep(100 * time.Millisecond) {
		if _, running, _ := unitShow(); !running {
			return nil, nil
		}
		if !time.Now().Before(end) {
			return nil, errors.New("后台服务没有停下来。可以手动执行：sudo systemctl stop " + ServiceUnit)
		}
	}
}

func (b *Background) systemRestart() error {
	if out, e := Tool("systemctl", "restart", ServiceUnit); e != nil {
		return errors.New("后台服务没有重新启动：" + Plain(out))
	}
	return nil
}

func (b *Background) systemLogs() string { return "sudo journalctl -u " + ServiceUnit }

// UnderManager runs the service the way this system's service manager wants
// it run. systemd wants nothing special.
func UnderManager(ctx context.Context, run func(context.Context) error) error { return run(ctx) }
