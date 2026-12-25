package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
)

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

// settle writes a newly enrolled computer's files into its directory. Where
// the directory is already there it is used as it stands, and never replaced
// by a new one: a package, the service manager or the person made it, for an
// owner and with permissions that a new one in its place would not have, and
// the account a machine's service runs as cannot make one there at all.
//
// whale.yaml goes in last, and in one step. Until it is there the directory
// is that of a computer that is not signed in, whatever else is in it, so a
// failure never leaves half an enrolment behind.
func settle(dir string, s *LocalState, key ed25519.PrivateKey, out *enrolled) (e error) {
	files, e := keyFiles(key, out)
	if e != nil {
		return e
	}
	if e = s.check(); e != nil {
		return fmt.Errorf("门户的回答不能用作本机的状态：%w", e)
	}
	made := !platform.Exists(dir)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return errors.New("不能创建状态目录 " + dir + "，请检查权限")
	}
	var put []string
	defer func() {
		if e == nil {
			return
		}
		for _, path := range put {
			_ = os.Remove(path)
		}
		if made {
			_ = os.Remove(dir)
		}
	}()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(dir, name)
		if e = platform.WriteFile(path, files[name], 0600); e != nil {
			return errors.New("登记没能写入 " + dir + "，请检查这个目录的权限")
		}
		put = append(put, path)
	}
	m, e := openWith(dir, s)
	if e == nil {
		_, e = m.Secure()
	}
	if e != nil {
		return fmt.Errorf("门户签发的材料没有通过本机校验：%w", e)
	}
	if e = s.Save(dir); e != nil {
		return e
	}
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
