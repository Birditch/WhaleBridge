package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/version"

	"whalebridge/internal/hubapi"

	"whalebridge/internal/tunnel"

	"whalebridge/internal/templates"

	"whalebridge/internal/platform"
)

// What a computer that is signed in to a hub keeps on its own disk.
//
//	whale.yaml      who it is, which hub and relay it belongs to, and where
//	                each service it offers leads on this computer
//	identity.key    its private key, which never leaves it
//	identity.crt    the certificate the hub signed for that key
//	ca.crt          what vouches for the relay
//	issuer.crt      what signed identity.crt
//
// The hub decides what a service is called, how it is reached and who may
// reach it. Where it leads is decided here and is told to nobody: the target
// of a service is in whale.yaml and nowhere else.

// stateSchema is the layout of whale.yaml this program reads and writes. A
// file of a later layout is left alone, and the person is told to update.
const stateSchema = 2

const stateName = "whale.yaml"

// localService is one service this computer offers, as far as this computer
// is concerned.
type localService struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name,omitempty"`  // as the hub last called it; the hub's word counts
	Proto    string `yaml:"proto,omitempty"` // as the hub last had it
	Target   string `yaml:"target,omitempty"`
	Template string `yaml:"template,omitempty"`
	Pool     int    `yaml:"pool,omitempty"`      // connections kept ready at the relay, 0 for the default
	LAN      bool   `yaml:"allow_lan,omitempty"` // the target may lie in the private network instead of on this computer
	// What a later version wrote and this one does not know is kept as it is.
	Extra map[string]any `yaml:",inline"`
}

func (s localService) scope() int {
	if s.LAN {
		return tunnel.ScopeLAN
	}
	return tunnel.ScopeLoop
}

type localDevice struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

// localState is whale.yaml.
type localState struct {
	Schema     int            `yaml:"schema"`
	Hub        string         `yaml:"hub"`
	Relay      string         `yaml:"relay"`
	Device     localDevice    `yaml:"device"`
	Account    string         `yaml:"account,omitempty"`
	Pool       int            `yaml:"pool,omitempty"` // how many ready connections the relay keeps for one service
	At         time.Time      `yaml:"at"`
	Update     string         `yaml:"update,omitempty"` // "off" keeps the program from updating itself
	AllowSleep bool           `yaml:"allow_sleep,omitempty"`
	Services   []localService `yaml:"services,omitempty"`
	Extra      map[string]any `yaml:",inline"`

	legacy bool   // read from the files of 0.3; whale.yaml has not been written yet
	remark string // what was left out while reading those files, for the log
}

var (
	errNotEnrolled = errors.New("这台电脑还没有登录。请先运行 whale login")
	errLoggedOut   = errors.New("这台电脑已经退出登录。运行 whale login 重新登录，原来的服务设置都还在")
	errBrokenState = errors.New("本机的登记文件已经损坏。请运行 whale uninstall 清理，再运行 whale login")
)

// newerState is a whale.yaml that a later version of this program wrote.
type newerState struct{ schema int }

func (e *newerState) Error() string {
	return fmt.Sprintf("本机的状态文件是更新版本的 whale 写的（schema %d），这个版本（%s）只认识到 schema %d，不会改动它。请把 whale 升级到写它的那个版本或更新的版本", e.schema, version.Current, stateSchema)
}

// check reports what keeps a state from being used.
func (s *localState) check() error {
	switch {
	case s.Schema > stateSchema:
		return &newerState{s.Schema}
	case s.Schema != stateSchema || !tunnel.ValidID.MatchString(s.Device.ID) || !tunnel.Addr(s.Relay, false) || s.Pool < 0 || s.Pool > 4096:
		return errBrokenState
	}
	if _, e := newPortal(s.Hub); e != nil {
		return errBrokenState
	}
	seen := map[string]bool{}
	for i := range s.Services {
		v := &s.Services[i]
		if !tunnel.ValidID.MatchString(v.ID) || seen[v.ID] || v.Pool < 0 || v.Pool > 64 {
			return errBrokenState
		}
		seen[v.ID] = true
		if v.Target != "" {
			if e := tunnel.Permitted(v.Target, v.scope()); e != nil {
				return fmt.Errorf("%s 里服务 %s 的目标 %s 不能用：%w", stateName, platform.Plain(v.Name), platform.Plain(v.Target), e)
			}
		}
	}
	return nil
}

