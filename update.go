package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A new version is taken only when its manifest carries a signature from one
// of the keys below. The hub, the release page and everything in between are
// places the files pass through, not places that are trusted: a manifest
// nobody signed, an older version, or a file whose digest differs is left
// alone.

// releaseKeys are the Ed25519 public keys that may sign a release manifest.
// A second key is listed for a while when the first is being replaced.
var releaseKeys = []string{"W0pNnr7t/dPO/ZMRtpBn9revPPmwTM17Zl053u7vzjU="}

// newer reports whether version a is later than b.
func newer(a, b string) bool {
	if !validVersion.MatchString(a) || !validVersion.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func assetName() string {
	name := "whalebridge-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// fetch downloads one of the hub's files into w, following the hub's pointer
// to the release page when it has no copy of its own.
func (p *portal) fetch(ctx context.Context, path string, limit int64, w io.Writer) error {
	client := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 6 || strings.HasPrefix(p.base, "https://") && req.URL.Scheme != "https" {
			return errors.New("下载被引到了不安全的地址")
		}
		return nil
	}}
	defer client.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, "GET", p.base+path, nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "whale/"+version)
	res, e := client.Do(req)
	if e != nil {
		return errors.New("下载没有成功，请检查网络")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("下载 %s 时服务器返回 HTTP %d", filepath.Base(path), res.StatusCode)
	}
	n, e := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if e != nil {
		return errors.New("下载中断，请重试")
	}
	if n > limit {
		return errors.New("下载的文件比声明的大")
	}
	return nil
}

type buffer struct{ b []byte }

func (b *buffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }

// latest reads the manifest of the newest published version and checks who
// signed it.
func latest(ctx context.Context, p *portal) (*manifest, error) {
	var text, sig buffer
	if e := p.fetch(ctx, "/dl/RELEASE.json", 1<<20, &text); e != nil {
		return nil, e
	}
	if e := p.fetch(ctx, "/dl/RELEASE.json.sig", 4096, &sig); e != nil {
		return nil, e
	}
	raw, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig.b)))
	signed := false
	for _, k := range releaseKeys {
		pub, ke := base64.StdEncoding.DecodeString(k)
		signed = signed || e == nil && ke == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, text.b, raw)
	}
	if !signed {
		return nil, errors.New("版本清单没有有效的签名，不予采用")
	}
	r := &manifest{}
	if json.Unmarshal(text.b, r) != nil || !validVersion.MatchString(r.Version) {
		return nil, errors.New("版本清单无法解析")
	}
	return r, nil
}

// A new version is not taken on its word either. Before it replaces the
// program that runs this computer it is asked to prove that it could: read the
// enrolment, reach the relay, be understood by the hub. Once in place it has
// a few starts to reach the relay, and the program it replaced is kept until
// it has. A version that fails is put aside and not tried again by itself.

const (
	startLimit   = 3                // a new version gets this many starts to reach the relay
	doubtLimit   = 2                // a version is given up when its check fails this often beside a working service
	provingLimit = 10 * time.Minute // how long one start of a new version may go on without the relay, while the hub finds nothing wrong with the computer
)

// updateState is what this computer remembers about updating itself. It is
// kept in update.json in the state directory.
type updateState struct {
	Skip    string         `json:"skip,omitempty"`    // a version that failed here: not taken by itself again
	Doubted string         `json:"doubted,omitempty"` // a version whose check failed while the running one was fine
	Doubts  int            `json:"doubts,omitempty"`  // and how often
	Pending *updatePending `json:"pending,omitempty"` // a version that is in place and has not proved itself yet
}

// updatePending is the note left when a new version is put in place.
type updatePending struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	At     time.Time `json:"at"`
	Starts int       `json:"starts"` // how often the service has started with it
}

// readUpdate reads that state. A file that is missing or damaged counts as
// nothing remembered.
func readUpdate(dir string) (s updateState) {
	raw, e := os.ReadFile(filepath.Join(dir, "update.json"))
	if e != nil || json.Unmarshal(raw, &s) != nil {
		return updateState{}
	}
	if !validVersion.MatchString(s.Skip) {
		s.Skip = ""
	}
	if !validVersion.MatchString(s.Doubted) || s.Doubts < 1 {
		s.Doubted, s.Doubts = "", 0
	}
	if p := s.Pending; p != nil && (!validVersion.MatchString(p.From) || !validVersion.MatchString(p.To) || p.Starts < 0) {
		s.Pending = nil
	}
	return s
}

