package integration

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

const day = 24 * time.Hour

// reissue replaces the certificate of the computer enrolled in dir with one
// the hub issued for the same key at another time: what a computer holds
// that was away for long, or whose clock is wrong.
func (r *hubRig) reissue(dir string, from, until time.Time) {
	r.t.Helper()
	r.reissueAs(dir, from, until, r.hub.CA)
}

// reissueAs is reissue by the given authority, or with none by the computer's
// own key: a certificate the hub never saw.
func (r *hubRig) reissueAs(dir string, from, until time.Time, ca *tunnel.Authority) {
	r.t.Helper()
	m := mustOpen(r.t, dir)
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 100))
	must(r.t, e)
	tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: m.State.Device.ID}, NotBefore: from, NotAfter: until,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	if ca == nil {
		ca = &tunnel.Authority{Cert: tmpl, Key: m.Key}
	}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, m.Key.Public(), ca.Key)
	must(r.t, e)
	must(r.t, os.WriteFile(filepath.Join(dir, "identity.crt"), tunnel.Encode("CERTIFICATE", der), 0600))
}

// outage stands between this test's computers and the hub. While it lasts,
// what they ask about themselves fails as it does without a network. It also
// counts how often a new certificate was asked for.
type outage struct {
	inner    http.RoundTripper
	all      atomic.Bool  // nothing a computer asks gets through
	renewal  atomic.Bool  // only asking for a certificate fails
	renewals atomic.Int64 // how often one was asked for, answered or not
}

func (o *outage) RoundTrip(q *http.Request) (*http.Response, error) {
	if strings.HasPrefix(q.URL.Path, "/api/v1/device/") {
		renew := strings.HasSuffix(q.URL.Path, "/renew")
		if renew {
			o.renewals.Add(1)
		}
		if o.all.Load() || renew && o.renewal.Load() {
			return nil, errors.New("network is unreachable")
		}
	}
	return o.inner.RoundTrip(q)
}

// lineOut puts an outage, which has not begun, in the way of every request this
// test makes. It is called before anything of the test runs.
func lineOut(t *testing.T) *outage {
	o := &outage{inner: http.DefaultTransport}
	http.DefaultTransport = o
	t.Cleanup(func() { http.DefaultTransport = o.inner })
	return o
}

// transcript collects what the program writes to its log during a test.
type transcript struct {
	mu   sync.Mutex
	text strings.Builder
}

func (j *transcript) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.text.Write(p)
}

// count reports how many lines of the log so far contain what.
func (j *transcript) count(what string) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return strings.Count(j.text.String(), what)
}

func overhear(t *testing.T) *transcript {
	j := &transcript{}
	old := log.Writer()
	log.SetOutput(j)
	t.Cleanup(func() { log.SetOutput(old) })
	return j
}

// brisk has the service look around, and try a renewal again, as often as a
// test can wait for.
func brisk(t *testing.T) {
	every, retry, most := agent.LoopEvery, agent.RenewRetry, agent.RenewRetryMax
	t.Cleanup(func() { agent.LoopEvery, agent.RenewRetry, agent.RenewRetryMax = every, retry, most })
	agent.LoopEvery, agent.RenewRetry, agent.RenewRetryMax = 40*time.Millisecond, 40*time.Millisecond, 200*time.Millisecond
}

