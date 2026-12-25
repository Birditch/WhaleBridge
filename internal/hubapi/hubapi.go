// Package hubapi is what the device program and the hub have to agree on to
// understand each other: the form of the secrets one hands the other, the
// names a person may give things, what a device signs, and the note that
// describes a release. Both sides read these here, so that neither can drift
// from the other, and neither has to know the other's code: they meet over
// HTTP and nowhere else.
package hubapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The forms of what passes between them. A key is what a person makes in the
// console for a script; a poll secret and a ticket belong to one sign-in from
// the command line; a link is the secret part of an address.
var (
	ValidKey    = regexp.MustCompile(`^wbk_([0-9a-z]{8})_[A-Za-z0-9_-]{43}$`)
	ValidPoll   = regexp.MustCompile(`^wbd_[A-Za-z0-9_-]{43}$`)
	ValidTicket = regexp.MustCompile(`^wbt_[A-Za-z0-9_-]{43}$`)
	ValidLink   = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{26}$`)
)

// Token is n random bytes, written so that they pass through an address.
func Token(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// CleanName validates a name a person typed. It ends up in commands and in
// the text handed to an assistant, so control characters never get in.
func CleanName(s string, most int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > most || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		// Invisible characters and the ones that reorder text would let one
		// name pass for another on the page where a person decides. The two
		// joiners stay: several scripts and emoji are written with them.
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d' {
			return "", false
		}
	}
	return s, true
}

// MachineMessage is what an enrolled machine signs to prove a request is its
// own. Client and hub build it the same way.
func MachineMessage(origin, method, path, at, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte("whale-machine-v1\n" + origin + "\n" + method + "\n" + path + "\n" + at + "\n" + nonce + "\n" + hex.EncodeToString(sum[:]))
}

// Manifest describes one published version. Clients accept it only with a
// valid signature; the hub reads it to learn which version it offers.
type Manifest struct {
	Version string                  `json:"version"`
	Files   map[string]ManifestFile `json:"files"`
}

// ManifestFile is one file of a published version: what it must hash to and
// how long it is.
type ManifestFile struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
