//go:build windows

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"

	"whalebridge/internal/agent"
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

// The machine's service for real: this program, built, signs the computer it
// runs on in to a hub, and Windows runs it as a service, which carries
// traffic, is stopped, started and restarted, and is gone without a trace
// once it is uninstalled. It leaves its marks on the computer while it runs,
// and is therefore for one that was set up for tests: WHALE_TEST_SERVICE=1
// says that this is one. A computer that has a WhaleBridge is left alone.
func TestTheServiceOfThisWindows(t *testing.T) {
	if os.Getenv("WHALE_TEST_SERVICE") != "1" {
		t.Skip("会在这台电脑上真的登记 Windows 服务，只在设置了 WHALE_TEST_SERVICE=1 时运行")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("需要管理员权限")
	}
	t.Setenv("WHALE_HOME", "")
	t.Setenv("WHALE_SCOPE", "")
	scoped(t, "system")
	state, place := platform.SystemHome(), filepath.Join(os.Getenv("ProgramFiles"), "WhaleBridgeTest")
	b, e := platform.NewBackground()
	must(t, e)
	if installed, _, _ := b.State(); installed || platform.Exists(state) || platform.Exists(place) {
		t.Fatal("这台电脑上已经有鲸桥，不在它上面试")
	}
	t.Cleanup(func() {
		_, _ = b.Remove(false)
		_ = os.RemoveAll(state)
		_ = os.RemoveAll(place)
	})
	exe := filepath.Join(place, "whale.exe")
	must(t, os.Mkdir(place, 0755))
	if out, e := exec.Command("go", "build", "-o", exe, "whalebridge/cmd/whale").CombinedOutput(); e != nil {
		t.Fatalf("没能编译：%v\n%s", e, out)
	}

	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice)
	whale := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "WHALE_HUB="+r.base, "WHALE_KEY="+key)
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("whale %s：%v\n%s\n日志：\n%s", strings.Join(args, " "), e, out, content(platform.LogPathFor(state)))
		}
		return string(out)
	}
	online := func(want bool) {
		t.Helper()
		var now agent.Standing
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			now = agent.Standing{}
			must(t, json.Unmarshal([]byte(whale("status", "--json")), &now))
			if now.Online == want && now.Agent.Running == want && now.Agent.Scope == "system" {
				return
			}
		}
		t.Fatalf("在线应当是 %v：%s\n日志：\n%s", want, asText(now), content(platform.LogPathFor(state)))
	}

	// Signed in, the service is registered and at work, as the account for
	// services that need nothing of the machine.
	whale("login")
	online(true)
	installed, running, first := b.State()
	if !installed || !running {
		t.Fatal("登录之后 Windows 服务应当在运行")
	}
	m, e := mgr.Connect()
	must(t, e)
	defer m.Disconnect()
	s, e := m.OpenService("WhaleBridge")
	must(t, e)
	c, e := s.Config()
	must(t, e)
	must(t, s.Close())
	if !strings.EqualFold(c.ServiceStartName, `NT AUTHORITY\LocalService`) || c.StartType != mgr.StartAutomatic || !strings.HasSuffix(c.BinaryPathName, " --system daemon") {
		t.Fatalf("服务应当以 LocalService 运行、随机器启动：%+v", c)
	}
	for _, name := range []string{"", "identity.key", "whale.yaml", filepath.Join("logs", "whale.log")} {
		if ok, how := secret(t, filepath.Join(state, name)); !ok {
			t.Fatalf("状态目录里的 %q 应当只有系统、管理员和服务账户能打开：%s", name, how)
		}
	}

	// What it offers is reached from another computer.
	whale("service", "add", "tcp", r.echo.Addr().String(), "--name", "echo", "--yes")
	list := r.roster(alice)
	if len(list) != 1 {
		t.Fatalf("账号里应当恰好有这台电脑：%+v", list)
	}
	office, e := r.device(r.newKey(alice, "enroll"), "visitor", false)
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	local, e := r.reach(office, list[0].Name+"/echo")
	must(t, e)
	carried := func(when string) {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if comesBack(t, local, "through "+when) {
				return
			}
		}
		t.Fatalf("%s：经 Windows 服务转发的内容没有回来\n日志：\n%s", when, content(platform.LogPathFor(state)))
	}
	carried("login")

	whale("restart")
	online(true)
	if _, _, again := b.State(); again == first || again == 0 {
		t.Fatalf("重新启动之后应当是另一个进程：%d %d", first, again)
	}
	carried("restart")
	whale("stop")
	online(false)
	whale("start")
	online(true)
	carried("start")
	if out := whale("logs"); !strings.Contains(out, "WhaleBridge") {
		t.Fatalf("whale logs 应当给出服务的日志：%q", out)
	}

	// Uninstalled by the very program that goes with it.
	out := whale("uninstall", "--yes")
	if installed, running, _ = b.State(); installed || running || platform.Exists(state) || platform.Exists(exe) {
		t.Fatalf("卸载之后不应留下服务、登记或程序：\n%s", out)
	}
	for _, d := range r.roster(alice) {
		if d.ID == list[0].ID {
			t.Fatalf("账号里不应再有这台电脑：%+v", d)
		}
	}
}
