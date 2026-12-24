package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// What a person types on a computer that offers something:
//
//	whale login               sign this computer in to a hub, once
//	whale service add ssh     offer what listens on its port 22
//	whale status              see what it offers and how that is doing
//
// and on a computer that wants to reach it:
//
//	whale connect ssh         a local port that leads there
//
// A service that speaks HTTP or WebSocket can be given an address that needs
// no program on the other side at all.

// OfficialHub is where a freshly installed program signs in.
var OfficialHub = "https://bridge.birditch.net"

// stateFiles are the names this program writes into its state directory.
// Only these, and what it leaves beside them while writing, are ever deleted
// from it.
var stateFiles = []string{"whale.yaml", "state.lock", "bridge.yaml", "identity.key", "identity.crt", "ca.crt", "issuer.crt", "join.json", "update.json", "no-service", "daemon.lock"}

// logFiles are the service's log and the cut-off end kept beside it.
var logFiles = []string{"whale.log", "whale.log.1"}

// own reports whether a name is one this program made: a file from the list,
// or the copy it writes beside one before putting it in place.
func own(name string, list []string) bool {
	for _, f := range list {
		if name == f || name == f+".new" || strings.HasPrefix(name, "."+f+".whale-") {
			return true
		}
	}
	return false
}

// clearDir deletes this program's files from one of its directories, and the
// directory itself once nothing is left in it but Finder's note about how to
// show it. inner names subdirectories that are this program's as well. It
// reports whether anything went, and which names stayed because they are
// somebody else's: a directory given with WHALE_HOME may hold more than this
// program put there.
func clearDir(dir string, list []string, inner map[string][]string) (gone bool, left []string) {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return false, nil
	}
	finder := false
	for _, f := range entries {
		name := f.Name()
		path := filepath.Join(dir, name)
		switch {
		case f.IsDir() && inner[name] != nil:
			g, l := clearDir(path, inner[name], nil)
			if gone = gone || g; len(l) > 0 || platform.Exists(path) {
				left = append(left, name)
			}
		case !f.IsDir() && name == ".DS_Store":
			finder = true
		case !f.IsDir() && own(name, list) && os.Remove(path) == nil:
			gone = true
		default:
			left = append(left, name)
		}
	}
	if len(left) == 0 {
		if finder {
			_ = os.Remove(filepath.Join(dir, ".DS_Store"))
		}
		_ = os.Remove(dir)
	}
	return gone, left
}

// ClearState removes this program's files from the state directory.
func ClearState(dir string) (gone bool, left []string) {
	return clearDir(dir, stateFiles, map[string][]string{"logs": logFiles})
}

// roomFor reports what stands in the way of enrolling into dir: something in
// it that is not this program's, or a place that cannot be written to. It is
// asked before the hub is, so that nothing is registered there which cannot
// be kept here.
func roomFor(dir string) error {
	entries, e := os.ReadDir(dir)
	switch {
	case errors.Is(e, os.ErrNotExist):
	case e != nil:
		return fmt.Errorf("目录 %s 无法读取，请检查权限，或用 WHALE_HOME 指定别的目录", dir)
	}
	var foreign []string
	for _, f := range entries {
		name := f.Name()
		switch {
		case !f.IsDir() && (name == ".DS_Store" || own(name, stateFiles)):
		case f.IsDir() && name == "logs":
			inside, _ := os.ReadDir(filepath.Join(dir, name))
			for _, l := range inside {
				if l.IsDir() || l.Name() != ".DS_Store" && !own(l.Name(), logFiles) {
					foreign = append(foreign, name+"/"+l.Name())
				}
			}
		default:
			foreign = append(foreign, name)
		}
	}
	if len(foreign) > 0 {
		if len(foreign) > 3 {
			foreign = append(foreign[:3], "…")
		}
		return fmt.Errorf("目录 %s 里有不属于本程序的文件（%s），不会覆盖。请先移走，或用 WHALE_HOME 指定别的目录", dir, platform.Plain(strings.Join(foreign, "、")))
	}
	parent := filepath.Dir(dir)
	if os.MkdirAll(parent, 0700) != nil {
		return fmt.Errorf("不能创建目录 %s，请检查权限，或用 WHALE_HOME 指定别的目录", parent)
	}
	probe, e := os.MkdirTemp(parent, ".whale-probe-*")
	if e != nil {
		return fmt.Errorf("目录 %s 不可写，登记无法保存。请检查权限，或用 WHALE_HOME 指定别的目录", parent)
	}
	_ = os.Remove(probe)
	return nil
}

// What the person last decided about the background service, where it is
// not this program's to keep running. It is kept in a file of its own beside
// the enrolment, so that a command which only wants the computer's address
// does not start a service somebody has stopped.
const (
	ParkedManual  = "manual"  // enrolled with --no-service: the person runs the daemon
	ParkedStopped = "stopped" // stopped with down
)

// Parked reads that decision: empty when the service is to be kept running.
func Parked(dir string) string {
	raw, e := os.ReadFile(filepath.Join(dir, "no-service"))
	switch {
	case e != nil:
		return ""
	case strings.TrimSpace(string(raw)) == ParkedStopped:
		return ParkedStopped
	}
	return ParkedManual
}

