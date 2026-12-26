//go:build linux

package integration

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
)

// Whose service a command is about, where nobody said, is read from the
// rights it came with: an administrator's is about the machine's. That is
// settled before those rights are given up. Asked again afterwards the answer
// would be the other one, and "sudo whale status" would report on a service of
// the account it had just become, which has none.
func TestUnsaidScopeOutlastsTheStepDown(t *testing.T) {
	if _, e := user.Lookup(platform.ServiceAccount); os.Geteuid() != 0 || e != nil {
		t.Skip("需要以 root 运行，并且系统里有 " + platform.ServiceAccount + " 账户（在容器里跑）")
	}
	root := t.TempDir()
	must(t, os.Chmod(root, 0755))
	must(t, os.Chmod(filepath.Dir(root), 0755))
	unit := filepath.Join(root, "whalebridge.service")
	must(t, os.WriteFile(unit, []byte("[Unit]\n"), 0644))
	places := platform.UnitPlaces
	platform.UnitPlaces = []string{unit}
	scoped(t, "")
	t.Setenv("WHALE_SCOPE", "")
	t.Setenv("WHALE_HOME", filepath.Join(root, "state"))
	t.Cleanup(func() {
		platform.UnitPlaces, platform.Elevate, platform.DropPrivilege = places, nil, nil
		_ = syscall.Seteuid(0)
		_ = syscall.Setegid(0)
	})
	if !platform.SystemScope() || platform.MachineNote() != "" {
		t.Fatal("管理员在装了系统级服务的机器上，没有写明时说的应当是系统级的")
	}
	must(t, platform.EnterScope(false))
	if os.Geteuid() == 0 {
		t.Fatal("命令应当已经换成服务账户")
	}
	b, e := platform.NewBackground()
	must(t, e)
	if !platform.SystemScope() || !b.Machine() || platform.MachineNote() != "" {
		t.Fatalf("换成服务账户之后，这条命令说的仍然应当是系统级的服务：%v %q", b.Machine(), platform.MachineNote())
	}
	if got := platform.Administrator("whale status"); got != "sudo whale status" {
		t.Fatalf("系统级的命令应当写成带 sudo 的：%q", got)
	}
	// Somebody without those rights means their own, and is told of the other.
	platform.ScopeAsked = ""
	if platform.SystemScope() || !strings.Contains(platform.MachineNote(), "sudo") {
		t.Fatalf("没有管理员权限时说的是自己的那一份，并且应当得到提示：%q", platform.MachineNote())
	}
}

// An administrator's command for the machine's service acts as the service's
// account: what it writes is the service's, and it gets its rights back only
// for the tool that tells systemd.
func TestAdministratorActsAsTheService(t *testing.T) {
	account, e := user.Lookup(platform.ServiceAccount)
	if os.Geteuid() != 0 || e != nil {
		t.Skip("需要以 root 运行，并且系统里有 " + platform.ServiceAccount + " 账户（在容器里跑）")
	}
	uid, _ := strconv.Atoi(account.Uid)
	gid, _ := strconv.Atoi(account.Gid)
	// The service's account has to get to the place, as it does to /var/lib.
	root := t.TempDir()
	must(t, os.Chmod(root, 0755))
	must(t, os.Chmod(filepath.Dir(root), 0755))
	dir := filepath.Join(root, "state")
	t.Setenv("WHALE_HOME", dir)
	t.Cleanup(func() {
		platform.Elevate, platform.DropPrivilege = nil, nil
		_ = syscall.Seteuid(0)
		_ = syscall.Setegid(0)
	})
	must(t, platform.StepDown(uid, gid))
	if os.Geteuid() != uid || os.Getegid() != gid || os.Getuid() != 0 {
		t.Fatalf("应当只换掉有效身份：euid=%d egid=%d uid=%d", os.Geteuid(), os.Getegid(), os.Getuid())
	}
	owner := func(path string) (int, os.FileMode) {
		st, e := os.Stat(path)
		must(t, e)
		return int(st.Sys().(*syscall.Stat_t).Uid), st.Mode().Perm()
	}
	if who, mode := owner(dir); who != uid || mode != 0700 {
		t.Fatalf("状态目录应当是服务账户的、只有它能进：%d %o", who, mode)
	}
	must(t, platform.WriteFile(filepath.Join(dir, "whale.yaml"), []byte("schema: 2\n"), 0600))
	release, ok, e := platform.Hold(filepath.Join(dir, "state.lock"))
	if e != nil || !ok {
		t.Fatalf("拿不到锁：%v", e)
	}
	release()
	for _, name := range []string{"whale.yaml", "state.lock"} {
		if who, _ := owner(filepath.Join(dir, name)); who != uid {
			t.Fatalf("%s 应当属于服务账户，实际属于 %d", name, who)
		}
	}
	// It cannot write where only an administrator can.
	if e := os.WriteFile("/etc/whale-should-not-be-here", []byte("x"), 0600); e == nil {
		_ = syscall.Seteuid(0)
		os.Remove("/etc/whale-should-not-be-here")
		t.Fatal("降下来之后还能写 /etc")
	}
	// A tool of the system runs with the rights the command was started with,
	// anything else as the service's account.
	if out, e := platform.Tool("id", "-u"); e != nil || out != "0" {
		t.Fatalf("系统工具应当以管理员身份运行：%q %v", out, e)
	}
	out, e := exec.Command("id", "-u").Output()
	if e != nil || strings.TrimSpace(string(out)) != account.Uid {
		t.Fatalf("其余的命令应当以服务账户运行：%q %v", out, e)
	}
	// A program that is only being tried out, a new version before it is put
	// in place, gets nothing of the administrator: not the real identity this
	// command kept, which it could take back, and none of its groups.
	if platform.DropPrivilege == nil {
		t.Skip("这台机器上没有 setpriv，试运行的程序和命令本身一个身份")
	}
	tried := exec.Command("/bin/cat", "/proc/self/status")
	platform.DropPrivilege(tried)
	out, e = tried.Output()
	must(t, e)
	four := func(id string) string { return id + "\t" + id + "\t" + id + "\t" + id + "\n" }
	if status := string(out); !strings.Contains(status, "Uid:\t"+four(account.Uid)) || !strings.Contains(status, "Gid:\t"+four(account.Gid)) ||
		!regexp.MustCompile(`(?m)^Groups:\s*$`).MatchString(status) {
		t.Fatalf("试运行的程序应当只有服务账户的身份，没有附加组：\n%s", status)
	}

	// Uninstalling empties the directory. The account cannot take the
	// directory itself out of a place that is not its own, as it cannot out of
	// /var/lib: that is done with the rights it was made with, and only once
	// nothing is left in it.
	platform.DropState()
	if !platform.Exists(filepath.Join(dir, "whale.yaml")) {
		t.Fatal("里面还有文件的状态目录不应被删除")
	}
	if gone, left := agent.ClearState(dir); !gone || len(left) != 0 || !platform.Exists(dir) {
		t.Fatalf("服务账户应当清空目录，却删不掉目录本身：%v %v", gone, left)
	}
	platform.DropState()
	if platform.Exists(dir) {
		t.Fatal("清空之后状态目录应当一并删除")
	}
	if !platform.Exists(root) {
		t.Fatal("上级目录不应被动到")
	}
}
