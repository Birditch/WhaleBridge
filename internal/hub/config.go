package hub

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/epay"
	"whalebridge/internal/tunnel"
)

// Config is hub.yaml, which sits beside the relay's bridge.yaml. The file
// being there is what switches the hub on.
type Config struct {
	URL string // the address people open in a browser
	// Aliases are addresses this hub was reached at before it moved to URL.
	// A computer that logged in at one of them goes on being answered there,
	// and is told the address the hub has now.
	Aliases     []string `yaml:",omitempty"`
	Listen      string   // loopback address the reverse proxy forwards to
	Relay       string   // what devices dial, as in the relay certificate
	Database    string   `yaml:",omitempty"` // postgres://user@host:port/name, empty for the bundled SQLite file
	Proxies     []string `yaml:",omitempty"` // networks whose proxy_header is believed
	ProxyHeader string   `yaml:"proxy_header,omitempty"`
	GitHub      struct {
		ClientID string `yaml:"client_id,omitempty"`
	} `yaml:"github,omitempty"`
	Admins []string     `yaml:",omitempty"` // GitHub logins or numeric ids
	Allow  []string     `yaml:",omitempty"` // empty admits every GitHub account
	Block  []string     `yaml:",omitempty"`
	Limits Limits       `yaml:",omitempty"`
	Region string       `yaml:",omitempty"`
	Repo   string       `yaml:",omitempty"`
	Tunnel TunnelConfig `yaml:",omitempty"`
	// Billing lists what accounts can have beyond the limits above, and how
	// they pay for it.
	Billing BillingConfig `yaml:",omitempty"`
}

// Limits bounds what one account may hold and use.
type Limits struct {
	Devices  int   `yaml:",omitempty"` // devices per account
	Services int   `yaml:",omitempty"` // services per device
	Keys     int   // API keys per account
	Streams  int   // simultaneous requests per service
	Quota    int64 `yaml:",omitempty"` // bytes an account may move in a calendar month, 0 for no limit
	Rate     int64 `yaml:",omitempty"` // bytes per second one stream may move, 0 for the relay's own rate

	// As files written before 0.4 name them. bridges is read as devices;
	// access has no counterpart any more and is only accepted.
	Bridges int `yaml:",omitempty"`
	Access  int `yaml:",omitempty"`
}

// TunnelConfig gives mapped web services names of their own, apart from the
// hub's: https://<label>.<domain>. A page served there is the service's, with
// its own cookies, and can touch nothing of the hub or of another service.
type TunnelConfig struct {
	Domain string `yaml:",omitempty"`
}

type hubSettings struct {
	Config
	Origin  string        `json:"-" yaml:"-"` // scheme and host of URL
	host    string        // host of URL without a port, in lower case
	Secure  bool          `json:"-" yaml:"-"`
	Secret  string        `json:"-" yaml:"-"` // GitHub OAuth client secret, empty while sign-in is not set up
	DSN     string        `json:"-" yaml:"-"` // complete database address, empty for SQLite
	pay     *epay.Gateway // the payment gateway, nil while nothing can be bought
	proxies []*net.IPNet
	former  map[string]string // host of an address this hub had before, in lower case → that address
	digest  [32]byte
}

// origins are the addresses a computer may have signed its requests for:
// the hub's own first, then those it had before.
func (s *hubSettings) origins() []string {
	return append([]string{s.Origin}, s.Aliases...)
}

// callback is where GitHub is asked to send a person back to after a
// sign-in, or "" to leave that to the OAuth App. A hub that lists addresses
// it had before leaves it out: GitHub sends people only to an address the
// App names, the old one until its owner changes it, and treats a request
// that names another as an error. Left out, the App's own is used, and
// whichever that is leads here, the old one by way of the redirect a page
// there gets: signing in works on either side of that change.
func (s *hubSettings) callback() string {
	if len(s.Aliases) > 0 {
		return ""
	}
	return s.Origin + "/auth/github/callback"
}

