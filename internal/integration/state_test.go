package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
)

func names(t *testing.T, dir string) (list []string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, f := range entries {
		list = append(list, f.Name())
	}
	return list
}

// A directory named with WHALE_HOME may hold more than this program put
// there. Nothing of somebody else's is deleted, and nothing is registered
// with the hub that could not be kept in it.
func TestOnlyOwnFilesAreTouched(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	ctx := context.Background()
	dir, _ := platform.StateDir()
	must(t, os.MkdirAll(filepath.Join(dir, "logs"), 0755))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "app.log"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("finder"), 0644))
	t.Setenv("WHALE_KEY", r.newKey(alice))
	o := agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say}
	if _, e := agent.Login(ctx, o); e == nil || !strings.Contains(e.Error(), "notes.txt") || !strings.Contains(e.Error(), "logs/app.log") || !strings.Contains(e.Error(), "WHALE_HOME") {
		t.Fatalf("目录里有别人的文件时应当先说明：%v", e)
	}
	if len(r.roster(alice)) != 0 {
		t.Fatal("本机存不下登记时不应先去门户登记")
	}
	if got := names(t, dir); !slices.Equal(got, []string{".DS_Store", "logs", "notes.txt"}) {
		t.Fatalf("别人的文件不应被改动：%v", got)
	}

	// Finder's note about the directory is in nobody's way.
	must(t, os.Remove(filepath.Join(dir, "notes.txt")))
	must(t, os.RemoveAll(filepath.Join(dir, "logs")))
	now, e := agent.Login(ctx, o)
	must(t, e)
	if !now.Enrolled || len(r.roster(alice)) != 1 {
		t.Fatalf("只有 .DS_Store 的目录应当可以登记：%+v", now)
	}

	// Uninstalling takes this program's files and leaves the rest where it is.
	must(t, os.MkdirAll(filepath.Join(dir, "logs"), 0755))
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "app.log"), []byte("mine"), 0644))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "whale.log"), []byte("ours"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "logs", "whale.log.1"), []byte("ours"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("finder"), 0644))
	done, trouble, _ := agent.Purge(ctx, false)
	if got := names(t, dir); !slices.Equal(got, []string{".DS_Store", "logs", "notes.txt"}) {
		t.Fatalf("卸载后应当只剩别人的文件：%v", got)
	}
	if got := names(t, filepath.Join(dir, "logs")); !slices.Equal(got, []string{"app.log"}) {
		t.Fatalf("日志目录里别人的文件应当留着，自己的应当删除：%v", got)
	}
	if text := strings.Join(trouble, "\n"); !strings.Contains(text, "notes.txt") || !strings.Contains(text, "没有删除") || len(done) == 0 {
		t.Fatalf("卸载应当说明留下了什么：%v / %v", done, trouble)
	}
	if len(r.roster(alice)) != 0 {
		t.Fatal("卸载应当从账号里注销")
	}

	// With nothing foreign in it the directory goes, Finder's note included.
	must(t, os.Remove(filepath.Join(dir, "notes.txt")))
	must(t, os.RemoveAll(filepath.Join(dir, "logs")))
	for _, name := range []string{"join.json", "bridge.yaml", "whale.yaml", "state.lock"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0600))
	}
	if gone, left := agent.ClearState(dir); !gone || len(left) != 0 || platform.Exists(dir) {
		t.Fatalf("只剩自己的文件时目录应当一并删除：%v %v", gone, left)
	}
	if gone, left := agent.ClearState(dir); gone || len(left) != 0 {
		t.Fatal("不存在的目录没有可清理的")
	}
}

// What the hub has registered and this computer could not keep is taken back.
func TestEnrolmentThatCannotBeKeptIsWithdrawn(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	dir, _ := platform.StateDir()
	approve := r.approve(alice, true, nil)
	d.agree = func(link string) {
		// Between the check of the directory and the enrolment something
		// appears in it that is not this program's.
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0644)
		approve(link)
	}
	_, e := agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
	if e == nil || !strings.Contains(e.Error(), "已经撤销") {
		t.Fatalf("存不下的登记应当撤销并说明：%v", e)
	}
	if list := r.roster(alice); len(list) != 0 {
		t.Fatalf("门户上不应留下没有密钥的电脑：%+v", list)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"notes.txt"}) {
		t.Fatalf("别人的文件应当原样留着，本机不留半份登记：%v", got)
	}
}

