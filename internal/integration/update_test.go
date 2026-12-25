package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// press publishes versions on a test hub, signed with a key this test's
// program accepts.
type press struct {
	t   *testing.T
	r   *hubRig
	key ed25519.PrivateKey
}

func newPress(t *testing.T, r *hubRig) *press {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	old := agent.ReleaseKeys
	agent.ReleaseKeys = []string{base64.StdEncoding.EncodeToString(pub)}
	t.Cleanup(func() { agent.ReleaseKeys = old })
	return &press{t: t, r: r, key: key}
}

func (p *press) publish(v, program string) {
	p.t.Helper()
	sum := sha256.Sum256([]byte(program))
	text, _ := json.Marshal(hubapi.Manifest{Version: v, Files: map[string]hubapi.ManifestFile{agent.AssetName(): {SHA256: hex.EncodeToString(sum[:]), Size: int64(len(program))}}})
	p.r.stock(map[string]string{agent.AssetName(): program, "RELEASE.json": string(text), "RELEASE.json.sig": base64.StdEncoding.EncodeToString(ed25519.Sign(p.key, text)) + "\n"})
}

// pretend is a release of this program for a test: it says which version it
// is, and answers the check the way it is told to.
func pretend(v, verdict string, code int) string {
	return standIn(act{Args: []string{"daemon", "--check"}, Say: "whale-check: " + verdict + "\n", Code: code}, act{Say: "WhaleBridge " + v + " (test) x y z\n"})
}

// enrolDesk sits a computer down, signs it in to a test hub and has it offer
// one service, which leads to the rig's echo server.
func enrolDesk(t *testing.T, r *hubRig, name string) (d *desk, dir string, m *agent.Machine) {
	t.Helper()
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	d = sit(t, name)
	t.Setenv("WHALE_KEY", r.newKey(owner))
	_, e := agent.Login(context.Background(), agent.LoginOptions{Hub: r.base, Foreground: true, Say: d.say})
	must(t, e)
	t.Setenv("WHALE_KEY", "")
	dir, _ = platform.StateDir()
	_, e = cli.AddService(context.Background(), mustOpen(t, dir), cli.AddOptions{Template: "orca", Target: r.echo.Addr().String()})
	must(t, e)
	return d, dir, mustOpen(t, dir)
}

func content(path string) string {
	raw, _ := os.ReadFile(path)
	return string(raw)
}

// A new version is asked whether it could run this computer before it gets
// to. One that could not is left alone, and the service does not try it
// again by itself.
func TestUpdateIsCheckedFirst(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	p, e := agent.NewPortal(r.base)
	must(t, e)
	ctx := context.Background()
	shop := newPress(t, r)
	current := content(d.exe)
	untouched := func(when string) {
		t.Helper()
		left, _ := filepath.Glob(filepath.Join(filepath.Dir(d.exe), ".whale-*"))
		if content(d.exe) != current || len(left) != 0 {
			t.Fatalf("%s：现有的程序不应改动，也不应留下别的文件：%v", when, left)
		}
	}
	reset := func() {
		t.Helper()
		must(t, os.WriteFile(d.exe, []byte(current), 0755))
		os.Remove(agent.PreviousOf(d.exe))
		must(t, agent.UpdateState{}.Save(dir))
	}

	// It cannot read what this computer is enrolled with: given up at once.
	shop.publish("9.9.9", pretend("9.9.9", "state", 1))
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "没有通过预检") || !strings.Contains(line, "不再自动尝试") {
		t.Fatalf("读不了本机登记的新版本不应被采用：%q", line)
	}
	if st := agent.ReadUpdate(dir); st.Skip != "9.9.9" || st.Pending != nil {
		t.Fatalf("应当记下跳过的版本：%+v", st)
	}
	untouched("预检没过")
	if line := agent.Refresh(ctx, dir, d.exe); line != "" {
		t.Fatalf("跳过的版本不应再自动尝试：%q", line)
	}
	now := agent.Survey(ctx, dir)
	said := &bytes.Buffer{}
	if now.Print(said); now.Skipped != "9.9.9" || !strings.Contains(asText(now), `"skipped":"9.9.9"`) || !strings.Contains(said.String(), "已跳过") || strings.Contains(said.String(), "空闲时自动安装") {
		t.Fatalf("状态里应当说明这个版本被跳过了：%s\n%s", asText(now), said)
	}
	// Asked for by hand it is tried once more, and refused with the reason.
	m, e := agent.Latest(ctx, p)
	must(t, e)
	if _, e = agent.Upgrade(ctx, p, m, d.exe, dir, false); e == nil || !strings.Contains(e.Error(), "没有采用") || !strings.Contains(e.Error(), "读不了本机的登记或配置") {
		t.Fatalf("手动更新也要过预检：%v", e)
	}
	untouched("手动更新没过预检")
	// A program that gives no verdict, or contradicts itself, is no better.
	for _, odd := range []string{saying("9.9.9"), pretend("9.9.9", "ok", 1), pretend("9.9.9", "state", 0), pretend("9.9.9", "fine", 0)} {
		reset()
		shop.publish("9.9.9", odd)
		if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "没有给出检查结果") || agent.ReadUpdate(dir).Skip != "9.9.9" {
			t.Fatalf("没有给出明确结果的程序不应被采用：%q", line)
		}
		untouched("没有检查结果")
	}

	// A later version is looked at afresh. It passes, takes the place of the
	// program, and the one it replaced is kept with a note of what happened.
	shop.publish("9.9.10", pretend("9.9.10", "ok", 0))
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "已下载并校验新版本 9.9.10") {
		t.Fatalf("通过预检的新版本应当被采用：%q", line)
	}
	st := agent.ReadUpdate(dir)
	if content(d.exe) != pretend("9.9.10", "ok", 0) || content(agent.PreviousOf(d.exe)) != current || st.Pending == nil || st.Pending.From != version.Current || st.Pending.To != "9.9.10" || st.Pending.Starts != 0 {
		t.Fatalf("采用新版本时应当留下上一版和待确认的记录：%+v", st)
	}
	if info, _ := os.Stat(d.exe); !sameMode(info.Mode(), 0755) {
		t.Fatal("新程序应当可以执行")
	}
	// While it has not proved itself, nothing else is fetched.
	shop.publish("9.9.11", pretend("9.9.11", "ok", 0))
	if line := agent.Refresh(ctx, dir, d.exe); line != "" || agent.ReadUpdate(dir).Pending.To != "9.9.10" {
		t.Fatalf("新版本还没确认时不应再自动更新：%q", line)
	}

	// It cannot reach the relay. That is held against it only when the running
	// service can: otherwise the network is as likely to be at fault.
	reset()
	shop.publish("9.9.9", pretend("9.9.9", "relay", 1))
	for range 3 {
		if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "预检没能完成") {
			t.Fatalf("后台服务自己也没连上时，不应把连不上算在新版本头上：%q", line)
		}
	}
	if st := agent.ReadUpdate(dir); st.Skip != "" || st.Doubts != 0 {
		t.Fatalf("没有结论时什么都不应记下：%+v", st)
	}
	untouched("预检没有结论")
	// A person who asks for it gets it all the same, and is told.
	m, e = agent.Latest(ctx, p)
	must(t, e)
	note, e := agent.Upgrade(ctx, p, m, d.exe, dir, false)
	if e != nil || !strings.Contains(note, "预检没能完成") || content(d.exe) != pretend("9.9.9", "relay", 1) || content(agent.PreviousOf(d.exe)) != current {
		t.Fatalf("预检没有结论时，手动更新应当照做并说明：%q %v", note, e)
	}
	reset()
	d.serve(r)
	eventually(t, func() bool { return agent.Survey(ctx, dir).Online })
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "下次再检查一遍") {
		t.Fatalf("后台服务连得上而新版本连不上，第一次先记下：%q", line)
	}
	if st := agent.ReadUpdate(dir); st.Skip != "" || st.Doubted != "9.9.9" || st.Doubts != 1 {
		t.Fatalf("第一次没过应当只记一笔：%+v", st)
	}
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "不再自动尝试") {
		t.Fatalf("第二次还没过就应当跳过这个版本：%q", line)
	}
	if st := agent.ReadUpdate(dir); st.Skip != "9.9.9" || st.Doubts != 0 {
		t.Fatalf("应当记下跳过的版本：%+v", st)
	}
	untouched("两次预检都没过")
	if _, e = agent.Upgrade(ctx, p, m, d.exe, dir, false); e == nil || !strings.Contains(e.Error(), "新程序连不上中继") {
		t.Fatalf("后台服务连得上而新版本连不上时，手动更新也不采用：%v", e)
	}
	untouched("手动更新没过预检")
}