// unknown lists the settings in the file that this version does not know.
// They are kept when the file is written again, and they are said.
func (s *localState) unknown() (keys []string) {
	keys = slices.Sorted(maps.Keys(s.Extra))
	for _, v := range s.Services {
		for _, k := range slices.Sorted(maps.Keys(v.Extra)) {
			if !slices.Contains(keys, "services."+k) {
				keys = append(keys, "services."+k)
			}
		}
	}
	return keys
}

// find returns the service with the given id, or the one of that name.
func (s *localState) find(ref string) *localService {
	for i := range s.Services {
		if s.Services[i].ID == ref {
			return &s.Services[i]
		}
	}
	for i := range s.Services {
		if s.Services[i].Name == ref {
			return &s.Services[i]
		}
	}
	return nil
}

// readState reads what this computer is signed in as. Where only the files of
// 0.3 are there, they are read as what they amount to today and nothing is
// written: a program that is being tried out before an update, or that will
// be put back afterwards, must leave them as they are.
func readState(dir string) (*localState, error) {
	raw, e := os.ReadFile(filepath.Join(dir, stateName))
	if errors.Is(e, os.ErrNotExist) {
		return fromV1(dir)
	}
	if e != nil || len(raw) > 1<<20 {
		return nil, errBrokenState
	}
	s := &localState{}
	if yaml.Unmarshal(raw, s) != nil {
		// A later layout may have another shape altogether. That is no damage.
		if s.Schema > stateSchema {
			return nil, &newerState{s.Schema}
		}
		return nil, errBrokenState
	}
	if e = s.check(); e != nil {
		return nil, e
	}
	return s, nil
}