// An enrolment goes into the directory as it stands. The place may be one a
// package made for the account the machine's service runs as, inside a
// directory that account can make nothing in: /var/lib/whalebridge is that.
// A new directory put in its place could not be made there at all, and where
// it could be, it would have neither the owner nor the permissions the old
// one was given.
func TestEnrolmentGoesIntoTheDirectoryAsItStands(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	d := sit(t, "mini")
	ctx := context.Background()
	above := filepath.Join(d.home, "var")
	dir := filepath.Join(above, "state")
	t.Setenv("WHALE_HOME", dir)
	must(t, os.MkdirAll(dir, 0700))
	must(t, os.Chmod(dir, 0750))
	// Half of an enrolment that never got as far as whale.yaml is no
	// enrolment, and is in nobody's way.
	must(t, os.WriteFile(filepath.Join(dir, "identity.key"), []byte("half"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "ca.crt"), []byte("half"), 0600))
	if _, e := agent.ReadState(dir); !errors.Is(e, agent.ErrNotEnrolled) {
		t.Fatalf("没有 whale.yaml 的目录应当算作没有登记：%v", e)
	}
	before, e := os.Stat(dir)
	must(t, e)
	// Nothing can be made beside the directory, and it cannot be taken away.
	sealed := runtime.GOOS != "windows" && os.Getuid() != 0
	if sealed {
		must(t, os.Chmod(above, 0500))
		t.Cleanup(func() { _ = os.Chmod(above, 0700) })
	}
	t.Setenv("WHALE_KEY", r.newKey(alice))
	o := agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say}
	now, e := agent.Login(ctx, o)
	must(t, e)
	after, e := os.Stat(dir)
	must(t, e)
	if !now.Enrolled || len(r.roster(alice)) != 1 || !os.SameFile(before, after) {
		t.Fatalf("登记应当写进原来的目录：%+v", now)
	}
	if runtime.GOOS != "windows" && after.Mode().Perm() != 0750 {
		t.Fatalf("目录的权限不应被改动：%o", after.Mode().Perm())
	}
	if got := names(t, above); !slices.Equal(got, []string{"state"}) {
		t.Fatalf("目录旁边不应多出东西：%v", got)
	}
	for _, name := range []string{"ca.crt", "identity.crt", "identity.key", "issuer.crt", "whale.yaml"} {
		st, e := os.Stat(filepath.Join(dir, name))
		must(t, e)
		if runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
			t.Fatalf("%s 应当只有本人能读：%o", name, st.Mode().Perm())
		}
	}
	m, e := agent.OpenMachine(dir)
	must(t, e)
	if _, e = m.Secure(); e != nil || m.State.Device.Name != "mini" {
		t.Fatalf("写下的登记应当可用：%v %+v", e, m.State.Device)
	}

	// Uninstalling empties the directory. Where it cannot take the directory
	// away it says so, and the next enrolment goes into it again.
	_, trouble, _ := agent.Purge(ctx, false)
	if got := names(t, dir); len(got) != 0 || len(r.roster(alice)) != 0 {
		t.Fatalf("卸载后目录里不应留下本程序的文件：%v", got)
	}
	if sealed && !strings.Contains(strings.Join(trouble, "\n"), "没能删除") {
		t.Fatalf("删不掉的目录应当说明：%v", trouble)
	}
	if !sealed {
		return
	}

	// What the hub has registered is taken back when the directory turns out
	// not to take the files, and nothing of them stays.
	approve := r.approve(alice, true, nil)
	d.agree = func(link string) {
		_ = os.Chmod(dir, 0500)
		approve(link)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	t.Setenv("WHALE_KEY", "")
	_, e = agent.Login(ctx, o)
	must(t, os.Chmod(dir, 0750))
	if e == nil || !strings.Contains(e.Error(), "已经撤销") || !strings.Contains(e.Error(), dir) {
		t.Fatalf("写不进去的登记应当撤销并说明：%v", e)
	}
	// The directory was closed under a login that was at work in it. The lock
	// that login had made there is the one file it could not take away again;
	// of the enrolment there is nothing.
	if got := names(t, dir); !slices.Equal(got, []string{"login.lock"}) || len(r.roster(alice)) != 0 {
		t.Fatalf("不应留下半份登记，门户上也不应留下设备：%v %+v", got, r.roster(alice))
	}
	if st, e := os.Stat(dir); e != nil || !os.SameFile(before, st) {
		t.Fatalf("原来就有的目录应当留着：%v", e)
	}
}

