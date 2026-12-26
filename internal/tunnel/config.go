package tunnel

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/datagram"
	"whalebridge/internal/wire"
)

type Route struct {
	Name   string
	Device string   `yaml:",omitempty"`
	Access []string `yaml:",omitempty"`
	Target string   `yaml:",omitempty"`
	Local  string   `yaml:",omitempty"`
	// Proto says what the target speaks, on a device, and what is listened
	// for at the local address, on an access side: "udp" for datagrams, empty
	// or "tcp" for a stream. A relay carries either without being told.
	Proto string `yaml:",omitempty"`

	// Scope limits where the target of a managed device's route may lead, see
	// scope.go. A configuration file cannot set it.
	Scope int `json:"-" yaml:"-"`
}

// Datagrams reports whether the route carries datagrams rather than a stream.
func (r Route) Datagrams() bool { return r.Proto == "udp" }

type Config struct {
	Role      string
	Server    string              `yaml:",omitempty"`
	Listen    string              `yaml:",omitempty"`
	Admin     string              `yaml:",omitempty"`
	Pins      map[string][]string `yaml:",omitempty"`
	Routes    []Route
	Pool      int
	BurstPool int           `yaml:"burst_pool,omitempty"`
	BurstHold time.Duration `yaml:"burst_hold"`
	Limit     int
	Queue     int
	Rate      int64
	Dial      time.Duration
	Handshake time.Duration
	Wait      time.Duration
	Heartbeat time.Duration
	Pong      time.Duration
	Idle      time.Duration
	Drain     time.Duration
	RetryMin  time.Duration `yaml:"retry_min"`
	RetryMax  time.Duration `yaml:"retry_max"`
	// Added in 0.3. Both are written to a generated file only when they differ
	// from the default, so a 0.2 binary can still read it after a rollback.
	KeepAlive time.Duration `yaml:"keepalive,omitempty"` // dead-peer budget for TCP keep-alive, 0 keeps the system default
	SelfTest  time.Duration `yaml:"selftest,omitempty"`  // relay: interval of the end-to-end self check, 0 disables it
	// Device on macOS: by default the process asks the system not to idle-sleep
	// while it runs, because a sleeping device is an unreachable one.
	AllowSleep bool `yaml:"allow_sleep,omitempty"`
	// Added after 0.4. Direct says whether two ends may meet without the relay
	// in between: empty or auto for yes, off for no. On an access side, only
	// carries nothing through the relay at all.
	Direct string `yaml:"direct,omitempty"`

	// Hub is set while loading a relay that has a hub.yaml beside it. Such a
	// relay may start without a single configured route.
	Hub bool `json:"-" yaml:"-"`
}

// Settings is a configuration as it was read and checked, with what was
// loaded for it. Only the Config inside is ever written out: what is beside
// it holds keys and is kept out of any encoding.
type Settings struct {
	Config
	TLS    *tls.Config `json:"-" yaml:"-"`
	Token  string      `json:"-" yaml:"-"`
	digest [32]byte
	Dir    string            `json:"-" yaml:"-"`
	Leaf   *x509.Certificate `json:"-" yaml:"-"`
	CAPEM  []byte            `json:"-" yaml:"-"` // the trust root as read, for the hub to hand to enrolled peers
	Portal any               `json:"-" yaml:"-"` // relay only: the settings of the hub beside it, as the hub read them; nil without one
	// Ages is how long a quiet flow of datagrams is kept. The zero value is
	// the times a router keeps a UDP mapping for; tests shorten them.
	Ages datagram.Ages `json:"-" yaml:"-"`
	// Peers is who signs the certificates of the other ends: what a device
	// and an access side check each other against when they meet. Nil where
	// that is not known, and then they do not meet.
	Peers *x509.CertPool `json:"-" yaml:"-"`
	// DirectGrace is how long a local connection waits for a meeting that is
	// under way before it goes through the relay instead. Zero is a second
	// and a bit, negative is not at all.
	DirectGrace time.Duration `json:"-" yaml:"-"`
}

