package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

// ErrStopped is what a request reports that was given up because its caller
// was told to stop.
var ErrStopped = errors.New("已取消")

// OfflineError is a request that never got an answer: the network, not the
// hub, is what failed.
type OfflineError struct{ Text string }

func (e *OfflineError) Error() string { return e.Text }

// Certified makes sure an enrolled computer has a certificate the relay takes
// before anything is done about its service: one that has run out, or is about
// to, is renewed here. Where that fails and the certificate is of no use any
// longer, the command ends with what stands in the way. A service started
// without a certificate could only wait for the same thing.
func Certified(ctx context.Context, m *Machine, paint term.Paint, say func(string, ...any)) error {
	const date = "2006-01-02"
	now := time.Now()
	if now.Before(m.Leaf.NotBefore) {
		return fmt.Errorf("这台电脑的证书从 %s 起才有效，而系统时间还没有到那一天。请校准系统时间后再运行 whale login", m.Leaf.NotBefore.Local().Format(date))
	}
	left := m.Leaf.NotAfter.Sub(now)
	if left >= renewForce {
		return nil
	}
	was := m.Leaf.NotAfter.UTC().Format(date)
	e := m.Renew(ctx)
	switch {
	case e == nil && left <= 0:
		say(paint.Lead(term.OK, "这台电脑的证书已于 %s 过期，已经向门户续期，新的证书 %s 到期。"), was, m.Leaf.NotAfter.UTC().Format(date))
		return nil
	case e == nil:
		say(paint.Lead(term.OK, "这台电脑的证书快到期了（%s），已经向门户续期，新的证书 %s 到期。"), was, m.Leaf.NotAfter.UTC().Format(date))
		return nil
	case errors.Is(e, ErrStopped):
		return e
	case left > 0:
		say(paint.Lead(term.Warn, "提示：这台电脑的证书 %s 到期，这次没能续期（%v）。后台服务会继续尝试。"), was, e)
		return nil
	}
	next := "请稍后再运行 whale login"
	switch ReasonOf(e) {
	case "unreachable":
		next = "网络恢复后再运行 whale login；已经装着的后台服务也会自己续期"
	case "rate_limited", "busy", "unavailable":
		next = "请过几分钟再运行 whale login；已经装着的后台服务也会自己续期"
	case "account_disabled":
		next = "账号恢复后再运行 whale login；已经装着的后台服务也会自己续期"
	case "unverified":
		next = "请确认 whale 是最新版本（whale update），再运行 whale login"
	case "clock":
		next = "请校准系统时间后再运行 whale login"
	case "device_removed", "device_revoked":
		next = "请再运行一次 whale login 重新登录"
	}
	return fmt.Errorf("这台电脑的证书已于 %s 过期，向门户续期没有成功：%w\n登记没有改动，后台服务这次没有动。%s", was, e, next)
}

// Browse opens an address in the person's browser and reports whether it had
// one to ask: over SSH, or on a machine without a screen, there is none. Tests
// replace it.
var Browse = func(address string) bool {
	// The machine's service is signed in by an administrator, whose browser
	// is somewhere else as a rule and is not this command's to open.
	if os.Getenv("WHALE_NO_BROWSER") != "" || platform.SystemScope() {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		// Without a session at the screen, open has nowhere to show a window.
		if os.Getenv("SSH_CONNECTION") != "" {
			return false
		}
		return exec.Command("/usr/bin/open", address).Start() == nil //nolint:gosec // G204: the system's own opener, given the hub address this program composed; no shell reads it
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", address).Start() == nil //nolint:gosec // G204: as above
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	return exec.Command("xdg-open", address).Start() == nil //nolint:gosec // G204: as above
}

// ComputerName is what this computer is called in its owner's list. Tests
// replace it.
var ComputerName = func() string {
	name := ""
	if runtime.GOOS == "darwin" {
		if out, e := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output(); e == nil {
			name = strings.TrimSpace(string(out))
		}
	}
	if name == "" {
		name, _ = os.Hostname()
		for _, suffix := range []string{".local", ".lan", ".home"} {
			name = strings.TrimSuffix(name, suffix)
		}
	}
	if r := []rune(name); len(r) > 48 {
		name = string(r[:48])
	}
	if clean, ok := hubapi.CleanName(name, 48); ok {
		return clean
	}
	return "我的电脑"
}

var validShownCode = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)