func TestWriteFileLeavesNothingBeside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "whale.yaml")
	must(t, platform.WriteFile(path, []byte("one"), 0600))
	must(t, platform.WriteFile(path, []byte("two"), 0640))
	got, _ := os.ReadFile(path)
	if st, e := os.Stat(path); e != nil || string(got) != "two" || !sameMode(st.Mode(), 0640) || len(names(t, dir)) != 1 {
		t.Fatalf("文件应当整份换掉且不留副本：%q %v", got, names(t, dir))
	}
	if os.Getuid() == 0 {
		return
	}
	// A file that cannot be replaced stays as it was: its directory takes
	// nothing new, or, on Windows, somebody has it open and keeps it.
	var e error
	if runtime.GOOS == "windows" {
		held, oe := os.Open(path)
		must(t, oe)
		e = platform.WriteFile(path, []byte("three"), 0600)
		must(t, held.Close())
	} else {
		must(t, os.Chmod(dir, 0500))
		e = platform.WriteFile(path, []byte("three"), 0600)
		must(t, os.Chmod(dir, 0700))
	}
	if got, _ = os.ReadFile(path); e == nil || string(got) != "two" || len(names(t, dir)) != 1 {
		t.Fatalf("写不进去时原文件应当不变：%v %q %v", e, got, names(t, dir))
	}
}

// The service tidies away what an interrupted run left behind, and nothing
// that merely looks similar.
func TestSweepTakesOnlyWhatInterruptedRunsLeft(t *testing.T) {
	d := sit(t, "mini")
	dir, _ := platform.StateDir()
	bin := filepath.Dir(d.exe)
	must(t, os.MkdirAll(filepath.Join(dir, "logs"), 0700))
	half := dir + ".tmp-0a1b2c3d"
	must(t, os.MkdirAll(half, 0700))
	must(t, os.WriteFile(filepath.Join(half, "identity.key"), []byte("secret"), 0600))
	foreign := dir + ".tmp-backup01"
	must(t, os.MkdirAll(foreign, 0700))
	must(t, os.WriteFile(filepath.Join(foreign, "thesis.doc"), []byte("x"), 0600))
	must(t, os.MkdirAll(filepath.Join(bin, ".whale-install.Ab12Cd"), 0700))
	must(t, os.WriteFile(filepath.Join(bin, ".whale-install.Ab12Cd", "whale"), []byte("x"), 0755))
	stale := []string{filepath.Join(dir, ".whale.yaml.whale-123"), filepath.Join(dir, ".join.json.whale-123"), filepath.Join(dir, "bridge.yaml.new"), filepath.Join(dir, "logs", ".whale.log.1.whale-9"),
		filepath.Join(bin, ".whale-update-77")}
	keep := []string{filepath.Join(dir, "whale.yaml"), filepath.Join(dir, "state.lock"), filepath.Join(dir, "join.json"), filepath.Join(dir, "bridge.yaml"), filepath.Join(dir, "identity.key"), filepath.Join(dir, "notes.new"), filepath.Join(dir, ".zshrc.whale-1"),
		filepath.Join(dir, "logs", "whale.log"), filepath.Join(bin, "whale-update-notes"), filepath.Join(foreign, "thesis.doc"), d.exe}
	for _, path := range slices.Concat(stale, keep) {
		if !platform.Exists(path) {
			must(t, os.WriteFile(path, []byte("x"), 0600))
		}
	}
	fresh := filepath.Join(dir, ".whale.yaml.whale-456")
	must(t, os.WriteFile(fresh, []byte("x"), 0600))
	long := time.Now().Add(-time.Hour)
	for _, path := range slices.Concat(stale, keep, []string{half, foreign, filepath.Join(bin, ".whale-install.Ab12Cd")}) {
		must(t, os.Chtimes(path, long, long))
	}

	gone := agent.Sweep(dir, d.exe, false, agent.StaleAfter)
	for _, path := range slices.Concat(stale, []string{half, filepath.Join(bin, ".whale-install.Ab12Cd")}) {
		if platform.Exists(path) || !slices.Contains(gone, path) {
			t.Fatalf("%s 是中断后留下的，应当清掉：%v", path, gone)
		}
	}
	for _, path := range slices.Concat(keep, []string{fresh, foreign}) {
		if !platform.Exists(path) {
			t.Fatalf("%s 不该被清掉", path)
		}
	}
	// A package manager's program is not this program's to tidy around.
	must(t, os.WriteFile(filepath.Join(bin, ".whale-update-88"), []byte("x"), 0600))
	must(t, os.Chtimes(filepath.Join(bin, ".whale-update-88"), long, long))
	if agent.Sweep(dir, d.exe, true, agent.StaleAfter); !platform.Exists(filepath.Join(bin, ".whale-update-88")) {
		t.Fatal("由包管理器管理的程序旁边不应动")
	}
	// On uninstalling nothing waits to grow old.
	if agent.Sweep(dir, d.exe, false, 0); platform.Exists(fresh) || platform.Exists(filepath.Join(bin, ".whale-update-88")) || !platform.Exists(foreign) {
		t.Fatal("卸载时刚留下的也应当清掉，别人的仍然不动")
	}
}