// A computer that was away for longer than its certificate lasts comes back
// by itself: the service asks the hub for a new one before it does anything
// else, and waits where it is for as long as the hub cannot be asked.
func TestServiceRenewsACertificateThatRanOut(t *testing.T) {
	net := lineOut(t)
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	ctx := context.Background()
	brisk(t)
	d.tune()
	online := func() bool { return agent.Survey(ctx, dir).Online }
	// The relay learns that a service has ended a moment after it has. Until
	// then the hub still calls the computer online, and a wait for "online"
	// that began at once would be over before the next start had done a thing.
	gone := func() {
		t.Helper()
		eventually(t, func() bool { return !online() })
	}
	left := func() time.Duration { return time.Until(mustOpen(t, dir).Leaf.NotAfter) }
	now := time.Now()

	// With time left it starts as it always did: the hub is not asked for
	// anything first.
	before := tunnel.Pin(mustOpen(t, dir).Leaf)
	s := d.start()
	eventually(t, online)
	if e := s.stop(); e != nil || net.renewals.Load() != 0 || tunnel.Pin(mustOpen(t, dir).Leaf) != before {
		t.Fatalf("证书还有效时启动不应去续期：%v，问了 %d 次", e, net.renewals.Load())
	}
	gone()

	// Run out a month ago. Before, the service ended on that and was started
	// again every few seconds, for good.
	r.reissue(dir, now.Add(-400*day), now.Add(-35*day))
	if left() > 0 || mustOpen(t, dir).Usable(now) {
		t.Fatal("这张证书应当已经过期，中继也不会接纳它")
	}
	s = d.start()
	eventually(t, online)
	if net.renewals.Load() != 1 || left() < 300*day || s.exited() {
		t.Fatalf("证书过期的电脑应当先续期再启动：问了 %d 次，还剩 %v", net.renewals.Load(), left())
	}
	if e := s.stop(); e != nil {
		t.Fatalf("后台服务应当正常停下：%v", e)
	}
	gone()

	// About to run out: renewed first as well, so that the tunnel does not
	// start with a certificate it has to replace a moment later.
	r.reissue(dir, now.Add(-362*day), now.Add(3*day))
	s = d.start()
	eventually(t, online)
	if net.renewals.Load() != 2 || left() < 300*day {
		t.Fatalf("证书快到期的电脑应当先续期再启动：问了 %d 次，还剩 %v", net.renewals.Load(), left())
	}
	must(t, s.stop())
	gone()

	// Run out, and the hub cannot be reached. The service does not end. It
	// tries again and again, and says in status what it is waiting for.
	r.reissue(dir, now.Add(-400*day), now.Add(-35*day))
	net.all.Store(true)
	s = d.start()
	eventually(t, func() bool { return net.renewals.Load() >= 6 })
	if s.exited() || left() > 0 {
		t.Fatal("证书过期而门户连不上时，后台服务应当留在原地重试，不应退出")
	}
	waiting := agent.Survey(ctx, dir)
	if waiting.Online || !waiting.Expired || waiting.Reason != "unreachable" || !strings.Contains(asText(waiting), `"certificateExpired":true`) {
		t.Fatalf("状态里应当写明证书已经过期：%s", asText(waiting))
	}
	// The hub is back: renewed, and connected.
	net.all.Store(false)
	eventually(t, online)
	if left() < 300*day || s.exited() {
		t.Fatalf("门户恢复后应当续上证书并接上：还剩 %v", left())
	}
	now2 := agent.Survey(ctx, dir)
	if now2.Expired || strings.Contains(asText(now2), "certificateExpired") {
		t.Fatalf("续期之后状态里不应再说证书过期：%s", asText(now2))
	}
	must(t, s.stop())

	// A clock that is far behind: the certificate has not begun yet. Nothing
	// can be renewed, and the service waits for the clock. Then a certificate
	// that is good turns up on disk, as whale login leaves one: it is taken up.
	r.reissue(dir, now.Add(day), now.Add(300*day))
	asked := net.renewals.Load()
	s = d.start()
	time.Sleep(10 * agent.LoopEvery)
	if s.exited() || net.renewals.Load() != asked {
		t.Fatalf("证书还没生效时后台服务应当等着，既不退出也不去续期：问了 %d 次", net.renewals.Load()-asked)
	}
	r.reissue(dir, now.Add(-time.Hour), now.Add(400*day))
	eventually(t, online)
	if s.exited() || net.renewals.Load() != asked {
		t.Fatal("磁盘上换成了有效的证书，后台服务应当直接用它")
	}
	must(t, s.stop())
}

