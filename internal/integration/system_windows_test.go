//go:build windows

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"whalebridge/internal/platform"
)

// commonPlace stands in for %ProgramData%: as there, whatever is made inside
// can be read by everybody on the machine, unless it says otherwise. It is
// for an administrator's terminal, which is what these tests need.
func commonPlace(t *testing.T) string {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("需要在“以管理员身份运行”的终端里跑")
	}
	place := filepath.Join(t.TempDir(), "ProgramData")
	must(t, os.Mkdir(place, 0755))
	sd, e := windows.SecurityDescriptorFromString("D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)")
	must(t, e)
	list, _, e := sd.DACL()
	must(t, e)
	must(t, windows.SetNamedSecurityInfo(place, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil))
	t.Setenv("ProgramData", place)
	t.Setenv("WHALE_HOME", "")
	t.Setenv("WHALE_SCOPE", "")
	return place
}

// open says whether everybody on the machine may open path. The list is read
// back from the system, in its own notation: BU are the users of the machine,
// AU, IU and WD the wider circles they belong to.
func open(t *testing.T, path string) (everybody bool, list string) {
	t.Helper()
	sd, e := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	must(t, e)
	list = sd.String()
	for _, who := range []string{"BU", "AU", "IU", "WD"} {
		everybody = everybody || strings.Contains(list, ";;;"+who+")")
	}
	return everybody, list
}

// secret reports whether nobody but its owner, the system and administrators
// can open a file, and what the system says about that. A person's files are
// so by where they are: whatever is made inside a profile inherits it.
func secret(t *testing.T, path string) (ok bool, how string) {
	t.Helper()
	if _, e := os.Stat(path); e != nil {
		return false, e.Error()
	}
	everybody, list := open(t, path)
	return !everybody, list
}

// The keys of the machine's service are for the service and administrators.
// Its state directory has the access list that says so from the moment it is
// made, wherever in the program that happens, and what is written into it
// inherits the list.
func TestStateOfTheMachineIsClosedToOthers(t *testing.T) {
	place := commonPlace(t)
	scoped(t, "system")
	plain := filepath.Join(place, "plain")
	must(t, os.Mkdir(plain, 0700))
	if everybody, list := open(t, plain); !everybody {
		t.Fatalf("这里新建的普通目录应当人人可读，否则下面什么都没有检查到：%s", list)
	}

	dir, e := platform.StateDir()
	must(t, e)
	if dir != filepath.Join(place, "WhaleBridge") {
		t.Fatalf("系统级的状态目录是 %s", dir)
	}
	made, e := platform.MakeStateDir(dir)
	if e != nil || !made {
		t.Fatalf("应当建出状态目录：%v %v", made, e)
	}
	if made, e = platform.MakeStateDir(dir); e != nil || made {
		t.Fatalf("已经有了就不再建，也不算出错：%v %v", made, e)
	}
	key := filepath.Join(dir, "identity.key")
	must(t, platform.WriteFile(key, []byte("key"), 0600))
	for _, path := range []string{dir, key} {
		everybody, list := open(t, path)
		if everybody || !strings.Contains(list, ";;;LS)") || !strings.Contains(list, ";;;SY)") || !strings.Contains(list, ";;;BA)") {
			t.Errorf("%s 应当只有系统、管理员和服务账户能打开：%s", filepath.Base(path), list)
		}
	}
}

// The state directory is how others can tell that the machine has a service
// of its own. An administrator who only asked something has not given it one.
func TestAskingLeavesNoStateOfTheMachine(t *testing.T) {
	place := commonPlace(t)
	dir := filepath.Join(place, "WhaleBridge")
	enter := func() {
		t.Helper()
		scoped(t, "system")
		must(t, platform.EnterScope(false))
		if everybody, list := open(t, dir); everybody {
			t.Fatalf("状态目录应当只有系统、管理员和服务账户能打开：%s", list)
		}
	}
	noted := func() bool {
		scoped(t, "user")
		return platform.MachineNote() != ""
	}

	enter()
	platform.LeaveScope()
	if platform.Exists(dir) || noted() {
		t.Fatal("命令没有写下任何东西，不应留下状态目录，也不应让别人以为这台机器有系统级的服务")
	}

	// What signed the machine in stays.
	enter()
	must(t, os.WriteFile(filepath.Join(dir, "whale.yaml"), []byte("x"), 0600))
	platform.LeaveScope()
	if !platform.Exists(filepath.Join(dir, "whale.yaml")) || !noted() {
		t.Fatal("有登记的状态目录应当留着")
	}
	must(t, os.RemoveAll(dir))

	// A directory somebody else made is closed to others, and is not this
	// command's to take away.
	must(t, os.Mkdir(dir, 0700))
	enter()
	platform.LeaveScope()
	if !platform.Exists(dir) {
		t.Fatal("原来就有的目录不应删除")
	}
}