func (s updateState) save(dir string) error {
	path := filepath.Join(dir, "update.json")
	if s.Skip == "" && s.Doubted == "" && s.Pending == nil {
		if e := os.Remove(path); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		return nil
	}
	text, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	return writeFile(path, append(text, '\n'), 0600)
}

// previousOf is where the program that was replaced is kept until its
// successor has proved itself.
func previousOf(exe string) string {
	if runtime.GOOS == "windows" {
		return exe + ".old"
	}
	return filepath.Join(filepath.Dir(exe), ".whale-previous")
}

// What a check of a new program comes to.
const (
	checkPassed = iota
	checkUnsure // nothing can be concluded: what failed fails for the running program as well
	checkFailed // it failed where the running program works
	checkBroken // it cannot run this computer at all
)

// examine asks the program at path whether it could run the computer
// enrolled in dir, and returns the stage it got to: ok, state, relay or hub,
// with the hub's reason, or none when it gave no verdict.
func examine(ctx context.Context, path, dir string) (stage, reason string) {
	check, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(check, path, "daemon", "--check")
	cmd.Env = append(os.Environ(), "WHALE_HOME="+dir)
	out, e := cmd.Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	verdict, found := strings.CutPrefix(strings.TrimSpace(lines[len(lines)-1]), "whale-check: ")
	stage, reason, _ = strings.Cut(verdict, " ")
	switch {
	case !found, stage == "ok" && e != nil, stage != "ok" && e == nil:
		return "none", ""
	case stage == "ok", stage == "state", stage == "relay":
		return stage, ""
	case stage == "hub":
		// One of the words reasonOf knows, or nothing.
		if reason != reasonOf(&apiError{0, reason, ""}) && reason != "unreachable" {
			reason = "error"
		}
		return stage, reason
	}
	return "none", ""
}

// judge decides what a check means. online and baseline are how the running
// program is doing at the same moment: whether the relay has it, and what the
// hub answered it. Only where the running program works is a failure of the
// new one held against it.
func judge(stage, reason string, online bool, baseline string) int {
	switch stage {
	case "ok":
		return checkPassed
	case "relay":
		if online {
			return checkFailed
		}
		return checkUnsure
	case "hub":
		switch reason {
		case "device_removed", "device_revoked", "account_disabled":
			// The hub understood the request. What it says is about the
			// account, not about the program.
			return checkPassed
		case "unreachable", "rate_limited", "busy", "unavailable":
			return checkUnsure
		}
		if baseline == "" {
			return checkFailed
		}
		return checkUnsure
	}
	return checkBroken
}

// told says in a few words where a check ended.
func told(stage, reason string) string {
	switch stage {
	case "state":
		return "新程序读不了本机的登记或配置"
	case "relay":
		return "新程序连不上中继"
	case "hub":
		return "新程序向门户发的请求没有得到认可：" + reason
	}
	return "新程序没有给出检查结果"
}