// A program built from a candidate tag moves on to the release it was a
// candidate for, by itself as by hand, and is what comes back when that
// release cannot run this computer.
func TestCandidateMovesOnToTheRelease(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	p, e := agent.NewPortal(r.base)
	must(t, e)
	ctx := context.Background()
	shop := newPress(t, r)
	was := version.Current
	version.Current = "9.9.9-rc.2"
	defer func() { version.Current = was }()
	current := content(d.exe)

	// The release before it is not later than it.
	shop.publish("9.9.8", pretend("9.9.8", "ok", 0))
	if line := agent.Refresh(ctx, dir, d.exe); line != "" || content(d.exe) != current {
		t.Fatalf("候选版本不应退回到更早的正式版：%q", line)
	}
	// The hub keeps the candidate's name for the computer, and does not take
	// it for a program from before the version it leads to.
	now := agent.Survey(ctx, dir)
	said := &bytes.Buffer{}
	if now.Print(said); now.Version != "9.9.9-rc.2" || now.Offered != "9.9.8" || strings.Contains(said.String(), "有新版本") {
		t.Fatalf("更早的正式版不应被说成新版本：%s\n%s", asText(now), said)
	}

	// The release it was a candidate for is.
	shop.publish("9.9.9", pretend("9.9.9", "ok", 0))
	now, said = agent.Survey(ctx, dir), &bytes.Buffer{}
	if now.Print(said); now.Offered != "9.9.9" || !strings.Contains(said.String(), "有新版本 9.9.9") {
		t.Fatalf("候选版本应当看到它对应的正式版：%s\n%s", asText(now), said)
	}
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "已下载并校验新版本 9.9.9") {
		t.Fatalf("候选版本应当自动更新到它对应的正式版：%q", line)
	}
	st := agent.ReadUpdate(dir)
	if content(d.exe) != pretend("9.9.9", "ok", 0) || content(agent.PreviousOf(d.exe)) != current || st.Pending == nil || st.Pending.From != "9.9.9-rc.2" || st.Pending.To != "9.9.9" {
		t.Fatalf("更新之后应当留着候选版本和待确认的记录：%+v", st)
	}

	// The release never reaches the relay: the candidate comes back, under
	// its own name, and does not fetch that release again by itself.
	for range agent.StartLimit {
		agent.SettleUpdate(dir, d.exe, "9.9.9")
	}
	proving, reverted, note := agent.SettleUpdate(dir, d.exe, "9.9.9")
	if st = agent.ReadUpdate(dir); proving || !reverted || !strings.Contains(note, "已换回 9.9.9-rc.2") || content(d.exe) != current || st.Pending != nil || st.Skip != "9.9.9" {
		t.Fatalf("正式版一直连不上时应当换回候选版本：%q %+v", note, st)
	}
	if line := agent.Refresh(ctx, dir, d.exe); line != "" || content(d.exe) != current {
		t.Fatalf("换回之后不应再自动尝试同一个版本：%q", line)
	}
	// Asked for by hand it is taken once more.
	m, e := agent.Latest(ctx, p)
	must(t, e)
	_, e = agent.Upgrade(ctx, p, m, d.exe, dir, false)
	must(t, e)
	if st = agent.ReadUpdate(dir); st.Skip != "" || st.Pending == nil || st.Pending.From != "9.9.9-rc.2" || content(d.exe) != pretend("9.9.9", "ok", 0) {
		t.Fatalf("手动更新应当从候选版本换到正式版：%+v", st)
	}
	// A candidate is never what an update leads to: a manifest that names one
	// is not a release.
	shop.publish("9.9.10-rc.1", pretend("9.9.10-rc.1", "ok", 0))
	if _, e = agent.Latest(ctx, p); e == nil {
		t.Fatal("清单里的版本是候选版本时不应被当作可更新的版本")
	}
}