// How a renewal that failed is tried again depends on how much time is left,
// and on whether waiting can help.
func TestRenewalPressesWhenTheCertificateRunsOut(t *testing.T) {
	net := lineOut(t)
	said := overhear(t)
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	ctx := context.Background()
	start := time.Now()
	minute := func(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }
	keeper := func() *agent.Keeper {
		k := keeps(t, mustOpen(t, dir), d.exe, false)
		k.Update, k.Renewal = start.Add(240*time.Hour), start
		return k
	}
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	account := func(disabled bool) {
		t.Helper()
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": disabled}, nil); code != 200 {
			t.Fatalf("停用或恢复账号返回 %d", code)
		}
	}

	// Weeks left: one that fails waits for the next round, hours away, and
	// only an idle moment is used for it.
	r.reissue(dir, start.Add(-340*day), start.Add(20*day))
	net.all.Store(true)
	k := keeper()
	if k.Tick(ctx, minute(0)); net.renewals.Load() != 0 {
		t.Fatal("还有几周才到期时，不空闲就不必续期")
	}
	if k.Tick(ctx, minute(2)); net.renewals.Load() != 1 || k.Renewal != minute(2).Add(agent.UpdateEvery) {
		t.Fatalf("还有几周才到期时，续期失败等下一轮再试：%v", k.Renewal.Sub(minute(2)))
	}

	// Run out: tried again after seconds, then minutes, and never further
	// apart than that.
	r.reissue(dir, start.Add(-400*day), start.Add(-35*day))
	k = keeper()
	at := minute(0)
	for i, want := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute} {
		asked := net.renewals.Load()
		if k.Tick(ctx, at) || net.renewals.Load() != asked+1 || k.Renewal.Sub(at) != want {
			t.Fatalf("证书过期后第 %d 次续期失败，应当 %v 后再试：%v", i+1, want, k.Renewal.Sub(at))
		}
		// Not before its time.
		if k.Tick(ctx, at.Add(want-time.Second)); net.renewals.Load() != asked+1 {
			t.Fatalf("第 %d 次之后不应提前再试", i+1)
		}
		at = at.Add(want)
	}
	if n := said.count("证书续期没有成功"); n != 2 || k.Refused == "" {
		t.Fatalf("同一个原因只写一次日志：前后两台各一行，一共 %d 行", n)
	}
	// The account is switched off. Asking more often would change nothing.
	net.all.Store(false)
	account(true)
	if k.Tick(ctx, at); k.Renewal.Sub(at) != agent.AskEvery || k.Retry != 0 || agent.ReasonOf(k.Machine.Renew(ctx)) != "account_disabled" {
		t.Fatalf("账号被停用时续期应当隔几分钟再试：%v", k.Renewal.Sub(at))
	}
	if !platform.Exists(filepath.Join(dir, "whale.yaml")) || said.count("证书续期没有成功") != 3 {
		t.Fatalf("续期被拒绝不应清理登记，换了原因写一行日志：%d 行", said.count("证书续期没有成功"))
	}
	// Switched on again: renewed, and from then on there is nothing pressing.
	account(false)
	at = at.Add(agent.AskEvery)
	if k.Tick(ctx, at); time.Until(k.Machine.Leaf.NotAfter) < 300*day || k.Renewal != at.Add(agent.UpdateEvery) || k.Retry != 0 || k.Refused != "" || said.count("证书已续期") != 1 {
		t.Fatalf("账号恢复后应当续上证书：还剩 %v", time.Until(k.Machine.Leaf.NotAfter))
	}
	asked := net.renewals.Load()
	if k.Tick(ctx, at.Add(24*time.Hour)); net.renewals.Load() != asked {
		t.Fatal("证书续上之后不应再去续期")
	}

	// A new version on trial is not blamed for a certificate that ran out:
	// the relay turns the computer away for that, whatever the hub says. Once
	// the certificate is good, the ten minutes begin.
	r.reissue(dir, start.Add(-400*day), start.Add(-35*day))
	net.renewal.Store(true)
	must(t, agent.UpdateState{Pending: &agent.UpdatePending{From: "0.2.9", To: version.Current, Starts: 1}}.Save(dir))
	k = keeper()
	k.Pending = true
	for _, n := range []int{0, 2, 7, 12, 17, 60} {
		if k.Tick(ctx, minute(n)) || k.Failed != "" || !k.Pending {
			t.Fatalf("证书过期时不应把连不上算在新版本头上（第 %d 分钟）", n)
		}
	}
	net.renewal.Store(false)
	for _, n := range []int{65, 70, 75, 79} {
		if k.Tick(ctx, minute(n)) || k.Failed != "" {
			t.Fatalf("证书续上之后新版本应当重新有十分钟（第 %d 分钟）", n)
		}
	}
	if time.Until(k.Machine.Leaf.NotAfter) < 300*day {
		t.Fatal("证书应当已经续上")
	}
	if !k.Tick(ctx, minute(80)) || k.Failed == "" {
		t.Fatal("证书续上之后门户一直说没有问题而仍然连不上，才应当结束这次启动")
	}
	must(t, agent.UpdateState{}.Save(dir))

	// Removed in the panel while the certificate had run out. The renewal is
	// turned down for it at once, but one answer ends nothing: the same three
	// answers over ten minutes are needed as for any other computer.
	r.reissue(dir, start.Add(-400*day), start.Add(-35*day))
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+mustOpen(t, dir).State.Device.ID, nil, nil); code != 204 {
		t.Fatalf("面板里移除返回 %d", code)
	}
	k = keeper()
	for _, n := range []int{0, 2, 7, 11} {
		if k.Tick(ctx, minute(n)) || !platform.Exists(filepath.Join(dir, "whale.yaml")) {
			t.Fatalf("门户只说了 %d 次已移除时不应清理登记（第 %d 分钟）", k.Denied, n)
		}
	}
	if k.Denied != 2 || !agent.Forgotten(k.Machine.Renew(ctx)) {
		t.Fatalf("续期被拒绝不算进确认的次数：%d", k.Denied)
	}
	if !k.Tick(ctx, minute(12)) || platform.Exists(filepath.Join(dir, "whale.yaml")) {
		t.Fatal("门户十分钟里三次都说已移除，才清理登记")
	}
}