// fromV1 reads the two files whale 0.3 kept: join.json, which said who the
// computer was, and bridge.yaml, which carried its one tunnel.
func fromV1(dir string) (*localState, error) {
	raw, e := os.ReadFile(filepath.Join(dir, "join.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil, errNotEnrolled
	}
	var note joined
	if e != nil || json.Unmarshal(raw, &note) != nil || note.Role != "device" || !tunnel.ValidID.MatchString(note.Identity) {
		return nil, errBrokenState
	}
	c := tunnel.Defaults()
	if raw, e = os.ReadFile(filepath.Join(dir, "bridge.yaml")); e != nil || yaml.Unmarshal(raw, &c) != nil || len(c.Routes) != 1 {
		return nil, errBrokenState
	}
	s := &localState{Schema: stateSchema, Hub: note.Hub, Relay: c.Server, Device: localDevice{ID: note.Identity, Name: note.Name},
		Pool: c.Pool, At: note.At, Update: note.Update, AllowSleep: c.AllowSleep, legacy: true}
	// 0.3 carried one thing, and it was Orca.
	v := localService{ID: c.Routes[0].Name, Name: "orca", Proto: "ws", Target: c.Routes[0].Target, Template: "orca"}
	if tunnel.Permitted(v.Target, tunnel.ScopeLoop) != nil {
		if v.LAN = true; tunnel.Permitted(v.Target, tunnel.ScopeLAN) != nil {
			s.remark = "0.3 时设置的目标 " + platform.Plain(v.Target) + " 既不在本机也不在私有网段，这个版本不再接出这样的地址。请用 whale service update " + v.Name + " --target 重新指定"
			v.Target, v.LAN = "", false
		}
	}
	s.Services = []localService{v}
	if e = s.check(); e != nil {
		return nil, e
	}
	return s, nil
}

const stateHead = `# 鲸桥在这台电脑上的状态，由 whale 维护。可以看，改动请用 whale 的命令：
# 直接改这里的内容不会被门户知道。target 只保存在这台电脑上。
`

// save writes whale.yaml in one step.
func (s *localState) save(dir string) error {
	s.Schema = stateSchema
	text, e := yaml.Marshal(s)
	if e != nil {
		return e
	}
	if e = platform.WriteFile(filepath.Join(dir, stateName), append([]byte(stateHead), text...), 0600); e != nil {
		return errors.New("状态没能写入 " + dir + "，请检查这个目录的权限")
	}
	s.legacy = false
	return nil
}

// amendWait is how long a command waits for another one that is changing the
// state at the same moment. Tests shorten it.
var amendWait = 5 * time.Second

// amend changes whale.yaml. Whoever changes it reads it again first, under a
// lock, so that a command and the service never write over each other. change
// reports whether it altered anything.
func amend(dir string, change func(*localState) (bool, error)) error {
	path := filepath.Join(dir, "state.lock")
	var release func()
	for end := time.Now().Add(amendWait); ; time.Sleep(50 * time.Millisecond) {
		r, ok, e := platform.Hold(path)
		if ok {
			release = r
			break
		}
		if e != nil || !time.Now().Before(end) {
			return errors.New("本机的状态正被另一条 whale 命令改动，请稍后重试")
		}
	}
	defer release()
	s, e := readState(dir)
	if e != nil {
		return e
	}
	was := s.legacy
	changed, e := change(s)
	if e != nil || !changed && !was {
		return e
	}
	if e = s.check(); e != nil {
		return e
	}
	return s.save(dir)
}

// --- a signed-in computer ----------------------------------------------------------------

type machine struct {
	dir   string
	state *localState
	key   ed25519.PrivateKey
	leaf  *x509.Certificate
	hub   *portal
}

func pemBlock(dir, name string) []byte {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	p, _ := pem.Decode(b)
	if p == nil {
		return nil
	}
	return p.Bytes
}

func openMachine(dir string) (*machine, error) {
	s, e := readState(dir)
	if e != nil {
		return nil, e
	}
	m := &machine{dir: dir, state: s}
	if m.hub, e = newPortal(s.Hub); e != nil {
		return nil, errBrokenState
	}
	if !platform.Exists(filepath.Join(dir, "identity.key")) && !platform.Exists(filepath.Join(dir, "identity.crt")) {
		return nil, errLoggedOut
	}
	parsed, e := x509.ParsePKCS8PrivateKey(pemBlock(dir, "identity.key"))
	key, ok := parsed.(ed25519.PrivateKey)
	if e != nil || !ok {
		return nil, errBrokenState
	}
	if m.leaf, e = x509.ParseCertificate(pemBlock(dir, "identity.crt")); e != nil {
		return nil, errBrokenState
	}
	if pub, ok := m.leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(key.Public()) || m.leaf.Subject.CommonName != s.Device.ID {
		return nil, errBrokenState
	}
	m.key = key
	return m, nil
}

// call sends a request this computer signs with its own key.
func (m *machine) call(ctx context.Context, path string, in, out any) error {
	body := []byte("{}")
	if in != nil {
		body, _ = json.Marshal(in)
	}
	at, nonce := strconv.FormatInt(time.Now().Unix(), 10), hubapi.Token(16)
	sig := ed25519.Sign(m.key, hubapi.MachineMessage(m.hub.base, "POST", path, at, nonce, body))
	return m.hub.ask(ctx, path, map[string]string{"X-Whale-Machine": m.state.Device.ID, "X-Whale-Time": at, "X-Whale-Nonce": nonce,
		"X-Whale-Certificate": base64.StdEncoding.EncodeToString(m.leaf.Raw), "X-Whale-Signature": base64.StdEncoding.EncodeToString(sig)}, body, out)
}

// What the hub tells a device. The fields are the hub's; what is not used
// here is still passed on by the commands that print JSON.

type probeSeen struct {
	State string     `json:"state"`
	At    *time.Time `json:"at"`
	Ms    float64    `json:"ms"`
	Error string     `json:"error"`
}

type serviceSeen struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Proto   string     `json:"proto"`
	Mode    string     `json:"mode"`
	State   string     `json:"state"`
	Paused  bool       `json:"paused"`
	Online  bool       `json:"online"`
	Since   *time.Time `json:"since"`
	Target  string     `json:"target"` // what the relay last learnt about the target: reachable, unreachable, unknown
	Address string     `json:"address"`
	Allow   []string   `json:"allow"`
	Device  struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"device"`
	Pool struct {
		Idle    int `json:"idle"`
		Active  int `json:"active"`
		Waiting int `json:"waiting"`
	} `json:"pool"`
	Traffic struct {
		Up      int64 `json:"up"`
		Down    int64 `json:"down"`
		Streams int64 `json:"streams"`
	} `json:"traffic"`
	Probe     probeSeen `json:"probe"`
	LastError *struct {
		Code string    `json:"code"`
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	} `json:"lastError"`
	Route  string `json:"route"`  // resolve only
	Server string `json:"server"` // resolve only
}

type deviceSeen struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Vacant   bool          `json:"vacant"`
	Online   bool          `json:"online"`
	Self     bool          `json:"self"`
	Since    *time.Time    `json:"since"`
	Seen     *time.Time    `json:"seen"`
	Created  *time.Time    `json:"created"`
	Expires  *time.Time    `json:"expires"`
	RTT      *float64      `json:"rttMs"`
	Version  string        `json:"version"`
	Platform string        `json:"platform"`
	Services []serviceSeen `json:"services"`
}

type statusSeen struct {
	Device  deviceSeen `json:"device"`
	Account string     `json:"account"`
	Hub     string     `json:"hub"`
	Relay   string     `json:"relay"`
	Pool    int        `json:"pool"`
	Offered string     `json:"offered"`
	Tunnel  string     `json:"tunnel"`
	Limits  struct {
		Devices  int   `json:"devices"`
		Services int   `json:"services"`
		Streams  int   `json:"streams"`
		Quota    int64 `json:"quota"`
		Rate     int64 `json:"rate"`
	} `json:"limits"`
	Usage struct {
		Period string `json:"period"`
		Bytes  int64  `json:"bytes"`
	} `json:"usage"`
}

func (m *machine) status(ctx context.Context) (*statusSeen, error) {
	v := &statusSeen{}
	if e := m.call(ctx, "/api/v1/device/status", nil, v); e != nil {
		return nil, e
	}
	return v, nil
}

// forgotten reports whether the hub says it has removed this computer from
// its owner's account. It is the one answer that ends an enrolment. An
// account that is switched off, a request the hub could not check and every
// kind of failure leave it alone.
func forgotten(e error) bool {
	var fail *apiError
	return errors.As(e, &fail) && fail.status == 410 && (fail.code == "device_removed" || fail.code == "machine_removed")
}

// revoked reports whether the hub says this computer's key is no longer the
// key of its device: it was signed out from the console or from another
// device, or another computer took its place. The device and what it offers
// are still in the account, and signing in again takes them up.
func revoked(e error) bool {
	var fail *apiError
	return errors.As(e, &fail) && fail.status == 410 && fail.code == "device_revoked"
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
		case "machine_removed":
			return "device_removed"
		case "device_removed", "device_revoked", "account_disabled", "unverified", "clock", "rate_limited", "busy", "unavailable", "upgrade_required":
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
	if e = m.call(ctx, "/api/v1/device/renew", map[string]string{"csr": string(tunnel.Encode("CERTIFICATE REQUEST", csr))}, &out); e != nil {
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
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(m.key.Public()) || !leaf.NotAfter.After(m.leaf.NotAfter) || leaf.Subject.CommonName != m.state.Device.ID {
		return errors.New("门户签发的证书不属于这台电脑")
	}
	if e = platform.WriteFile(filepath.Join(m.dir, "identity.crt"), []byte(out.Certificate), 0600); e != nil {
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
// for the same key, and reports whether there was one.
func (m *machine) reread() bool {
	leaf, e := x509.ParseCertificate(pemBlock(m.dir, "identity.crt"))
	if e != nil {
		return false
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); ok && pub.Equal(m.key.Public()) && leaf.NotAfter.After(m.leaf.NotAfter) {
		m.leaf = leaf
		return true
	}
	return false
}

// secure builds what every connection of this computer to the relay is made
// with: its certificate, and the root that vouches for the relay. The
// certificate is checked against what issued it, as far as that can be done
// without the clock: one that has run out is a matter for usable.
func (m *machine) secure() (*tls.Config, error) {
	ca, e := os.ReadFile(filepath.Join(m.dir, "ca.crt"))
	roots := x509.NewCertPool()
	if e != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errBrokenState
	}
	issuers := roots
	if raw, e := os.ReadFile(filepath.Join(m.dir, "issuer.crt")); e == nil {
		if issuers = x509.NewCertPool(); !issuers.AppendCertsFromPEM(raw) {
			return nil, errBrokenState
		}
	}
	at := time.Now()
	if !m.usable(at) {
		at = m.leaf.NotBefore.Add(time.Second)
	}
	if _, e = m.leaf.Verify(x509.VerifyOptions{Roots: issuers, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, CurrentTime: at}); e != nil {
		return nil, errBrokenState
	}
	host, _, _ := net.SplitHostPort(m.state.Relay)
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: host, NextProtos: []string{tunnel.ALPN}, DynamicRecordSizingDisabled: true,
		Certificates:       []tls.Certificate{{Certificate: [][]byte{m.leaf.Raw}, PrivateKey: m.key, Leaf: m.leaf}},
		ClientSessionCache: tls.NewLRUClientSessionCache(8)}, nil
}

// poolFor is how many connections a service keeps ready at the relay.
func (m *machine) poolFor(v localService) int {
	n := v.Pool
	if n == 0 {
		n = templates.Of(v.Template).Pool
	}
	if limit := m.state.Pool; limit > 0 && n > limit {
		n = limit
	}
	return max(n, 1)
}

// adjust lets tests shorten the timers of the engines a computer runs.
var adjust func(*tunnel.Config)

// settingsFor makes the configuration of one engine of this computer: the
// device side of one route, or the access side of one.
func (m *machine) settingsFor(secure *tls.Config, role string, r tunnel.Route, pool int) (*tunnel.Settings, error) {
	c := tunnel.Defaults()
	c.Role, c.Server, c.Drain, c.Pool = role, m.state.Relay, 3*time.Second, max(pool, 1)
	if role == "device" {
		c.BurstPool = 16
	}
	c.Routes = []tunnel.Route{r}
	if adjust != nil {
		adjust(&c)
	}
	if role != "device" || r.Target != "" {
		if e := c.Validate(); e != nil {
			return nil, e
		}
	}
	return &tunnel.Settings{Config: c, TLS: secure, Dir: m.dir, Leaf: m.leaf}, nil
}

// --- settling an enrolment --------------------------------------------------------------

// enrolled is what the hub answers an enrolment with.
type enrolled struct {
	Device      deviceSeen `json:"device"`
	Server      string     `json:"server"`
	Certificate string     `json:"certificate"`
	CA          string     `json:"ca"`
	Issuer      string     `json:"issuer"`
	Expires     time.Time  `json:"expires"`
	Pool        int        `json:"pool"`
	Account     string     `json:"account"`
	Hub         string     `json:"hub"`
}

// register makes a key on this machine and has the hub sign it. bearer is an
// API key or the ticket a person approved in their browser.
func (p *portal) register(ctx context.Context, bearer string, ask map[string]any) (*enrolled, ed25519.PrivateKey, error) {
	_, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return nil, nil, e
	}
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, priv)
	if e != nil {
		return nil, nil, e
	}
	ask["csr"] = string(tunnel.Encode("CERTIFICATE REQUEST", csr))
	body, _ := json.Marshal(ask)
	out := &enrolled{}
	if e = p.ask(ctx, "/api/v1/enroll", map[string]string{"Authorization": "Bearer " + bearer}, body, out); e != nil {
		if fail := (*apiError)(nil); errors.As(e, &fail) {
			return nil, nil, &apiError{fail.status, fail.code, "门户拒绝了登记：" + fail.message}
		}
		return nil, nil, e
	}
	if !tunnel.ValidID.MatchString(out.Device.ID) || !tunnel.Addr(out.Server, false) {
		return nil, nil, errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return out, priv, nil
}

// keyFiles are what an enrolment writes beside whale.yaml.
func keyFiles(key ed25519.PrivateKey, out *enrolled) (map[string][]byte, error) {
	pk, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return nil, e
	}
	return map[string][]byte{"identity.key": tunnel.Encode("PRIVATE KEY", pk), "identity.crt": []byte(out.Certificate), "ca.crt": []byte(out.CA), "issuer.crt": []byte(out.Issuer)}, nil
}

// settle writes a newly enrolled computer's directory. Everything is written
// beside the final place and moved in one step, so a failure never leaves
// half an enrolment behind.
func settle(dir string, s *localState, key ed25519.PrivateKey, out *enrolled) error {
	files, e := keyFiles(key, out)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(dir), 0700); e != nil {
		return errors.New("不能创建状态目录的上级目录，请检查权限")
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	tmp := dir + ".tmp-" + hex.EncodeToString(suffix)
	if e = os.Mkdir(tmp, 0700); e != nil {
		return errors.New("不能创建状态目录，请检查权限")
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(tmp)
		}
	}()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if e = tunnel.Save(tmp, name, files[name]); e != nil {
			return e
		}
	}
	if e = s.save(tmp); e != nil {
		return e
	}
	if _, e = verified(tmp); e != nil {
		return fmt.Errorf("门户签发的材料没有通过本机校验：%w", e)
	}
	if e = os.Rename(tmp, dir); e != nil {
		return fmt.Errorf("目录 %s 无法就位，请检查它是否已被占用", dir)
	}
	done = true
	return nil
}

// resettle puts a new key into the directory of a computer that signed out
// and is signing in as the same device again. Its services, and where they
// lead, were kept and stay.
func resettle(dir string, s *localState, key ed25519.PrivateKey, out *enrolled) error {
	files, e := keyFiles(key, out)
	if e != nil {
		return e
	}
	// The key goes last: until it is there, the directory is that of a
	// computer that is signed out, which is what it was.
	for _, name := range []string{"ca.crt", "issuer.crt", "identity.crt", "identity.key"} {
		if e = platform.WriteFile(filepath.Join(dir, name), files[name], 0600); e != nil {
			return errors.New("新的登记没能写入 " + dir + "，请检查这个目录的权限")
		}
	}
	if e = s.save(dir); e != nil {
		return e
	}
	if _, e = verified(dir); e != nil {
		return fmt.Errorf("门户签发的材料没有通过本机校验：%w", e)
	}
	return nil
}

// verified opens what a directory holds and checks that it hangs together:
// the key fits the certificate, and the certificate is one its issuer signed.
func verified(dir string) (*machine, error) {
	m, e := openMachine(dir)
	if e != nil {
		return nil, e
	}
	if _, e = m.secure(); e != nil {
		return nil, e
	}
	return m, nil
}
