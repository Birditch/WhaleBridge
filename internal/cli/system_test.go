package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"whalebridge/internal/exit"
)

// scoped sets what --system or --user would have said, for one test.
func scoped(t *testing.T, scope string) {
	t.Helper()
	was := scopeAsked
	scopeAsked = scope
	t.Cleanup(func() { scopeAsked = was })
}

// Whose service a command is about is said in front of the command or by the
// environment, and what is said on the command line counts first.
func TestScopeIsSaidInFront(t *testing.T) {
	scoped(t, "")
	if rest := takeScope([]string{"--system", "status", "--json"}); scopeAsked != "system" || len(rest) != 2 || rest[0] != "status" {
		t.Fatalf("--system 没有被读出来：%q %v", scopeAsked, rest)
	}
	if !systemScope() {
		t.Fatal("写了 --system 应当是系统级")
	}
	t.Setenv("WHALE_SCOPE", "system")
	if rest := takeScope([]string{"--user", "status"}); scopeAsked != "user" || len(rest) != 1 || systemScope() {
		t.Fatalf("命令行写的 --user 应当盖过环境变量：%q %v", scopeAsked, rest)
	}
	scopeAsked = ""
	if !systemScope() {
		t.Fatal("WHALE_SCOPE=system 应当是系统级")
	}
	// Behind the command it belongs to the command, which does not know it.
	if rest := takeScope([]string{"status", "--system"}); scopeAsked != "" || len(rest) != 2 {
		t.Fatalf("命令后面的 --system 不应当被拿走：%q %v", scopeAsked, rest)
	}
	t.Setenv("WHALE_SCOPE", "everywhere")
	var use *exit.UsageError
	if e := enterScope(false); !errors.As(e, &use) {
		t.Fatalf("WHALE_SCOPE 写错应当是用法错误：%v", e)
	}
	t.Setenv("WHALE_SCOPE", "user")
	if e := enterScope(false); e != nil || systemScope() {
		t.Fatalf("WHALE_SCOPE=user 应当就是当前用户的：%v", e)
	}
	if got := exitStatus(&deniedError{"不行"}); got != exit.Denied {
		t.Fatalf("没有权限应当以 %d 结束：%d", exit.Denied, got)
	}
}

// The machine's service keeps its state in one place for the machine, unless
// somebody says where.
func TestStateOfTheMachine(t *testing.T) {
	scoped(t, "system")
	t.Setenv("WHALE_HOME", "")
	dir, e := stateDir()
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
		if e := enterScope(false); !errors.As(e, &use) {
			t.Fatalf("这个系统没有系统级的服务，应当是用法错误：%v", e)
		}
	}
	t.Setenv("WHALE_HOME", t.TempDir())
	if dir, _ = stateDir(); dir != os.Getenv("WHALE_HOME") {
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
	if got := packagerOf(exe); got != "" {
		t.Fatalf("没有标记不应当算是包管理器安装的：%q", got)
	}
	for text, want := range map[string]string{"deb\n": "deb", "rpm": "rpm", " msi \n": "msi", "": "", "DEB": "", "deb rpm": "", "../../etc": "", "a-very-long-word-that-is-no-name": ""} {
		must(t, os.WriteFile(mark, []byte(text), 0644))
		if got := packagerOf(exe); got != want {
			t.Fatalf("标记 %q 读成了 %q，应当是 %q", text, got, want)
		}
	}
	for _, kind := range []string{"homebrew", "deb", "rpm", "msi", "other"} {
		if upgradeWith(kind) == "" {
			t.Fatalf("%s 没有更新的说法", kind)
		}
	}
	// What its package owns it leaves alone.
	was := executable
	executable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { executable = was })
	must(t, os.WriteFile(mark, []byte("deb\n"), 0644))
	real, _ := filepath.EvalSymlinks(exe)
	if path, packaged, e := program(); e != nil || !packaged || path != real {
		t.Fatalf("deb 包装的程序应当算是包管理器的：%s %v %v", path, packaged, e)
	}
	if packaging() != "deb" {
		t.Fatalf("应当认出 deb：%q", packaging())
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
	was := tool
	var asked []string
	tool = func(name string, args ...string) (string, error) {
		asked = append(asked, name)
		return "", errors.New("不应当被调用")
	}
	t.Cleanup(func() { tool = was })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := daemonIn(ctx, dir, filepath.Join(dir, "whale"), true)
	var told *exit.Said
	if !errors.As(e, &told) || told.Status != exit.Idle || exit.Idle != 78 {
		t.Fatalf("没有登录的系统级服务应当以 78 结束：%v", e)
	}
	if finish(e, os.Stderr) != 78 {
		t.Fatal("进程的退出码应当是 78")
	}
	if len(asked) != 0 {
		t.Fatalf("它不应当去动服务管理器：%v", asked)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("它不应当留下什么：%v", left)
	}
}
