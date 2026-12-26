package tunnel

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Authority struct {
	Cert *x509.Certificate
	Key  ed25519.PrivateKey
}

func Save(dir, name string, b []byte) error {
	f, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return fmt.Errorf("不能新建 %s，请使用空目录并检查权限", name)
	}
	_, e = f.Write(b)
	ce := f.Close()
	if e != nil || ce != nil {
		return fmt.Errorf("%s 写入失败", name)
	}
	return nil
}
func SaveConfig(dir string, c Config) error {
	// Keys a 0.2 binary does not know are left out while they hold their
	// default, which keeps a generated kit usable after a rollback.
	d := Defaults()
	if c.KeepAlive == d.KeepAlive {
		c.KeepAlive = 0
	}
	if c.SelfTest == d.SelfTest {
		c.SelfTest = 0
	}
	b, e := yaml.Marshal(c)
	if e != nil {
		return e
	}
	return Save(dir, "bridge.yaml", b)
}
func Encode(label string, b []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: label, Bytes: b})
}

// CreateCert writes a key and its certificate. Without an authority it makes
// one. With hosts it makes a relay certificate valid for each of them, an IP
// address or a DNS name; without, a client certificate.
func CreateCert(dir, id string, hosts []string, ca *Authority) (*Authority, error) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return nil, e
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return nil, e
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: id}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(1, 0, 0), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	name := "identity"
	if ca == nil {
		name = "ca"
		t.IsCA = true
		t.MaxPathLenZero = true
		t.KeyUsage = x509.KeyUsageCertSign
		t.NotAfter = now.AddDate(10, 0, 0)
		ca = &Authority{t, priv}
	} else {
		if e = Save(dir, "ca.crt", Encode("CERTIFICATE", ca.Cert.Raw)); e != nil {
			return nil, e
		}
		t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		if len(hosts) > 0 {
			t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		}
		for _, host := range hosts {
			if ip := net.ParseIP(host); ip != nil {
				t.IPAddresses = append(t.IPAddresses, ip)
			} else {
				t.DNSNames = append(t.DNSNames, host)
			}
		}
	}
	der, e := x509.CreateCertificate(rand.Reader, t, ca.Cert, pub, ca.Key)
	if e != nil {
		return nil, e
	}
	key, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		return nil, e
	}
	if e = Save(dir, name+".key", Encode("PRIVATE KEY", key)); e != nil {
		return nil, e
	}
	if e = Save(dir, name+".crt", Encode("CERTIFICATE", der)); e != nil {
		return nil, e
	}
	cert, e := x509.ParseCertificate(der)
	return &Authority{cert, priv}, e
}
func OpenCA(dir string) (*Authority, error) {
	err := errors.New("ca 请检查离线 CA 目录和证书有效期")
	read := func(n string) *pem.Block { b, _ := os.ReadFile(filepath.Join(dir, n)); v, _ := pem.Decode(b); return v }
	c, k := read("ca.crt"), read("ca.key")
	if c == nil || k == nil {
		return nil, err
	}
	cert, e := x509.ParseCertificate(c.Bytes)
	if e != nil || !cert.IsCA || time.Now().After(cert.NotAfter) {
		return nil, err
	}
	key, e := x509.ParsePKCS8PrivateKey(k.Bytes)
	if e != nil {
		return nil, err
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, err
	}
	if pub, ok := cert.PublicKey.(ed25519.PublicKey); !ok || !priv.Public().(ed25519.PublicKey).Equal(pub) {
		return nil, err
	}
	return &Authority{cert, priv}, nil
}

type Options struct{ Dir, Server, Listen, Admin, Target, Local, Role, ID, Route, CA, Alt, Hub, Web string }

func Fresh(dir string) error {
	if os.Mkdir(dir, 0700) != nil {
		return errors.New("dir 请使用尚不存在且父目录可写的目录")
	}
	return nil
}
func Issue(o Options, ca *Authority) (string, error) {
	if !ValidID.MatchString(o.ID) || !Addr(o.Server, false) {
		return "", errors.New("id 必须为小写标识符，server 必须为域名或 IP 加端口")
	}
	c := Defaults()
	c.Role = o.Role
	c.Server = o.Server
	r := Route{Name: o.Route}
	if c.Role == "device" {
		c.BurstPool = 16
		r.Target = o.Target
	} else if c.Role == "access" {
		r.Local = o.Local
	} else if c.Role != "relay" {
		return "", errors.New("role 请使用 device、access 或 relay")
	}
	c.Routes = []Route{r}
	var hosts []string
	if c.Role == "relay" {
		// The relay certificate names what peers dial, plus any other address
		// or name the same relay is reached by.
		host, _, _ := net.SplitHostPort(o.Server)
		hosts = []string{host}
		for _, alt := range strings.Split(o.Alt, ",") {
			if alt = strings.TrimSpace(alt); alt == "" || slices.Contains(hosts, alt) {
				continue
			}
			if net.ParseIP(alt) == nil && !validHost.MatchString(alt) {
				return "", errors.New("alt 请填写中继的其他域名或 IP，多个用逗号分隔")
			}
			hosts = append(hosts, alt)
		}
	} else if o.Alt != "" {
		return "", errors.New("alt 只用于 relay 的证书")
	} else if e := c.Validate(); e != nil {
		return "", e
	}
	if e := Fresh(o.Dir); e != nil {
		return "", e
	}
	a, e := CreateCert(o.Dir, o.ID, hosts, ca)
	if e != nil {
		return "", e
	}
	if c.Role != "relay" {
		if e = SaveConfig(o.Dir, c); e != nil {
			return "", e
		}
	}
	return Pin(a.Cert), nil
}
func Initialize(o Options) error {
	if !Addr(o.Server, false) || !Addr(o.Local, true) || !Addr(o.Target, false) {
		return errors.New("server、local 和 target 请使用 host:port，local 需回环 IP")
	}
	if e := Fresh(o.Dir); e != nil {
		return e
	}
	offline := filepath.Join(o.Dir, "offline")
	if e := Fresh(offline); e != nil {
		return e
	}
	ca, e := CreateCert(offline, "WhaleBridge CA", nil, nil)
	if e != nil {
		return e
	}
	c := Defaults()
	c.Role = "relay"
	c.BurstPool = 16
	c.Listen = o.Listen
	c.Admin = o.Admin
	c.Pins = map[string][]string{}
	c.Routes = []Route{{Name: o.Route, Device: "japan", Access: []string{"home"}}}
	root := o.Dir
	for _, v := range []struct{ role, id string }{{"device", "japan"}, {"access", "home"}, {"relay", "relay"}} {
		o.Role, o.ID, o.Dir = v.role, v.id, filepath.Join(root, v.role)
		p, e := Issue(o, ca)
		if e != nil {
			return e
		}
		if v.role != "relay" {
			c.Pins[v.id] = []string{p}
		}
	}
	if e = c.Validate(); e != nil {
		return e
	}
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		return e
	}
	if e = Save(o.Dir, "admin.token", []byte(hex.EncodeToString(b)+"\n")); e != nil {
		return e
	}
	return SaveConfig(o.Dir, c)
}
