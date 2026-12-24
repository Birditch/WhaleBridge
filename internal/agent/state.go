package agent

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

	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
	"whalebridge/internal/wire"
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

// StateSchema is the layout of whale.yaml this program reads and writes. A
// file of a later layout is left alone, and the person is told to update.
const StateSchema = 2

const StateName = "whale.yaml"

// LocalService is one service this computer offers, as far as this computer
// is concerned.
type LocalService struct {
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

func (s LocalService) Scope() int {
	if s.LAN {
		return tunnel.ScopeLAN
	}
	return tunnel.ScopeLoop
}

type LocalDevice struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

// LocalState is whale.yaml.
type LocalState struct {
	Schema     int            `yaml:"schema"`
	Hub        string         `yaml:"hub"`
	Relay      string         `yaml:"relay"`
	Device     LocalDevice    `yaml:"device"`
	Account    string         `yaml:"account,omitempty"`
	Pool       int            `yaml:"pool,omitempty"` // how many ready connections the relay keeps for one service
	At         time.Time      `yaml:"at"`
	Update     string         `yaml:"update,omitempty"` // "off" keeps the program from updating itself
	AllowSleep bool           `yaml:"allow_sleep,omitempty"`
	Services   []LocalService `yaml:"services,omitempty"`
	Extra      map[string]any `yaml:",inline"`

	Legacy bool   `json:"-" yaml:"-"` // read from the files of 0.3; whale.yaml has not been written yet
	Remark string `json:"-" yaml:"-"` // what was left out while reading those files, for the log
}

var (
	ErrNotEnrolled = errors.New("这台电脑还没有登录。请先运行 whale login")
	ErrLoggedOut   = errors.New("这台电脑已经退出登录。运行 whale login 重新登录，原来的服务设置都还在")
	errBrokenState = errors.New("本机的登记文件已经损坏。请运行 whale uninstall 清理，再运行 whale login")
)

// NewerState is a whale.yaml that a later version of this program wrote.
type NewerState struct{ Schema int }

func (e *NewerState) Error() string {
	return fmt.Sprintf("本机的状态文件是更新版本的 whale 写的（schema %d），这个版本（%s）只认识到 schema %d，不会改动它。请把 whale 升级到写它的那个版本或更新的版本", e.Schema, version.Current, StateSchema)
}

// check reports what keeps a state from being used.
func (s *LocalState) check() error {
	switch {
	case s.Schema > StateSchema:
		return &NewerState{s.Schema}
	case s.Schema != StateSchema || !tunnel.ValidID.MatchString(s.Device.ID) || !tunnel.Addr(s.Relay, false) || s.Pool < 0 || s.Pool > 4096:
		return errBrokenState
	}
	if _, e := NewPortal(s.Hub); e != nil {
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
			if e := tunnel.Permitted(v.Target, v.Scope()); e != nil {
				return fmt.Errorf("%s 里服务 %s 的目标 %s 不能用：%w", StateName, platform.Plain(v.Name), platform.Plain(v.Target), e)
			}
		}
	}
	return nil
}

