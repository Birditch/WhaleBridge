package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// Machine is a signed-in computer: the directory its state is in, the key and
// certificate it was enrolled with, and the hub it belongs to.
type Machine struct {
	Dir   string
	State *LocalState
	Key   ed25519.PrivateKey
	Leaf  *x509.Certificate
	Hub   *Portal
}

func pemBlock(dir, name string) []byte {
	b, _ := platform.ReadFile(filepath.Join(dir, name))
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
	return openWith(dir, s)
}

// openWith opens the key and certificate in dir as those of the computer s
// describes. An enrolment that is being written is checked with it before
// whale.yaml, which is what makes it one, is there.
func openWith(dir string, s *LocalState) (*Machine, error) {
	var e error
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
	Direct    int       `json:"direct"` // connections to this service that do not pass through the relay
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
	Facts    *hubapi.Facts `json:"facts,omitempty"` // what it said of itself; only of the device that asks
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
		Spare  int64  `json:"spare"` // what the account's traffic packs still hold. A hub before billing does not say
	} `json:"usage"`
	// Plan is the plan the account holds, when it holds one. No end date:
	// whoever runs the hub gave it for good.
	Plan *struct {
		Name  string `json:"name"`
		Until string `json:"until"`
	} `json:"plan"`
}

// Status asks the hub what it has of this computer.
func (m *Machine) Status(ctx context.Context) (*StatusSeen, error) {
	return m.Report(ctx, hubapi.StatusReport{})
}

// Report is Status with what the service has to tell the hub on the way.
func (m *Machine) Report(ctx context.Context, r hubapi.StatusReport) (*StatusSeen, error) {
	v := &StatusSeen{}
	if e := m.Call(ctx, "/api/v1/device/status", r, v); e != nil {
		return nil, e
	}
	return v, nil
}

// There asks the hub at an address what it has of this computer, and gives
// the answer when that hub is the one the computer belongs to: it has to
// know the computer by the key it has here, and name that address as its
// own. Anything else is no answer. What a hub says about having moved is
// taken up only after this. Until then whoever answers there may be anyone,
// so the question is the bare one: Status, never Report.
func (m *Machine) There(ctx context.Context, address string) *StatusSeen {
	at, e := NewPortal(address)
	if e != nil || at.Base != address {
		return nil
	}
	// A hub on the internet has not moved to an address on this computer:
	// nothing it says makes this computer talk to a program beside it.
	if strings.HasPrefix(m.Hub.Base, "https://") && !strings.HasPrefix(address, "https://") {
		return nil
	}
	there := *m
	there.Hub = at
	v, e := there.Status(ctx)
	if e != nil || v.Device.ID != m.State.Device.ID || v.Hub != address {
		return nil
	}
	return v
}

// Reaches reports whether the hub at an address is the one this computer
// belongs to, as There finds out.
func (m *Machine) Reaches(ctx context.Context, address string) bool {
	return m.There(ctx, address) != nil
}

// Follow goes with the hub to the address given, when that is where it has
// moved: the hub this computer knows says so, and the computer is found
// there. A hub that can no longer be asked, or no longer takes this
// computer's requests as made for it, says nothing either way; then the
// person naming the address is what there is to go by, and the computer
// still has to be found there. A hub that answers from somewhere else is
// believed over any address that claims the computer. The enrolment stays
// the one it was. It reports whether the computer now asks at that address.
func (m *Machine) Follow(ctx context.Context, address string) bool {
	v, e := m.Status(ctx)
	if why := ReasonOf(e); e == nil && v.Hub != address || e != nil && why != "unreachable" && why != "unverified" {
		return false
	}
	if !m.Reaches(ctx, address) {
		return false
	}
	was, moved := m.State, false
	if e := Amend(m.Dir, func(s *LocalState) (bool, error) {
		moved = s.Device.ID == was.Device.ID && s.Hub == was.Hub
		if moved {
			s.Hub = address
		}
		return moved, nil
	}); e != nil || !moved {
		return false
	}
	s := *m.State
	s.Hub = address
	m.Hub, m.State = &Portal{Base: address, Client: m.Hub.Client}, &s
	return true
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
	ca, e := platform.ReadFile(filepath.Join(m.Dir, "ca.crt"))
	roots := x509.NewCertPool()
	if e != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errBrokenState
	}
	issuers := roots
	if raw, e := platform.ReadFile(filepath.Join(m.Dir, "issuer.crt")); e == nil {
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

// Peers is who signs the certificates of the other computers of this hub:
// what two of them check each other against when they connect without the
// relay in between. Nil when that cannot be read, and then they do not.
func (m *Machine) Peers() *x509.CertPool {
	for _, name := range []string{"issuer.crt", "ca.crt"} {
		if raw, e := platform.ReadFile(filepath.Join(m.Dir, name)); e == nil {
			if pool := x509.NewCertPool(); pool.AppendCertsFromPEM(raw) {
				return pool
			}
			return nil
		}
	}
	return nil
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
	if m.State.Direct == "off" {
		c.Direct = "off"
	}
	if Adjust != nil {
		Adjust(&c)
	}
	if role != "device" || r.Target != "" {
		if e := c.Validate(); e != nil {
			return nil, e
		}
	}
	return &tunnel.Settings{Config: c, TLS: secure, Dir: m.Dir, Leaf: m.Leaf, Peers: m.Peers()}, nil
}
