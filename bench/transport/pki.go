package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"time"
)

const serverName = "transport.bench.internal"

// PKI is generated in memory for every driver process and handed to the child
// processes over stdin. Nothing is ever written to disk.
type PKI struct {
	CA         string `json:"ca"`
	ServerCert string `json:"server_cert"`
	ServerKey  string `json:"server_key"`
	ClientCert string `json:"client_cert"`
	ClientKey  string `json:"client_key"`
}

func newPKI() (*PKI, error) {
	pub, caKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "transport bench CA"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(0, 0, 2),
		BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, caKey)
	if err != nil {
		return nil, err
	}
	encode := func(kind string, b []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}))
	}
	// Same shape as the WhaleBridge identities: Ed25519 leaf, one level deep.
	leaf := func(serial int64, cn string, usage x509.ExtKeyUsage, names ...string) (string, string, error) {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return "", "", err
		}
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: cn},
			NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, BasicConstraintsValid: true,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}, DNSNames: names,
		}, ca, pub, caKey)
		if err != nil {
			return "", "", err
		}
		raw, err := x509.MarshalPKCS8PrivateKey(key)
		return encode("CERTIFICATE", der), encode("PRIVATE KEY", raw), err
	}
	p := &PKI{CA: encode("CERTIFICATE", caDER)}
	if p.ServerCert, p.ServerKey, err = leaf(2, "relay", x509.ExtKeyUsageServerAuth, serverName); err != nil {
		return nil, err
	}
	p.ClientCert, p.ClientKey, err = leaf(3, "access", x509.ExtKeyUsageClientAuth)
	return p, err
}

// configs mirrors the TLS settings of WhaleBridge: TLS 1.3 only, mutual
// authentication and dynamic record sizing disabled. QUIC adds an ALPN.
func (p *PKI) configs() (server, client *tls.Config, err error) {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(p.CA)) {
		return nil, nil, errors.New("bad CA")
	}
	sc, err := tls.X509KeyPair([]byte(p.ServerCert), []byte(p.ServerKey))
	if err != nil {
		return nil, nil, err
	}
	cc, err := tls.X509KeyPair([]byte(p.ClientCert), []byte(p.ClientKey))
	if err != nil {
		return nil, nil, err
	}
	alpn := []string{"wb-transport-bench"}
	server = &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{sc}, NextProtos: alpn,
		ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert, DynamicRecordSizingDisabled: true,
	}
	client = &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cc}, NextProtos: alpn,
		RootCAs: roots, ServerName: serverName, DynamicRecordSizingDisabled: true,
	}
	return server, client, nil
}