// signIn has the person in front of this computer approve it in a browser and
// returns the ticket that enrols it.
func signIn(ctx context.Context, p *Portal, name, resume string, replace, named bool, paint term.Paint, say func(string, ...any)) (ticket string, err error) {
	body, _ := json.Marshal(map[string]any{"name": name, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": version.Current, "replace": replace, "named": named, "resume": resume})
	var start struct {
		Secret, Code, URL string
		Interval          int
		Expires           time.Time
	}
	if e := p.Ask(ctx, "/api/v1/cli/start", nil, body, &start); e != nil {
		return "", e
	}
	wantURL := p.Base + "/link?code=" + start.Code
	parsed, perr := url.Parse(start.URL)
	if !hubapi.ValidPoll.MatchString(start.Secret) || !validShownCode.MatchString(start.Code) || perr != nil || start.URL != wantURL || parsed.Scheme != "https" && parsed.Scheme != "http" || strings.ContainsAny(start.URL, " \t\r\n\"'<>\\") {
		return "", errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	how := "请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑："
	if Browse(start.URL) {
		how = "已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开："
	}
	say("%s\n\n  %s\n\n%s  %s\n\n%s", how, paint.Accent(platform.Plain(start.URL)), paint.Dim("验证码"), paint.Bold(platform.Plain(start.Code)), paint.Dim("等待确认…（Ctrl-C 取消）"))
	wait := time.Duration(min(max(start.Interval, 1), 10)) * time.Second
	if v := os.Getenv("WHALE_POLL_MS"); v != "" { // tests do not wait whole seconds
		if ms, e := strconv.Atoi(v); e == nil && ms > 0 {
			wait = time.Duration(ms) * time.Millisecond
		}
	}
	ask, _ := json.Marshal(map[string]string{"secret": start.Secret})
	for failures := 0; ; {
		select {
		case <-ctx.Done():
			return "", errors.New("已取消")
		case <-time.After(wait):
		}
		var got struct{ State, Ticket, Login string }
		if e := p.Ask(ctx, "/api/v1/cli/poll", nil, ask, &got); e != nil {
			if errors.Is(e, ErrStopped) {
				return "", ErrStopped
			}
			var fail *APIError
			if errors.As(e, &fail) && fail.Status == 404 {
				return "", errors.New("等待超时，这次登录已经过期。请重新运行 whale login")
			}
			if failures++; failures > 30 {
				return "", e
			}
			continue
		}
		failures = 0
		switch got.State {
		case "approved":
			if !hubapi.ValidTicket.MatchString(got.Ticket) {
				return "", errors.New("门户的回答格式不对，请确认两边版本一致")
			}
			say(paint.Lead(term.OK, "已确认，账号 %s。"), platform.Plain(got.Login))
			return got.Ticket, nil
		case "refused":
			return "", errors.New("你在浏览器里拒绝了这次登录")
		}
	}
}

// LoginOptions is what whale login was asked for.
type LoginOptions struct {
	Hub, Name  string
	Replace    bool
	Sleep      bool // let the computer idle-sleep even on mains power
	SleepGiven bool // --allow-sleep was written out, with either value
	Foreground bool // sign in only; the person runs "whale daemon" themselves
	stopped    bool // sign in only; the service stays stopped, as "whale stop" left it
	Say        func(string, ...any)
	Paint      term.Paint // how what is said may look where Say puts it
}

// Recheck is how long login waits before it asks the hub a second time
// whether this computer was removed. Tests shorten it.
var Recheck = time.Second

// again asks the hub once more whether it has removed this computer: nothing
// is thrown away on one answer.
func again(ctx context.Context, m *Machine) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(Recheck):
	}
	_, e := m.Status(ctx)
	return Forgotten(e)
}

// Resleep sets whether this computer may idle-sleep on mains power, and
// reports whether that was a change. The running service follows within
// seconds.
func Resleep(dir string, allow bool) (changed bool, err error) {
	err = Amend(dir, func(s *LocalState) (bool, error) {
		changed = s.AllowSleep != allow
		s.AllowSleep = allow
		return changed, nil
	})
	return changed, err
}

// loginLock is the file a login holds for as long as it finds out whether
// this computer is to be enrolled, and enrols it.
const loginLock = "login.lock"

// atLogin is what this process holds while it signs the computer in.
// Clearing the state directory leaves the lock where it is: without it a
// second login would get in beside this one.
var atLogin atomic.Pointer[loginHold]

type loginHold struct {
	path    string      // the lock file
	emptied atomic.Bool // the directory was cleared to be removed, which the lock kept from happening
}

// LoginRetry is how often a login that found another one at work looks
// whether it is its turn. Tests shorten it.
var LoginRetry = 200 * time.Millisecond

// soleLogin waits until this process is the only one that signs the computer
// in dir in. Two that ran side by side would each register with the hub and
// write their keys over each other's. The one that comes second waits, and
// then finds what the first one did.
//
// The lock is a file in the state directory, which is made for it where
// there is none yet. A login that leaves no enrolment behind takes the file
// away again, and the directory as well if it made it: what came to nothing
// leaves nothing. Where the file cannot be made, an enrolment cannot be
// written either, and what comes after says so in its own words.
func soleLogin(ctx context.Context, dir string, say func(string, ...any)) (release func(), err error) {
	hold, made := &loginHold{path: filepath.Join(dir, loginLock)}, false
	for tries := 1; ; tries++ {
		first, e := platform.MakeStateDir(dir)
		if e != nil {
			return func() {}, nil //nolint:nilerr // what comes after says so in its own words, see above
		}
		made = made || first
		give, ok, e := platform.Take(hold.path)
		switch {
		case ok:
			atLogin.Store(hold)
			return sync.OnceFunc(func() {
				atLogin.Store(nil)
				over := !platform.Exists(filepath.Join(dir, StateName))
				give(over)
				if over && (made || hold.emptied.Load()) {
					_ = os.Remove(dir)
				}
			}), nil
		case e != nil && platform.Exists(dir):
			if made {
				_ = os.Remove(dir)
			}
			return func() {}, nil
		}
		// Another login has the lock, or one that came to nothing has just
		// taken the directory away with it.
		if tries == 5 {
			say("这台电脑上另一条 whale 命令正在登录，等它结束…（Ctrl-C 取消）")
		}
		select {
		case <-ctx.Done():
			if made {
				_ = os.Remove(dir)
			}
			return nil, ErrStopped
		case <-time.After(LoginRetry):
		}
	}
}

// Login signs this computer in and sees to it that its service runs. A
// computer that is signed in already stays what it is.
func Login(ctx context.Context, o LoginOptions) (*Standing, error) {
	say, paint := o.Say, o.Paint
	if say == nil {
		say = func(string, ...any) {}
	}
	dir, e := platform.StateDir()
	if e != nil {
		return nil, e
	}
	// Whether this computer is signed in is found out, and changed, by one
	// login at a time.
	release, e := soleLogin(ctx, dir, say)
	if e != nil {
		return nil, e
	}
	defer release()
	var prior *LocalState // what a computer that signed out kept
	m, e := OpenMachine(dir)
	switch {
	case errors.Is(e, ErrNotEnrolled):
	case errors.Is(e, ErrLoggedOut):
		if prior, e = ReadState(dir); e != nil {
			return nil, e
		}
	case e != nil:
		return nil, e
	}
	if o.SleepGiven && runtime.GOOS != "darwin" {
		say(paint.Lead(term.Warn, "--allow-sleep 只在 macOS 上起作用，这里没有用到。"))
	}
	if known := m; known != nil || prior != nil {
		var at string
		if known != nil {
			at = known.State.Hub
		} else {
			at = prior.Hub
		}
		if o.Hub != "" {
			p, e := NewPortal(o.Hub)
			if e != nil {
				return nil, e
			}
			// The same hub at the address it has moved to is not another one.
			if p.Base != at && known != nil && known.Follow(ctx, p.Base) {
				say("门户换了地址：%s（原来是 %s）。这台电脑的登记不变，以后到新地址去问。", platform.Plain(p.Base), platform.Plain(at))
				at = p.Base
			}
			if p.Base != at {
				return nil, fmt.Errorf("这台电脑已经登记在 %s。要换一个门户，请先运行 whale uninstall", at)
			}
		}
	}
	name := "" // what the hub calls this computer, which may have been renamed there
	if m != nil {
		v, e := m.Status(ctx)
		if name = m.State.Device.Name; e == nil && v.Device.Name != "" {
			name = v.Device.Name
		}
		if e == nil {
			// The service goes to the new relay by itself. Somebody who runs this
			// command because the computer cannot be reached does not wait for it.
			was := m.State.Relay
			switch moved, bad := m.Handed(v); {
			case bad != nil:
				return nil, bad
			case moved:
				say("中继换了地址：%s（原来是 %s）。登记和服务都不变，后台服务几秒内自己换过去。", platform.Plain(v.Relay), platform.Plain(was))
			}
		}
		switch {
		case Forgotten(e) && again(ctx, m):
			say(paint.Lead(term.Warn, "这台电脑的登记已经失效（在控制台里被移除），重新登录。它原来接出的服务随设备一起移除了，需要的话登录后重新添加。"))
			if b, e := platform.NewBackground(); e == nil {
				_, _ = b.Remove(false)
			}
			o.Hub = m.State.Hub
			ClearState(dir)
			m = nil
		case Revoked(e):
			say(paint.Lead(term.Warn, "这台电脑的密钥已经被吊销（在控制台里被退出登录，或被另一台电脑接替），重新登录。设备和它的服务都还在。"))
			prior, m = m.State, nil
		}
	}
	if m == nil {
		if _, e = Enlist(ctx, dir, o, prior, say); e != nil {
			return nil, e
		}
	} else {
		if e = Certified(ctx, m, paint, say); e != nil {
			return nil, e
		}
		// The computer is signed in and stays so. What can be changed here is
		// changed, and what was only meant for signing in is said to be unused:
		// an option is never dropped without a word.
		if asked, ok := hubapi.CleanName(o.Name, 48); o.Name != "" && (!ok || asked != name) {
			say(paint.Lead(term.Warn, "这台电脑已经登录为“%s”。改名请用 whale device rename，--name 这次没有用到。"), platform.Plain(name))
		}
		if o.Replace {
			say(paint.Lead(term.Warn, "--replace 只在登录时用来接替账号里同名的设备。这台电脑已经登录，这次没有用到。"))
		}
	}
	// What follows is the same for every login that runs, and changes the
	// state under its own lock.
	release()
	if o.SleepGiven && runtime.GOOS == "darwin" {
		changed, e := Resleep(dir, o.Sleep)
		switch {
		case e != nil:
			return nil, e
		case changed && o.Sleep:
			say(paint.Lead(term.OK, "已改为：接着电源时也允许这台电脑闲置睡眠（睡着后连不上）。后台服务几秒内自己换用。"))
		case changed:
			say(paint.Lead(term.OK, "已改为：接着电源时不让这台电脑闲置睡眠。后台服务几秒内自己换用。"))
		}
	}
	// What was asked for about the service is remembered for the commands
	// that come later.
	switch {
	case o.stopped:
		Park(dir, ParkedStopped)
	case o.Foreground:
		Park(dir, ParkedManual)
	default:
		Park(dir, "")
	}
	if !o.Foreground && !o.stopped {
		b, e := platform.NewBackground()
		if e == nil {
			e = b.Ensure()
		}
		switch {
		case errors.Is(e, platform.ErrNoService):
			say(paint.Lead(term.Warn, "%v。\n请让下面这条命令一直运行（例如放进你自己的服务管理器）：\n  %s daemon"), e, platform.Quoted(b.Exe))
			return Survey(ctx, dir), nil
		case e != nil:
			return nil, e
		}
		if runtime.GOOS == "linux" && !b.Machine() && !platform.Lingering() {
			say(paint.Lead(term.Warn, "提示：要让它在你退出登录后继续运行，请执行一次 sudo loginctl enable-linger %s"), os.Getenv("USER"))
		}
	}
	// The service needs a moment to reach the relay.
	var now *Standing
	for end := time.Now().Add(ReachWait); ; {
		now = Survey(ctx, dir)
		if o.Foreground || o.stopped || now.Online || now.Problem != "" || !time.Now().Before(end) {
			break
		}
		select {
		case <-ctx.Done():
			return now, nil
		case <-time.After(500 * time.Millisecond):
		}
	}
	return now, nil
}

// ReachWait is how long login waits for the service it has just started to
// reach the relay, before it reports what it sees. Tests shorten it.
var ReachWait = 20 * time.Second

// Enlist signs this computer in: with an API key from the environment, or
// with the approval of the person in front of it. prior is what a computer
// that signed out has kept: it takes its old place again, and what it
// offered there with it.
func Enlist(ctx context.Context, dir string, o LoginOptions, prior *LocalState, say func(string, ...any)) (*Machine, error) {
	address := o.Hub
	if prior != nil {
		address = prior.Hub
	}
	if address == "" {
		address = os.Getenv("WHALE_HUB")
	}
	if address == "" {
		address = OfficialHub
	}
	p, e := NewPortal(address)
	if e != nil {
		return nil, e
	}
	defer p.Client.CloseIdleConnections()
	if prior == nil {
		if e = roomFor(dir); e != nil {
			return nil, e
		}
	}
	name, named, resume := ComputerName(), o.Name != "", ""
	if prior != nil {
		name, resume = prior.Device.Name, prior.Device.ID
	}
	if named {
		var ok bool
		if name, ok = hubapi.CleanName(o.Name, 48); !ok {
			return nil, exit.Misuse("name 需要 1–48 个字符")
		}
	}
	bearer := strings.TrimSpace(os.Getenv("WHALE_KEY"))
	if bearer != "" && !hubapi.ValidKey.MatchString(bearer) {
		return nil, errors.New("环境变量 WHALE_KEY 不是有效的 API 密钥（形如 wbk_…）")
	}
	// Said before anything is sent: whoever minds can still stop here.
	say("登录时会把这台电脑的基本情况（系统、版本、时区等）告诉门户，出了问题好查原因。具体有哪些，运行 whale facts 就能看到。")
	if bearer == "" {
		// A computer that had a place is not given another one without a word:
		// where its services lead would be lost with the old one.
		if bearer, e = signIn(ctx, p, name, resume, o.Replace, named || prior != nil, o.Paint, say); e != nil {
			return nil, e
		}
	}
	out, key, e := p.register(ctx, bearer, map[string]any{"name": name, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": version.Current,
		"replace": o.Replace, "unique": !named && prior == nil, "resume": resume, "facts": Facts(prior, o.Foreground)})
	if e != nil {
		return nil, e
	}
	s := &LocalState{Schema: StateSchema, Hub: p.Base, Relay: out.Server, Device: LocalDevice{ID: out.Device.ID, Name: out.Device.Name},
		Account: out.Account, Pool: out.Pool, At: time.Now().UTC().Truncate(time.Second), AllowSleep: o.Sleep}
	back := prior != nil && prior.Device.ID == out.Device.ID
	if back {
		// The same device as before. What it offered is still on the hub, and
		// where each of those leads was kept here.
		s.Update, s.Extra = prior.Update, prior.Extra
		if !o.SleepGiven {
			s.AllowSleep = prior.AllowSleep
		}
		for _, v := range prior.Services {
			if slices.ContainsFunc(out.Device.Services, func(r ServiceSeen) bool { return r.ID == v.ID }) {
				s.Services = append(s.Services, v)
			}
		}
	}
	switch {
	case back:
		e = resettle(dir, s, key, out)
	default:
		// What this computer kept about a place that is gone means nothing in
		// the new one, and whatever an earlier, removed enrolment left behind
		// makes way as well. The directory itself stays as it is.
		if left := vacate(dir); len(left) > 0 {
			e = fmt.Errorf("目录 %s 里有不属于本程序的文件（%s），请先移走", dir, platform.Plain(strings.Join(left, "、")))
		} else {
			e = settle(dir, s, key, out)
		}
	}
	if e != nil {
		// What the hub has just registered cannot be kept here. It is taken
		// back, so that no device without a key stays on the account. A place
		// that was taken up again is only given up again: what it offers stays.
		if withdraw(ctx, p, key, out, back) == nil {
			return nil, fmt.Errorf("%w\n登录没能保存在这台电脑上，门户上的登记已经撤销", e)
		}
		return nil, fmt.Errorf("%w\n登录没能保存在这台电脑上。门户上留下了一台没有用的设备“%s”，请到 %s/app 移除", e, platform.Plain(out.Device.Name), p.Base)
	}
	switch {
	case back && len(s.Services) > 0:
		say(o.Paint.Lead(term.OK, "已重新登录：%s，原来的 %d 个服务接着用。"), platform.Plain(out.Device.Name), len(s.Services))
	case prior != nil && !back:
		// Whether the old one is still in the account is not known here: it
		// may have been removed, or its place may have gone to another computer.
		say(o.Paint.Lead(term.OK, "已登录：%s。这是账号里的一台新设备，还没有服务。原来的设备“%s”如果还在账号里，它的服务不会搬过来；不再需要的话请到 %s/app 移除。"),
			platform.Plain(out.Device.Name), platform.Plain(prior.Device.Name), p.Base)
	default:
		say(o.Paint.Lead(term.OK, "已登录：%s"), platform.Plain(out.Device.Name))
	}
	return OpenMachine(dir)
}

// withdraw takes back an enrolment the hub has just made, with the key it was
// made for: the device is removed, or with keep only its key is given up.
func withdraw(ctx context.Context, p *Portal, key ed25519.PrivateKey, out *enrolled, keep bool) error {
	block, _ := pem.Decode([]byte(out.Certificate))
	if block == nil {
		return errors.New("门户签发的证书无法解析")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return e
	}
	m := &Machine{State: &LocalState{Device: LocalDevice{ID: out.Device.ID}}, Key: key, Leaf: leaf, Hub: p}
	// Also when the person has just pressed Ctrl-C: that is no reason to leave
	// the registration behind.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if keep {
		return m.Call(ctx, "/api/v1/device/logout", nil, nil)
	}
	return m.Call(ctx, "/api/v1/device/leave", nil, nil)
}