// whale login renews a certificate that has run out before it does anything
// about the service, and when it cannot, says what stands in the way instead
// of starting a service that could only wait.
func TestLoginRenewsACertificateThatRanOut(t *testing.T) {
	net := lineOut(t)
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	wait := agent.ReachWait
	t.Cleanup(func() { agent.ReachWait = wait })
	agent.ReachWait = 100 * time.Millisecond
	now := time.Now()
	left := func() time.Duration { return time.Until(mustOpen(t, dir).Leaf.NotAfter) }
	expire := func() { r.reissue(dir, now.Add(-400*day), now.Add(-35*day)) }
	captain := browser()
	r.signIn(captain, 1, "captain", "")
	account := func(disabled bool) {
		t.Helper()
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]bool{"disabled": disabled}, nil); code != 200 {
			t.Fatalf("停用或恢复账号返回 %d", code)
		}
	}

	// With time left nothing is asked for.
	code, out, said := typed(t, "login")
	if code != 0 || said != "" || !d.live || net.renewals.Load() != 0 || strings.Contains(out, "已经向门户续期") || !strings.Contains(out, "到期前自动续期") {
		t.Fatalf("证书还有效时 whale login 不应去续期：%d %q %q", code, out, said)
	}
	if code, _, _ = typed(t, "stop"); code != 0 || d.live {
		t.Fatal("停止后台服务")
	}

	// Run out, and the hub cannot be reached: the command ends with that, and
	// the service is left as it was.
	expire()
	net.all.Store(true)
	code, out, said = typed(t, "login")
	if code != exit.Offline || d.live || d.ran("launchctl bootstrap") != 1 || left() > 0 {
		t.Fatalf("证书过期又续不上时不应去装后台服务：%d %q %q", code, out, said)
	}
	for _, want := range []string{"证书已于", "过期", "续期没有成功", "连不上门户", "登记没有改动", "网络恢复后再运行 whale login"} {
		if !strings.Contains(said, want) {
			t.Fatalf("应当说明证书过期、为什么续不上、接下来怎么办，缺少 %q：%q", want, said)
		}
	}
	if now := mustOpen(t, dir); now.State.Device.ID != m.State.Device.ID || !now.Key.Equal(m.Key) || agent.Parked(dir) != agent.ParkedStopped {
		t.Fatal("续不上证书时登记和之前的选择都不应改动")
	}
	if code, out, _ = typed(t, "status"); code != 0 || !strings.Contains(out, "已经过期") || !strings.Contains(out, "whale login") {
		t.Fatalf("状态里应当写明证书已经过期：%q", out)
	}

	// The hub is back: renewed first, then the service.
	net.all.Store(false)
	code, out, said = typed(t, "login")
	if code != 0 || said != "" || !d.live || d.ran("launchctl bootstrap") != 2 || left() < 300*day {
		t.Fatalf("证书过期的电脑，whale login 应当先续期再装后台服务：%d %q %q", code, out, said)
	}
	if !strings.Contains(out, "证书已于") || !strings.Contains(out, "已经向门户续期") || strings.Contains(out, "已经过期") {
		t.Fatalf("应当说明证书续过期了：%q", out)
	}

	// The account is switched off: that is what is said.
	expire()
	account(true)
	code, _, said = typed(t, "login", "--no-service")
	if code != exit.Denied || left() > 0 || !strings.Contains(said, "续期没有成功") || !strings.Contains(said, "账号") || !strings.Contains(said, "账号恢复后再运行 whale login") {
		t.Fatalf("账号被停用时应当说明证书为什么续不上：%d %q", code, said)
	}
	account(false)

	// About to run out. Renewed when that works, and when it does not the
	// command goes on: the certificate is still good, and the service will
	// try again.
	asked := net.renewals.Load()
	r.reissue(dir, now.Add(-362*day), now.Add(3*day))
	net.all.Store(true)
	code, out, said = typed(t, "login")
	if code != 0 || said != "" || !d.live || net.renewals.Load() != asked+1 || !strings.Contains(out, "这次没能续期") || !strings.Contains(out, "后台服务会继续尝试") || left() > 4*day {
		t.Fatalf("证书快到期而续不上时，whale login 应当说明并照常进行：%d %q %q", code, out, said)
	}
	net.all.Store(false)
	code, out, said = typed(t, "login")
	if code != 0 || said != "" || !strings.Contains(out, "快到期了") || !strings.Contains(out, "已经向门户续期") || left() < 300*day {
		t.Fatalf("证书快到期时 whale login 应当顺手续期：%d %q %q", code, out, said)
	}

	// A clock that is far behind.
	r.reissue(dir, now.Add(day), now.Add(300*day))
	asked = net.renewals.Load()
	code, _, said = typed(t, "login")
	if code != 1 || net.renewals.Load() != asked || !strings.Contains(said, "校准系统时间") {
		t.Fatalf("证书还没生效时应当提示校准时间：%d %q", code, said)
	}

	// Start stands before the same question, and answers it the same way.
	expire()
	net.all.Store(true)
	starts := d.ran("launchctl bootstrap")
	must(t, os.Remove((&platform.Background{Home: d.home}).Plist()))
	d.live = false
	if code, _, said = typed(t, "start"); code != exit.Offline || d.live || d.ran("launchctl bootstrap") != starts || !strings.Contains(said, "登记没有改动") {
		t.Fatalf("证书过期又续不上时 whale start 也不应装后台服务：%d %q", code, said)
	}
	net.all.Store(false)

	// The hub does not take the certificate for one of its own. What to do
	// about that is said with commands that exist.
	r.reissueAs(dir, now.Add(-400*day), now.Add(-35*day), nil)
	code, _, said = typed(t, "login")
	if code != exit.Denied || d.live || !strings.Contains(said, "（whale update）") || !strings.Contains(said, "登记没有改动") {
		t.Fatalf("门户不认可这张证书时应当说明怎么办：%d %q", code, said)
	}
}