// vet has a new program checked against this computer before it is put in
// place. With auto set the service is updating itself: a version that fails
// is remembered, and not tried again once it is given up. A person who asked
// for the update is told instead, and gets it when the check could merely not
// be finished.
func vet(ctx context.Context, m *machine, staged, dir, to string, auto bool) (note string, err error) {
	v, e := m.status(ctx)
	baseline, online := reasonOf(e), v != nil && v.Device.Online
	stage, reason := examine(ctx, staged, dir)
	if ctx.Err() != nil {
		return "", errStopped
	}
	verdict, why := judge(stage, reason, online, baseline), told(stage, reason)
	switch {
	case verdict == checkPassed:
		return "", nil
	case verdict == checkUnsure && auto:
		return "", fmt.Errorf("新版本 %s 的预检没能完成（%s），这次不更新，稍后再试", to, why)
	case verdict == checkUnsure:
		return fmt.Sprintf("注意：新版本的预检没能完成（%s）。已按你的要求更新；它连不上服务器的话，后台服务会自动换回 %s。", why, version), nil
	case !auto:
		return "", fmt.Errorf("新版本 %s 没有通过预检（%s），没有采用。现在的 %s 没有改动", to, why, version)
	}
	st := readUpdate(dir)
	if verdict == checkFailed {
		if st.Doubted != to {
			st.Doubted, st.Doubts = to, 0
		}
		if st.Doubts++; st.Doubts < doubtLimit {
			_ = st.save(dir)
			return "", fmt.Errorf("新版本 %s 没有通过预检（%s），没有采用。下次再检查一遍", to, why)
		}
	}
	st.Skip, st.Doubted, st.Doubts = to, "", 0
	_ = st.save(dir)
	return "", fmt.Errorf("新版本 %s 没有通过预检（%s），没有采用，也不再自动尝试这个版本。需要时可以手动运行 whale update", to, why)
}

// copyFile copies a program file, for a place where it cannot be linked.
func copyFile(from, to string) error {
	in, e := os.Open(from)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755) //nolint:gosec // G302: a copy of the program, which has to be executable
	if e != nil {
		return e
	}
	if _, e = io.Copy(out, in); e == nil {
		e = out.Sync()
	}
	if ce := out.Close(); e == nil {
		e = ce
	}
	return e
}

// swap puts the new program at staged in the place of exe. With keep the
// program it replaces stays at previous. twoStep is the way of Windows, where
// a running program cannot be overwritten but can be moved aside; when the
// second step fails there, the first is undone, so that the computer is not
// left without a program. rename is os.Rename, which tests replace.
func swap(staged, exe, previous string, keep, twoStep bool, rename func(from, to string) error) error {
	if twoStep {
		_ = os.Remove(previous)
		if e := rename(exe, previous); e != nil {
			return errors.New("不能替换正在运行的程序")
		}
		if e := rename(staged, exe); e != nil {
			if back := rename(previous, exe); back != nil {
				return fmt.Errorf("新版本没能就位，原来的程序也没能放回去。请把 %s 改名为 %s", previous, filepath.Base(exe))
			}
			return errors.New("新版本没能就位：" + filepath.Dir(exe) + " 不可写。原来的程序已经放回")
		}
		return nil
	}
	if keep {
		_ = os.Remove(previous)
		if os.Link(exe, previous) != nil {
			if e := copyFile(exe, previous); e != nil {
				_ = os.Remove(previous)
				return errors.New("没能保留现在的程序以备退回，这次不更新：" + filepath.Dir(exe) + " 不可写")
			}
		}
	}
	if e := rename(staged, exe); e != nil {
		if keep {
			_ = os.Remove(previous)
		}
		return errors.New("新版本没能就位：" + filepath.Dir(exe) + " 不可写")
	}
	return nil
}

// putBack undoes an update: the program that was replaced takes its place
// again.
func putBack(previous, exe string) error {
	if st, e := os.Stat(previous); e != nil || !st.Mode().IsRegular() {
		return errors.New("上一版程序已经不在")
	}
	if runtime.GOOS == "windows" {
		// The running program is the one to go. It can only be moved.
		failed := exe + ".failed"
		_ = os.Remove(failed)
		if e := os.Rename(exe, failed); e != nil {
			return e
		}
		if e := os.Rename(previous, exe); e != nil {
			_ = os.Rename(failed, exe)
			return e
		}
		return nil
	}
	return os.Rename(previous, exe)
}