func mustOpen(t *testing.T, dir string) *agent.Machine {
	t.Helper()
	m, e := agent.OpenMachine(dir)
	must(t, e)
	return m
}

// What a check comes to depends on how the running program is doing.
func TestCheckIsJudgedAgainstTheRunningProgram(t *testing.T) {
	for _, c := range []struct {
		stage, reason string
		online        bool
		baseline      string
		want          int
	}{
		{"ok", "", false, "unreachable", agent.CheckPassed},
		{"state", "", true, "", agent.CheckBroken},
		{"none", "", true, "", agent.CheckBroken},
		{"relay", "", true, "", agent.CheckFailed},
		{"relay", "", false, "", agent.CheckUnsure},
		{"hub", "unverified", true, "", agent.CheckFailed},
		{"hub", "unverified", true, "unverified", agent.CheckUnsure},
		{"hub", "clock", false, "clock", agent.CheckUnsure},
		{"hub", "error", false, "", agent.CheckFailed},
		{"hub", "unreachable", true, "", agent.CheckUnsure},
		{"hub", "rate_limited", true, "", agent.CheckUnsure},
		{"hub", "busy", true, "", agent.CheckUnsure},
		{"hub", "device_removed", false, "", agent.CheckPassed},
		{"hub", "device_revoked", false, "", agent.CheckPassed},
		{"hub", "account_disabled", false, "account_disabled", agent.CheckPassed},
	} {
		if got := agent.Judge(c.stage, c.reason, c.online, c.baseline); got != c.want {
			t.Fatalf("%+v 应当判为 %d，得到 %d", c, c.want, got)
		}
	}
	// The verdict is read from the last line a program prints, and only when
	// its exit status agrees.
	dir := t.TempDir()
	file := filepath.Join(dir, named("new"))
	for _, c := range []struct {
		does act
		want [2]string
	}{
		{act{Say: "hello\nwhale-check: ok\n"}, [2]string{"ok", ""}},
		{act{Say: "whale-check: ok\n", Code: 1}, [2]string{"none", ""}},
		{act{Say: "whale-check: ok\nlater\n"}, [2]string{"none", ""}},
		{act{Say: "whale-check: state\n", Code: 1}, [2]string{"state", ""}},
		{act{Say: "whale-check: relay\n", Code: 1}, [2]string{"relay", ""}},
		{act{Say: "whale-check: relay\n"}, [2]string{"none", ""}},
		{act{Say: "whale-check: hub unverified\n", Code: 1}, [2]string{"hub", "unverified"}},
		{act{Say: "whale-check: hub unreachable\n", Code: 1}, [2]string{"hub", "unreachable"}},
		{act{Say: "whale-check: hub device_removed\n", Code: 1}, [2]string{"hub", "device_removed"}},
		{act{Say: "whale-check: hub device_revoked\n", Code: 1}, [2]string{"hub", "device_revoked"}},
		{act{Say: "whale-check: hub \x1b[31mboo\n", Code: 1}, [2]string{"hub", "error"}},
		{act{Say: "whale-check: hub\n", Code: 1}, [2]string{"hub", "error"}},
		{act{Say: "whale-check: something else\n", Code: 1}, [2]string{"none", ""}},
		{act{Code: 1}, [2]string{"none", ""}},
		{act{Dies: true}, [2]string{"none", ""}},
		{act{}, [2]string{"none", ""}},
		{act{Home: dir, Say: "whale-check: ok\n"}, [2]string{"ok", ""}}, // it is told whose computer it is asked about
	} {
		must(t, os.WriteFile(file, []byte(standIn(c.does)), 0755))
		if stage, reason := agent.Examine(context.Background(), file, dir); stage != c.want[0] || reason != c.want[1] {
			t.Fatalf("%+v 应当读成 %v，得到 %s %s", c.does, c.want, stage, reason)
		}
	}
}

