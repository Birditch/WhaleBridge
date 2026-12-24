package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"whalebridge/internal/tunnel"
)

// --- the enrolment authority ----------------------------------------------------

// openHubCA loads the authority that signs the certificates of enrolled
// machines, creating it on first use. The relay accepts it for client
// certificates only, and it is marked for that single purpose, so it cannot
// vouch for a relay even if it were added to a peer's trust store. Holding it
// is not enough to get in either: every certificate is also matched against
// the fingerprint registered at enrolment.
func openHubCA(dir string) (*tunnel.Authority, []byte, error) {
	bad := errors.New("门户登记 CA 不可用，请检查数据目录里的 hub-ca.crt 和 hub-ca.key")
	crt, key := filepath.Join(dir, "hub-ca.crt"), filepath.Join(dir, "hub-ca.key")
	cb, ce := os.ReadFile(crt)
	kb, ke := os.ReadFile(key)
	if errors.Is(ce, os.ErrNotExist) && errors.Is(ke, os.ErrNotExist) {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return nil, nil, bad
		}
		serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if e != nil {
			return nil, nil, bad
		}
		now := time.Now()
		t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "WhaleBridge Hub CA"},
			NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(10, 0, 0), BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
			KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		der, e := x509.CreateCertificate(rand.Reader, t, t, pub, priv)
		if e != nil {
			return nil, nil, bad
		}
		pk, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			return nil, nil, bad
		}
		if os.MkdirAll(dir, 0700) != nil || tunnel.Save(dir, "hub-ca.key", tunnel.Encode("PRIVATE KEY", pk)) != nil || tunnel.Save(dir, "hub-ca.crt", tunnel.Encode("CERTIFICATE", der)) != nil {
			return nil, nil, bad
		}
		cb, kb = tunnel.Encode("CERTIFICATE", der), tunnel.Encode("PRIVATE KEY", pk)
	} else if ce != nil || ke != nil {
		return nil, nil, bad
	}
	c, _ := pem.Decode(cb)
	k, _ := pem.Decode(kb)
	if c == nil || k == nil {
		return nil, nil, bad
	}
	cert, e := x509.ParseCertificate(c.Bytes)
	if e != nil || !cert.IsCA || time.Now().After(cert.NotAfter) {
		return nil, nil, bad
	}
	parsed, e := x509.ParsePKCS8PrivateKey(k.Bytes)
	priv, ok := parsed.(ed25519.PrivateKey)
	if e != nil || !ok || !priv.Public().(ed25519.PublicKey).Equal(cert.PublicKey) {
		return nil, nil, bad
	}
	return &tunnel.Authority{Cert: cert, Key: priv}, tunnel.Encode("CERTIFICATE", cert.Raw), nil
}

// requested reads the key a machine asks a certificate for. Nothing but the
// key is taken from the request.
func requested(request string) (ed25519.PublicKey, error) {
	bad := errors.New("csr 需要是本机生成的 Ed25519 证书签名请求（PEM）")
	block, _ := pem.Decode([]byte(request))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, bad
	}
	csr, e := x509.ParseCertificateRequest(block.Bytes)
	if e != nil || csr.CheckSignature() != nil {
		return nil, bad
	}
	pub, ok := csr.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, bad
	}
	return pub, nil
}

// certify signs a machine's own public key as the given identity. The
// fingerprint it returns is the pin of that key.
func (h *hub) certify(pub ed25519.PublicKey, identity string) (certificate []byte, fingerprint string, expires time.Time, err error) {
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return nil, "", expires, e
	}
	now := time.Now()
	expires = now.AddDate(1, 0, 0)
	if expires.After(h.ca.Cert.NotAfter) {
		expires = h.ca.Cert.NotAfter
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: identity}, NotBefore: now.Add(-5 * time.Minute), NotAfter: expires,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, t, h.ca.Cert, pub, h.ca.Key)
	if e != nil {
		return nil, "", expires, e
	}
	cert, e := x509.ParseCertificate(der)
	if e != nil {
		return nil, "", expires, e
	}
	return tunnel.Encode("CERTIFICATE", der), tunnel.KeyPin(cert), cert.NotAfter.UTC(), nil
}
