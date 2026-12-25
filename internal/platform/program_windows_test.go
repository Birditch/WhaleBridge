//go:build windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// TestMain lets this test program stand in for a whale that uninstalls
// itself: started with WHALE_TEST_REMOVE it removes its own file and ends.
func TestMain(m *testing.M) {
	if os.Getenv("WHALE_TEST_REMOVE") != "" {
		exe, e := os.Executable()
		if e == nil {
			e = RemoveProgram(exe)
		}
		if e != nil || Exists(exe) {
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A program that is running removes its own file, and nothing of it is left
// once it has ended.
func TestARunningProgramRemovesItself(t *testing.T) {
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(self)
	if e != nil {
		t.Fatal(e)
	}
	dir, temp := t.TempDir(), t.TempDir()
	exe := filepath.Join(dir, "a & b", "whale.exe")
	if e = os.Mkdir(filepath.Dir(exe), 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(exe, raw, 0755); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "WHALE_TEST_REMOVE=1", "TEMP="+temp, "TMP="+temp)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("正在运行的程序应当能把自己移走：%v %s", e, out)
	}
	if e = os.Remove(filepath.Dir(exe)); e != nil {
		t.Fatalf("程序原来的目录里不应留下东西：%v", e)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		left, e := os.ReadDir(temp)
		if e != nil {
			t.Fatal(e)
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("程序结束后，移走的那一份应当被删除：%v", left)
		}
	}
}

// The install script's entry goes from the PATH of the person, and what else
// is on it stays the way it was written.
func TestLeavingThePathOfThePerson(t *testing.T) {
	const scratch = `Software\WhaleBridgeTest`
	key, _, e := registry.CreateKey(registry.CURRENT_USER, scratch, registry.ALL_ACCESS)
	if e != nil {
		t.Fatal(e)
	}
	was := userEnvironment
	userEnvironment = scratch
	t.Cleanup(func() {
		userEnvironment = was
		_ = key.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, scratch)
	})
	home := t.TempDir()
	t.Setenv("LocalAppData", home)
	dir := installDirs(home)[0]
	if leavePath(dir) {
		t.Fatal("没有 PATH 的时候没有可去掉的")
	}
	if e = key.SetExpandStringValue("Path", `%USERPROFILE%\bin;%LocalAppData%\Programs\WhaleBridge;C:\tools`); e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	if gone, off := LeaveInstallDir(home, dir); len(gone) != 1 || !off {
		t.Fatalf("空的安装目录和它在 PATH 里的那一项应当一起去掉：%v %v", gone, off)
	}
	if list, kind, e := key.GetStringValue("Path"); e != nil || kind != registry.EXPAND_SZ || list != `%USERPROFILE%\bin;C:\tools` {
		t.Fatalf("PATH 里其余的应当原样留着：%q %d %v", list, kind, e)
	}
	if leavePath(dir) {
		t.Fatal("已经去掉的不应再报告一次")
	}
}