// A new version has a few starts to reach the relay. When it has not, the
// program it replaced comes back, and the version is not tried again.
func TestNewVersionHasToProveItself(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	p, e := agent.NewPortal(r.base)
	must(t, e)
	ctx := context.Background()
	shop := newPress(t, r)
	old, fresh := content(d.exe), pretend("9.9.9", "ok", 0)
	before, e := os.Stat(d.exe)
	must(t, e)
	mode := before.Mode()
	shop.publish("9.9.9", fresh)
	m, e := agent.Latest(ctx, p)
	must(t, e)
	_, e = agent.Upgrade(ctx, p, m, d.exe, dir, false)
	must(t, e)

	// Three starts are counted. One that was ended from outside is not.
	for start := 1; start <= agent.StartLimit; start++ {
		proving, reverted, note := agent.SettleUpdate(dir, d.exe, "9.9.9")
		if st := agent.ReadUpdate(dir); !proving || reverted || note == "" || st.Pending == nil || st.Pending.Starts != start || content(d.exe) != fresh {
			t.Fatalf("第 %d 次启动应当只是记数：%+v", start, st)
		}
		if start == 2 {
			agent.UncountStart(dir)
			if st := agent.ReadUpdate(dir); st.Pending.Starts != 1 {
				t.Fatalf("被外面结束的那次启动不应算数：%+v", st)
			}
			agent.SettleUpdate(dir, d.exe, "9.9.9")
		}
	}
	// The next start finds the count used up, and puts the old program back.
	proving, reverted, note := agent.SettleUpdate(dir, d.exe, "9.9.9")
	st := agent.ReadUpdate(dir)
	if proving || !reverted || !strings.Contains(note, "已换回 "+version.Current) || content(d.exe) != old || platform.Exists(agent.PreviousOf(d.exe)) || st.Pending != nil || st.Skip != "9.9.9" {
		t.Fatalf("三次都没连上应当换回上一版并跳过这个版本：%q %+v", note, st)
	}
	if info, e := os.Stat(d.exe); e != nil || info.Mode() != mode || runtime.GOOS != "windows" && info.Mode().Perm()&0100 == 0 {
		t.Fatalf("换回来的程序应当和原来一样可以执行：%v %v", info.Mode(), e)
	}
	// The old program starts again, with nothing left to settle, and does not
	// fetch that version a second time.
	if proving, reverted, note = agent.SettleUpdate(dir, d.exe, version.Current); proving || reverted || note != "" {
		t.Fatalf("换回之后不应再有待确认的更新：%q", note)
	}
	if line := agent.Refresh(ctx, dir, d.exe); line != "" || content(d.exe) != old {
		t.Fatalf("换回之后不应再自动尝试同一个版本：%q", line)
	}
	// By hand it can be taken once more, which also ends the skipping.
	_, e = agent.Upgrade(ctx, p, m, d.exe, dir, false)
	must(t, e)
	if st = agent.ReadUpdate(dir); st.Skip != "" || st.Pending == nil || st.Pending.To != "9.9.9" || content(agent.PreviousOf(d.exe)) != old {
		t.Fatalf("手动更新应当重新开始确认：%+v", st)
	}
	// Replaced once more before it proved itself: what is kept to go back to
	// is still the program from before both.
	shop.publish("9.9.10", pretend("9.9.10", "ok", 0))
	next, e := agent.Latest(ctx, p)
	must(t, e)
	oldVersion := version.Current
	version.Current = "9.9.9"
	_, e = agent.Upgrade(ctx, p, next, d.exe, dir, false)
	version.Current = oldVersion
	must(t, e)
	if st = agent.ReadUpdate(dir); st.Pending == nil || st.Pending.From != oldVersion || st.Pending.To != "9.9.10" || st.Pending.Starts != 0 || content(agent.PreviousOf(d.exe)) != old {
		t.Fatalf("接连两次更新时，留着备用的应当还是最早那一版：%+v", st)
	}
	// A program put there by other means has nothing to prove: the note goes,
	// and the kept program with it.
	if proving, reverted, _ = agent.SettleUpdate(dir, d.exe, "1.2.3"); proving || reverted || platform.Exists(agent.PreviousOf(d.exe)) || agent.ReadUpdate(dir).Pending != nil {
		t.Fatal("程序被别的途径换掉后，不应留着上一版和记录")
	}
	// Nothing to go back to: the service goes on with what it has.
	must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.1.0", To: "9.9.9", Starts: agent.StartLimit}}.Save(dir))
	if proving, reverted, note = agent.SettleUpdate(dir, d.exe, "9.9.9"); proving || reverted || !strings.Contains(note, "无法换回") || agent.ReadUpdate(dir).Pending != nil {
		t.Fatalf("上一版不在时不应假装换回：%q", note)
	}

	// With the real service: a start is counted, and taken back when the
	// service is stopped from outside before it could show anything.
	must(t, os.WriteFile(d.exe, []byte(old), 0755))
	must(t, os.WriteFile(agent.PreviousOf(d.exe), []byte("the one before"), 0755))
	must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current}}.Save(dir))
	// One that ends because the program cannot run this computer stays
	// counted: that is what the count is for.
	for _, name := range []string{"whale.yaml", "ca.crt"} {
		file := filepath.Join(dir, name)
		good := content(file)
		must(t, os.WriteFile(file, []byte("schema: 2\nhub: [\n"), 0600))
		if e := agent.DaemonIn(ctx, dir, d.exe, false); e == nil {
			t.Fatalf("读不了 %s 的程序不应启动", name)
		}
		if st = agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 1 {
			t.Fatalf("读不了 %s 的那次启动应当算数：%+v", name, st)
		}
		must(t, os.WriteFile(file, []byte(good), 0600))
		must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current}}.Save(dir))
	}
	stopped, cancel := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() { ended <- agent.DaemonIn(stopped, dir, d.exe, false) }()
	eventually(t, func() bool { st := agent.ReadUpdate(dir); return st.Pending != nil && st.Pending.Starts == 1 })
	cancel()
	if e := <-ended; e != nil {
		t.Fatalf("后台服务应当正常停下：%v", e)
	}
	if st = agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 0 || !platform.Exists(agent.PreviousOf(d.exe)) {
		t.Fatalf("被停掉的那次启动不应算数：%+v", st)
	}
	// Left running, it reaches the relay: the update is confirmed, and the
	// program kept for going back is deleted.
	d.serve(r)
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if st = agent.ReadUpdate(dir); st.Pending == nil && !platform.Exists(agent.PreviousOf(d.exe)) {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("连上服务器后应当确认更新并删除上一版：%+v", st)
		}
	}
	if content(d.exe) != old {
		t.Fatal("确认更新不应改动程序")
	}
}