// Park records the decision, or with an empty one takes it back.
func Park(dir, how string) {
	path := filepath.Join(dir, "no-service")
	if how == "" {
		_ = os.Remove(path)
		return
	}
	if Parked(dir) != how {
		_ = platform.WriteFile(path, []byte(how+"\n"), 0600)
	}
}

// StaleAfter is how old something an interrupted run left behind has to be
// before the service tidies it away. Younger, it may be a command at work.
const StaleAfter = 10 * time.Minute

// Sweep removes what an interrupted run of this program left behind: the
// copies it writes beside a file before putting it in place, half an
// enrolment with a private key in it, half an update, the working directory
// of the install script. Only names this program makes up are matched, and
// only what is at least age old. It reports what it removed.
func Sweep(dir, exe string, brewed bool, age time.Duration) (gone []string) {
	old := func(path string) bool {
		st, e := os.Lstat(path)
		return e == nil && time.Since(st.ModTime()) >= age
	}
	beside := func(place string, list []string) {
		entries, _ := os.ReadDir(place)
		for _, f := range entries {
			name := f.Name()
			if f.IsDir() || slices.Contains(list, name) || !own(name, list) {
				continue
			}
			if path := filepath.Join(place, name); old(path) && os.Remove(path) == nil {
				gone = append(gone, path)
			}
		}
	}
	beside(dir, stateFiles)
	beside(filepath.Join(dir, "logs"), logFiles)
	beside(filepath.Dir(platform.LogPathFor(dir)), logFiles)
	if b, e := platform.NewBackground(); e == nil {
		beside(filepath.Dir(b.Plist()), []string{platform.ServiceLabel + ".plist"})
		beside(filepath.Dir(b.Unit()), []string{platform.ServiceUnit})
	}
	// Half an enrolment is a directory beside the state directory.
	parent, base := filepath.Dir(dir), filepath.Base(dir)
	entries, _ := os.ReadDir(parent)
	for _, f := range entries {
		tail, found := strings.CutPrefix(f.Name(), base+".tmp-")
		if !found || !f.IsDir() || len(tail) != 8 || strings.Trim(tail, "0123456789abcdef") != "" {
			continue
		}
		path := filepath.Join(parent, f.Name())
		inside, e := os.ReadDir(path)
		mine := e == nil && old(path)
		for _, i := range inside {
			mine = mine && !i.IsDir() && own(i.Name(), stateFiles)
		}
		if mine && os.RemoveAll(path) == nil {
			gone = append(gone, path)
		}
	}
	// Half an update or half an installation lies beside the program.
	if brewed || exe == "" {
		return gone
	}
	place := filepath.Dir(exe)
	entries, _ = os.ReadDir(place)
	for _, f := range entries {
		name, path := f.Name(), filepath.Join(place, f.Name())
		switch {
		case !f.IsDir() && strings.HasPrefix(name, ".whale-update-") && old(path) && os.Remove(path) == nil:
			gone = append(gone, path)
		case f.IsDir() && strings.HasPrefix(name, ".whale-install.") && old(path) && os.RemoveAll(path) == nil:
			gone = append(gone, path)
		}
	}
	return gone
}

// --- talking to the hub --------------------------------------------------------------

// Ask posts one request like send does, and gives up as soon as ctx ends: a
// service that is told to stop does not sit out a slow answer.
func (p *Portal) Ask(ctx context.Context, path string, head map[string]string, body []byte, out any) error {
	return p.Do(ctx, "POST", path, head, body, out)
}