// A state directory whose place is missing is a disk that is not mounted: the
// service waits, it does not conclude that it was uninstalled.
func TestServiceWaitsForItsPlace(t *testing.T) {
	d := sit(t, "mini")
	old := agent.PlaceRetry
	agent.PlaceRetry = 10 * time.Millisecond
	t.Cleanup(func() { agent.PlaceRetry = old })
	missing := filepath.Join(d.home, "volume-not-mounted", "state")
	e := agent.DaemonIn(context.Background(), missing, d.exe, false)
	if e == nil || !strings.Contains(e.Error(), "稍后重试") || d.ran("launchctl") != 0 {
		t.Fatalf("状态目录所在的位置不存在时应当等待，不动后台服务：%v %v", e, d.calls)
	}
	// With its place there and no enrolment in it, the service has nothing to
	// run and takes its registration away.
	must(t, os.MkdirAll(filepath.Dir((&platform.Background{Home: d.home}).Plist()), 0755))
	must(t, os.WriteFile((&platform.Background{Home: d.home}).Plist(), []byte("x"), 0644))
	if e = agent.DaemonIn(context.Background(), filepath.Join(d.home, "state"), d.exe, false); e != nil {
		t.Fatalf("没有登记时应当安静地结束：%v", e)
	}
	if platform.Exists((&platform.Background{Home: d.home}).Plist()) {
		t.Fatal("没有登记时后台服务应当自行移除")
	}
}

// The service reads the files of this computer whenever it likes, and commands
// replace and delete them whenever somebody runs one. Neither gets in the way
// of the other, and whoever reads has one whole version. On Windows the system
// refuses each of the two while the other is at it.
func TestFilesInUseAreReplacedReadAndRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "whale.yaml")
	versions := []string{strings.Repeat("a", 700), strings.Repeat("b", 900)}
	must(t, platform.WriteFile(path, []byte(versions[0]), 0600))
	var over atomic.Bool
	var reads atomic.Int64
	failed := make(chan error, 3)
	var readers sync.WaitGroup
	for range 2 {
		readers.Go(func() {
			for !over.Load() {
				raw, e := platform.ReadFile(path)
				if errors.Is(e, os.ErrNotExist) && over.Load() {
					return
				}
				if e == nil && !slices.Contains(versions, string(raw)) {
					e = fmt.Errorf("读到了不完整的内容：%d 字节", len(raw))
				}
				if e != nil {
					failed <- e
					return
				}
				reads.Add(1)
				// About as often as anything here ever looks.
				time.Sleep(100 * time.Microsecond)
			}
		})
	}
	writes := 0
	for end := time.Now().Add(time.Second); time.Now().Before(end) && len(failed) == 0; writes++ {
		must(t, platform.WriteFile(path, []byte(versions[writes%2]), 0600))
	}
	over.Store(true)
	must(t, platform.Remove(path))
	readers.Wait()
	select {
	case e := <-failed:
		t.Fatalf("替换过 %d 次、读过 %d 次之后，读失败了：%v", writes, reads.Load(), e)
	default:
	}
	if writes < 10 || reads.Load() < 10 || platform.Exists(path) {
		t.Fatalf("应当反复替换和读取，最后删除：%d 次替换，%d 次读取", writes, reads.Load())
	}
}