// settleUpdate is the first thing a service does once it is the one at work:
// it reads the note an update left. A version that has had its starts without
// ever reaching the relay is replaced by the one before it, and given up.
// running is the version of this process. It reports whether this process is
// a new version still to prove itself, whether the program was just put back,
// in which case this process, which is the one that failed, has to end, and a
// line for the log.
func settleUpdate(dir, exe, running string) (proving, reverted bool, note string) {
	st, previous := readUpdate(dir), previousOf(exe)
	p := st.Pending
	switch {
	case p == nil:
		// Nothing is being tried. A program an earlier update kept goes, and
		// so does the one Windows could not delete while it ran.
		_ = os.Remove(previous)
		if runtime.GOOS == "windows" {
			_ = os.Remove(exe + ".failed")
		}
		return false, false, ""
	case p.To != running:
		// The program was replaced again, by hand or by another update.
		st.Pending = nil
		_ = st.save(dir)
		_ = os.Remove(previous)
		return false, false, ""
	case p.Starts < startLimit:
		p.Starts++
		_ = st.save(dir)
		return true, false, fmt.Sprintf("这是更新到 %s 之后的第 %d 次启动。连上服务器才算更新成功，%d 次都连不上就换回 %s", p.To, p.Starts, startLimit, p.From)
	}
	st.Pending = nil
	if e := putBack(previous, exe); e != nil {
		_ = st.save(dir)
		return false, false, fmt.Sprintf("新版本 %s 启动 %d 次都没有连上服务器，但上一版程序已经不在，无法换回：继续使用 %s", p.To, startLimit, p.To)
	}
	st.Skip = p.To
	_ = st.save(dir)
	return false, true, fmt.Sprintf("新版本 %s 启动 %d 次都没有连上服务器：已换回 %s，并且不再自动尝试 %s", p.To, startLimit, p.From, p.To)
}

// confirmUpdate ends the trial of a new version that has reached the relay.
// The program it replaced is no longer needed. It returns the version.
func confirmUpdate(dir, exe string) string {
	st := readUpdate(dir)
	if st.Pending == nil {
		return ""
	}
	to := st.Pending.To
	st.Pending = nil
	if st.Doubted == to {
		st.Doubted, st.Doubts = "", 0
	}
	_ = st.save(dir)
	_ = os.Remove(previousOf(exe))
	return to
}

// uncountStart takes back the start that settleUpdate counted. A start that
// was ended from outside, by a shutdown or a restart for another reason, says
// nothing about the new version.
func uncountStart(dir string) {
	st := readUpdate(dir)
	if st.Pending != nil && st.Pending.Starts > 0 {
		st.Pending.Starts--
		_ = st.save(dir)
	}
}

