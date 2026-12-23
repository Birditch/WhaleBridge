package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"
)

// What a person types on the computer that runs Orca:
//
//	whale up      sign in, enrol this computer, keep it connected
//	whale pair    hand the computer's address to Orca, which prints the link
//
// The other side installs nothing. It opens that link in its own Orca and
// connects straight to the hub, which passes the connection on.

// officialHub is where a freshly installed program signs in.
var officialHub = "https://bridge.birditch.net"

// orcaPort is where Orca listens on the computer it runs on.
const orcaPort = "127.0.0.1:6768"

var errNotEnrolled = errors.New("这台电脑还没有登记，请先运行 whale up")

// stateDir is where this computer keeps what it was enrolled with. It is
// apart from the directories of hand-made configurations, so removing it
// never touches those.
func stateDir() (string, error) {
	if d := os.Getenv("WHALE_HOME"); d != "" {
		return filepath.Abs(d)
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", errors.New("找不到用户主目录")
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "WhaleBridge"), nil
	case "windows":
		if d := os.Getenv("LocalAppData"); d != "" {
			return filepath.Join(d, "WhaleBridge"), nil
		}
		return filepath.Join(home, "AppData", "Local", "WhaleBridge"), nil
	}
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "whalebridge"), nil
	}
	return filepath.Join(home, ".local", "share", "whalebridge"), nil
}

// logPathFor is the file the service of the computer enrolled in dir writes
// to. On Linux the journal keeps the log, and this is only the place a
// foreground run would use. It depends on nothing but the directory: the
// command that installs the service and the service itself agree on it,
// whatever their environments are.
func logPathFor(dir string) string {
	if runtime.GOOS == "darwin" {
		if home, e := os.UserHomeDir(); e == nil && dir == filepath.Join(home, "Library", "Application Support", "WhaleBridge") {
			return filepath.Join(home, "Library", "Logs", "WhaleBridge", "whale.log")
		}
	}
	return filepath.Join(dir, "logs", "whale.log")
}

func logPath() string {
	dir, _ := stateDir()
	return logPathFor(dir)
}