// A service that was told to wait stays when nobody has signed in: it does not
// end to be started over and over, takes no registration away, and goes to
// work by itself once the computer is signed in. Signed out, the next one
// waits again.
func TestServiceWaitsToBeSignedIn(t *testing.T) {
	r := hubStage(t, nil)
	d := sit(t, "mini")
	old := agent.EnrolRetry
	agent.EnrolRetry = 10 * time.Millisecond
	t.Cleanup(func() { agent.EnrolRetry = old })
	dir, e := platform.StateDir()
	must(t, e)
	// A registration of this program's own that happens to be there is not
	// the one this service was started through.
	plist := (&platform.Background{Home: d.home}).Plist()
	waits := func(when string) (stop func() error) {
		t.Helper()
		must(t, os.MkdirAll(filepath.Dir(plist), 0755))
		must(t, os.WriteFile(plist, []byte("x"), 0644))
		asked := d.ran("launchctl")
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan error, 1)
		go func() { ended <- agent.DaemonWaiting(ctx, dir, d.exe, false) }()
		select {
		case e := <-ended:
			t.Fatalf("%s：应当等着，而不是结束：%v", when, e)
		case <-time.After(200 * time.Millisecond):
		}
		if !platform.Exists(plist) || d.ran("launchctl") != asked {
			t.Fatalf("%s：等着的服务不应动任何登记，也不必问系统：%v", when, d.calls)
		}
		return func() error {
			cancel()
			select {
			case e := <-ended:
				return e
			case <-time.After(10 * time.Second):
				t.Fatalf("%s：后台服务没有停下", when)
				return nil
			}
		}
	}
	stop := waits("没有登录")
	if now := agent.Survey(context.Background(), dir); now.Enrolled || now.Online {
		t.Fatalf("等着的服务不应留下登记：%s", asText(now))
	}

	// Somebody signs in, and installs no service of this program's own. The
	// one that waited goes to work without being started again.
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	key := r.newKey(owner)
	t.Setenv("WHALE_HUB", r.base)
	t.Setenv("WHALE_KEY", key)
	code, out, said := typed(t, "login", "--no-service")
	t.Setenv("WHALE_KEY", "")
	if code != 0 || said != "" {
		t.Fatalf("whale login --no-service：%d %q %q", code, out, said)
	}
	eventually(t, func() bool { return agent.Survey(context.Background(), dir).Online })
	if d.ran("launchctl bootstrap") != 0 {
		t.Fatalf("--no-service 不应安装后台服务：%v", d.calls)
	}
	if e = stop(); e != nil {
		t.Fatalf("等到登录的后台服务应当正常停下：%v", e)
	}

	// Signed out: what is kept of the computer is no enrolment, and the next
	// service waits like the first.
	if code, out, said = typed(t, "logout"); code != 0 || said != "" {
		t.Fatalf("whale logout：%d %q %q", code, out, said)
	}
	if _, e = agent.OpenMachine(dir); !errors.Is(e, agent.ErrLoggedOut) {
		t.Fatalf("退出登录之后应当报告已退出：%v", e)
	}
	stop = waits("退出登录之后")
	t.Setenv("WHALE_KEY", key)
	code, out, said = typed(t, "login", "--no-service")
	t.Setenv("WHALE_KEY", "")
	if code != 0 || said != "" {
		t.Fatalf("重新登录：%d %q %q", code, out, said)
	}
	eventually(t, func() bool { return agent.Survey(context.Background(), dir).Online })
	if e = stop(); e != nil {
		t.Fatalf("后台服务应当正常停下：%v", e)
	}
	// What is on disk and stays unreadable is not waited for: after a moment
	// the service says what is wrong with it, the way it does without waiting.
	file := filepath.Join(dir, agent.StateName)
	good := content(file)
	must(t, os.WriteFile(file, []byte("schema: 2\nhub: [\n"), 0600))
	settle := agent.EnrolSettle
	agent.EnrolSettle = 100 * time.Millisecond
	t.Cleanup(func() { agent.EnrolSettle = settle })
	broken := make(chan error, 1)
	began := time.Now()
	go func() { broken <- agent.DaemonWaiting(context.Background(), dir, d.exe, false) }()
	select {
	case e = <-broken:
		if e == nil || time.Since(began) < agent.EnrolSettle {
			t.Fatalf("读不了的登记应当先等一小会儿，再报告出来：%v（%v）", e, time.Since(began))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("读不了的登记不应一直等下去")
	}
	must(t, os.WriteFile(file, []byte(good), 0600))
	// The command takes the option, and nothing it does not know.
	if code, out, said = typed(t, "daemon", "-h"); code != 0 || !strings.Contains(out, "-wait") {
		t.Fatalf("whale daemon -h 应当说明 --wait：%d %q %q", code, out, said)
	}
	if code, _, said = typed(t, "daemon", "--wait", "extra"); code != exit.Usage || !strings.Contains(said, "多余参数") {
		t.Fatalf("多余的参数应当是用法错误：%d %q", code, said)
	}
}