// Logout gives up this computer's key. The device stays in the account with
// what it offers, and this computer keeps where each of those leads: signing
// in again takes everything up where it was. It reports what it did.
func Logout(ctx context.Context, force bool) (done []string, err error) {
	dir, e := platform.StateDir()
	if e != nil {
		return nil, e
	}
	m, e := OpenMachine(dir)
	switch {
	case errors.Is(e, ErrLoggedOut):
		return []string{"这台电脑已经是退出登录的状态。"}, nil
	case e != nil:
		return nil, e
	}
	defer m.Hub.Client.CloseIdleConnections()
	told := m.Call(ctx, "/api/v1/device/logout", nil, nil)
	switch {
	case told == nil || Forgotten(told) || Revoked(told):
		done = append(done, "门户已经吊销这台电脑的密钥。设备“"+platform.Plain(m.State.Device.Name)+"”和它的服务留在账号里，等这台电脑（或接替它的电脑）再次登录。")
	case !force:
		return nil, fmt.Errorf("没能通知门户（%w），什么都没有改动。\n网络恢复后再试；确实只想在这台电脑上退出，请加 --force：密钥会从本机删除，下次登录需要加 --replace", told)
	default:
		done = append(done, "没能通知门户（"+told.Error()+"）。本机的密钥照样删除；门户那边还记着它，下次登录请加 --replace。")
	}
	if b, e := platform.NewBackground(); e == nil {
		if gone, e := b.Remove(false); e != nil {
			done = append(done, "后台服务没有完全停止："+e.Error())
		} else if len(gone) > 0 {
			done = append(done, "已停止后台服务。")
		}
	}
	// A computer whose state was still in the layout of 0.3 gets the one of
	// today first: what is kept has to be readable without the key.
	if e = Amend(dir, func(*LocalState) (bool, error) { return false, nil }); e != nil {
		return done, e
	}
	for _, name := range []string{"identity.key", "identity.crt"} {
		if e := platform.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
			return done, fmt.Errorf("本机的密钥文件 %s 没能删除，请手动删除", filepath.Join(dir, name))
		}
	}
	done = append(done, "已删除本机的密钥。服务的设置（各自接到哪里）还留着，whale login 之后接着用；要连这些也删掉，运行 whale uninstall。")
	return done, nil
}
