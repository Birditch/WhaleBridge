//go:build ignore

// sign-release writes the signed manifest that lets installed programs update
// themselves: RELEASE.json, which lists the version and the digest of every
// program file, and RELEASE.json.sig, its Ed25519 signature. When the directory
// holds SHA256SUMS, that is signed as well, into SHA256SUMS.sig, in the format
// of OpenSSH, so that anyone can check a download with the tools they have:
//
//	ssh-keygen -Y verify -f packaging/allowed_signers -I whalebridge-release \
//	    -n whalebridge-release -s SHA256SUMS.sig < SHA256SUMS
//
//	go run scripts/sign-release.go -new release.key
//	go run scripts/sign-release.go -key release.key -dir dist -version 0.3.0
//	go run scripts/sign-release.go -unsigned -dir dist -version 0.3.0
//
// The private key stays with the maintainer. Only its public half, which -new
// prints, goes into internal/agent/update.go. -unsigned writes the manifest alone, for a build
// that is signed elsewhere: the signature is plain Ed25519 over the file's
// bytes, which openssl pkeyutl -sign -rawin produces as well, and SHA256SUMS.sig
// is what ssh-keygen -Y sign -n whalebridge-release writes with the same key.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

type file struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// sshsig is an OpenSSH signature of data for one purpose, the namespace, as
// described in PROTOCOL.sshsig of the OpenSSH sources.
func sshsig(key ed25519.PrivateKey, namespace string, data []byte) []byte {
	str := func(b, s []byte) []byte {
		return append(binary.BigEndian.AppendUint32(b, uint32(len(s))), s...)
	}
	const kind, magic, hash = "ssh-ed25519", "SSHSIG", "sha512"
	sum := sha512.Sum512(data)
	about := str(str(str(nil, []byte(namespace)), nil), []byte(hash))
	sig := ed25519.Sign(key, str(append([]byte(magic), about...), sum[:]))
	blob := binary.BigEndian.AppendUint32([]byte(magic), 1)
	blob = str(blob, str(str(nil, []byte(kind)), key.Public().(ed25519.PublicKey)))
	blob = append(blob, about...)
	blob = str(blob, str(str(nil, []byte(kind)), sig))
	text := base64.StdEncoding.EncodeToString(blob)
	out := "-----BEGIN SSH SIGNATURE-----\n"
	for len(text) > 70 {
		out, text = out+text[:70]+"\n", text[70:]
	}
	return []byte(out + text + "\n-----END SSH SIGNATURE-----\n")
}

func main() {
	fresh := flag.String("new", "", "create a signing key in this file and print its public half")
	keyFile := flag.String("key", "", "the signing key")
	dir := flag.String("dir", "dist", "the directory holding the program files")
	version := flag.String("version", "", "the version being released, as in 0.3.0")
	unsigned := flag.Bool("unsigned", false, "write RELEASE.json only, to be signed elsewhere")
	flag.Parse()
	if *fresh != "" {
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			fail("%v", e)
		}
		der, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			fail("%v", e)
		}
		f, e := os.OpenFile(*fresh, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			fail("cannot create %s: %v", *fresh, e)
		}
		if e = pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); e != nil || f.Close() != nil {
			fail("cannot write %s", *fresh)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}
	if !regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(-rc\.[1-9][0-9]{0,3})?$`).MatchString(*version) {
		fail("-version must look like 0.3.0 or 0.3.0-rc.1")
	}
	var key ed25519.PrivateKey
	if !*unsigned {
		raw, e := os.ReadFile(*keyFile)
		if e != nil {
			fail("cannot read the key: %v", e)
		}
		block, _ := pem.Decode(raw)
		if block == nil {
			fail("%s is not a PEM private key", *keyFile)
		}
		parsed, e := x509.ParsePKCS8PrivateKey(block.Bytes)
		var ok bool
		if key, ok = parsed.(ed25519.PrivateKey); e != nil || !ok {
			fail("%s is not an Ed25519 private key", *keyFile)
		}
	}
	// Only the programs: a release directory holds archives named alike.
	program := regexp.MustCompile(`^whalebridge-(darwin|linux|windows)-(amd64|arm64)(\.exe)?$`)
	entries, e := os.ReadDir(*dir)
	if e != nil {
		fail("cannot read %s: %v", *dir, e)
	}
	files := map[string]file{}
	for _, entry := range entries {
		if !program.MatchString(entry.Name()) {
			continue
		}
		data, e := os.ReadFile(filepath.Join(*dir, entry.Name()))
		if e != nil {
			fail("%v", e)
		}
		sum := sha256.Sum256(data)
		files[entry.Name()] = file{hex.EncodeToString(sum[:]), int64(len(data))}
	}
	if len(files) == 0 {
		fail("no whalebridge-<os>-<arch> programs in %s", *dir)
	}
	text, e := json.MarshalIndent(map[string]any{"version": *version, "files": files}, "", "  ")
	if e != nil {
		fail("%v", e)
	}
	text = append(text, '\n')
	if os.WriteFile(filepath.Join(*dir, "RELEASE.json"), text, 0644) != nil {
		fail("cannot write the manifest into %s", *dir)
	}
	if *unsigned {
		fmt.Printf("listed %d files for %s, not signed\n", len(files), *version)
		return
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, text)) + "\n"
	if os.WriteFile(filepath.Join(*dir, "RELEASE.json.sig"), []byte(sig), 0644) != nil {
		fail("cannot write the signature into %s", *dir)
	}
	sums, e := os.ReadFile(filepath.Join(*dir, "SHA256SUMS"))
	switch {
	case os.IsNotExist(e):
		fmt.Println("no SHA256SUMS here, so no SHA256SUMS.sig")
	case e != nil:
		fail("%v", e)
	case os.WriteFile(filepath.Join(*dir, "SHA256SUMS.sig"), sshsig(key, "whalebridge-release", sums), 0644) != nil:
		fail("cannot write the signature of SHA256SUMS into %s", *dir)
	}
	fmt.Printf("signed %d files for %s with key %s\n", len(files), *version, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
}