// The service is told where its state is, in so many words: left to work it
// out from its own environment it might look somewhere else than the command
// that installed it.
func TestServiceIsToldItsStateDirectory(t *testing.T) {
	d := sit(t, "mini")
	t.Setenv("WHALE_HOME", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(d.home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d.home, "conf"))
	dir, e := platform.StateDir()
	must(t, e)
	b, e := platform.NewBackground()
	must(t, e)
	if b.Dir != dir || b.Env["WHALE_HOME"] != dir || !filepath.IsAbs(dir) {
		t.Fatalf("服务应当被明确告知状态目录：%+v（%s）", b, dir)
	}
	if unit := b.SystemdUnit(); !strings.Contains(unit, `Environment="WHALE_HOME=`+strings.ReplaceAll(dir, `\`, `\\`)+`"`) {
		t.Fatalf("systemd 单元里应当写明状态目录：\n%s", unit)
	}
	if agent := b.LaunchAgent(); !strings.Contains(agent, "<key>WHALE_HOME</key><string>"+dir+"</string>") || !strings.Contains(agent, "<string>"+platform.LogPathFor(dir)+"</string>") {
		t.Fatalf("LaunchAgent 里应当写明状态目录和同一份日志：\n%s", agent)
	}
	// The unit goes where systemd looks for it, and an earlier one in the
	// usual place is still found.
	if want := filepath.Join(d.home, "conf", "systemd", "user", platform.ServiceUnit); b.Unit() != want || len(b.Units()) != 2 || b.Units()[1] != filepath.Join(d.home, ".config", "systemd", "user", platform.ServiceUnit) {
		t.Fatalf("单元文件的位置应当跟随 XDG_CONFIG_HOME：%v", b.Units())
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d.home, ".config"))
	if len(b.Units()) != 1 {
		t.Fatalf("XDG_CONFIG_HOME 就是默认位置时只有一处：%v", b.Units())
	}
	// The service, started with nothing but what its file gives it, arrives
	// at the same directory and the same log.
	command := platform.LogPath()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("WHALE_HOME", b.Env["WHALE_HOME"])
	if got, _ := platform.StateDir(); got != dir {
		t.Fatalf("服务算出的状态目录应当和安装它的命令一致：%s / %s", got, dir)
	}
	if service := platform.LogPath(); service != command || service != platform.LogPathFor(dir) {
		t.Fatalf("服务和命令应当指向同一份日志：%s / %s", service, command)
	}
	if runtime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		if got := platform.LogPathFor(filepath.Join(home, "Library", "Application Support", "WhaleBridge")); got != filepath.Join(home, "Library", "Logs", "WhaleBridge", "whale.log") {
			t.Fatalf("默认位置的日志应当在 ~/Library/Logs：%s", got)
		}
	}
}