// Unknown lists the settings in the file that this version does not know.
// They are kept when the file is written again, and they are said.
func (s *LocalState) Unknown() (keys []string) {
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

// Find returns the service with the given id, or the one of that name.
func (s *LocalState) Find(ref string) *LocalService {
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

// ReadState reads what this computer is signed in as. Where only the files of
// 0.3 are there, they are read as what they amount to today and nothing is
// written: a program that is being tried out before an update, or that will
// be put back afterwards, must leave them as they are.
func ReadState(dir string) (*LocalState, error) {
	raw, e := os.ReadFile(filepath.Join(dir, StateName))
	if errors.Is(e, os.ErrNotExist) {
		return fromV1(dir)
	}
	if e != nil || len(raw) > 1<<20 {
		return nil, errBrokenState
	}
	s := &LocalState{}
	if yaml.Unmarshal(raw, s) != nil {
		// A later layout may have another shape altogether. That is no damage.
		if s.Schema > StateSchema {
			return nil, &NewerState{s.Schema}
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
func fromV1(dir string) (*LocalState, error) {
	raw, e := os.ReadFile(filepath.Join(dir, "join.json"))
	if errors.Is(e, os.ErrNotExist) {
		return nil, ErrNotEnrolled
	}
	var note Joined
	if e != nil || json.Unmarshal(raw, &note) != nil || note.Role != "device" || !tunnel.ValidID.MatchString(note.Identity) {
		return nil, errBrokenState
	}
	c := tunnel.Defaults()
	if raw, e = os.ReadFile(filepath.Join(dir, "bridge.yaml")); e != nil || yaml.Unmarshal(raw, &c) != nil || len(c.Routes) != 1 {
		return nil, errBrokenState
	}
	s := &LocalState{Schema: StateSchema, Hub: note.Hub, Relay: c.Server, Device: LocalDevice{ID: note.Identity, Name: note.Name},
		Pool: c.Pool, At: note.At, Update: note.Update, AllowSleep: c.AllowSleep, Legacy: true}
	// 0.3 carried one thing, and it was Orca.
	v := LocalService{ID: c.Routes[0].Name, Name: "orca", Proto: "ws", Target: c.Routes[0].Target, Template: "orca"}
	if tunnel.Permitted(v.Target, tunnel.ScopeLoop) != nil {
		if v.LAN = true; tunnel.Permitted(v.Target, tunnel.ScopeLAN) != nil {
			s.Remark = "0.3 时设置的目标 " + platform.Plain(v.Target) + " 既不在本机也不在私有网段，这个版本不再接出这样的地址。请用 whale service update " + v.Name + " --target 重新指定"
			v.Target, v.LAN = "", false
		}
	}
	s.Services = []LocalService{v}
	if e = s.check(); e != nil {
		return nil, e
	}
	return s, nil
}

const stateHead = `# 鲸桥在这台电脑上的状态，由 whale 维护。可以看，改动请用 whale 的命令：
# 直接改这里的内容不会被门户知道。target 只保存在这台电脑上。
`

// Save writes whale.yaml in one step.
func (s *LocalState) Save(dir string) error {
	s.Schema = StateSchema
	text, e := yaml.Marshal(s)
	if e != nil {
		return e
	}
	if e = platform.WriteFile(filepath.Join(dir, StateName), append([]byte(stateHead), text...), 0600); e != nil {
		return errors.New("状态没能写入 " + dir + "，请检查这个目录的权限")
	}
	s.Legacy = false
	return nil
}

// amendWait is how long a command waits for another one that is changing the
// state at the same moment. Tests shorten it.
var amendWait = 5 * time.Second

// Amend changes whale.yaml. Whoever changes it reads it again first, under a
// lock, so that a command and the service never write over each other. change
// reports whether it altered anything.
func Amend(dir string, change func(*LocalState) (bool, error)) error {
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
	s, e := ReadState(dir)
	if e != nil {
		return e
	}
	was := s.Legacy
	changed, e := change(s)
	if e != nil || !changed && !was {
		return e
	}
	if e = s.check(); e != nil {
		return e
	}
	return s.Save(dir)
}

// --- a signed-in computer ----------------------------------------------------------------

type Machine struct {
	Dir   string
	State *LocalState
	Key   ed25519.PrivateKey
	Leaf  *x509.Certificate
	Hub   *Portal
}

func pemBlock(dir, name string) []byte {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	p, _ := pem.Decode(b)
	if p == nil {
		return nil
	}
	return p.Bytes
}

func OpenMachine(dir string) (*Machine, error) {
	s, e := ReadState(dir)
	if e != nil {
		return nil, e
	}
	m := &Machine{Dir: dir, State: s}
	if m.Hub, e = NewPortal(s.Hub); e != nil {
		return nil, errBrokenState
	}
	if !platform.Exists(filepath.Join(dir, "identity.key")) && !platform.Exists(filepath.Join(dir, "identity.crt")) {
		return nil, ErrLoggedOut
	}
	parsed, e := x509.ParsePKCS8PrivateKey(pemBlock(dir, "identity.key"))
	key, ok := parsed.(ed25519.PrivateKey)
	if e != nil || !ok {
		return nil, errBrokenState
	}
	if m.Leaf, e = x509.ParseCertificate(pemBlock(dir, "identity.crt")); e != nil {
		return nil, errBrokenState
	}
	if pub, ok := m.Leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(key.Public()) || m.Leaf.Subject.CommonName != s.Device.ID {
		return nil, errBrokenState
	}
	m.Key = key
	return m, nil
}

// Call sends a request this computer signs with its own key.
func (m *Machine) Call(ctx context.Context, path string, in, out any) error {
	body := []byte("{}")
	if in != nil {
		body, _ = json.Marshal(in)
	}
	at, nonce := strconv.FormatInt(time.Now().Unix(), 10), hubapi.Token(16)
	sig := ed25519.Sign(m.Key, hubapi.MachineMessage(m.Hub.Base, "POST", path, at, nonce, body))
	return m.Hub.Ask(ctx, path, map[string]string{"X-Whale-Machine": m.State.Device.ID, "X-Whale-Time": at, "X-Whale-Nonce": nonce,
		"X-Whale-Certificate": base64.StdEncoding.EncodeToString(m.Leaf.Raw), "X-Whale-Signature": base64.StdEncoding.EncodeToString(sig)}, body, out)
}

// What the hub tells a device. The fields are the hub's; what is not used
// here is still passed on by the commands that print JSON.

type ProbeSeen struct {
	State string     `json:"state"`
	At    *time.Time `json:"at"`
	Ms    float64    `json:"ms"`
	Error string     `json:"error"`
}

type ServiceSeen struct {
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
	Probe     ProbeSeen `json:"probe"`
	LastError *struct {
		Code string    `json:"code"`
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	} `json:"lastError"`
	Route  string `json:"route"`  // resolve only
	Server string `json:"server"` // resolve only
}

type DeviceSeen struct {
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
	Services []ServiceSeen `json:"services"`
}

type StatusSeen struct {
	Device  DeviceSeen `json:"device"`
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

func (m *Machine) Status(ctx context.Context) (*StatusSeen, error) {
	v := &StatusSeen{}
	if e := m.Call(ctx, "/api/v1/device/status", nil, v); e != nil {
		return nil, e
	}
	return v, nil
}

// Forgotten reports whether the hub says it has removed this computer from
// its owner's account. It is the one answer that ends an enrolment. An
// account that is switched off, a request the hub could not check and every
// kind of failure leave it alone.
func Forgotten(e error) bool {
	var fail *APIError
	return errors.As(e, &fail) && fail.Status == 410 && (fail.Code == "device_removed" || fail.Code == "machine_removed")
}

// Revoked reports whether the hub says this computer's key is no longer the
// key of its device: it was signed out from the console or from another
// device, or another computer took its place. The device and what it offers
// are still in the account, and signing in again takes them up.
func Revoked(e error) bool {
	var fail *APIError
	return errors.As(e, &fail) && fail.Status == 410 && fail.Code == "device_revoked"
}

// ReasonOf names why the hub could not be asked, or would not answer, in a
// word a program can act on. Only words this program knows are passed on.
func ReasonOf(e error) string {
	var fail *APIError
	var offline *OfflineError
	switch {
	case e == nil:
		return ""
	case errors.As(e, &offline):
		return "unreachable"
	case errors.As(e, &fail):
		switch fail.Code {
		case "machine_removed":
			return "device_removed"
		case "device_removed", "device_revoked", "account_disabled", "unverified", "clock", "rate_limited", "busy", "unavailable", "upgrade_required":
			return fail.Code
		}
	}
	return "error"
}

// Renew gets a fresh certificate for the same key and puts it in place.
func (m *Machine) Renew(ctx context.Context) error {
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, m.Key)
	if e != nil {
		return e
	}
	var out struct {
		Certificate string
	}
	if e = m.Call(ctx, "/api/v1/device/renew", map[string]string{"csr": string(tunnel.Encode("CERTIFICATE REQUEST", csr))}, &out); e != nil {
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
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(m.Key.Public()) || !leaf.NotAfter.After(m.Leaf.NotAfter) || leaf.Subject.CommonName != m.State.Device.ID {
		return errors.New("门户签发的证书不属于这台电脑")
	}
	if e = platform.WriteFile(filepath.Join(m.Dir, "identity.crt"), []byte(out.Certificate), 0600); e != nil {
		return errors.New("新证书没能写入 " + m.Dir)
	}
	m.Leaf = leaf
	return nil
}

// Usable reports whether the relay takes this computer's certificate at the
// given moment: one that has run out is turned away, and so is one that, by a
// clock far behind, has not begun yet. The hub is less strict: it still
// answers the key, which is how a certificate that ran out is renewed.
func (m *Machine) Usable(now time.Time) bool {
	return !now.Before(m.Leaf.NotBefore) && now.Before(m.Leaf.NotAfter)
}

// reread takes up a later certificate that another process has put in place
// for the same key, and reports whether there was one.
func (m *Machine) reread() bool {
	leaf, e := x509.ParseCertificate(pemBlock(m.Dir, "identity.crt"))
	if e != nil {
		return false
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); ok && pub.Equal(m.Key.Public()) && leaf.NotAfter.After(m.Leaf.NotAfter) {
		m.Leaf = leaf
		return true
	}
	return false
}

// Secure builds what every connection of this computer to the relay is made
// with: its certificate, and the root that vouches for the relay. The
// certificate is checked against what issued it, as far as that can be done
// without the clock: one that has run out is a matter for usable.
func (m *Machine) Secure() (*tls.Config, error) {
	ca, e := os.ReadFile(filepath.Join(m.Dir, "ca.crt"))
	roots := x509.NewCertPool()
	if e != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errBrokenState
	}
	issuers := roots
	if raw, e := os.ReadFile(filepath.Join(m.Dir, "issuer.crt")); e == nil {
		if issuers = x509.NewCertPool(); !issuers.AppendCertsFromPEM(raw) {
			return nil, errBrokenState
		}
	}
	at := time.Now()
	if !m.Usable(at) {
		at = m.Leaf.NotBefore.Add(time.Second)
	}
	if _, e = m.Leaf.Verify(x509.VerifyOptions{Roots: issuers, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, CurrentTime: at}); e != nil {
		return nil, errBrokenState
	}
	host, _, _ := net.SplitHostPort(m.State.Relay)
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: host, NextProtos: []string{wire.ALPN}, DynamicRecordSizingDisabled: true,
		Certificates:       []tls.Certificate{{Certificate: [][]byte{m.Leaf.Raw}, PrivateKey: m.Key, Leaf: m.Leaf}},
		ClientSessionCache: tls.NewLRUClientSessionCache(8)}, nil
}

// poolFor is how many connections a service keeps ready at the relay.
func (m *Machine) poolFor(v LocalService) int {
	n := v.Pool
	if n == 0 {
		n = templates.Of(v.Template).Pool
	}
	if limit := m.State.Pool; limit > 0 && n > limit {
		n = limit
	}
	return max(n, 1)
}

// Adjust lets tests shorten the timers of the engines a computer runs.
var Adjust func(*tunnel.Config)

// SettingsFor makes the configuration of one engine of this computer: the
// device side of one route, or the access side of one.
func (m *Machine) SettingsFor(secure *tls.Config, role string, r tunnel.Route, pool int) (*tunnel.Settings, error) {
	c := tunnel.Defaults()
	c.Role, c.Server, c.Drain, c.Pool = role, m.State.Relay, 3*time.Second, max(pool, 1)
	if role == "device" {
		c.BurstPool = 16
	}
	c.Routes = []tunnel.Route{r}
	if Adjust != nil {
		Adjust(&c)
	}
	if role != "device" || r.Target != "" {
		if e := c.Validate(); e != nil {
			return nil, e
		}
	}
	return &tunnel.Settings{Config: c, TLS: secure, Dir: m.Dir, Leaf: m.Leaf}, nil
}

// --- settling an enrolment --------------------------------------------------------------

// enrolled is what the hub answers an enrolment with.
type enrolled struct {
	Device      DeviceSeen `json:"device"`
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
func (p *Portal) register(ctx context.Context, bearer string, ask map[string]any) (*enrolled, ed25519.PrivateKey, error) {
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
	if e = p.Ask(ctx, "/api/v1/enroll", map[string]string{"Authorization": "Bearer " + bearer}, body, out); e != nil {
		if fail := (*APIError)(nil); errors.As(e, &fail) {
			return nil, nil, &APIError{fail.Status, fail.Code, "门户拒绝了登记：" + fail.Message}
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
func settle(dir string, s *LocalState, key ed25519.PrivateKey, out *enrolled) error {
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
	if e = s.Save(tmp); e != nil {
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
func resettle(dir string, s *LocalState, key ed25519.PrivateKey, out *enrolled) error {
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
	if e = s.Save(dir); e != nil {
		return e
	}
	if _, e = verified(dir); e != nil {
		return fmt.Errorf("门户签发的材料没有通过本机校验：%w", e)
	}
	return nil
}

// verified opens what a directory holds and checks that it hangs together:
// the key fits the certificate, and the certificate is one its issuer signed.
func verified(dir string) (*Machine, error) {
	m, e := OpenMachine(dir)
	if e != nil {
		return nil, e
	}
	if _, e = m.Secure(); e != nil {
		return nil, e
	}
	return m, nil
}