// A new version that runs on without the relay gives its start up, but only
// when the hub keeps saying that nothing is wrong with the computer. Where the
// hub explains why the relay does not have it, or cannot be asked, a start
// proves nothing, however long it lasts.
func TestNewVersionGivesUpAStartThatLeadsNowhere(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	start := time.Now()
	minute := func(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }
	// trial is this program as a new version in its first start, with a relay
	// that never has it.
	trial := func() *agent.Keeper {
		t.Helper()
		must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current, Starts: 1}}.Save(dir))
		k := keeps(t, m, d.exe, false)
		k.Update, k.Pending = start.Add(24*time.Hour), true
		return k
	}
	unsettled := func(k *agent.Keeper, why string, at ...int) {
		t.Helper()
		for _, n := range at {
			if k.Tick(ctx, minute(n)) || k.Failed != "" || !k.Pending {
				t.Fatalf("%s（第 %d 分钟）", why, n)
			}
		}
		if st := agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 1 || st.Skip != "" || st.Doubts != 0 {
			t.Fatalf("%s：这次启动不应有结论：%+v", why, st)
		}
	}
	givenUp := func(k *agent.Keeper, why string, at int) {
		t.Helper()
		if !k.Tick(ctx, minute(at)) || k.Failed == "" {
			t.Fatalf("%s（第 %d 分钟）", why, at)
		}
		if st := agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 1 {
			t.Fatalf("这次启动应当算数：%+v", st)
		}
	}
	captain, alice := browser(), browser()
	r.signIn(captain, 1, "captain", "")
	r.signIn(alice, 2001, "alice", "")
	account := func(disabled bool) {
		t.Helper()
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": disabled}, nil); code != 200 {
			t.Fatalf("停用或恢复账号返回 %d", code)
		}
	}
	pause := func(paused bool) {
		t.Helper()
		if code := r.do(alice, "PATCH", "/api/v1/services/"+m.State.Services[0].ID, map[string]bool{"paused": paused}, nil); code != 200 {
			t.Fatalf("暂停或恢复服务返回 %d", code)
		}
	}

	// The hub knows the computer and has nothing against it, every time it is
	// asked over ten minutes, and still the relay does not have it: that is
	// for the program to answer. The start is given up on a fresh answer, not
	// on one that is minutes old.
	k := trial()
	unsettled(k, "还没到时候不应放弃这次启动", 0, 2, 8, 12)
	givenUp(k, "门户一直说这台电脑没有问题而它十分钟连不上中继，应当结束这次启动", 13)

	// The account is switched off. The relay turns the computer away because
	// of that, and the hub says so: the new version is not to blame, for as
	// long as it lasts. Nothing is put back, and the version is not given up.
	account(true)
	k = trial()
	unsettled(k, "账号被停用时不应把连不上算在新版本头上", 0, 2, 7, 12, 17, 30, 120, 600)
	if k.Told != "account_disabled" {
		t.Fatalf("账号被停用应当记进日志：%q", k.Told)
	}
	// Switched on again, the ten minutes begin there, not when the process
	// started: the computer gets its time to come back.
	account(false)
	unsettled(k, "账号恢复后新版本应当重新有十分钟", 605, 610, 614)
	givenUp(k, "账号恢复后门户一直说没有问题而仍然连不上，才应当结束这次启动", 615)

	// One answer in between that explains the silence starts the count again.
	k = trial()
	unsettled(k, "还没到时候不应放弃这次启动", 0, 2, 7)
	account(true)
	unsettled(k, "中间有一次回答说明了原因，就应当重新算起", 12)
	account(false)
	unsettled(k, "重新算起后还没到十分钟", 17, 22, 26)
	givenUp(k, "重新算起满十分钟应当结束这次启动", 27)

	// A service that is paused in the panel explains why that service is not
	// served, and not why the relay does not have the device: the device is let
	// in all the same. So it neither excuses the new version nor, further down,
	// keeps one that works from proving itself.
	r.signIn(alice, 2001, "alice", "")
	pause(true)
	k = trial()
	unsettled(k, "还没到时候不应放弃这次启动", 0, 2, 7, 11)
	givenUp(k, "暂停一个服务不影响设备自己连上，连不上仍然要由新版本负责", 12)
	pause(false)

	// The hub cannot be reached either: the computer has no network.
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	k = trial()
	hub := m.Hub
	m.Hub, _ = agent.NewPortal(dead.URL)
	unsettled(k, "没有网络时不应把连不上算在新版本头上", 0, 2, 7, 12, 17, 30, 120)
	// Something answers that is not a hub: that settles as little.
	lost := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(lost.Close)
	k = trial()
	m.Hub, _ = agent.NewPortal(lost.URL)
	unsettled(k, "门户的回答看不懂时不应把连不上算在新版本头上", 0, 2, 7, 12, 17, 30, 120)
	m.Hub = hub

	// A version that is not on trial is never given up this way.
	k = keeps(t, m, d.exe, false)
	k.Update = start.Add(24 * time.Hour)
	for _, n := range []int{0, 2, 7, 12, 17, 30} {
		if k.Tick(ctx, minute(n)) || k.Failed != "" {
			t.Fatalf("不在确认期的程序不应因为连不上而退出（第 %d 分钟）", n)
		}
	}

	// With the real service and the real relay: while the account is switched
	// off the new version is neither confirmed nor put back, and once it is
	// switched on again the computer is let in and the update is done.
	account(true)
	must(t, os.WriteFile(agent.PreviousOf(d.exe), []byte("the one before"), 0755))
	must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current}}.Save(dir))
	program := content(d.exe)
	d.serve(r)
	eventually(t, func() bool { st := agent.ReadUpdate(dir); return st.Pending != nil && st.Pending.Starts == 1 })
	time.Sleep(time.Second)
	if st := agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 1 || st.Skip != "" || !platform.Exists(agent.PreviousOf(d.exe)) || content(d.exe) != program {
		t.Fatalf("账号被停用期间，新版本应当一直等着：%+v", st)
	}
	if now := agent.Survey(ctx, dir); now.Online || now.Reason != "account_disabled" {
		t.Fatalf("账号被停用时这台电脑不应在线：%s", asText(now))
	}
	account(false)
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if st := agent.ReadUpdate(dir); st.Pending == nil && !platform.Exists(agent.PreviousOf(d.exe)) {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("账号恢复、连上服务器后应当确认更新并删除上一版：%+v", agent.ReadUpdate(dir))
		}
	}
	if content(d.exe) != program {
		t.Fatal("确认更新不应改动程序")
	}
}