// A program asked whether it could run this computer does not fail for a
// certificate that ran out: the one at work can do no more with it.
func TestCheckWithACertificateThatRanOut(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, _ := enrolDesk(t, r, "mini")
	now := time.Now()
	r.reissue(dir, now.Add(-400*day), now.Add(-35*day))
	var e error
	out := printed(t, func() { e = agent.SelfCheck(context.Background()) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if line := lines[len(lines)-1]; !errors.Is(e, exit.ErrSaid) || line != "whale-check: relay" {
		t.Fatalf("证书过期时应当报告连不上中继，而不是读不了本机的登记：%q %v", line, e)
	}
	// Which is no reason to give a version up, while the service at work is
	// not connected either.
	if agent.Judge("relay", "", false, "") != agent.CheckUnsure {
		t.Fatal("后台服务自己也没连上时，这样的结果不应算在新版本头上")
	}
}

// A computer that was away for longer than its certificate lasts can still
// give its key up and be taken out of the account, without renewing first:
// neither gives it anything. Whatever else it asks waits for the renewal.
func TestComputerWithACertificateThatRanOutCanStillLeave(t *testing.T) {
	r := hubStage(t, nil)
	_, dir, m := enrolDesk(t, r, "mini")
	ctx, now := context.Background(), time.Now()
	r.reissue(dir, now.Add(-400*day), now.Add(-35*day))
	late := mustOpen(t, dir)
	refused(t, late.Call(ctx, "/api/v1/device/devices", nil, nil), 401, "expired")
	if _, e := agent.Logout(ctx, false); e != nil {
		t.Fatalf("证书过期的电脑应当还能退出登录：%v", e)
	}
	r.hub.Mu.RLock()
	kept := r.hub.Devices[m.State.Device.ID]
	held := kept != nil && kept.Fingerprint != ""
	r.hub.Mu.RUnlock()
	if kept == nil || held {
		t.Fatalf("退出登录之后设备应当留在账号里、密钥作废：%+v", kept)
	}
}
