package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
)

// scoped sets what --system or --user would have said, for one test.
func scoped(t *testing.T, scope string) {
	t.Helper()
	was := platform.ScopeAsked
	platform.ScopeAsked = scope
	t.Cleanup(func() { platform.ScopeAsked = was })
}

// Whose service a command is about is said in front of the command or by the
// environment, and what is said on the command line counts first.
func TestScopeIsSaidInFront(t *testing.T) {
	scoped(t, "")
	if rest := platform.TakeScope([]string{"--system", "status", "--json"}); platform.ScopeAsked != "system" || len(rest) != 2 || rest[0] != "status" {
		t.Fatalf("--system 没有被读出来：%q %v", platform.ScopeAsked, rest)
	}
	if !platform.SystemScope() {
		t.Fatal("写了 --system 应当是系统级")
	}
	t.Setenv("WHALE_SCOPE", "system")
	if rest := platform.TakeScope([]string{"--user", "status"}); platform.ScopeAsked != "user" || len(rest) != 1 || platform.SystemScope() {
		t.Fatalf("命令行写的 --user 应当盖过环境变量：%q %v", platform.ScopeAsked, rest)
	}
	platform.ScopeAsked = ""
	if !platform.SystemScope() {
		t.Fatal("WHALE_SCOPE=system 应当是系统级")
	}
	// Behind the command it belongs to the command, which does not know it.
	if rest := platform.TakeScope([]string{"status", "--system"}); platform.ScopeAsked != "" || len(rest) != 2 {
		t.Fatalf("命令后面的 --system 不应当被拿走：%q %v", platform.ScopeAsked, rest)
	}
	t.Setenv("WHALE_SCOPE", "everywhere")
	var use *exit.UsageError
	if e := platform.EnterScope(false); !errors.As(e, &use) {
		t.Fatalf("WHALE_SCOPE 写错应当是用法错误：%v", e)
	}
	t.Setenv("WHALE_SCOPE", "user")
	if e := platform.EnterScope(false); e != nil || platform.SystemScope() {
		t.Fatalf("WHALE_SCOPE=user 应当就是当前用户的：%v", e)
	}
	if got := cli.ExitStatus(&platform.DeniedError{Text: "不行"}); got != exit.Denied {
		t.Fatalf("没有权限应当以 %d 结束：%d", exit.Denied, got)
	}
}

// The machine's service keeps its state in one place for the machine, unless
// somebody says where.
func TestStateOfTheMachine(t *testing.T) {
	scoped(t, "system")
	t.Setenv("WHALE_HOME", "")
	dir, e := platform.StateDir()
	must(t, e)
	switch runtime.GOOS {
	case "linux":
		if dir != "/var/lib/whalebridge" {
			t.Fatalf("系统级的状态目录是 %s", dir)
		}
	case "windows":
		if filepath.Base(dir) != "WhaleBridge" || filepath.Base(filepath.Dir(dir)) == "Local" {
			t.Fatalf("系统级的状态目录是 %s", dir)
		}
	default:
		// No such service here, and saying so is a mistake in the command.
		var use *exit.UsageError
		if e := platform.EnterScope(false); !errors.As(e, &use) {
			t.Fatalf("这个系统没有系统级的服务，应当是用法错误：%v", e)
		}
	}
	t.Setenv("WHALE_HOME", t.TempDir())
	if dir, _ = platform.StateDir(); dir != os.Getenv("WHALE_HOME") {
		t.Fatalf("WHALE_HOME 应当优先：%s", dir)
	}
}

// A program a package manager installed says so through one word its package
// left beside it, and nothing else is taken for that word.
func TestPackagedProgramIsKnown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上这个标记在程序旁边，路径不同")
	}
	root := t.TempDir()
	exe := filepath.Join(root, "usr", "bin", "whale")
	mark := filepath.Join(root, "usr", "lib", "whalebridge", "managed")
	must(t, os.MkdirAll(filepath.Dir(exe), 0755))
	must(t, os.MkdirAll(filepath.Dir(mark), 0755))
	must(t, os.WriteFile(exe, []byte("x"), 0755))
	if got := platform.PackagerOf(exe); got != "" {
		t.Fatalf("没有标记不应当算是包管理器安装的：%q", got)
	}
	for text, want := range map[string]string{"deb\n": "deb", "rpm": "rpm", " msi \n": "msi", "": "", "DEB": "", "deb rpm": "", "../../etc": "", "a-very-long-word-that-is-no-name": ""} {
		must(t, os.WriteFile(mark, []byte(text), 0644))
		if got := platform.PackagerOf(exe); got != want {
			t.Fatalf("标记 %q 读成了 %q，应当是 %q", text, got, want)
		}
	}
	for _, kind := range []string{"homebrew", "deb", "rpm", "msi", "other"} {
		if platform.UpgradeWith(kind) == "" {
			t.Fatalf("%s 没有更新的说法", kind)
		}
	}
	// What its package owns it leaves alone.
	was := platform.Executable
	platform.Executable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { platform.Executable = was })
	must(t, os.WriteFile(mark, []byte("deb\n"), 0644))
	real, _ := filepath.EvalSymlinks(exe)
	if path, packaged, e := platform.Program(); e != nil || !packaged || path != real {
		t.Fatalf("deb 包装的程序应当算是包管理器的：%s %v %v", path, packaged, e)
	}
	if platform.Packaging() != "deb" {
		t.Fatalf("应当认出 deb：%q", platform.Packaging())
	}
}

// Started with nothing to run, the machine's service ends with the status its
// service manager is told not to answer by starting it again. It removes
// nothing: the registration is the package's, not its own.
func TestServiceOfTheMachineStopsWithNothingToRun(t *testing.T) {
	scoped(t, "system")
	dir := filepath.Join(t.TempDir(), "state")
	must(t, os.Mkdir(dir, 0700))
	t.Setenv("WHALE_HOME", dir)
	was := platform.Tool
	var asked []string
	platform.Tool = func(name string, args ...string) (string, error) {
		asked = append(asked, name)
		return "", errors.New("不应当被调用")
	}
	t.Cleanup(func() { platform.Tool = was })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := agent.DaemonIn(ctx, dir, filepath.Join(dir, "whale"), true)
	var told *exit.Said
	if !errors.As(e, &told) || told.Status != exit.Idle || exit.Idle != 78 {
		t.Fatalf("没有登录的系统级服务应当以 78 结束：%v", e)
	}
	if cli.Finish(e, os.Stderr) != 78 {
		t.Fatal("进程的退出码应当是 78")
	}
	if len(asked) != 0 {
		t.Fatalf("它不应当去动服务管理器：%v", asked)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("它不应当留下什么：%v", left)
	}
}