// upgrade replaces the program file with the version a signed manifest
// describes. The new program is checked against the manifest, run once, and
// asked whether it could run the computer enrolled in dir, before it takes
// the place of the old one in a single step. The old one is kept beside it,
// with a note in dir, until the new one has reached the relay. With auto set
// the caller is the service updating itself. note is something the person
// who asked should be told when the update went ahead.
func upgrade(ctx context.Context, p *portal, r *manifest, exe, dir string, auto bool) (note string, err error) {
	f, ok := r.Files[assetName()]
	want, e := hex.DecodeString(f.SHA256)
	if !ok || e != nil || len(want) != sha256.Size || f.Size < 1 || f.Size > 256<<20 {
		return "", errors.New("这个版本没有适用于本机系统的程序")
	}
	tmp, e := os.CreateTemp(filepath.Dir(exe), ".whale-update-*")
	if e != nil {
		return "", errors.New("程序所在的目录不可写，无法自动更新：" + filepath.Dir(exe))
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	sum := sha256.New()
	e = p.fetch(ctx, "/dl/"+assetName()+"?v="+r.Version, f.Size, io.MultiWriter(tmp, sum))
	size, _ := tmp.Seek(0, io.SeekCurrent)
	if e == nil {
		e = tmp.Sync()
	}
	if ce := tmp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return "", e
	}
	if size != f.Size || hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(f.SHA256) {
		return "", errors.New("下载的程序和签名清单不一致，已丢弃")
	}
	if e = os.Chmod(staged, 0755); e != nil { //nolint:gosec // G302: the program file has to be executable
		return "", e
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	out, e := exec.CommandContext(check, staged, "version").Output() //nolint:gosec // G204: the program just downloaded, whose digest the signed manifest vouches for
	cancel()
	if e != nil || !strings.HasPrefix(string(out), "WhaleBridge "+r.Version+" ") {
		return "", errors.New("新版本的程序在这台电脑上不能运行，已丢弃")
	}
	// A computer that is not enrolled has nothing a new program could fail at,
	// and no service to notice that it did.
	m, _ := openMachine(dir)
	if m != nil {
		defer m.hub.client.CloseIdleConnections()
		if note, err = vet(ctx, m, staged, dir, r.Version, auto); err != nil {
			return "", err
		}
	}
	st, previous := readUpdate(dir), previousOf(exe)
	was := st
	// An earlier update that has not proved itself yet is replaced in turn.
	// What is kept to go back to stays the program from before both.
	again := m != nil && runtime.GOOS != "windows" && st.Pending != nil && st.Pending.To == version && exists(previous)
	if m != nil {
		from := version
		if again {
			from = st.Pending.From
		}
		st.Pending = &updatePending{From: from, To: r.Version, At: time.Now().UTC().Truncate(time.Second)}
		if !auto && st.Skip == r.Version {
			st.Skip = ""
		}
		// The note is written first. Should this process end before the
		// program is in place, the note names a version that is not running,
		// and is dropped.
		if e = st.save(dir); e != nil {
			return "", errors.New("没能在 " + dir + " 里记下这次更新。为了出问题时能退回，这次不更新")
		}
	}
	if e = swap(staged, exe, previous, m != nil && !again, runtime.GOOS == "windows", os.Rename); e != nil {
		if m != nil {
			_ = was.save(dir)
		}
		return "", e
	}
	return note, nil
}

// refresh looks for a newer version and takes it. The service runs it beside
// its loop, which a download must not hold up. It returns a line for the log,
// or nothing when there was nothing to do.
func refresh(ctx context.Context, dir, exe string) string {
	m, e := openMachine(dir)
	if e != nil {
		return ""
	}
	defer m.hub.client.CloseIdleConnections()
	r, e := latest(ctx, m.hub)
	if e != nil || !newer(r.Version, version) {
		return ""
	}
	if st := readUpdate(dir); st.Skip == r.Version || st.Pending != nil {
		return ""
	}
	if _, e = upgrade(ctx, m.hub, r, exe, dir, true); e != nil {
		if ctx.Err() != nil || errors.Is(e, errStopped) {
			return ""
		}
		return "自动更新到 " + r.Version + " 没有成功：" + e.Error()
	}
	return "已下载并校验新版本 " + r.Version
}

// knockWait is how long a relay gets to turn this computer's certificate down
// after the handshake. Tests shorten it.
var knockWait = time.Second

// tryRelay opens a connection to the relay the way the service does, as far as
// both sides having shown their certificates, and closes it again. No role
// is announced, so the relay has nothing to act on and the service at work
// keeps its place.
func tryRelay(ctx context.Context, cfg *settings) error {
	g := newEngine(cfg)
	defer g.cancel()
	defer g.kill()
	raw, e := g.dialTCP(ctx, cfg.Server)
	if e != nil {
		return errors.New("连不上中继 " + cfg.Server)
	}
	defer raw.Close()
	c := tls.Client(raw, cfg.tls)
	timeout(c, cfg.Handshake)
	if e = c.HandshakeContext(ctx); e != nil {
		return errors.New("和中继 " + cfg.Server + " 的握手没有成功")
	}
	// A relay that does not accept the certificate says so only after the
	// handshake has ended on this side. Silence means it is waiting to hear
	// who is calling.
	timeout(c, knockWait)
	var first [1]byte
	_, e = c.Read(first[:])
	var op *net.OpError
	if errors.As(e, &op) && op.Op == "remote error" {
		return errors.New("中继 " + cfg.Server + " 不接受这台电脑的证书")
	}
	return nil
}

// selfCheck is what a program is asked before it takes the place of the one
// that runs this computer: can it read the enrolment and the configuration,
// reach the relay with this computer's certificate, and have the hub accept
// a request it signs. It changes nothing, here or anywhere else. Its last
// line is the verdict the running version reads:
//
//	whale-check: ok
//	whale-check: state | relay | hub <reason>
//
// Every later version has to keep the command and that line: the version in
// the field decides by them whether it lets itself be replaced.
func selfCheck(ctx context.Context) error {
	fail := func(stage string, e error) error {
		fmt.Fprintln(os.Stderr, e)
		fmt.Println("whale-check: " + stage)
		return errSaid
	}
	dir, e := stateDir()
	if e != nil {
		return fail("state", e)
	}
	// Without a credential there is nothing a new program could fail at.
	m, e := openMachine(dir)
	if errors.Is(e, errNotEnrolled) || errors.Is(e, errLoggedOut) {
		fmt.Println("whale-check: ok")
		return nil
	}
	if e != nil {
		return fail("state", e)
	}
	defer m.hub.client.CloseIdleConnections()
	// A certificate that has run out is nothing this program could do better
	// with than the one at work: the relay takes it from neither, and the
	// configuration loads for neither. That is no verdict on the program, so
	// it is reported as the relay being out of reach, which is held against a
	// new version only while the running one is connected.
	if !m.usable(time.Now()) {
		return fail("relay", errors.New("这台电脑的证书不在有效期内，中继不会接纳它。等后台服务续期之后再检查"))
	}
	secure, e := m.secure()
	var cfg *settings
	if e == nil {
		cfg, e = m.settingsFor(secure, "device", Route{Name: m.state.Device.ID}, 1)
	}
	if e != nil {
		return fail("state", e)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if e = tryRelay(ctx, cfg); e != nil {
		return fail("relay", e)
	}
	if _, e = m.status(ctx); e != nil {
		return fail("hub "+reasonOf(e), e)
	}
	fmt.Println("whale-check: ok")
	return nil
}

func updateCommand(ctx context.Context, f *flag.FlagSet, args []string) error {
	auto := f.String("auto", "", "on 或 off：是否自动更新")
	only := f.Bool("check", false, "只检查，不安装")
	if e := parse(f, args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return misuse("多余参数，请查看 whale update -h")
	}
	if *auto != "" && *auto != "on" && *auto != "off" {
		return misuse("auto 请填 on 或 off")
	}
	dir, e := stateDir()
	if e != nil {
		return e
	}
	// A computer that signed out still knows its hub and keeps its settings,
	// and is updated like any other.
	var known *localState
	m, e := openMachine(dir)
	switch {
	case e == nil:
		known = m.state
	case errors.Is(e, errLoggedOut):
		if known, e = readState(dir); e != nil {
			return e
		}
	case !errors.Is(e, errNotEnrolled):
		return e
	}
	exe, brewed, e := program()
	if e != nil {
		return e
	}
	if *auto != "" {
		if known == nil {
			return errNotEnrolled
		}
		want := ""
		if *auto == "off" {
			want = "off"
		}
		if e = amend(dir, func(st *localState) (bool, error) {
			changed := st.Update != want
			st.Update = want
			return changed, nil
		}); e != nil {
			return e
		}
		switch {
		case *auto == "off":
			fmt.Println("已关闭自动更新。需要时运行 whale update。")
		case brewed:
			fmt.Println("这份程序由 Homebrew 管理，更新请用 brew upgrade whalebridge。")
		default:
			fmt.Println("已打开自动更新：有新版本时，后台服务在空闲时自动换用。")
		}
		return nil
	}
	var p *portal
	if m != nil {
		p = m.hub
	} else {
		address := os.Getenv("WHALE_HUB")
		if known != nil {
			address = known.Hub
		}
		if address == "" {
			address = officialHub
		}
		if p, e = newPortal(address); e != nil {
			return e
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	r, e := latest(ctx, p)
	if e != nil {
		return e
	}
	switch {
	case !newer(r.Version, version):
		fmt.Printf("已是最新版本 %s。\n", version)
	case brewed:
		fmt.Printf("有新版本 %s。这份程序由 Homebrew 管理，请运行：brew upgrade whalebridge\n", r.Version)
	case *only:
		fmt.Printf("有新版本 %s（现在是 %s）。运行 whale update 安装。\n", r.Version, version)
	default:
		note, e := upgrade(ctx, p, r, exe, dir, false)
		if e != nil {
			return e
		}
		if note != "" {
			fmt.Println(note)
		}
		fmt.Printf("已更新到 %s。后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。\n", r.Version)
		if m != nil {
			fmt.Printf("原来的 %s 先留着：新版本连上服务器后删除，一直连不上就自动换回。\n", version)
		}
	}
	return nil
}