// stateFiles are the names this program writes into its state directory.
// Only these, and what it leaves beside them while writing, are ever deleted
// from it.
var stateFiles = []string{"bridge.yaml", "identity.key", "identity.crt", "ca.crt", "issuer.crt", "join.json", "update.json", "no-service", "daemon.lock"}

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
			if gone = gone || g; len(l) > 0 || exists(path) {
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

// clearState removes this program's files from the state directory.
func clearState(dir string) (gone bool, left []string) {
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
		return fmt.Errorf("目录 %s 里有不属于本程序的文件（%s），不会覆盖。请先移走，或用 WHALE_HOME 指定别的目录", dir, plain(strings.Join(foreign, "、")))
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

func exists(path string) bool {
	_, e := os.Lstat(path)
	return e == nil
}

// What the person last decided about the background service, where it is
// not this program's to keep running. It is kept in a file of its own beside
// the enrolment, so that a command which only wants the computer's address
// does not start a service somebody has stopped.
const (
	parkedManual  = "manual"  // enrolled with --no-service: the person runs the daemon
	parkedStopped = "stopped" // stopped with down
)

// parked reads that decision: empty when the service is to be kept running.
func parked(dir string) string {
	raw, e := os.ReadFile(filepath.Join(dir, "no-service"))
	switch {
	case e != nil:
		return ""
	case strings.TrimSpace(string(raw)) == parkedStopped:
		return parkedStopped
	}
	return parkedManual
}

// park records the decision, or with an empty one takes it back.
func park(dir, how string) {
	path := filepath.Join(dir, "no-service")
	if how == "" {
		_ = os.Remove(path)
		return
	}
	if parked(dir) != how {
		_ = writeFile(path, []byte(how+"\n"), 0600)
	}
}

// staleAfter is how old something an interrupted run left behind has to be
// before the service tidies it away. Younger, it may be a command at work.
const staleAfter = 10 * time.Minute

// sweep removes what an interrupted run of this program left behind: the
// copies it writes beside a file before putting it in place, half an
// enrolment with a private key in it, half an update, the working directory
// of the install script. Only names this program makes up are matched, and
// only what is at least age old. It reports what it removed.
func sweep(dir, exe string, brewed bool, age time.Duration) (gone []string) {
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
	beside(filepath.Dir(logPathFor(dir)), logFiles)
	if b, e := newBackground(); e == nil {
		beside(filepath.Dir(b.plist()), []string{serviceLabel + ".plist"})
		beside(filepath.Dir(b.unit()), []string{serviceUnit})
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

// --- an enrolled computer ------------------------------------------------------------

type machine struct {
	dir  string
	note joined
	key  ed25519.PrivateKey
	leaf *x509.Certificate
	hub  *portal
}

func openMachine(dir string) (*machine, error) {
	raw, e := os.ReadFile(filepath.Join(dir, "join.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil, errNotEnrolled
	}
	broken := errors.New("本机的登记文件已经损坏。请运行 whale uninstall 清理，再运行 whale up")
	m := &machine{dir: dir}
	if e != nil || json.Unmarshal(raw, &m.note) != nil || m.note.Role != "device" || !validID.MatchString(m.note.Identity) {
		return nil, broken
	}
	if m.hub, e = newPortal(m.note.Hub); e != nil {
		return nil, broken
	}
	block := func(name string) []byte {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		p, _ := pem.Decode(b)
		if p == nil {
			return nil
		}
		return p.Bytes
	}
	parsed, e := x509.ParsePKCS8PrivateKey(block("identity.key"))
	key, ok := parsed.(ed25519.PrivateKey)
	if e != nil || !ok {
		return nil, broken
	}
	if m.leaf, e = x509.ParseCertificate(block("identity.crt")); e != nil {
		return nil, broken
	}
	if pub, ok := m.leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(key.Public()) {
		return nil, broken
	}
	m.key = key
	return m, nil
}

// ask posts one request like send does, and gives up as soon as ctx ends: a
// service that is told to stop does not sit out a slow answer.
func (p *portal) ask(ctx context.Context, path string, head map[string]string, body []byte, out any) error {
	req, e := http.NewRequestWithContext(ctx, "POST", p.base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whale/"+version)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	res, e := p.client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return &offlineError{"连不上门户 " + p.base + "，请检查网络"}
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return &offlineError{"门户的回答没有读完，请重试"}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var fail struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(raw, &fail) == nil && fail.Error.Message != "" {
			return &apiError{res.StatusCode, fail.Error.Code, plain(fail.Error.Message)}
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 %s 是鲸桥门户", res.StatusCode, p.base)
	}
	if out != nil && len(raw) > 0 && json.Unmarshal(raw, out) != nil {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return nil
}

// errStopped is what a request reports that was given up because its caller
// was told to stop.
var errStopped = errors.New("已取消")

// offlineError is a request that never got an answer: the network, not the
// hub, is what failed.
type offlineError struct{ text string }

func (e *offlineError) Error() string { return e.text }

// call sends a request this computer signs with its own key.
func (m *machine) call(ctx context.Context, path string, in, out any) error {
	body := []byte("{}")
	if in != nil {
		body, _ = json.Marshal(in)
	}
	at, nonce := strconv.FormatInt(time.Now().Unix(), 10), token(16)
	sig := ed25519.Sign(m.key, machineMessage(m.hub.base, "POST", path, at, nonce, body))
	return m.hub.ask(ctx, path, map[string]string{"X-Whale-Machine": m.note.Identity, "X-Whale-Time": at, "X-Whale-Nonce": nonce,
		"X-Whale-Certificate": base64.StdEncoding.EncodeToString(m.leaf.Raw), "X-Whale-Signature": base64.StdEncoding.EncodeToString(sig)}, body, out)
}

// machineView is what the hub knows about this computer.
type machineView struct {
	ID, Name, State, Address, Account, Hub, Offered string
	Paused                                          bool
	Device                                          *struct {
		Online bool
		Target string
		Since  *time.Time
	}
	Traffic struct{ Up, Down, Streams int64 }
}

func (m *machine) status(ctx context.Context) (*machineView, error) {
	v := &machineView{}
	if e := m.call(ctx, "/api/v1/machine/status", nil, v); e != nil {
		return nil, e
	}
	return v, nil
}

// forgotten reports whether the hub says it has removed this computer. It is
// the one answer that ends an enrolment. An account that is switched off, a
// request the hub could not check and every kind of failure leave it alone.
func forgotten(e error) bool {
	var fail *apiError
	return errors.As(e, &fail) && fail.status == 410 && fail.code == "machine_removed"
}

// reasonOf names why the hub could not be asked, or would not answer, in a
// word a program can act on. Only words this program knows are passed on.
func reasonOf(e error) string {
	var fail *apiError
	var offline *offlineError
	switch {
	case e == nil:
		return ""
	case errors.As(e, &offline):
		return "unreachable"
	case errors.As(e, &fail):
		switch fail.code {
		case "machine_removed", "account_disabled", "unverified", "clock", "rate_limited", "busy", "unavailable":
			return fail.code
		}
	}
	return "error"
}

// renew gets a fresh certificate for the same key and puts it in place.
func (m *machine) renew(ctx context.Context) error {
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, m.key)
	if e != nil {
		return e
	}
	var out struct {
		Certificate string
	}
	if e = m.call(ctx, "/api/v1/machine/renew", map[string]string{"csr": string(encode("CERTIFICATE REQUEST", csr))}, &out); e != nil {
		return e
	}
	block, _ := pem.Decode([]byte(out.Certificate))
	if block == nil {
		return errors.New("门户签发的证书无法解析")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return errors.New("门户签发的证书无法解析")
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(m.key.Public()) || !leaf.NotAfter.After(m.leaf.NotAfter) {
		return errors.New("门户签发的证书不属于这台电脑")
	}
	if e = writeFile(filepath.Join(m.dir, "identity.crt"), []byte(out.Certificate), 0600); e != nil {
		return errors.New("新证书没能写入 " + m.dir)
	}
	m.leaf = leaf
	return nil
}

// usable reports whether the relay takes this computer's certificate at the
// given moment: one that has run out is turned away, and so is one that, by a
// clock far behind, has not begun yet. The hub is less strict: it still
// answers the key, which is how a certificate that ran out is renewed.
func (m *machine) usable(now time.Time) bool {
	return !now.Before(m.leaf.NotBefore) && now.Before(m.leaf.NotAfter)
}

// reread takes up a later certificate that another process has put in place
// for the same key: whale up renews one that has run out, as the service does.
func (m *machine) reread() {
	raw, e := os.ReadFile(filepath.Join(m.dir, "identity.crt"))
	if e != nil {
		return
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); ok && pub.Equal(m.key.Public()) && leaf.NotAfter.After(m.leaf.NotAfter) {
		m.leaf = leaf
	}
}

// certified makes sure an enrolled computer has a certificate the relay takes
// before anything is done about its service: one that has run out, or is about
// to, is renewed here. Where that fails and the certificate is of no use any
// longer, the command ends with what stands in the way. A service started
// without a certificate could only wait for the same thing.
func certified(ctx context.Context, m *machine, say func(string, ...any)) error {
	const date = "2006-01-02"
	now := time.Now()
	if now.Before(m.leaf.NotBefore) {
		return fmt.Errorf("这台电脑的证书从 %s 起才有效，而系统时间还没有到那一天。请校准系统时间后再运行 whale up", m.leaf.NotBefore.Local().Format(date))
	}
	left := m.leaf.NotAfter.Sub(now)
	if left >= renewForce {
		return nil
	}
	was := m.leaf.NotAfter.UTC().Format(date)
	e := m.renew(ctx)
	switch {
	case e == nil && left <= 0:
		say("这台电脑的证书已于 %s 过期，已经向门户续期，新的证书 %s 到期。", was, m.leaf.NotAfter.UTC().Format(date))
		return nil
	case e == nil:
		say("这台电脑的证书快到期了（%s），已经向门户续期，新的证书 %s 到期。", was, m.leaf.NotAfter.UTC().Format(date))
		return nil
	case errors.Is(e, errStopped):
		return e
	case left > 0:
		say("提示：这台电脑的证书 %s 到期，这次没能续期（%v）。后台服务会继续尝试。", was, e)
		return nil
	}
	next := "请稍后再运行 whale up"
	switch reasonOf(e) {
	case "unreachable":
		next = "网络恢复后再运行 whale up；已经装着的后台服务也会自己续期"
	case "rate_limited", "busy", "unavailable":
		next = "请过几分钟再运行 whale up；已经装着的后台服务也会自己续期"
	case "account_disabled":
		next = "账号恢复后再运行 whale up；已经装着的后台服务也会自己续期"
	case "unverified":
		next = "请确认 whale 是最新版本（whale update），再运行 whale up"
	case "clock":
		next = "请校准系统时间后再运行 whale up"
	case "machine_removed":
		next = "请再运行一次 whale up 重新登记"
	}
	return fmt.Errorf("这台电脑的证书已于 %s 过期，向门户续期没有成功：%w\n登记没有改动，后台服务这次没有动。%s", was, e, next)
}

// --- signing in ------------------------------------------------------------------------

// browse opens an address in the person's browser and reports whether it had
// one to ask: over SSH, or on a machine without a screen, there is none. Tests
// replace it.
var browse = func(address string) bool {
	if os.Getenv("WHALE_NO_BROWSER") != "" {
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

// computerName is what this computer is called in its owner's list. Tests
// replace it.
var computerName = func() string {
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
	if clean, ok := cleanName(name, 48); ok {
		return clean
	}
	return "我的电脑"
}

// signIn has the person in front of this computer approve it in a browser and
// returns the ticket that enrols it.
func signIn(ctx context.Context, p *portal, name, resume string, replace, named bool, say func(string, ...any)) (ticket string, err error) {
	body, _ := json.Marshal(map[string]any{"name": name, "platform": runtime.GOOS + "/" + runtime.GOARCH, "version": version, "replace": replace, "named": named, "resume": resume})
	var start struct {
		Secret, Code, URL string
		Interval          int
		Expires           time.Time
	}
	if e := p.ask(ctx, "/api/v1/cli/start", nil, body, &start); e != nil {
		return "", e
	}
	if !validPoll.MatchString(start.Secret) || !strings.HasPrefix(start.URL, p.base+"/") || start.Code == "" {
		return "", errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	how := "请在浏览器里打开下面的地址（用哪台设备都行），用 GitHub 登录并确认这台电脑："
	if browse(start.URL) {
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
		if e := p.ask(ctx, "/api/v1/cli/poll", nil, ask, &got); e != nil {
			if errors.Is(e, errStopped) {
				return "", errStopped
			}
			var fail *apiError
			if errors.As(e, &fail) && fail.status == 404 {
				return "", errors.New("等待超时，这次登录已经过期。请重新运行 whale up")
			}
			if failures++; failures > 30 {
				return "", e
			}
			continue
		}
		failures = 0
		switch got.State {
		case "approved":
			if !validTicket.MatchString(got.Ticket) {
				return "", errors.New("门户的回答格式不对，请确认两边版本一致")
			}
			say("已确认，账号 %s。", plain(got.Login))
			return got.Ticket, nil
		case "refused":
			return "", errors.New("你在浏览器里拒绝了这次登录")
		}
	}
}

// --- up ------------------------------------------------------------------------------------

type upOptions struct {
	hub, name, target string
	replace           bool
	sleep             bool   // let the computer idle-sleep even on mains power
	sleepGiven        bool   // --allow-sleep was written out, with either value
	resume            string // the bridge this computer had before the hub forgot it
	foreground        bool   // enrol only; the person runs "whale daemon" themselves
	stopped           bool   // enrol only; the service stays stopped, as "whale down" left it
	say               func(string, ...any)
}

// standing is the state of this computer as status and up report it.
type standing struct {
	Version  string `json:"version"`
	Enrolled bool   `json:"enrolled"`
	Name     string `json:"name,omitempty"`
	Account  string `json:"account,omitempty"`
	Hub      string `json:"hub,omitempty"`
	Address  string `json:"address,omitempty"`
	State    string `json:"state,omitempty"`  // as the hub sees it: ready, device_offline, target_down, no_slots, paused
	Online   bool   `json:"online"`           // connected to the hub's relay
	Orca     string `json:"orca,omitempty"`   // reachable, unreachable or unknown
	Target   string `json:"target,omitempty"` // where this computer forwards to
	Service  struct {
		Installed bool `json:"installed"`
		Running   bool `json:"running"`
		PID       int  `json:"pid,omitempty"`
		Disabled  bool `json:"disabled,omitempty"` // macOS: switched off in System Settings, so not started at login
		ByHand    bool `json:"byHand,omitempty"`   // a whale daemon somebody runs by hand is at work, not the service the system keeps
	} `json:"service"`
	Certificate string `json:"certificate,omitempty"`        // expiry
	Expired     bool   `json:"certificateExpired,omitempty"` // it has run out: the relay turns this computer away until it is renewed
	Offered     string `json:"offered,omitempty"`            // the version the hub hands out
	Skipped     string `json:"skipped,omitempty"`            // a version that failed on this computer and is not taken by itself again
	AutoUpdate  bool   `json:"autoUpdate"`
	Managed     string `json:"managed,omitempty"` // "homebrew" when a package manager owns the program
	Problem     string `json:"problem,omitempty"`
	Reason      string `json:"reason,omitempty"` // why the hub gave no status: unreachable, machine_removed, account_disabled, unverified, clock, …
	Awake       string `json:"awake,omitempty"`  // macOS: when the service keeps the computer from idle sleep: mains (and while someone is connected) or never
	log         string // where the log of the service is read, when one is installed
	manual      bool   // enrolled with --no-service: the person runs the daemon
	stopped     bool   // the person stopped the service with down
	streams     int64
	up, down    int64
	since       *time.Time
}

// target reads where an enrolled computer forwards to.
func targetOf(dir string) string {
	raw, e := os.ReadFile(filepath.Join(dir, "bridge.yaml"))
	c := defaults()
	if e != nil || yaml.Unmarshal(raw, &c) != nil || len(c.Routes) != 1 {
		return ""
	}
	return c.Routes[0].Target
}

// retarget points an enrolled computer at another local service. The running
// service picks the change up by itself.
func retarget(dir, target string) error {
	_, e := reconfigure(dir, func(c *Config) bool {
		if c.Routes[0].Target == target {
			return false
		}
		c.Routes[0].Target = target
		return true
	})
	return e
}

// resleep sets whether an enrolled computer may idle-sleep on mains power,
// and reports whether that was a change. The running service follows within
// seconds.
func resleep(dir string, allow bool) (changed bool, err error) {
	return reconfigure(dir, func(c *Config) bool {
		if c.AllowSleep == allow {
			return false
		}
		c.AllowSleep = allow
		return true
	})
}

// reconfigure changes the configuration of an enrolled computer. change
// reports whether it altered anything; when it did not, the file is left as
// it is.
func reconfigure(dir string, change func(*Config) bool) (changed bool, err error) {
	path := filepath.Join(dir, "bridge.yaml")
	raw, e := os.ReadFile(path)
	c := defaults()
	if e != nil || yaml.Unmarshal(raw, &c) != nil || len(c.Routes) != 1 {
		return false, errors.New("本机的配置无法读取。请运行 whale uninstall 清理，再运行 whale up")
	}
	if !change(&c) {
		return false, nil
	}
	if e = c.validate(); e != nil {
		return false, e
	}
	d := defaults()
	if c.KeepAlive == d.KeepAlive {
		c.KeepAlive = 0
	}
	if c.SelfTest == d.SelfTest {
		c.SelfTest = 0
	}
	text, e := yaml.Marshal(c)
	if e != nil {
		return false, e
	}
	return true, writeFile(path, text, 0600)
}

// sleepOf reads whether an enrolled computer may idle-sleep on mains power.
func sleepOf(dir string) bool {
	raw, e := os.ReadFile(filepath.Join(dir, "bridge.yaml"))
	c := defaults()
	return e == nil && yaml.Unmarshal(raw, &c) == nil && c.AllowSleep
}

// survey gathers what is known about this computer right now.
func survey(ctx context.Context, dir string, m *machine) *standing {
	o := &standing{Version: version, Enrolled: m != nil}
	_, brewed, _ := program()
	if brewed {
		o.Managed = "homebrew"
	}
	if b, e := newBackground(); e == nil {
		o.Service.Installed, o.Service.Running, o.Service.PID = b.state()
		o.Service.Disabled = o.Service.Installed && b.disabled()
		o.log = b.logs()
	}
	if m == nil {
		return o
	}
	o.Service.ByHand = !o.Service.Running && working(dir)
	switch parked(dir) {
	case parkedManual:
		o.manual = true
	case parkedStopped:
		o.stopped = true
	}
	o.Name, o.Hub, o.Target, o.AutoUpdate = m.note.Name, m.note.Hub, targetOf(dir), m.note.Update != "off" && !brewed
	o.Skipped = readUpdate(dir).Skip
	if runtime.GOOS == "darwin" {
		if o.Awake = "mains"; sleepOf(dir) {
			o.Awake = "never"
		}
	}
	o.Certificate, o.Expired = m.leaf.NotAfter.UTC().Format("2006-01-02"), !time.Now().Before(m.leaf.NotAfter)
	v, e := m.status(ctx)
	if e != nil {
		o.Problem, o.Reason = e.Error(), reasonOf(e)
		return o
	}
	o.Name, o.Account, o.Address, o.State, o.Offered = v.Name, v.Account, v.Address, v.State, v.Offered
	if d := v.Device; d != nil {
		o.Online, o.Orca, o.since = d.Online, d.Target, d.Since
	}
	o.streams, o.up, o.down = v.Traffic.Streams, v.Traffic.Up, v.Traffic.Down
	return o
}

// recheck is how long up waits before it asks the hub a second time whether
// this computer was removed. Tests shorten it.
var recheck = time.Second

// again asks the hub once more whether it has removed this computer: nothing
// is thrown away on one answer.
func again(ctx context.Context, m *machine) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(recheck):
	}
	_, e := m.status(ctx)
	return forgotten(e)
}

func up(ctx context.Context, o upOptions) (*standing, error) {
	say := o.say
	if say == nil {
		say = func(string, ...any) {}
	}
	dir, e := stateDir()
	if e != nil {
		return nil, e
	}
	if o.target != "" && !addr(o.target, false) {
		return nil, errors.New("target 请填写这台电脑上 Orca 的地址，例如 127.0.0.1:6768")
	}
	m, e := openMachine(dir)
	if e != nil && !errors.Is(e, errNotEnrolled) {
		return nil, e
	}
	if o.sleepGiven && runtime.GOOS != "darwin" {
		say("--allow-sleep 只在 macOS 上起作用，这里没有用到。")
	}
	known := "" // what this computer is called now, when it is enrolled
	if m != nil {
		known = m.note.Name
		if o.hub != "" {
			if p, e := newPortal(o.hub); e != nil {
				return nil, e
			} else if p.base != m.note.Hub {
				return nil, fmt.Errorf("这台电脑已经登记在 %s。要换一个门户，请先运行 whale uninstall", m.note.Hub)
			}
		}
		v, e := m.status(ctx)
		if v != nil && v.Name != "" {
			known = v.Name
		}
		if forgotten(e) && again(ctx, m) {
			say("这台电脑的登记已经失效（在面板里被移除、被吊销，或被另一台电脑用 --replace 接管），重新登记。")
			if b, e := newBackground(); e == nil {
				_, _ = b.remove(false)
			}
			if o.hub, o.resume = m.note.Hub, m.note.Bridge; o.target == "" {
				o.target = targetOf(dir)
			}
			clearState(dir)
			m = nil
		}
	}
	if m == nil {
		if m, e = enlist(ctx, dir, o, say); e != nil {
			return nil, e
		}
	} else {
		if e = certified(ctx, m, say); e != nil {
			return nil, e
		}
		// The computer is enrolled and stays so. What can be changed here is
		// changed, and what was only meant for enrolling is said to be unused:
		// an option is never dropped without a word.
		if o.target != "" {
			if e = retarget(dir, o.target); e != nil {
				return nil, e
			}
		}
		if o.sleepGiven && runtime.GOOS == "darwin" {
			changed, e := resleep(dir, o.sleep)
			switch {
			case e != nil:
				return nil, e
			case changed && o.sleep:
				say("已改为：接着电源时也允许这台电脑闲置睡眠（睡着后连不上）。后台服务几秒内自己换用，进行中的连接会重连一次。")
			case changed:
				say("已改为：接着电源时不让这台电脑闲置睡眠。后台服务几秒内自己换用，进行中的连接会重连一次。")
			}
		}
		if name, ok := cleanName(o.name, 48); o.name != "" && (!ok || name != known) {
			say("这台电脑已经登记为“%s”，名字由门户保管，--name 这次没有用到。改名请到 %s/app", plain(known), m.note.Hub)
		}
		if o.replace {
			say("--replace 只在登记时用来接管账号里同名的电脑。这台电脑已经登记，这次没有用到。")
		}
	}
	// What was asked for about the service is remembered for the commands
	// that come later.
	switch {
	case o.stopped:
		park(dir, parkedStopped)
	case o.foreground:
		park(dir, parkedManual)
	default:
		park(dir, "")
	}
	if !o.foreground && !o.stopped {
		b, e := newBackground()
		if e == nil {
			e = b.ensure()
		}
		switch {
		case errors.Is(e, errNoService):
			say("%v。\n请让下面这条命令一直运行（例如放进你自己的服务管理器）：\n  %s daemon", e, quoted(b.exe))
			return survey(ctx, dir, m), nil
		case e != nil:
			return nil, e
		}
		if runtime.GOOS == "linux" && !lingering() {
			say("提示：要让它在你退出登录后继续运行，请执行一次 sudo loginctl enable-linger %s", os.Getenv("USER"))
		}
	}
	// The service needs a moment to reach the relay.
	var now *standing
	for end := time.Now().Add(reachWait); ; {
		now = survey(ctx, dir, m)
		if o.foreground || o.stopped || now.Online || now.Problem != "" || !time.Now().Before(end) {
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

// reachWait is how long up waits for the service it has just started to
// reach the relay, before it reports what it sees. Tests shorten it.
var reachWait = 20 * time.Second

// enlist enrols this computer: with an API key from the environment, or with
// the approval of the person in front of it.
func enlist(ctx context.Context, dir string, o upOptions, say func(string, ...any)) (*machine, error) {
	address := o.hub
	if address == "" {
		address = os.Getenv("WHALE_HUB")
	}
	if address == "" {
		address = officialHub
	}
	p, e := newPortal(address)
	if e != nil {
		return nil, e
	}
	defer p.client.CloseIdleConnections()
	if e = roomFor(dir); e != nil {
		return nil, e
	}
	name, named := computerName(), o.name != ""
	if named {
		var ok bool
		if name, ok = cleanName(o.name, 48); !ok {
			return nil, errors.New("name 需要 1–48 个字符")
		}
	}
	target := o.target
	if target == "" {
		target = orcaPort
	}
	bearer := strings.TrimSpace(os.Getenv("WHALE_KEY"))
	if bearer != "" && !validKey.MatchString(bearer) {
		return nil, errors.New("环境变量 WHALE_KEY 不是有效的 API 密钥（形如 wbk_…）")
	}
	if bearer == "" {
		if bearer, e = signIn(ctx, p, name, o.resume, o.replace, named, say); e != nil {
			return nil, e
		}
	}
	out, key, e := p.register(bearer, map[string]any{"bridge": name, "label": name, "role": "device", "create": true, "replace": o.replace, "unique": !named, "resume": o.resume})
	if e != nil {
		return nil, e
	}
	c := defaults()
	c.Role, c.Server, c.BurstPool, c.Drain, c.AllowSleep = "device", out.Server, 16, 3*time.Second, o.sleep
	if out.Pool > 0 && out.Pool < c.Pool {
		c.Pool = out.Pool
	}
	c.Routes = []Route{{Name: out.Route, Target: target}}
	if e = c.validate(); e != nil {
		return nil, e
	}
	// Whatever an earlier, removed enrolment left behind makes way.
	clearState(dir)
	note := joined{Hub: p.base, Bridge: out.Bridge.ID, Name: out.Bridge.Name, Identity: out.Identity, Role: "device", At: time.Now().UTC().Truncate(time.Second)}
	if exists(dir) {
		e = fmt.Errorf("目录 %s 里有不属于本程序的文件，请先移走", dir)
	} else {
		_, e = settle(dir, c, key, out, note)
	}
	if e != nil {
		// What the hub has just registered cannot be kept here. It is taken
		// back, so that no computer without a key stays on the account.
		if withdraw(ctx, p, key, out) == nil {
			return nil, fmt.Errorf("%w\n登记没能保存在这台电脑上，门户上的登记已经撤销", e)
		}
		return nil, fmt.Errorf("%w\n登记没能保存在这台电脑上。门户上留下了一台没有用的电脑“%s”，请到 %s/app 移除", e, plain(out.Bridge.Name), p.base)
	}
	say("已登记：%s", plain(out.Bridge.Name))
	return openMachine(dir)
}

// withdraw takes back an enrolment the hub has just made, with the key it was
// made for.
func withdraw(ctx context.Context, p *portal, key ed25519.PrivateKey, out *enrolled) error {
	block, _ := pem.Decode([]byte(out.Certificate))
	if block == nil {
		return errors.New("门户签发的证书无法解析")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return e
	}
	m := &machine{note: joined{Identity: out.Identity}, key: key, leaf: leaf, hub: p}
	// Also when the person has just pressed Ctrl-C: that is no reason to leave
	// the registration behind.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	return m.call(ctx, "/api/v1/machine/leave", nil, nil)
}

// --- what the commands print ---------------------------------------------------------------

func size(n int64) string {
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

func (o *standing) print(w io.Writer) {
	line := func(k, v string) { _, _ = fmt.Fprintf(w, "  %s  %s\n", k, v) }
	_, _ = fmt.Fprintf(w, "鲸桥 %s\n", o.Version)
	if !o.Enrolled {
		line("状态    ", "这台电脑还没有登记。运行 whale up 开始")
		return
	}
	name := o.Name
	if o.Account != "" {
		name += "（账号 " + o.Account + "）"
	}
	line("这台电脑", name)
	switch {
	case o.Reason == "machine_removed":
		line("状态    ", "这台电脑的登记已经失效：在面板里被移除、被吊销，或被另一台电脑用 --replace 接管。运行 whale up 重新登记")
	case o.Reason == "account_disabled":
		line("状态    ", "账号已被停用，这台电脑暂时不能使用。登记保留，恢复后自动接上")
	case o.Reason == "unverified":
		line("状态    ", "门户没有认可这台电脑的请求。请确认系统时间正确、whale 是最新版本（whale update）。登记没有改动")
	case o.Reason == "clock":
		line("状态    ", "这台电脑的时钟和服务器相差太多，请校准系统时间。登记没有改动")
	case o.Reason == "unreachable":
		line("状态    ", "连不上门户 "+o.Hub+"，请检查网络。后台服务会自己重试")
	case o.Problem != "":
		line("状态    ", "暂时无法从门户取得状态："+o.Problem)
	case o.State == "paused":
		line("状态    ", "已在面板里暂停")
	case !o.Online && o.manual && !o.Service.ByHand:
		line("状态    ", "已登记，还没有连接：等你运行 whale daemon")
	case !o.Online && o.stopped && !o.Service.Running && !o.Service.ByHand:
		line("状态    ", "没有连接：后台服务已经用 whale down 停掉。运行 whale up 恢复")
	case !o.Online && !o.Service.Running && !o.Service.ByHand:
		line("状态    ", "没有连接：后台服务没有在运行。运行 whale up 启动")
	case !o.Online && o.Expired:
		line("状态    ", "没有连接：这台电脑的证书已经过期，后台服务正在向门户续期，续上就会接上")
	case !o.Online:
		line("状态    ", "没有连上服务器，正在重试")
	case o.Orca == "unreachable":
		line("状态    ", "已连上服务器，但 Orca 没有在这台电脑上运行（"+o.Target+" 连不上）。打开 Orca 就会接上")
	case o.Orca == "reachable":
		line("状态    ", "已连上服务器，Orca 可以被访问")
	default:
		line("状态    ", "已连上服务器。Orca 能不能被访问还不知道")
	}
	if o.Address != "" {
		line("地址    ", o.Address)
	}
	switch {
	case o.Service.Running && o.Service.Disabled:
		line("后台服务", "运行中（进程 "+strconv.Itoa(o.Service.PID)+"），但已在“系统设置 → 通用 → 登录项与扩展”里被关闭，下次登录不会自动启动。在那里重新打开，或运行 whale up")
	case o.Service.Running:
		line("后台服务", "运行中（进程 "+strconv.Itoa(o.Service.PID)+"），登录后自动启动")
	case o.Service.ByHand:
		line("后台服务", "手动运行中：有一个 whale daemon 在运行，它不是系统管理的后台服务，结束后这台电脑就离线。要它开机自动运行，先结束它，再运行 whale up")
	case o.Service.Disabled:
		line("后台服务", "已在“系统设置 → 通用 → 登录项与扩展”里被关闭，所以没有运行。在那里重新打开，或运行 whale up")
	case o.Service.Installed:
		line("后台服务", "已安装，但没有在运行。原因见下面的日志")
	case o.manual:
		line("后台服务", "没有安装（按你的要求）")
	case o.stopped:
		line("后台服务", "已经用 whale down 停掉，不会自动启动。whale up 会重新安装并启动")
	default:
		line("后台服务", "没有安装（whale up 会安装并启动）")
	}
	// Wherever a service is installed, however it is doing: when something is
	// wrong, this is where to look.
	if o.Service.Installed && o.log != "" {
		line("日志    ", o.log)
	}
	if o.streams > 0 || o.up+o.down > 0 {
		line("流量    ", fmt.Sprintf("收 %s，发 %s，共 %d 次连接", size(o.up), size(o.down), o.streams))
	}
	switch o.Awake {
	case "mains":
		line("睡眠    ", "接着电源时不闲置睡眠，有人连接时用电池也保持唤醒。要允许睡眠：whale up --allow-sleep")
	case "never":
		line("睡眠    ", "允许闲置睡眠（睡着后连不上，唤醒后自动接上）。要保持唤醒：whale up --allow-sleep=false")
	}
	if o.Expired {
		line("证书    ", o.Certificate+" 已经过期。后台服务会自动向门户续期；一直没有恢复的话，运行 whale up")
	} else {
		line("证书    ", o.Certificate+" 到期，到期前自动续期")
	}
	switch {
	case o.Offered != "" && newer(o.Offered, o.Version) && o.Managed == "homebrew":
		line("更新    ", "有新版本 "+o.Offered+"：brew upgrade whalebridge")
	case o.Offered != "" && newer(o.Offered, o.Version) && o.Skipped == o.Offered:
		line("更新    ", "有新版本 "+o.Offered+"，但它在这台电脑上没有通过检查，已跳过，不再自动安装。可以运行 whale update 再试一次")
	case o.Offered != "" && newer(o.Offered, o.Version) && o.AutoUpdate:
		line("更新    ", "有新版本 "+o.Offered+"，空闲时自动安装（或运行 whale update）")
	case o.Offered != "" && newer(o.Offered, o.Version):
		line("更新    ", "有新版本 "+o.Offered+"：whale update")
	}
}

// --- pair ----------------------------------------------------------------------------------

// orcaCommand finds Orca's own command line. On Linux it is called orca-ide;
// plain "orca" there is the GNOME screen reader and is never run.
func orcaCommand() string {
	if v := os.Getenv("WHALE_ORCA"); v != "" {
		return v
	}
	name := "orca"
	if runtime.GOOS == "linux" {
		name = "orca-ide"
	}
	if p, e := exec.LookPath(name); e == nil {
		return p
	}
	if runtime.GOOS == "darwin" {
		if st, e := os.Stat("/usr/local/bin/orca"); e == nil && !st.IsDir() {
			return "/usr/local/bin/orca"
		}
	}
	return ""
}

// ownAddress reports whether address is the address the hub this computer is
// enrolled with gives a computer: ws(s)://<the hub's host>/t/<link>, and
// nothing before, between or after. What the hub answers is passed to
// another program as an argument, and is not taken on trust for that.
func ownAddress(hub, address string) bool {
	var front string
	if host, ok := strings.CutPrefix(hub, "https://"); ok {
		front = "wss://" + host + "/t/"
	} else if host, ok := strings.CutPrefix(hub, "http://"); ok {
		front = "ws://" + host + "/t/"
	} else {
		return false
	}
	link, ok := strings.CutPrefix(address, front)
	return ok && validLink.MatchString(link)
}

// pair has Orca make an access link that carries this computer's address. A
// computer that is enrolled is only asked about: its service is left as the
// person left it, stopped or handed over to them. One that is not signed in
// gets the sign-in, as it would from up.
func pair(ctx context.Context, mobile bool, extra []string) error {
	say := func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
	dir, e := stateDir()
	if e != nil {
		return e
	}
	m, e := openMachine(dir)
	if e != nil && !errors.Is(e, errNotEnrolled) {
		return e
	}
	var now *standing
	if m != nil {
		now = survey(ctx, dir, m)
	}
	if m == nil || now.Reason == "machine_removed" {
		o := upOptions{say: say}
		if now != nil {
			o.foreground, o.stopped = now.manual, now.stopped
		}
		if now, e = up(ctx, o); e != nil {
			return e
		}
		if m, e = openMachine(dir); e != nil {
			return e
		}
	}
	switch {
	case now.Problem != "":
		return errors.New("暂时无法从门户取得这台电脑的地址：" + now.Problem)
	case now.Address == "":
		return errors.New("门户没有给出这台电脑的地址，请稍后再试")
	case !ownAddress(m.note.Hub, now.Address):
		return fmt.Errorf("门户给出的地址不是 %s 上的鲸桥地址，没有交给 Orca：%s", m.note.Hub, plain(now.Address))
	case now.Orca == "unreachable":
		return fmt.Errorf("Orca 没有在这台电脑上运行（%s 连不上）。请先打开 Orca，再运行 whale pair", now.Target) //nolint:staticcheck // ST1005: the sentence begins with the name of a product
	}
	switch {
	case now.Online:
	case now.manual:
		say("注意：这台电脑现在没有连上服务器。后台服务由你自己运行：请让 whale daemon 一直开着，链接才打得开。\n")
	case now.stopped || !now.Service.Running:
		say("注意：后台服务没有在运行，这台电脑现在连不上。链接照常生成，但要等你运行 whale up 之后才打得开。\n")
	default:
		say("注意：这台电脑还没有连上服务器，后台服务正在重试。连上之后链接才打得开。\n")
	}
	address := plain(now.Address)
	bin := orcaCommand()
	if bin == "" {
		say("没有找到 Orca 的命令行。请在这台电脑的 Orca 里手动生成链接：\n\n  Settings → Remote Orca Servers → This computer → Share\n  “Who will open the link” 选 Custom address，填入下面的地址，再点 Create link\n\n  %s\n\n把生成的 Access link 交给另一台设备的 Orca 即可。", address)
		return nil
	}
	args := []string{"pair"}
	if mobile {
		args = append(args, "--mobile")
	}
	args = append(append(args, "--address", address), extra...)
	say("正在让 Orca 生成访问链接（通告地址是这台电脑的鲸桥地址）。\n链接等同于密码，请只交给你自己的设备。\n")
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // G204: Orca's own command line, found on this computer, with the options the person wrote; no shell reads them
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if e = cmd.Run(); e != nil {
		return errors.New("Orca 没有生成链接。请确认 Orca 已经打开，并且是较新的版本") //nolint:staticcheck // ST1005: the sentence begins with the name of a product
	}
	say("\n在另一台设备的 Orca 里粘贴这条链接，手机直接扫码。对方不需要安装鲸桥。")
	return nil
}

// --- uninstall ---------------------------------------------------------------------------------

// profiles are the shell files the install script may have added a PATH line
// to, between its two marker lines.
func profiles(home string) []string {
	list := []string{filepath.Join(home, ".zshrc"), filepath.Join(home, ".bash_profile"), filepath.Join(home, ".bash_login"), filepath.Join(home, ".profile"), filepath.Join(home, ".bashrc")}
	if dir := os.Getenv("ZDOTDIR"); filepath.IsAbs(dir) && dir != home {
		list = append(list, filepath.Join(dir, ".zshrc"))
	}
	return list
}

const (
	profileBegin = "# >>> whale (WhaleBridge) >>>"
	profileEnd   = "# <<< whale (WhaleBridge) <<<"
)

// unprofile takes the install script's block out of a shell file and reports
// whether it found one. Nothing else in the file is touched. A shell file
// that is a link, as with dotfiles kept in a directory of their own, stays a
// link: the file it points to is the one that is edited.
func unprofile(path string) bool {
	if real, e := filepath.EvalSymlinks(path); e == nil {
		path = real
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return false
	}
	text := string(raw)
	i := strings.Index(text, profileBegin)
	j := strings.Index(text, profileEnd)
	if i < 0 || j < i {
		return false
	}
	j += len(profileEnd)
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
	if writeFile(path, rest, st.Mode().Perm()) == nil {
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
	if raw, e := executable(); e == nil {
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

// purge takes everything this program put on the computer away again, and
// takes the computer off its owner's account. It reports what it did, line
// by line, what it could not do, and what is left for the person to do. With
// self set the caller is the background service cleaning up after its
// program was uninstalled.
func purge(ctx context.Context, self bool) (done, trouble, next []string) {
	dir, e := stateDir()
	if e != nil {
		return nil, []string{e.Error()}, nil
	}
	m, _ := openMachine(dir)
	if m != nil {
		var last error
		for attempt := 0; attempt < 3; attempt++ {
			if last = m.call(ctx, "/api/v1/machine/leave", nil, nil); last == nil || forgotten(last) {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
		if last == nil || forgotten(last) {
			done = append(done, "已从账号里注销这台电脑“"+m.note.Name+"”，它的地址随之失效")
		} else {
			trouble = append(trouble, "没能通知门户（"+last.Error()+"）。这台电脑还留在你的账号里，请到 "+m.note.Hub+"/app 手动移除")
		}
		m.hub.client.CloseIdleConnections()
	}
	exe, brewed, _ := program()
	b, e := newBackground()
	if e == nil && !self {
		gone, e := b.remove(false)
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
	logs := filepath.Dir(logPathFor(dir))
	// What an interrupted run left lying about goes as well, however new.
	sweep(dir, exe, brewed, 0)
	gone, left := clearState(dir)
	if gone {
		done = append(done, "已删除登记和密钥 "+dir)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+dir+" 里还有不属于本程序的文件（"+plain(strings.Join(left, "、"))+"），没有删除")
	} else if exists(dir) {
		trouble = append(trouble, "目录 "+dir+" 没能删除，请手动删除")
	}
	if gone, left = clearDir(logs, logFiles, nil); gone {
		done = append(done, "已删除日志 "+logs)
	}
	if len(left) > 0 {
		trouble = append(trouble, "目录 "+logs+" 里还有不属于本程序的文件（"+plain(strings.Join(left, "、"))+"），没有删除")
	}
	if home, e := os.UserHomeDir(); e == nil {
		for _, f := range profiles(home) {
			if unprofile(f) {
				done = append(done, "已从 "+f+" 里去掉安装时加的 PATH 设置")
			}
		}
	}
	switch {
	case self:
	case brewed:
		next = append(next, "程序本身由 Homebrew 管理，请再运行：brew uninstall whalebridge")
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
		_ = os.Remove(previousOf(exe))
		if e := os.Remove(exe); e == nil {
			done = append(done, "已删除程序 "+exe)
		} else if !errors.Is(e, os.ErrNotExist) {
			trouble = append(trouble, "程序 "+exe+" 没能删除，请手动删除")
		}
	}
	if b != nil && self {
		// Last, because launchd ends this process when the service goes.
		_, _ = b.remove(true)
	}
	return done, trouble, next
}

// --- the command line ----------------------------------------------------------------------------

const usage = `鲸桥 WhaleBridge：把这台电脑上的 Orca 安全地开放给你自己的其他设备。

  whale up          登录并保持连接（第一次会打开浏览器）
  whale pair        让 Orca 生成访问链接；加 --mobile 生成手机二维码
  whale status      查看状态和地址；加 --json 输出给程序读
  whale down        停止后台服务，取消自动启动（保留登记）
  whale update      更新到最新版本
  whale uninstall   注销这台电脑并彻底卸载
  whale version     显示版本

连接的那一方不需要安装任何东西：在它的 Orca 里粘贴链接或扫码即可。
自建服务器等高级用法见 https://github.com/Birditch/WhaleBridge`

// invocation is how to call this program from the person's shell: by name
// when the shell finds it, by its path otherwise.
func invocation() string {
	exe, _, e := program()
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
		return "~" + quoted(strings.TrimPrefix(exe, home))
	}
	return quoted(exe)
}

func interactive() bool {
	st, e := os.Stdin.Stat()
	return e == nil && st.Mode()&os.ModeCharDevice != 0
}

// command runs one of the everyday commands.
func command(args []string) error {
	cmd := args[0]
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	say := func(format string, a ...any) { fmt.Printf(format+"\n", a...) }
	switch cmd {
	case "up":
		var o upOptions
		f.StringVar(&o.name, "name", "", "这台电脑在你的列表里叫什么，默认取电脑名")
		f.BoolVar(&o.replace, "replace", false, "接管账号里同名的那台电脑：它原来的登记失效，地址不变")
		f.StringVar(&o.target, "target", "", "Orca 在这台电脑上的地址，默认 "+orcaPort)
		f.StringVar(&o.hub, "hub", "", "门户地址，默认 "+officialHub)
		f.BoolVar(&o.foreground, "no-service", false, "只登记，不安装后台服务；之后自行运行 whale daemon")
		f.BoolVar(&o.sleep, "allow-sleep", false, "macOS：接着电源时也允许这台电脑闲置睡眠（睡着后连不上）")
		asJSON := f.Bool("json", false, "以 JSON 输出结果")
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("多余参数，请查看 whale up -h")
		}
		f.Visit(func(given *flag.Flag) { o.sleepGiven = o.sleepGiven || given.Name == "allow-sleep" })
		if o.say = say; *asJSON {
			o.say = func(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }
		}
		now, e := up(ctx, o)
		if e != nil {
			return e
		}
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(now)
		}
		fmt.Println()
		now.print(os.Stdout)
		if o.foreground && now.Service.Installed {
			fmt.Println("\n注意：后台服务是之前装上的，--no-service 不会把它卸掉。要停掉它，请运行 whale down")
		}
		self, next := invocation(), "下一步："
		if o.foreground && !now.Online {
			fmt.Printf("\n下一步：让下面这条命令一直运行，这台电脑才在线\n  %s daemon\n", self)
			next = "然后"
		}
		if now.Address != "" {
			fmt.Printf("\n%s让 Orca 生成访问链接\n  %s pair            给另一台电脑\n  %s pair --mobile   给手机（二维码）\n", next, self, self)
		}
		return nil
	case "pair":
		mobile := f.Bool("mobile", false, "给手机生成二维码")
		if e := parse(f, args[1:]); e != nil {
			if errors.Is(e, flag.ErrHelp) {
				return e
			}
			// An option this command does not have was most likely meant for
			// orca. Which ones orca has is not for this program to know: it
			// only says where they go.
			own, rest := []string{"whale", "pair"}, []string{"--"}
			for _, a := range args[1:] {
				switch a {
				case "-mobile", "--mobile":
					own = append(own, a)
				case "--":
				default:
					rest = append(rest, plain(a))
				}
			}
			return fmt.Errorf("%w\n要传给 orca 的选项请写在 -- 之后：%s", e, strings.Join(append(own, rest...), " "))
		}
		return pair(ctx, *mobile, f.Args())
	case "status":
		asJSON := f.Bool("json", false, "以 JSON 输出")
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		dir, e := stateDir()
		if e != nil {
			return e
		}
		m, e := openMachine(dir)
		if e != nil && !errors.Is(e, errNotEnrolled) {
			return e
		}
		now := survey(ctx, dir, m)
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(now)
		}
		now.print(os.Stdout)
		return nil
	case "down":
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		b, e := newBackground()
		if e != nil {
			return e
		}
		// Remembered, so that a later pair does not start it again.
		dir, _ := stateDir()
		if dir != "" && exists(filepath.Join(dir, "join.json")) {
			park(dir, parkedStopped)
		}
		// A whale daemon somebody runs by hand is not this command's to stop,
		// and the computer stays connected through it. That is said, and is
		// not passed off as done.
		byHand := "这台电脑还在线：有一个手动运行的 whale daemon，它不归后台服务管。请在运行它的地方结束它（例如按 Ctrl-C）"
		installed, running, _ := b.state()
		gone, e := b.remove(false)
		// Said only once it is true: the service manager is asked again.
		if still, alive, _ := b.state(); e == nil && (still || alive) {
			e = errors.New("后台服务还在，没有停掉。请再运行一次 whale down")
		}
		if e != nil {
			for _, f := range gone {
				say("已删除 %s", f)
			}
			return fmt.Errorf("后台服务没有完全停止：\n%w", e)
		}
		if !installed && !running {
			if working(dir) {
				return errors.New("这台电脑没有装后台服务，没有需要停止的。" + byHand)
			}
			say("后台服务本来就没有安装，没有需要停止的。登记还在，whale up 随时恢复。")
			return nil
		}
		say("已停止后台服务，并取消登录时自动启动。登记还在，whale up 随时恢复。")
		if working(dir) {
			return errors.New(byHand)
		}
		return nil
	case "uninstall":
		yes := f.Bool("yes", false, "不询问，直接卸载")
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if !*yes {
			if !interactive() {
				return errors.New("卸载会注销这台电脑并删除它的地址。确认要继续，请加 --yes")
			}
			fmt.Print("这会注销这台电脑、删除它的地址（已有的 Orca 链接全部失效），并删除本程序的全部文件。继续吗？[y/N] ")
			answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
				return errors.New("已取消，什么都没有改动")
			}
		}
		done, trouble, next := purge(ctx, false)
		for _, line := range done {
			say("%s", line)
		}
		if len(done) == 0 && len(trouble) == 0 {
			say("这台电脑上没有需要清理的东西。")
		}
		for _, line := range trouble {
			say("没有完成：%s", line)
		}
		for _, line := range next {
			say("下一步：%s", line)
		}
		if len(trouble) > 0 {
			// Each line has said what is left. The command still did not do all
			// it was asked to.
			return errSaid
		}
		return nil
	case "update":
		return updateCommand(ctx, f, args[1:])
	case "daemon":
		// Not among the options a person is shown: the running version asks a
		// new one this before it lets itself be replaced.
		if len(args) == 2 && args[1] == "--check" {
			return selfCheck(ctx)
		}
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		return daemon(ctx)
	}
	return errors.New(usage)
}