// A computer whose services are all paused is still let in as a device: a new
// version there is confirmed like any other.
func TestNewVersionProvesItselfWhileServicesArePaused(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	if code := r.do(alice, "PATCH", "/api/v1/services/"+m.State.Services[0].ID, map[string]bool{"paused": true}, nil); code != 200 {
		t.Fatalf("暂停服务返回 %d", code)
	}
	brisk(t)
	must(t, os.WriteFile(agent.PreviousOf(d.exe), []byte("the one before"), 0755))
	must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current}}.Save(dir))
	program := content(d.exe)
	d.serve(r)
	eventually(t, func() bool { return agent.ReadUpdate(dir).Pending == nil && !platform.Exists(agent.PreviousOf(d.exe)) })
	if st := agent.ReadUpdate(dir); st.Skip != "" || content(d.exe) != program {
		t.Fatalf("服务被暂停不应让新版本被放弃：%+v", st)
	}
	if now := agent.Survey(context.Background(), dir); !now.Online || now.Services[0].State != "paused" {
		t.Fatalf("服务暂停时设备应当照样在线：%s", asText(now))
	}
}

// An account that is switched off does not keep a computer from updating:
// what the hub says then is about the account, not about the new program.
// Once in place the new version waits on trial, and is not put back for the
// relay turning the computer away.
func TestUpdateWhileTheAccountIsSwitchedOff(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	shop := newPress(t, r)
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": true}, nil); code != 200 {
		t.Fatalf("停用账号返回 %d", code)
	}
	// The new program is told the same as the running one.
	old, fresh := content(d.exe), pretend("9.9.9", "hub account_disabled", 1)
	shop.publish("9.9.9", fresh)
	if line := agent.Refresh(ctx, dir, d.exe); !strings.Contains(line, "已下载并校验新版本 9.9.9") {
		t.Fatalf("账号被停用不是新版本的问题，应当照常采用：%q", line)
	}
	st := agent.ReadUpdate(dir)
	if content(d.exe) != fresh || content(agent.PreviousOf(d.exe)) != old || st.Pending == nil || st.Pending.To != "9.9.9" || st.Skip != "" || st.Doubts != 0 {
		t.Fatalf("采用新版本时应当留下上一版和待确认的记录：%+v", st)
	}
	// Its first start, and a long time with the account still off.
	proving, reverted, _ := agent.SettleUpdate(dir, d.exe, "9.9.9")
	if !proving || reverted {
		t.Fatal("新版本的第一次启动应当进入确认期")
	}
	start := time.Now()
	k := keeps(t, m, d.exe, false)
	k.Update, k.Pending = start.Add(240*time.Hour), true
	for _, minute := range []int{0, 2, 7, 12, 17, 60, 600, 6000} {
		if k.Tick(ctx, start.Add(time.Duration(minute)*time.Minute)) || k.Failed != "" || !k.Pending {
			t.Fatalf("账号被停用期间新版本应当一直等着（第 %d 分钟）", minute)
		}
	}
	if st = agent.ReadUpdate(dir); st.Pending == nil || st.Pending.Starts != 1 || st.Skip != "" || content(d.exe) != fresh || content(agent.PreviousOf(d.exe)) != old {
		t.Fatalf("账号被停用期间不应换回上一版，也不应跳过这个版本：%+v", st)
	}
}

// Where no service manager starts the service again, a computer does not
// update itself: it would end for the new version and stay ended. The person
// is told, and updates by hand.
func TestNoUpdateByItselfWhereNothingRestartsTheService(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	newPress(t, r).publish("9.9.9", pretend("9.9.9", "ok", 0))
	due := func() bool {
		k := keeps(t, m, d.exe, false)
		k.Update = time.Now()
		k.Tick(context.Background(), k.Update)
		began := k.Job != nil
		k.Finish()
		return began
	}
	platform.Manager = "windows"
	now := agent.Survey(context.Background(), dir)
	_, shown, _ := typed(t, "status")
	if now.AutoUpdate || due() || !strings.Contains(shown, "有新版本 9.9.9：whale update") {
		t.Fatalf("没有服务管理器时不应自动更新，应当请人自己来：%s\n%s", asText(now), shown)
	}
	if code, out, said := typed(t, "update", "--auto", "on"); code != 0 || said != "" || !strings.Contains(out, "不会自动更新") {
		t.Fatalf("打开自动更新时应当说明它不起作用：%d %q %q", code, out, said)
	}
	code, out, said := typed(t, "update")
	if code != 0 || said != "" || !strings.Contains(out, "已更新到 9.9.9") || !strings.Contains(out, "请再运行一次") || content(d.exe) != pretend("9.9.9", "ok", 0) {
		t.Fatalf("手动更新应当照做，并说明接下来怎么办：%d %q %q", code, out, said)
	}
	platform.Manager = "darwin"
	if now = agent.Survey(context.Background(), dir); !now.AutoUpdate || !due() {
		t.Fatalf("有服务管理器时应当自动更新：%s", asText(now))
	}
}