// Meets reports whether this end takes part in meetings.
func (c Config) Meets() bool { return c.Direct != "off" }

func Defaults() Config {
	return Config{Pool: 8, BurstHold: 45 * time.Second, Limit: 256, Queue: 32, Rate: 512 << 20, Dial: 5 * time.Second, Handshake: 8 * time.Second, Wait: 12 * time.Second, Heartbeat: 15 * time.Second, Pong: 6 * time.Second, Idle: 12 * time.Hour, Drain: 20 * time.Second, RetryMin: 500 * time.Millisecond, RetryMax: 5 * time.Second, KeepAlive: 30 * time.Second, SelfTest: time.Minute}
}

var validHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)
var ValidID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

func Addr(s string, local bool) bool {
	h, p, e := net.SplitHostPort(s)
	port, pe := strconv.Atoi(p)
	if e != nil || pe != nil || port < 1 || port > 65535 || h == "" || strings.ContainsAny(h, "/ \\?#\t\n") {
		return false
	}
	if local {
		return net.ParseIP(h).IsLoopback()
	}
	return net.ParseIP(h) != nil || validHost.MatchString(h)
}
func (c Config) Validate() error {
	switch c.Role {
	case "relay":
		if h, _, _ := net.SplitHostPort(c.Listen); !Addr(c.Listen, false) || net.ParseIP(h) == nil {
			return errors.New("listen 请设置中继监听地址 IP:端口")
		}
		if !Addr(c.Admin, true) {
			return errors.New("admin 请使用 127.0.0.1:端口")
		}
		if c.Server != "" {
			return errors.New("server 仅用于设备和接入端")
		}
	case "access", "device":
		if !Addr(c.Server, false) {
			return errors.New("server 请设置与证书匹配的域名或 IP 和端口")
		}
		if c.Listen != "" || c.Admin != "" || len(c.Pins) > 0 {
			return errors.New("listen/admin/pins 仅供 relay 使用")
		}
	default:
		return errors.New("role 请选择 relay、device 或 access")
	}
	if c.Limit < 1 || c.Limit > 32768 {
		return errors.New("limit 请设为 1..32768")
	}
	if c.Pool < 1 || c.Pool > c.Limit {
		return errors.New("pool 必须为正且不超过 limit")
	}
	if c.BurstPool < 0 || c.BurstPool > 128 || c.BurstHold < time.Second || c.BurstHold > 10*time.Minute {
		return errors.New("burst_pool 需在 0..128，burst_hold 请设为 1s..10m")
	}
	if c.Queue < 1 || c.Queue > 8192 {
		return errors.New("queue 请设为 1..8192")
	}
	if c.Rate < 4096 || c.Rate > 1<<40 {
		return errors.New("rate 请设为 4096..1099511627776 字节/秒")
	}
	for name, d := range map[string]time.Duration{"dial": c.Dial, "handshake": c.Handshake, "wait": c.Wait, "heartbeat": c.Heartbeat, "pong": c.Pong, "idle": c.Idle, "drain": c.Drain, "retry_min": c.RetryMin, "retry_max": c.RetryMax} {
		if d < 50*time.Millisecond || d > 7*24*time.Hour {
			return fmt.Errorf("%s 请设置 50ms 到 168h 的时长，例如 5s", name)
		}
	}
	if c.RetryMin < 100*time.Millisecond {
		return errors.New("retry_min 至少 100ms，避免重试过快")
	}
	if c.RetryMin > c.RetryMax {
		return errors.New("retry_max 不能小于 retry_min")
	}
	if c.KeepAlive != 0 && (c.KeepAlive < 3*time.Second || c.KeepAlive > 10*time.Minute) {
		return errors.New("keepalive 请设为 3s..10m，或 0 沿用系统默认")
	}
	if c.SelfTest != 0 && (c.SelfTest < 5*time.Second || c.SelfTest > 24*time.Hour) {
		return errors.New("selftest 请设为 5s..24h，或 0 关闭中继端到端自检")
	}
	if c.AllowSleep && c.Role != "device" {
		return errors.New("allow_sleep 仅用于设备端")
	}
	switch c.Direct {
	case "", "auto", "off":
	case "only":
		if c.Role != "access" {
			return errors.New("direct: only 仅用于接入端")
		}
	default:
		return errors.New("direct 请填 auto、off，接入端还可以填 only")
	}
	if len(c.Routes) > 64 || len(c.Routes) == 0 && !c.Hub {
		return errors.New("routes 需要 1..64 条隧道")
	}
	if c.Role != "access" && len(c.Routes)*c.Pool > c.Limit {
		return errors.New("limit 至少为 pool × 隧道数")
	}
	for id, pins := range c.Pins {
		if !ValidID.MatchString(id) || len(pins) == 0 {
			return errors.New("pins 请提供有效设备 ID 和非空证书指纹列表")
		}
		for _, p := range pins {
			raw, e := hex.DecodeString(p)
			if e != nil || len(raw) != 32 || p != strings.ToLower(p) {
				return errors.New("pins 请填 64 位小写 SHA256 证书指纹")
			}
		}
	}
	seen := map[string]bool{}
	for i, r := range c.Routes {
		if !ValidID.MatchString(r.Name) || seen[r.Name] {
			return fmt.Errorf("routes[%d].name 需唯一，以小写字母开头，最多 40 位小写字母、数字、_ 或 -", i)
		}
		seen[r.Name] = true
		if r.Proto != "" && r.Proto != "tcp" && r.Proto != "udp" || r.Proto != "" && c.Role == "relay" {
			return fmt.Errorf("routes[%d].proto 只用于设备和接入端，请填 tcp 或 udp", i)
		}
		switch c.Role {
		case "relay":
			if len(c.Pins[r.Device]) == 0 || len(r.Access) == 0 || len(r.Access) > 128 || r.Local != "" || r.Target != "" {
				return fmt.Errorf("routes[%d] 请指定已登记的 device 和非空 access，不可指定目标或本地地址", i)
			}
			for _, a := range r.Access {
				if len(c.Pins[a]) == 0 || r.Device == a {
					return fmt.Errorf("routes[%d].access 请使用已登记的独立接入身份", i)
				}
			}
		case "device":
			if !Addr(r.Target, false) || r.Local != "" || r.Device != "" || len(r.Access) > 0 {
				return fmt.Errorf("routes[%d].target 只允许一个固定 host:port", i)
			}
		case "access":
			if !Addr(r.Local, true) || seen[r.Local] || r.Target != "" || r.Device != "" || len(r.Access) > 0 {
				return fmt.Errorf("routes[%d].local 只允许唯一的回环 IP:端口", i)
			}
			seen[r.Local] = true
		}
	}
	return nil
}
func Pin(cert *x509.Certificate) string { return fmt.Sprintf("%x", sha256.Sum256(cert.Raw)) }

