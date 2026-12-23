package main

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

type authority struct {
	cert *x509.Certificate
	key  ed25519.PrivateKey
}

func save(dir, name string, b []byte) error {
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
func saveConfig(dir string, c Config) error {
	// Keys a 0.2 binary does not know are left out while they hold their
	// default, which keeps a generated kit usable after a rollback.
	d := defaults()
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
	return save(dir, "bridge.yaml", b)
}
func encode(label string, b []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: label, Bytes: b})
}

// createCert writes a key and its certificate. Without an authority it makes
// one. With hosts it makes a relay certificate valid for each of them, an IP
// address or a DNS name; without, a client certificate.
func createCert(dir, id string, hosts []string, ca *authority) (*authority, error) {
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
		ca = &authority{t, priv}
	} else {
		if e = save(dir, "ca.crt", encode("CERTIFICATE", ca.cert.Raw)); e != nil {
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
	der, e := x509.CreateCertificate(rand.Reader, t, ca.cert, pub, ca.key)
	if e != nil {
		return nil, e
	}
	key, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		return nil, e
	}
	if e = save(dir, name+".key", encode("PRIVATE KEY", key)); e != nil {
		return nil, e
	}
	if e = save(dir, name+".crt", encode("CERTIFICATE", der)); e != nil {
		return nil, e
	}
	cert, e := x509.ParseCertificate(der)
	return &authority{cert, priv}, e
}
func openCA(dir string) (*authority, error) {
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
	return &authority{cert, priv}, nil
}

type options struct{ dir, server, listen, admin, target, local, role, id, route, ca, alt, hub, web string }

func fresh(dir string) error {
	if os.Mkdir(dir, 0700) != nil {
		return errors.New("dir 请使用尚不存在且父目录可写的目录")
	}
	return nil
}
func issue(o options, ca *authority) (string, error) {
	if !validID.MatchString(o.id) || !addr(o.server, false) {
		return "", errors.New("id 必须为小写标识符，server 必须为域名或 IP 加端口")
	}
	c := defaults()
	c.Role = o.role
	c.Server = o.server
	r := Route{Name: o.route}
	if c.Role == "device" {
		c.BurstPool = 16
		r.Target = o.target
	} else if c.Role == "access" {
		r.Local = o.local
	} else if c.Role != "relay" {
		return "", errors.New("role 请使用 device、access 或 relay")
	}
	c.Routes = []Route{r}
	var hosts []string
	if c.Role == "relay" {
		// The relay certificate names what peers dial, plus any other address
		// or name the same relay is reached by.
		host, _, _ := net.SplitHostPort(o.server)
		hosts = []string{host}
		for _, alt := range strings.Split(o.alt, ",") {
			if alt = strings.TrimSpace(alt); alt == "" || slices.Contains(hosts, alt) {
				continue
			}
			if net.ParseIP(alt) == nil && !validHost.MatchString(alt) {
				return "", errors.New("alt 请填写中继的其他域名或 IP，多个用逗号分隔")
			}
			hosts = append(hosts, alt)
		}
	} else if o.alt != "" {
		return "", errors.New("alt 只用于 relay 的证书")
	} else if e := c.validate(); e != nil {
		return "", e
	}
	if e := fresh(o.dir); e != nil {
		return "", e
	}
	a, e := createCert(o.dir, o.id, hosts, ca)
	if e != nil {
		return "", e
	}
	if c.Role != "relay" {
		if e = saveConfig(o.dir, c); e != nil {
			return "", e
		}
	}
	return pin(a.cert), nil
}
func initialize(o options) error {
	if !addr(o.server, false) || !addr(o.local, true) || !addr(o.target, false) {
		return errors.New("server、local 和 target 请使用 host:port，local 需回环 IP")
	}
	if e := fresh(o.dir); e != nil {
		return e
	}
	offline := filepath.Join(o.dir, "offline")
	if e := fresh(offline); e != nil {
		return e
	}
	ca, e := createCert(offline, "WhaleBridge CA", nil, nil)
	if e != nil {
		return e
	}
	c := defaults()
	c.Role = "relay"
	c.BurstPool = 16
	c.Listen = o.listen
	c.Admin = o.admin
	c.Pins = map[string][]string{}
	c.Routes = []Route{{Name: o.route, Device: "japan", Access: []string{"home"}}}
	root := o.dir
	for _, v := range []struct{ role, id string }{{"device", "japan"}, {"access", "home"}, {"relay", "relay"}} {
		o.role, o.id, o.dir = v.role, v.id, filepath.Join(root, v.role)
		p, e := issue(o, ca)
		if e != nil {
			return e
		}
		if v.role != "relay" {
			c.Pins[v.id] = []string{p}
		}
	}
	if e = c.validate(); e != nil {
		return e
	}
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		return e
	}
	if e = save(o.dir, "admin.token", []byte(hex.EncodeToString(b)+"\n")); e != nil {
		return e
	}
	return saveConfig(o.dir, c)
}