// Do sends one request of any method. A refusal comes back as an *apiError
// carrying the hub's own words, a request that got no answer as an
// *offlineError.
func (p *Portal) Do(ctx context.Context, method, path string, head map[string]string, body []byte, out any) error {
	req, e := http.NewRequestWithContext(ctx, method, p.Base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whale/"+version.Current)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	res, e := p.Client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return ErrStopped
		}
		return &OfflineError{"连不上门户 " + p.Base + "，请检查网络"}
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil {
		if ctx.Err() != nil {
			return ErrStopped
		}
		return &OfflineError{"门户的回答没有读完，请重试"}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var fail struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(raw, &fail) == nil && fail.Error.Message != "" {
			return &APIError{res.StatusCode, fail.Error.Code, platform.Plain(fail.Error.Message)}
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 %s 是鲸桥门户", res.StatusCode, p.Base)
	}
	if out != nil && len(raw) > 0 && json.Unmarshal(raw, out) != nil {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return nil
}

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
func Certified(ctx context.Context, m *Machine, say func(string, ...any)) error {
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
		say("这台电脑的证书已于 %s 过期，已经向门户续期，新的证书 %s 到期。", was, m.Leaf.NotAfter.UTC().Format(date))
		return nil
	case e == nil:
		say("这台电脑的证书快到期了（%s），已经向门户续期，新的证书 %s 到期。", was, m.Leaf.NotAfter.UTC().Format(date))
		return nil
	case errors.Is(e, ErrStopped):
		return e
	case left > 0:
		say("提示：这台电脑的证书 %s 到期，这次没能续期（%v）。后台服务会继续尝试。", was, e)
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

// --- signing in ------------------------------------------------------------------------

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

// signIn has the person in front of this computer approve it in a browser and
// returns the ticket that enrols it.
func signIn(ctx context.Context, p *Portal, name, resume string, replace, named bool, say func(string, ...any)) (ticket string, err error) {
	body, _ := json.Marshal(map[string]any{"name": name, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": version.Current, "replace": replace, "named": named, "resume": resume})
	var start struct {
		Secret, Code, URL string
		Interval          int
		Expires           time.Time
	}
	if e := p.Ask(ctx, "/api/v1/cli/start", nil, body, &start); e != nil {
		return "", e
	}
	if !hubapi.ValidPoll.MatchString(start.Secret) || !strings.HasPrefix(start.URL, p.Base+"/") || start.Code == "" {
		return "", errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	how := "请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑："
	if Browse(start.URL) {
		how = "已为你打开浏览器，请用 GitHub 登录并确认这台电脑。没有弹出的话，手动打开："
	}
	say("%s\n\n  %s\n\n验证码  %s\n\n等待确认…（Ctrl-C 取消）", how, start.URL, start.Code)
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
			say("已确认，账号 %s。", platform.Plain(got.Login))
			return got.Ticket, nil
		case "refused":
			return "", errors.New("你在浏览器里拒绝了这次登录")
		}
	}
}

// --- login -----------------------------------------------------------------------------

type LoginOptions struct {
	Hub, Name  string
	Replace    bool
	Sleep      bool // let the computer idle-sleep even on mains power
	SleepGiven bool // --allow-sleep was written out, with either value
	Foreground bool // sign in only; the person runs "whale daemon" themselves
	stopped    bool // sign in only; the service stays stopped, as "whale stop" left it
	Say        func(string, ...any)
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

// Login signs this computer in and sees to it that its service runs. A
// computer that is signed in already stays what it is.
func Login(ctx context.Context, o LoginOptions) (*Standing, error) {
	say := o.Say
	if say == nil {
		say = func(string, ...any) {}
	}
	dir, e := platform.StateDir()
	if e != nil {
		return nil, e
	}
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
		say("--allow-sleep 只在 macOS 上起作用，这里没有用到。")
	}
	if known := m; known != nil || prior != nil {
		var at string
		if known != nil {
			at = known.State.Hub
		} else {
			at = prior.Hub
		}
		if o.Hub != "" {
			if p, e := NewPortal(o.Hub); e != nil {
				return nil, e
			} else if p.Base != at {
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
		switch {
		case Forgotten(e) && again(ctx, m):
			say("这台电脑的登记已经失效（在控制台里被移除），重新登录。它原来接出的服务随设备一起移除了，需要的话登录后重新添加。")
			if b, e := platform.NewBackground(); e == nil {
				_, _ = b.Remove(false)
			}
			o.Hub = m.State.Hub
			ClearState(dir)
			m = nil
		case Revoked(e):
			say("这台电脑的密钥已经被吊销（在控制台里被退出登录，或被另一台电脑接替），重新登录。设备和它的服务都还在。")
			prior, m = m.State, nil
		}
	}
	if m == nil {
		if _, e = Enlist(ctx, dir, o, prior, say); e != nil {
			return nil, e
		}
	} else {
		if e = Certified(ctx, m, say); e != nil {
			return nil, e
		}
		// The computer is signed in and stays so. What can be changed here is
		// changed, and what was only meant for signing in is said to be unused:
		// an option is never dropped without a word.
		if asked, ok := hubapi.CleanName(o.Name, 48); o.Name != "" && (!ok || asked != name) {
			say("这台电脑已经登录为“%s”。改名请用 whale device rename，--name 这次没有用到。", platform.Plain(name))
		}
		if o.Replace {
			say("--replace 只在登录时用来接替账号里同名的设备。这台电脑已经登录，这次没有用到。")
		}
	}
	if o.SleepGiven && runtime.GOOS == "darwin" {
		changed, e := Resleep(dir, o.Sleep)
		switch {
		case e != nil:
			return nil, e
		case changed && o.Sleep:
			say("已改为：接着电源时也允许这台电脑闲置睡眠（睡着后连不上）。后台服务几秒内自己换用。")
		case changed:
			say("已改为：接着电源时不让这台电脑闲置睡眠。后台服务几秒内自己换用。")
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
			say("%v。\n请让下面这条命令一直运行（例如放进你自己的服务管理器）：\n  %s daemon", e, platform.Quoted(b.Exe))
			return Survey(ctx, dir), nil
		case e != nil:
			return nil, e
		}
		if runtime.GOOS == "linux" && !b.Machine() && !platform.Lingering() {
			say("提示：要让它在你退出登录后继续运行，请执行一次 sudo loginctl enable-linger %s", os.Getenv("USER"))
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
	if bearer == "" {
		// A computer that had a place is not given another one without a word:
		// where its services lead would be lost with the old one.
		if bearer, e = signIn(ctx, p, name, resume, o.Replace, named || prior != nil, say); e != nil {
			return nil, e
		}
	}
	out, key, e := p.register(ctx, bearer, map[string]any{"name": name, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": version.Current,
		"replace": o.Replace, "unique": !named && prior == nil, "resume": resume})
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
	case prior != nil:
		// The place this computer had is gone, and it has a new one. What it
		// kept about the old one means nothing there.
		ClearState(dir)
		fallthrough
	default:
		// Whatever an earlier, removed enrolment left behind makes way.
		ClearState(dir)
		if platform.Exists(dir) {
			e = fmt.Errorf("目录 %s 里有不属于本程序的文件，请先移走", dir)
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
		say("已重新登录：%s，原来的 %d 个服务接着用。", platform.Plain(out.Device.Name), len(s.Services))
	case prior != nil && !back:
		// Whether the old one is still in the account is not known here: it
		// may have been removed, or its place may have gone to another computer.
		say("已登录：%s。这是账号里的一台新设备，还没有服务。原来的设备“%s”如果还在账号里，它的服务不会搬过来；不再需要的话请到 %s/app 移除。",
			platform.Plain(out.Device.Name), platform.Plain(prior.Device.Name), p.Base)
	default:
		say("已登录：%s", platform.Plain(out.Device.Name))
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
		if e := os.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
			return done, fmt.Errorf("本机的密钥文件 %s 没能删除，请手动删除", filepath.Join(dir, name))
		}
	}
	done = append(done, "已删除本机的密钥。服务的设置（各自接到哪里）还留着，whale login 之后接着用；要连这些也删掉，运行 whale uninstall。")
	return done, nil
}

// --- what this computer is doing ----------------------------------------------------------

// agentStanding is the background service of this computer.
type agentStanding struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	PID       int    `json:"pid,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"` // macOS: switched off in System Settings, so not started at login
	ByHand    bool   `json:"byHand,omitempty"`   // a whale daemon somebody runs by hand is at work, not the service the system keeps
	Scope     string `json:"scope"`              // user: the service of whoever signed in; system: the machine's, started with it
}

// Offered is one service of this device: what the hub says about it, and
// where it leads on this computer.
type Offered struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Proto    string   `json:"proto"`
	Mode     string   `json:"mode,omitempty"`
	State    string   `json:"state,omitempty"` // as the hub sees it: ready, paused, quota, not_served, device_offline, target_down, no_slots
	Paused   bool     `json:"paused"`
	Address  string   `json:"address,omitempty"`
	Allow    []string `json:"allow,omitempty"`
	Target   string   `json:"target,omitempty"`   // where it leads on this computer; known to this computer only
	AllowLAN bool     `json:"allowLan,omitempty"` // the target may lie in the private network
	Template string   `json:"template,omitempty"`
	Local    string   `json:"local,omitempty"` // does the target answer, asked from here just now: reachable or unreachable
	Up       int64    `json:"up"`
	Down     int64    `json:"down"`
	Streams  int64    `json:"streams"`
	Trouble  string   `json:"trouble,omitempty"` // the last thing that went wrong with it
}

// Standing is the state of this computer as status and login report it.
type Standing struct {
	Version     string        `json:"version"`
	Enrolled    bool          `json:"enrolled"`
	SignedOut   bool          `json:"signedOut,omitempty"`
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name,omitempty"`
	Account     string        `json:"account,omitempty"`
	Hub         string        `json:"hub,omitempty"`
	Relay       string        `json:"relay,omitempty"`
	Online      bool          `json:"online"` // the relay has this device
	Services    []Offered     `json:"services"`
	Agent       agentStanding `json:"agent"`
	Certificate string        `json:"certificate,omitempty"`        // expiry
	Expired     bool          `json:"certificateExpired,omitempty"` // it has run out: the relay turns this computer away until it is renewed
	Offered     string        `json:"offered,omitempty"`            // the version the hub hands out
	Skipped     string        `json:"skipped,omitempty"`            // a version that failed on this computer and is not taken by itself again
	AutoUpdate  bool          `json:"autoUpdate"`
	Managed     string        `json:"managed,omitempty"` // "homebrew" when a package manager owns the program
	Problem     string        `json:"problem,omitempty"`
	Reason      string        `json:"reason,omitempty"` // why the hub gave no status: unreachable, device_removed, device_revoked, account_disabled, unverified, clock, …
	Awake       string        `json:"awake,omitempty"`  // macOS: when the service keeps the computer from idle sleep: mains (and while someone is connected) or never
	Tunnel      string        `json:"tunnel,omitempty"` // the domain the hub gives web services names under, when it has one
	Usage       *usageSeen    `json:"usage,omitempty"`
	Log         string        `json:"-" yaml:"-"` // where the log of the service is read, when one is installed
	Manual      bool          `json:"-" yaml:"-"` // signed in with --no-service: the person runs the daemon
	Stopped     bool          `json:"-" yaml:"-"` // the person stopped the service
}

type usageSeen struct {
	Period string `json:"period"`
	Bytes  int64  `json:"bytes"`
	Quota  int64  `json:"quota"` // 0 for no limit
}

// Answers reports whether something listens at a target of this computer.
// The address it may be asked at is held to the same scope as the service.
func Answers(v LocalService) string {
	if v.Target == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	c, e := tunnel.Route{Target: v.Target, Scope: v.Scope()}.Reach(ctx, 1500*time.Millisecond)
	if e != nil {
		return "unreachable"
	}
	_ = c.Close()
	return "reachable"
}

// Survey gathers what is known about this computer right now.
func Survey(ctx context.Context, dir string) *Standing {
	o := &Standing{Version: version.Current, Services: []Offered{}}
	_, brewed, _ := platform.Program()
	o.Managed = platform.Packaging()
	if b, e := platform.NewBackground(); e == nil {
		o.Agent.Installed, o.Agent.Running, o.Agent.PID = b.State()
		if o.Agent.Scope = "user"; b.Machine() {
			o.Agent.Scope = "system"
		}
		o.Agent.Disabled = o.Agent.Installed && b.Disabled()
		o.Log = b.Logs()
	}
	m, e := OpenMachine(dir)
	var s *LocalState
	switch {
	case errors.Is(e, ErrNotEnrolled):
		return o
	case errors.Is(e, ErrLoggedOut):
		if s, e = ReadState(dir); e != nil {
			o.Problem = e.Error()
			return o
		}
		o.SignedOut = true
	case e != nil:
		o.Enrolled, o.Problem, o.Reason = true, e.Error(), "state"
		return o
	default:
		s = m.State
	}
	o.Enrolled = true
	o.ID, o.Name, o.Account, o.Hub, o.Relay = s.Device.ID, s.Device.Name, s.Account, s.Hub, s.Relay
	o.Agent.ByHand = !o.Agent.Running && Working(dir)
	switch Parked(dir) {
	case ParkedManual:
		o.Manual = true
	case ParkedStopped:
		o.Stopped = true
	}
	o.AutoUpdate, o.Skipped = s.Update != "off" && !brewed, ReadUpdate(dir).Skip
	if runtime.GOOS == "darwin" {
		if o.Awake = "mains"; s.AllowSleep {
			o.Awake = "never"
		}
	}
	local := func(v LocalService) Offered {
		return Offered{ID: v.ID, Name: v.Name, Proto: v.Proto, Target: v.Target, AllowLAN: v.LAN, Template: v.Template, Local: Answers(v)}
	}
	if m == nil {
		for _, v := range s.Services {
			o.Services = append(o.Services, local(v))
		}
		return o
	}
	o.Certificate, o.Expired = m.Leaf.NotAfter.UTC().Format("2006-01-02"), !time.Now().Before(m.Leaf.NotAfter)
	v, e := m.Status(ctx)
	if e != nil {
		o.Problem, o.Reason = e.Error(), ReasonOf(e)
		for _, v := range s.Services {
			o.Services = append(o.Services, local(v))
		}
		return o
	}
	o.Name, o.Account, o.Online, o.Offered, o.Tunnel = v.Device.Name, v.Account, v.Device.Online, v.Offered, v.Tunnel
	if tunnel.Addr(v.Relay, false) {
		o.Relay = v.Relay
	}
	o.Usage = &usageSeen{Period: v.Usage.Period, Bytes: v.Usage.Bytes, Quota: v.Limits.Quota}
	for _, r := range v.Device.Services {
		item := Offered{ID: r.ID, Name: r.Name, Proto: r.Proto}
		if l := s.Find(r.ID); l != nil {
			item = local(*l)
			item.Name, item.Proto = r.Name, r.Proto
		}
		item.Mode, item.State, item.Paused, item.Address, item.Allow = r.Mode, r.State, r.Paused, r.Address, r.Allow
		item.Up, item.Down, item.Streams = r.Traffic.Up, r.Traffic.Down, r.Traffic.Streams
		if r.LastError != nil && r.State != "ready" {
			item.Trouble = platform.Plain(r.LastError.Text)
		}
		o.Services = append(o.Services, item)
	}
	return o
}

// --- what the commands print ---------------------------------------------------------------

func Size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return strconv.FormatInt(n, 10) + " B"
}

// ModeText says in a few words how a service is reached.
func ModeText(mode string) string {
	switch mode {
	case "private":
		return "私有（同账号设备用 whale connect）"
	case "login":
		return "登录后访问（只有登录了你账号的浏览器）"
	case "link":
		return "凭地址访问（地址等同于密码）"
	case "public":
		return "公开（任何人都能打开）"
	}
	return mode
}

// StateText says how a service is doing, in a line somebody can act on.
func StateText(v Offered) string {
	switch v.State {
	case "ready":
		return "可以访问"
	case "paused":
		return "已暂停（whale service enable " + v.Name + " 恢复）"
	case "quota":
		return "账号本月的流量额度已经用完，下个月恢复"
	case "not_served":
		if v.Target == "" {
			return "这台电脑还没有说它接到哪里：whale service update " + v.Name + " --target 主机:端口"
		}
		return "这台电脑还没有把它接上，后台服务正在处理"
	case "device_offline", "new":
		return "这台设备没有连上中继"
	case "target_down":
		return "目标没有在运行（" + v.Target + " 连不上）。启动那个程序就会接上"
	case "no_slots":
		return "已连上，暂时没有空闲的连接"
	case "":
		if v.Local == "unreachable" {
			return "目标没有在运行（" + v.Target + " 连不上）"
		}
		return "状态未知（门户没有回答）"
	}
	return v.State
}

func (o *Standing) Print(w io.Writer) {
	line := func(k, v string) { _, _ = fmt.Fprintf(w, "  %s  %s\n", k, v) }
	_, _ = fmt.Fprintf(w, "鲸桥 %s\n", o.Version)
	if !o.Enrolled {
		line("状态    ", "这台电脑还没有登录。运行 whale login 开始")
		// Somebody without administrator rights looks at their own service by
		// default, and may not know the machine has one of its own.
		if o.Agent.Scope == "user" && platform.SystemHome() != "" && platform.Exists(platform.SystemHome()) {
			line("提示    ", "这台机器上有系统级的鲸桥服务，它由管理员管理：用 sudo whale status 查看")
		}
		return
	}
	name := o.Name
	if o.Account != "" {
		name += "（账号 " + o.Account + "）"
	}
	line("这台设备", name)
	switch {
	case o.SignedOut:
		line("状态    ", "已经退出登录。运行 whale login 重新登录，下面这些服务的设置都还在")
	case o.Reason == "state":
		line("状态    ", o.Problem)
	case o.Reason == "device_removed":
		line("状态    ", "这台设备已经从账号里移除。运行 whale login 重新登录")
	case o.Reason == "device_revoked":
		line("状态    ", "这台电脑的密钥已经被吊销：在控制台里被退出登录，或被另一台电脑接替。设备和服务都还在，运行 whale login 重新登录")
	case o.Reason == "account_disabled":
		line("状态    ", "账号已被停用，这台设备暂时不能使用。登记保留，恢复后自动接上")
	case o.Reason == "unverified":
		line("状态    ", "门户没有认可这台电脑的请求。请确认系统时间正确、whale 是最新版本（whale update）。登记没有改动")
	case o.Reason == "clock":
		line("状态    ", "这台电脑的时钟和服务器相差太多，请校准系统时间。登记没有改动")
	case o.Reason == "upgrade_required":
		line("状态    ", "这个版本的 whale 太旧，门户已经不再和它通信。请运行 whale update")
	case o.Reason == "unreachable":
		line("状态    ", "连不上门户 "+o.Hub+"，请检查网络。后台服务会自己重试")
	case o.Problem != "":
		line("状态    ", "暂时无法从门户取得状态："+o.Problem)
	case !o.Online && o.Manual && !o.Agent.ByHand:
		line("状态    ", "已登录，还没有连接：等你运行 whale daemon")
	case !o.Online && o.Stopped && !o.Agent.Running && !o.Agent.ByHand:
		line("状态    ", "没有连接：后台服务已经停掉。运行 whale start 恢复")
	case !o.Online && !o.Agent.Running && !o.Agent.ByHand:
		line("状态    ", "没有连接：后台服务没有在运行。运行 whale start 启动")
	case !o.Online && o.Expired:
		line("状态    ", "没有连接：这台电脑的证书已经过期，后台服务正在向门户续期，续上就会接上")
	case !o.Online:
		line("状态    ", "没有连上中继 "+o.Relay+"，正在重试。whale doctor 可以看卡在哪一步")
	default:
		line("状态    ", "已连上中继 "+o.Relay)
	}
	if !o.SignedOut {
		switch {
		case o.Agent.Running && o.Agent.Disabled:
			line("后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），但已在“系统设置 → 通用 → 登录项与扩展”里被关闭，下次登录不会自动启动。在那里重新打开，或运行 whale start")
		case o.Agent.Running && o.Agent.Scope == "system":
			line("后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），系统级服务，开机自动启动")
		case o.Agent.Running:
			line("后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），登录后自动启动")
		case o.Agent.ByHand:
			line("后台服务", "手动运行中：有一个 whale daemon 在运行，它不是系统管理的后台服务，结束后这台设备就离线。要它开机自动运行，先结束它，再运行 whale start")
		case o.Agent.Disabled:
			line("后台服务", "已在“系统设置 → 通用 → 登录项与扩展”里被关闭，所以没有运行。在那里重新打开，或运行 whale start")
		case o.Agent.Installed:
			line("后台服务", "已安装，但没有在运行。原因见日志：whale logs")
		case o.Manual:
			line("后台服务", "没有安装（按你的要求）")
		case o.Stopped:
			line("后台服务", "已经停掉，不会自动启动。whale start 会重新安装并启动")
		default:
			line("后台服务", "没有安装（whale start 会安装并启动）")
		}
		// Wherever a service is installed, however it is doing: when something
		// is wrong, this is where to look.
		if o.Agent.Installed && o.Log != "" {
			line("日志    ", o.Log)
		}
	}
	if len(o.Services) == 0 {
		line("服务    ", "还没有。添加一个：whale service add <模板> [端口]，例如 whale service add ssh。模板见 whale service templates")
	}
	for _, v := range o.Services {
		head := v.Name + "（" + v.Proto
		if v.Mode != "" {
			head += "，" + ModeText(v.Mode)
		}
		line("服务    ", head+"）")
		if !o.SignedOut {
			line("        ", "状态  "+StateText(v))
		}
		if v.Target != "" {
			to := v.Target
			if v.AllowLAN {
				to += "（局域网目标）"
			}
			line("        ", "目标  "+to)
		}
		if v.Address != "" {
			line("        ", "地址  "+platform.Plain(v.Address))
		}
		if v.Trouble != "" {
			line("        ", "最近  "+v.Trouble)
		}
		if v.Streams > 0 || v.Up+v.Down > 0 {
			line("        ", fmt.Sprintf("流量  收 %s，发 %s，共 %d 次连接", Size(v.Up), Size(v.Down), v.Streams))
		}
	}
	if u := o.Usage; u != nil && u.Quota > 0 {
		line("额度    ", fmt.Sprintf("%s 已用 %s，共 %s", u.Period, Size(u.Bytes), Size(u.Quota)))
	}
	if o.SignedOut {
		return
	}
	switch o.Awake {
	case "mains":
		line("睡眠    ", "接着电源时不闲置睡眠，有人连接时用电池也保持唤醒。要允许睡眠：whale login --allow-sleep")
	case "never":
		line("睡眠    ", "允许闲置睡眠（睡着后连不上，唤醒后自动接上）。要保持唤醒：whale login --allow-sleep=false")
	}
	if o.Certificate != "" {
		if o.Expired {
			line("证书    ", o.Certificate+" 已经过期。后台服务会自动向门户续期；一直没有恢复的话，运行 whale login")
		} else {
			line("证书    ", o.Certificate+" 到期，到期前自动续期")
		}
	}
	switch {
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.Managed != "":
		line("更新    ", "有新版本 "+o.Offered+"。"+platform.UpgradeWith(o.Managed))
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.Skipped == o.Offered:
		line("更新    ", "有新版本 "+o.Offered+"，但它在这台电脑上没有通过检查，已跳过，不再自动安装。可以运行 whale update 再试一次")
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.AutoUpdate:
		line("更新    ", "有新版本 "+o.Offered+"，空闲时自动安装（或运行 whale update）")
	case o.Offered != "" && version.Newer(o.Offered, o.Version):
		line("更新    ", "有新版本 "+o.Offered+"：whale update")
	}
}

// --- uninstall ---------------------------------------------------------------------------------

// Profiles are the shell files the install script may have added a PATH line
// to, between its two marker lines.
func Profiles(home string) []string {
	list := []string{filepath.Join(home, ".zshrc"), filepath.Join(home, ".bash_profile"), filepath.Join(home, ".bash_login"), filepath.Join(home, ".profile"), filepath.Join(home, ".bashrc")}
	if dir := os.Getenv("ZDOTDIR"); filepath.IsAbs(dir) && dir != home {
		list = append(list, filepath.Join(dir, ".zshrc"))
	}
	return list
}

const (
	ProfileBegin = "# >>> whale (WhaleBridge) >>>"
	ProfileEnd   = "# <<< whale (WhaleBridge) <<<"
)

// Unprofile takes the install script's block out of a shell file and reports
// whether it found one. Nothing else in the file is touched. A shell file
// that is a link, as with dotfiles kept in a directory of their own, stays a
// link: the file it points to is the one that is edited.
func Unprofile(path string) bool {
	if real, e := filepath.EvalSymlinks(path); e == nil {
		path = real
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return false
	}
	text := string(raw)
	i := strings.Index(text, ProfileBegin)
	j := strings.Index(text, ProfileEnd)
	if i < 0 || j < i {
		return false
	}
	j += len(ProfileEnd)
	if j < len(text) && text[j] == '\n' {
		j++
	}
	// The blank line the script put in front goes too.
	if i > 0 && strings.HasSuffix(text[:i], "\n\n") {
		i--
	}
	st, e := os.Stat(path)
	if e != nil {
		return false
	}
	rest := []byte(text[:i] + text[j:])
	if platform.WriteFile(path, rest, st.Mode().Perm()) == nil {
		return true
	}
	// The directory takes no new file. The file itself may still be written.
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if e != nil {
		return false
	}
	if _, e = f.Write(rest); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	return e == nil
}

// links finds the links a person starts the program at exe through: the name
// their shell finds, and the path this process was started by. They were made
// for this program, and go when it goes. Every link on the way counts, and
// only a way that ends at exe.
func links(exe string) (found []string) {
	var starts []string
	if raw, e := platform.Executable(); e == nil {
		starts = append(starts, raw)
	}
	if named, e := exec.LookPath("whale"); e == nil {
		if abs, e := filepath.Abs(named); e == nil {
			starts = append(starts, abs)
		}
	}
	for _, start := range starts {
		if real, e := filepath.EvalSymlinks(start); e != nil || real != exe {
			continue
		}
		for hop, n := start, 0; n < 16; n++ {
			st, e := os.Lstat(hop)
			if e != nil || st.Mode()&os.ModeSymlink == 0 {
				break
			}
			if !slices.Contains(found, hop) {
				found = append(found, hop)
			}
			next, e := os.Readlink(hop)
			if e != nil {
				break
			}
			if !filepath.IsAbs(next) {
				next = filepath.Join(filepath.Dir(hop), next)
			}
			hop = filepath.Clean(next)
		}
	}
	return found
}

// Purge takes everything this program put on the computer away again, and
// takes the computer off its owner's account. It reports what it did, line
// by line, what it could not do, and what is left for the person to do. With
// self set the caller is the background service cleaning up after its
// program was uninstalled.
func Purge(ctx context.Context, self bool) (done, trouble, next []string) {
	dir, e := platform.StateDir()
	if e != nil {
		return nil, []string{e.Error()}, nil
	}
	m, opened := OpenMachine(dir)
	switch {
	case errors.Is(opened, ErrLoggedOut):
		if s, e := ReadState(dir); e == nil {
			trouble = append(trouble, "这台电脑已经退出登录，没有密钥可以向门户证明自己。账号里的设备“"+platform.Plain(s.Device.Name)+"”和它的服务还在，不再需要的话请到 "+s.Hub+"/app 移除")
		}
	case opened != nil && !errors.Is(opened, ErrNotEnrolled):
		// What cannot be read cannot sign a request either. The files go all
		// the same, and whoever asked is told what that leaves behind.
		first, _, _ := strings.Cut(opened.Error(), "\n")
		trouble = append(trouble, "这台电脑的登记读不出来（"+first+"），没能通知门户。它如果还在你的账号里，请到门户的网页上移除")
	}
	if m != nil {
		var last error
		for attempt := 0; attempt < 3; attempt++ {
			if last = m.Call(ctx, "/api/v1/device/leave", nil, nil); last == nil || Forgotten(last) {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
		if last == nil || Forgotten(last) {
			done = append(done, "已从账号里注销这台设备“"+platform.Plain(m.State.Device.Name)+"”，它提供的服务和地址随之失效")
		} else {
			trouble = append(trouble, "没能通知门户（"+last.Error()+"）。这台设备还留在你的账号里，请到 "+m.State.Hub+"/app 手动移除")
		}
		m.Hub.Client.CloseIdleConnections()
	}
	exe, brewed, _ := platform.Program()
	b, e := platform.NewBackground()
	if e == nil && !self {
		gone, e := b.Remove(false)
		for _, f := range gone {
			if e != nil {
				done = append(done, "已删除 "+f)
			} else {
				done = append(done, "已停止后台服务并删除 "+f)
			}
		}
		if e != nil {
			trouble = append(trouble, e.Error())
		}
	}
	logDir := filepath.Dir(platform.LogPathFor(dir))
	// What an interrupted run left lying about goes as well, however new.
	Sweep(dir, exe, brewed, 0)
	gone, left := ClearState(dir)
	if gone {
		done = append(done, "已删除登记和密钥 "+dir)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+dir+" 里还有不属于本程序的文件（"+platform.Plain(strings.Join(left, "、"))+"），没有删除")
	} else if platform.Exists(dir) {
		trouble = append(trouble, "目录 "+dir+" 没能删除，请手动删除")
	}
	if gone, left = clearDir(logDir, logFiles, nil); gone {
		done = append(done, "已删除日志 "+logDir)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+logDir+" 里还有不属于本程序的文件（"+platform.Plain(strings.Join(left, "、"))+"），没有删除")
	}
	if home, e := os.UserHomeDir(); e == nil {
		for _, f := range Profiles(home) {
			if Unprofile(f) {
				done = append(done, "已从 "+f+" 里去掉安装时加的 PATH 设置")
			}
		}
	}
	switch {
	case self:
	case brewed:
		next = append(next, "程序本身由包管理器安装，请再用它卸载："+platform.RemoveWith(platform.Packaging()))
	case exe != "":
		// A link the program is started through would be left pointing at
		// nothing. It is looked for while there is still something it leads to.
		for _, link := range links(exe) {
			if os.Remove(link) == nil {
				done = append(done, "已删除指向程序的链接 "+link)
			} else {
				trouble = append(trouble, "指向程序的链接 "+link+" 没能删除，请手动删除")
			}
		}
		// The program an update kept to go back to is this program's as well.
		_ = os.Remove(PreviousOf(exe))
		if e := os.Remove(exe); e == nil {
			done = append(done, "已删除程序 "+exe)
		} else if !errors.Is(e, os.ErrNotExist) {
			trouble = append(trouble, "程序 "+exe+" 没能删除，请手动删除")
		}
	}
	if b != nil && self {
		// Last, because launchd ends this process when the service goes.
		_, _ = b.Remove(true)
	}
	return done, trouble, next
}

// --- how this program is called ----------------------------------------------------------------

// Invocation is how to call this program from the person's shell: by name
// when the shell finds it, by its path otherwise.
func Invocation() string {
	exe, _, e := platform.Program()
	if e != nil {
		return "whale"
	}
	if found, e := exec.LookPath("whale"); e == nil {
		if real, e := filepath.EvalSymlinks(found); e == nil {
			if mine, e := filepath.EvalSymlinks(exe); e == nil && real == mine {
				return "whale"
			}
		}
	}
	if home, e := os.UserHomeDir(); e == nil && strings.HasPrefix(exe, home+string(filepath.Separator)) {
		return "~" + platform.Quoted(strings.TrimPrefix(exe, home))
	}
	return platform.Quoted(exe)
}

// Interactive reports whether a question on the screen would reach anybody.
func Interactive() bool { return platform.Terminal(os.Stdin) }