// KeyPin names the key a certificate was issued for. It stays the same when
// the certificate is renewed for that key.
func KeyPin(cert *x509.Certificate) string {
	return fmt.Sprintf("%x", sha256.Sum256(cert.RawSubjectPublicKeyInfo))
}
func Load(path string) (*Settings, error) {
	s := &Settings{Config: Defaults(), Dir: filepath.Dir(path)}
	h := sha256.New()
	read := func(name string) ([]byte, error) {
		f, e := os.Open(filepath.Join(s.Dir, name))
		if e != nil {
			return nil, fmt.Errorf("%s 请检查文件和读权限", name)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 1<<20))
		if e != nil || len(b) >= 1<<20 {
			return nil, fmt.Errorf("%s 无法读取或超过 1 MiB", name)
		}
		fmt.Fprintf(h, "%d:", len(b))
		h.Write(b)
		return b, nil
	}
	b, e := read(filepath.Base(path))
	if e != nil {
		return nil, e
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s.Config); err != nil {
		// Never log the YAML value. Keep only a field name or line number.
		loc := regexp.MustCompile(`line [0-9]+(:( field [A-Za-z0-9_-]+)?)?`).FindString(err.Error())
		return nil, fmt.Errorf("YAML %s 请核对字段拼写、缩进和类型，时长带单位", loc)
	}
	if !errors.Is(dec.Decode(new(any)), io.EOF) {
		return nil, errors.New("YAML 只允许一个文档")
	}
	if s.Role == "relay" {
		// The hub has its own digest: changing its policy must not restart the
		// data path.
		if Controls.Load != nil {
			if s.Portal, e = Controls.Load(s.Dir); e != nil {
				return nil, e
			}
		} else if _, e := os.Stat(filepath.Join(s.Dir, "hub.yaml")); e == nil {
			// Left unread, a relay would run as if nobody had to sign in.
			return nil, errors.New("这个程序没有带门户，不能使用 hub.yaml")
		}
		s.Hub = s.Portal != nil
	}
	if e = s.Validate(); e != nil {
		return nil, e
	}
	ca, e := read("ca.crt")
	if e != nil {
		return nil, e
	}
	cert, e := read("identity.crt")
	if e != nil {
		return nil, e
	}
	// A machine enrolled with a hub holds a certificate from the hub's
	// enrolment authority. That authority is kept apart from ca.crt: it only
	// explains this machine's own certificate and is never trusted to vouch
	// for the relay.
	var issuer []byte
	if _, missing := os.Stat(filepath.Join(s.Dir, "issuer.crt")); missing == nil && s.Role != "relay" {
		if issuer, e = read("issuer.crt"); e != nil {
			return nil, e
		}
	}
	key, e := read("identity.key")
	if e != nil {
		return nil, e
	}
	pair, e := tls.X509KeyPair(cert, key)
	if e != nil {
		return nil, errors.New("identity.key 与 identity.crt 必须匹配")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("ca.crt 需要 PEM 根证书")
	}
	s.CAPEM = ca
	issuers := roots
	if issuer != nil {
		if issuers = x509.NewCertPool(); !issuers.AppendCertsFromPEM(issuer) {
			return nil, errors.New("issuer.crt 需要 PEM 证书")
		}
	}
	s.Leaf, e = x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		return nil, errors.New("identity.crt 请重新签发")
	}
	// The ALPN protocol only announces the 0.3 extensions. A 0.2 peer offers
	// and selects none, and the handshake then succeeds without one.
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{pair}, DynamicRecordSizingDisabled: true, NextProtos: []string{wire.ALPN}}
	usage := x509.ExtKeyUsageClientAuth
	if s.Role == "relay" {
		usage = x509.ExtKeyUsageServerAuth
		// A pool of its own: the hub adds its enrolment authority here, and
		// that one must only ever vouch for clients.
		s.TLS.ClientCAs = x509.NewCertPool()
		s.TLS.ClientCAs.AppendCertsFromPEM(ca)
		s.TLS.ClientAuth = tls.RequireAndVerifyClientCert
		token, e := read("admin.token")
		if e != nil {
			return nil, e
		}
		s.Token = strings.TrimSpace(string(token))
		if len(s.Token) < 32 || len(s.Token) > 256 || strings.ContainsAny(s.Token, "\r\n") {
			return nil, errors.New("admin.token 请提供至少 32 个随机字符")
		}
	} else {
		s.TLS.ClientSessionCache = tls.NewLRUClientSessionCache(4)
		s.TLS.ServerName, _, _ = net.SplitHostPort(s.Server)
		if !ValidID.MatchString(s.Leaf.Subject.CommonName) {
			return nil, errors.New("identity.crt 请使用有效设备 ID 签发")
		}
	}
	if _, e = s.Leaf.Verify(x509.VerifyOptions{Roots: issuers, KeyUsages: []x509.ExtKeyUsage{usage}}); e != nil {
		return nil, errors.New("identity.crt 请检查有效期、用途和 ca.crt 信任链")
	}
	if s.Role != "relay" {
		// Whoever signed this machine's certificate signed those of the
		// machines it may meet.
		s.Peers = issuers
	}
	copy(s.digest[:], h.Sum(nil))
	return s, nil
}
