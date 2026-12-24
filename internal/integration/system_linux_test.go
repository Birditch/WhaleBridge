//go:build linux

package integration

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
)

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
		platform.Elevate = nil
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