// Fetching a new version does not hold up the loop that keeps the computer
// connected, and ends when the service does.
func TestUpdateDoesNotHoldUpTheService(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	asked := make(chan struct{}, 8)
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
		asked <- struct{}{}
		<-q.Context().Done()
	}))
	t.Cleanup(slow.Close)
	m.State.Hub = slow.URL
	must(t, m.State.Save(dir))
	m = mustOpen(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	k := keeps(t, m, d.exe, false)
	start := time.Now()
	k.Update = start
	began := time.Now()
	if k.Tick(ctx, start) || k.Job == nil {
		t.Fatal("到了检查更新的时候应当开始检查")
	}
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("没有向门户询问新版本")
	}
	for i := 1; i <= 3; i++ {
		if k.Tick(ctx, start.Add(time.Duration(i)*3*time.Second)) || k.Job == nil {
			t.Fatal("下载还没结束时循环应当照常进行")
		}
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("循环不应等下载：用了 %v", took)
	}
	cancel()
	began = time.Now()
	k.Finish()
	if took := time.Since(began); took > 3*time.Second || k.Job != nil {
		t.Fatalf("服务停下时下载应当随之结束：用了 %v", took)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(d.exe), ".whale-*")); len(left) != 0 {
		t.Fatalf("中断的下载不应留下文件：%v", left)
	}
}

// Where a running program can only be moved aside, a second step that fails
// is followed by putting the program back.
func TestReplacingInTwoSteps(t *testing.T) {
	dir := t.TempDir()
	exe, staged, previous := filepath.Join(dir, "whale.exe"), filepath.Join(dir, "new"), filepath.Join(dir, "whale.exe.old")
	fill := func() {
		must(t, os.WriteFile(exe, []byte("old"), 0755))
		must(t, os.WriteFile(staged, []byte("new"), 0755))
		os.Remove(previous)
	}
	failing := func(which ...int) func(string, string) error {
		n := 0
		return func(from, to string) error {
			if n++; slices.Contains(which, n) {
				return errors.New("access denied")
			}
			return os.Rename(from, to)
		}
	}
	fill()
	must(t, os.WriteFile(previous, []byte("older"), 0755))
	if e := agent.Swap(staged, exe, previous, true, true, os.Rename); e != nil || content(exe) != "new" || content(previous) != "old" || platform.Exists(staged) {
		t.Fatalf("两步替换：%v", e)
	}
	fill()
	if e := agent.Swap(staged, exe, previous, true, true, failing(2)); e == nil || !strings.Contains(e.Error(), "原来的程序已经放回") || content(exe) != "old" || platform.Exists(previous) || content(staged) != "new" {
		t.Fatalf("第二步失败时应当把原来的程序放回去：%v", e)
	}
	fill()
	if e := agent.Swap(staged, exe, previous, true, true, failing(1)); e == nil || content(exe) != "old" || platform.Exists(previous) {
		t.Fatalf("第一步失败时什么都不应改动：%v", e)
	}
	fill()
	if e := agent.Swap(staged, exe, previous, true, true, failing(2, 3)); e == nil || !strings.Contains(e.Error(), "改名为 whale.exe") || content(previous) != "old" {
		t.Fatalf("放不回去时应当说明怎么手动恢复：%v", e)
	}
	// Not to be kept: what is there to go back to stays what it was, and the
	// program that was replaced goes, being run by nobody here.
	aside := exe + ".failed"
	fill()
	must(t, os.WriteFile(previous, []byte("older"), 0755))
	if e := agent.Swap(staged, exe, previous, false, true, os.Rename); e != nil || content(exe) != "new" || content(previous) != "older" || platform.Exists(aside) {
		t.Fatalf("两步替换、不保留：%v", e)
	}
	fill()
	must(t, os.WriteFile(previous, []byte("older"), 0755))
	if e := agent.Swap(staged, exe, previous, false, true, failing(2)); e == nil || content(exe) != "old" || content(previous) != "older" || platform.Exists(aside) {
		t.Fatalf("第二步失败时应当放回去，更早的那一份也不应动：%v", e)
	}
	// One step, as everywhere else: the old program is kept only when asked
	// for, and not left lying about when the new one does not get in.
	other := filepath.Join(dir, ".whale-previous")
	fill()
	if e := agent.Swap(staged, exe, other, true, false, os.Rename); e != nil || content(exe) != "new" || content(other) != "old" {
		t.Fatalf("一步替换并保留上一版：%v", e)
	}
	fill()
	os.Remove(other)
	if e := agent.Swap(staged, exe, other, false, false, os.Rename); e != nil || content(exe) != "new" || platform.Exists(other) {
		t.Fatalf("一步替换、不保留：%v", e)
	}
	fill()
	if e := agent.Swap(staged, exe, other, true, false, failing(1)); e == nil || content(exe) != "old" || platform.Exists(other) {
		t.Fatalf("没换成时不应留下备用的那一份：%v", e)
	}
}