// spoken is the hub's address as a request used it: one it had before when
// the request came in under that name, its own otherwise. A program from
// before the move insists on being answered with the address it asked at.
func (s *hubSettings) spoken(r *http.Request) string {
	if at, ok := s.former[strings.ToLower(r.Host)]; ok {
		return at
	}
	return s.Origin
}

// moved reports whether a request is somebody opening a page at an address
// the hub had before. They are sent on to where it is now. What programs
// ask for stays where it is: the API, addresses of services, downloads and
// the installer answer under the old name as they did.
func (s *hubSettings) moved(r *http.Request) bool {
	if _, ok := s.former[strings.ToLower(r.Host)]; !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	// Only a path is carried over. A request line that is not one, which no
	// browser sends, could spell a host of its own after the hub's address.
	if r.URL.Opaque != "" || !strings.HasPrefix(r.URL.Path, "/") {
		return false
	}
	for _, kept := range []string{"/api/", "/t/", "/dl/", "/install.sh", "/healthz", "/setup.md"} {
		if strings.HasPrefix(r.URL.Path, kept) {
			return false
		}
	}
	return true
}

const Repo = "https://github.com/Birditch/WhaleBridge"

var (
	validAccount = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})|[0-9]{1,15})$`)
	validClient  = regexp.MustCompile(`^[A-Za-z0-9._-]{8,80}$`)
	validHeader  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	validDomain  = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

// address reads an address of the hub the way hub.yaml gives one: a scheme
// and a host, with plain http only for this computer itself. It returns the
// address as programs name it, its host name in lower case, and which of
// three things is wrong with it when one is: the form, the name, the scheme.
func address(text string) (origin, host string, flaw int) {
	u, e := url.Parse(text)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", "", 1
	}
	host = strings.ToLower(u.Hostname())
	local := net.ParseIP(host).IsLoopback() || host == "localhost"
	if !local && net.ParseIP(host) == nil && !validDomain.MatchString(host) {
		return "", "", 2
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", "", 3
	}
	return u.Scheme + "://" + u.Host, host, 0
}

// Load reads hub.yaml and its secrets. It returns nil when the relay has
// no hub.
func Load(dir string) (*hubSettings, error) {
	h := sha256.New()
	read := func(name string, optional bool) ([]byte, error) {
		f, e := os.Open(filepath.Join(dir, name))
		if e != nil {
			if optional && errors.Is(e, os.ErrNotExist) {
				fmt.Fprintf(h, "-%s:", name)
				return nil, nil
			}
			return nil, fmt.Errorf("%s 请检查文件和读权限", name)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 1<<20))
		if e != nil || len(b) >= 1<<20 {
			return nil, fmt.Errorf("%s 无法读取或超过 1 MiB", name)
		}
		fmt.Fprintf(h, "%s:%d:", name, len(b))
		h.Write(b)
		return b, nil
	}
	b, e := read("hub.yaml", true)
	if b == nil {
		return nil, e
	}
	s := &hubSettings{}
	s.Limits = Limits{Keys: 10, Streams: 32}
	s.Repo = Repo
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s.Config); err != nil {
		loc := regexp.MustCompile(`line [0-9]+(:( field [A-Za-z0-9_-]+)?)?`).FindString(err.Error())
		return nil, fmt.Errorf("hub.yaml %s 请核对字段拼写、缩进和类型", loc)
	}
	var flaw int
	if s.Origin, s.host, flaw = address(s.URL); flaw != 0 {
		return nil, errors.New([]string{"hub.yaml url 请填写门户的访问地址，例如 https://bridge.example.com", "hub.yaml url 请填写合法的域名或 IP 地址",
			"hub.yaml url 必须是 https 地址，只有本机调试才可以用 http"}[flaw-1])
	}
	s.Secure, s.former = strings.HasPrefix(s.Origin, "https://"), map[string]string{}
	for i, alias := range s.Aliases {
		at, _, flaw := address(alias)
		if flaw != 0 || len(s.Aliases) > 8 {
			return nil, errors.New("hub.yaml aliases 请填写这个门户以前用过的地址，最多 8 个，写法和 url 一样，例如 https://old.example.com")
		}
		if at == s.Origin || slices.Contains(s.Aliases[:i], at) {
			return nil, errors.New("hub.yaml aliases 里的地址不能和 url 相同，也不能重复")
		}
		s.Aliases[i], s.former[strings.ToLower(at[strings.Index(at, "://")+3:])] = at, at
	}
	if !tunnel.Addr(s.Listen, true) {
		return nil, errors.New("hub.yaml listen 请使用 127.0.0.1:端口，公网的 HTTPS 交给反向代理")
	}
	if !tunnel.Addr(s.Relay, false) {
		return nil, errors.New("hub.yaml relay 请填写设备拨号的中继地址 host:port")
	}
	for _, list := range [][]string{s.Admins, s.Allow, s.Block} {
		for _, v := range list {
			if !validAccount.MatchString(v) {
				return nil, errors.New("hub.yaml admins/allow/block 请填写 GitHub 用户名或数字 ID")
			}
		}
	}
	l := &s.Limits
	// A file from before 0.4 says bridges where this one says devices.
	if l.Devices == 0 {
		if l.Devices = l.Bridges; l.Devices == 0 {
			l.Devices = 5
		}
	}
	if l.Services == 0 {
		l.Services = 8
	}
	if l.Devices < 1 || l.Devices > 1000 || l.Services < 1 || l.Services > 64 || l.Keys < 1 || l.Keys > 100 || l.Streams < 1 || l.Streams > 4096 ||
		l.Bridges < 0 || l.Access < 0 {
		return nil, errors.New("hub.yaml limits 需要 devices 1..1000、services 1..64、keys 1..100、streams 1..4096")
	}
	if l.Quota < 0 || l.Rate < 0 || l.Rate != 0 && l.Rate < 4096 {
		return nil, errors.New("hub.yaml limits 的 quota 是每个账号每月可以经过的字节数，rate 是每条连接每秒的字节数（至少 4096），0 表示不限")
	}
	if utf8.RuneCountInString(s.Region) > 32 || strings.ContainsFunc(s.Region, unicode.IsControl) {
		return nil, errors.New("hub.yaml region 最多 32 个字符")
	}
	if r, e := url.Parse(s.Repo); e != nil || r.Scheme != "https" || r.Host == "" || r.User != nil || r.RawQuery != "" || r.Fragment != "" || !validDomain.MatchString(strings.ToLower(r.Hostname())) {
		return nil, errors.New("hub.yaml repo 请填写 https 地址")
	}
	if s.ProxyHeader != "" && !validHeader.MatchString(s.ProxyHeader) {
		return nil, errors.New("hub.yaml proxy_header 请填写请求头名称，例如 X-Real-IP")
	}
	if d := s.Tunnel.Domain; d != "" {
		// The hub's own name under the tunnel domain would be taken for a
		// service. A tunnel domain beside or below the hub's name is the same
		// site to a browser, which is why every cookie of the hub carries the
		// __Host- prefix: no other name can set or shadow one.
		switch {
		case d != strings.ToLower(d) || len(d) > 190 || !validDomain.MatchString(d):
			return nil, errors.New("hub.yaml tunnel.domain 请填写一个小写的域名，例如 t.example.net；它和它的所有子域名都要解析到这台服务器")
		case d == s.host || strings.HasSuffix(s.host, "."+d):
			return nil, errors.New("hub.yaml tunnel.domain 不能是门户自己的域名，也不能是它的上级域名：服务的页面要和门户分开")
		}
	}
	for _, p := range s.Proxies {
		if !strings.Contains(p, "/") {
			if ip := net.ParseIP(p); ip != nil && ip.To4() != nil {
				p += "/32"
			} else {
				p += "/128"
			}
		}
		_, n, e := net.ParseCIDR(p)
		if e != nil {
			return nil, errors.New("hub.yaml proxies 请填写 IP 或 CIDR，例如 127.0.0.1")
		}
		s.proxies = append(s.proxies, n)
	}
	if id := s.GitHub.ClientID; id != "" {
		if !validClient.MatchString(id) {
			return nil, errors.New("hub.yaml github.client_id 请填写 GitHub OAuth App 的 Client ID")
		}
		secret, e := read("github.secret", false)
		if e != nil {
			return nil, e
		}
		s.Secret = strings.TrimSpace(string(secret))
		if len(s.Secret) < 16 || len(s.Secret) > 256 || strings.ContainsAny(s.Secret, "\r\n \t") {
			return nil, errors.New("github.secret 请只写入 GitHub OAuth App 的 Client secret")
		}
	}
	if e := s.Billing.check(); e != nil {
		return nil, e
	}
	if at := s.Billing.Epay; at.URL != "" || at.PID != "" {
		// The gateway is spoken to over https, as it reports back to this hub.
		// Only a stand-in on this machine, for trying things out, may be http.
		g, e := url.Parse(at.URL)
		standIn := e == nil && g.Scheme == "http" && (net.ParseIP(g.Hostname()).IsLoopback() || g.Hostname() == "localhost")
		if e != nil || g.Scheme != "https" && !standIn {
			return nil, errors.New("hub.yaml billing.epay.url 请填写支付平台的 https 地址，例如 https://pay.example.com/")
		}
		merchant, e := read("epay.key", false)
		if e != nil {
			return nil, e
		}
		platform, e := read("epay.pub", false)
		if e != nil {
			return nil, e
		}
		if s.pay, e = epay.New(at.URL, at.PID, platform, merchant); e != nil {
			return nil, fmt.Errorf("hub.yaml billing.epay：%w（商户私钥放在同目录的 epay.key，平台公钥放在 epay.pub）", e)
		}
	}
	if s.Database != "" {
		d, e := url.Parse(s.Database)
		if e != nil || d.Scheme != "postgres" && d.Scheme != "postgresql" || d.Host == "" || d.User == nil || d.User.Username() == "" || strings.Trim(d.Path, "/") == "" {
			return nil, errors.New("hub.yaml database 请填写 postgres://用户@主机:端口/库名，留空则使用自带的 SQLite")
		}
		if _, set := d.User.Password(); set {
			return nil, errors.New("hub.yaml database 不要写口令，口令请放进同目录的 database.secret")
		}
		secret, e := read("database.secret", true)
		if e != nil {
			return nil, e
		}
		if pass := strings.TrimSpace(string(secret)); pass != "" {
			d.User = url.UserPassword(d.User.Username(), pass)
		}
		q := d.Query()
		if q.Get("connect_timeout") == "" {
			q.Set("connect_timeout", "5")
		}
		if q.Get("application_name") == "" {
			q.Set("application_name", "whalebridge")
		}
		d.RawQuery = q.Encode()
		s.DSN = d.String()
	}
	copy(s.digest[:], h.Sum(nil))
	return s, nil
}

// Listed reports whether an account is named in a list, by login or by id.
// An entry made of digits is an id and nothing else: GitHub lets a login be
// all digits too, and whoever registered the number of an administrator as
// their name would otherwise pass for them.
func Listed(list []string, login string, id int64) bool {
	n := strconv.FormatInt(id, 10)
	for _, v := range list {
		if byID(v) {
			if v == n {
				return true
			}
		} else if v != "" && strings.EqualFold(v, login) {
			return true
		}
	}
	return false
}

// byID reports whether a list entry names an account by its number.
func byID(entry string) bool {
	return entry != "" && strings.Trim(entry, "0123456789") == ""
}

// renamableIn lists entries named by login rather than immutable numeric ID.
func renamableIn(list []string) (logins []string) {
	for _, v := range list {
		if !byID(v) {
			logins = append(logins, v)
		}
	}
	return logins
}

// renamable lists the administrators named by login. A login can be given
// up and taken by somebody else, an id cannot.
func (s *hubSettings) renamable() []string { return renamableIn(s.Admins) }

func (s *hubSettings) admin(u *hubUser) bool { return Listed(s.Admins, u.Login, u.ID) }

// Welcome reports whether an account may sign in at all.
func (s *hubSettings) Welcome(login string, id int64) bool {
	if Listed(s.Block, login, id) {
		return false
	}
	return len(s.Allow) == 0 || Listed(s.Allow, login, id) || Listed(s.Admins, login, id)
}