// The check a new program is asked for: it reads this computer's enrolment,
// knocks at the relay, has the hub answer a signed request, and changes
// nothing.
func TestCheckOfANewProgram(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, m := enrolDesk(t, r, "mini")
	ctx := context.Background()
	wait := agent.KnockWait
	t.Cleanup(func() { agent.KnockWait = wait })
	agent.KnockWait = 200 * time.Millisecond
	verdict := func() (string, error) {
		var e error
		out := printed(t, func() { e = agent.SelfCheck(ctx) })
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[len(lines)-1], e
	}
	before := names(t, dir)
	if line, e := verdict(); e != nil || line != "whale-check: ok" {
		t.Fatalf("登记完好的电脑应当通过检查：%q %v", line, e)
	}
	if code, out, said := typed(t, "daemon", "--check"); code != 0 || said != "" || !strings.HasSuffix(out, "whale-check: ok\n") {
		t.Fatalf("whale daemon --check：%d %q %q", code, out, said)
	}
	if after := names(t, dir); !slices.Equal(before, after) {
		t.Fatalf("检查不应改动任何文件：%v → %v", before, after)
	}
	// The relay is not there.
	path := filepath.Join(dir, "whale.yaml")
	good := content(path)
	gone := listener(t)
	elsewhere, e := agent.ReadState(dir)
	must(t, e)
	elsewhere.Relay = gone.Addr().String()
	gone.Close()
	must(t, elsewhere.Save(dir))
	if line, e := verdict(); !errors.Is(e, exit.ErrSaid) || line != "whale-check: relay" {
		t.Fatalf("连不上中继时应当这样报告：%q %v", line, e)
	}
	// What this computer is signed in with cannot be read, or was written by a
	// later version than the one that is asked.
	for _, text := range []string{"schema: 2\nhub: [\n", "schema: 3\n", strings.Replace(good, "schema: 2", "schema: 3", 1)} {
		must(t, os.WriteFile(path, []byte(text), 0600))
		if line, e := verdict(); !errors.Is(e, exit.ErrSaid) || line != "whale-check: state" {
			t.Fatalf("登记读不了时应当这样报告：%q %v", line, e)
		}
		if code, _, _ := typed(t, "daemon", "--check"); code != 1 {
			t.Fatalf("没通过检查时应当以非 0 结束：%d", code)
		}
		if content(path) != text {
			t.Fatal("检查不应改动读不了的登记")
		}
	}
	must(t, os.WriteFile(path, []byte(good), 0600))
	// The account is switched off: the relay still takes the knock, and what
	// the hub says is passed on as it said it.
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	for _, off := range []bool{true, false} {
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": off}, nil); code != 200 {
			t.Fatalf("停用或恢复账号返回 %d", code)
		}
		want := "whale-check: ok"
		if off {
			want = "whale-check: hub account_disabled"
		}
		if line, e := verdict(); errors.Is(e, exit.ErrSaid) != off || line != want {
			t.Fatalf("账号停用=%v 时应当报告 %q：%q %v", off, want, line, e)
		}
	}
	// The hub no longer knows the computer: that is said as the hub said it.
	owner := browser()
	r.signIn(owner, 2001, "alice", "")
	device := "/api/v1/devices/" + m.State.Device.ID
	if code := r.do(owner, "DELETE", device+"/key", nil, nil); code/100 != 2 {
		t.Fatalf("面板里吊销密钥返回 %d", code)
	}
	if line, e := verdict(); !errors.Is(e, exit.ErrSaid) || line != "whale-check: hub device_revoked" {
		t.Fatalf("门户吊销了这台电脑的密钥时应当原样报告：%q %v", line, e)
	}
	if code := r.do(owner, "DELETE", device, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	if line, e := verdict(); !errors.Is(e, exit.ErrSaid) || line != "whale-check: hub device_removed" {
		t.Fatalf("门户不认这台电脑时应当原样报告：%q %v", line, e)
	}
	// A computer that is not enrolled has nothing to check.
	sit(t, "新电脑")
	if line, e := verdict(); e != nil || line != "whale-check: ok" {
		t.Fatalf("没有登记的电脑没有可检查的：%q %v", line, e)
	}
}

// Knocking at the relay tells a relay that turns this computer's certificate
// down from one that waits to hear who is calling.
func TestKnock(t *testing.T) {
	authority := func(name string) (*x509.Certificate, ed25519.PrivateKey) {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
		der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
		must(t, e)
		cert, e := x509.ParseCertificate(der)
		must(t, e)
		return cert, key
	}
	issue := func(ca *x509.Certificate, caKey ed25519.PrivateKey, name string, usage x509.ExtKeyUsage) tls.Certificate {
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			ExtKeyUsage: []x509.ExtKeyUsage{usage}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
		der, e := x509.CreateCertificate(rand.Reader, tmpl, ca, key.Public(), caKey)
		must(t, e)
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	}
	pool := func(c *x509.Certificate) *x509.CertPool {
		p := x509.NewCertPool()
		p.AddCert(c)
		return p
	}
	rootCA, rootKey := authority("relay ca")
	known, knownKey := authority("clients this relay knows")
	other, otherKey := authority("somebody else's clients")
	relay, e := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{issue(rootCA, rootKey, "relay", x509.ExtKeyUsageServerAuth)},
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool(known)})
	must(t, e)
	t.Cleanup(func() { relay.Close() })
	go func() {
		for {
			c, e := relay.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				// Like the relay: it waits to hear who is calling.
				c.Read(make([]byte, 1))
			}()
		}
	}()
	wait := agent.KnockWait
	t.Cleanup(func() { agent.KnockWait = wait })
	agent.KnockWait = 300 * time.Millisecond
	calling := func(cert tls.Certificate) *tunnel.Settings {
		s := &tunnel.Settings{Config: tunnel.Defaults()}
		s.Server, s.Role = relay.Addr().String(), "device"
		s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool(rootCA), Certificates: []tls.Certificate{cert}, ServerName: "127.0.0.1"}
		return s
	}
	ctx := context.Background()
	if e := agent.TryRelay(ctx, calling(issue(known, knownKey, "device", x509.ExtKeyUsageClientAuth))); e != nil {
		t.Fatalf("中继认得的证书应当敲得开门：%v", e)
	}
	if e := agent.TryRelay(ctx, calling(issue(other, otherKey, "device", x509.ExtKeyUsageClientAuth))); e == nil || !strings.Contains(e.Error(), "不接受这台电脑的证书") {
		t.Fatalf("中继不认的证书应当被发现：%v", e)
	}
	stranger := calling(issue(known, knownKey, "device", x509.ExtKeyUsageClientAuth))
	stranger.TLS.RootCAs = pool(other)
	if e := agent.TryRelay(ctx, stranger); e == nil || !strings.Contains(e.Error(), "握手没有成功") {
		t.Fatalf("中继的证书不可信时握手应当失败：%v", e)
	}
	nobody := calling(issue(known, knownKey, "device", x509.ExtKeyUsageClientAuth))
	closed := listener(t)
	nobody.Server, nobody.Dial = closed.Addr().String(), time.Second
	closed.Close()
	if e := agent.TryRelay(ctx, nobody); e == nil || !strings.Contains(e.Error(), "连不上中继") {
		t.Fatalf("中继不在时应当报告连不上：%v", e)
	}
}
