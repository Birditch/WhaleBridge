// Package webui is the pages of the hub: what the Next.js application in web/
// was built to, carried inside the program. The hub runs where there is no
// Node.js, so the pages are plain files, and serving them is all this package
// does. It knows nothing of accounts, devices or the API the pages call.
//
// The files come from `npm run build` in web/, which puts them in dist/. They
// are not in git. A program compiled without them still does everything else;
// Built reports which of the two this one is.
//
// Every document is sent with a content security policy that allows scripts
// from this origin and, beside those, exactly the inline scripts the document
// was built with, each by its hash. Nothing else inline runs, and nothing is
// loaded from another host.
package webui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Asset is one file of the pages, ready to be sent.
type Asset struct {
	Body []byte
	// Packed is Body compressed with gzip, when that is worth sending instead.
	Packed []byte
	Type   string
	// Policy is the content security policy of a document. Other files have none.
	Policy string
	// Tag changes whenever Body does.
	Tag string
	// Fixed says that the address of this file changes whenever its content
	// does, so a browser may keep it for good.
	Fixed bool
}

// Site is the pages by the address each is asked for.
type Site struct {
	assets  map[string]*Asset
	missing *Asset
}

// Embedded is the site that was compiled into this program.
func Embedded() (*Site, error) {
	files, e := fs.Sub(dist, "dist")
	if e != nil {
		return nil, e
	}
	return Open(files)
}

var types = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".txt":   "text/plain; charset=utf-8", // what Next.js asks for when it moves between pages
	".json":  "application/json",
	".map":   "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
}

// Open reads an exported site. Every file is served at its own path; a page
// is served at its path without ".html", and index.html at "/". 404.html is
// what Missing returns and has no address of its own.
func Open(files fs.FS) (*Site, error) {
	s := &Site{assets: map[string]*Asset{}}
	e := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		if name == ".keep" || name == "_not-found.html" { // the second is 404.html once more
			return nil
		}
		body, e := fs.ReadFile(files, name)
		if e != nil {
			return e
		}
		a := &Asset{Body: body, Type: types[path.Ext(name)], Fixed: strings.HasPrefix(name, "_next/static/chunks/") || strings.HasPrefix(name, "_next/static/media/")}
		if a.Type == "" {
			a.Type = "application/octet-stream"
		}
		sum := sha256.Sum256(body)
		a.Tag = `"` + hex.EncodeToString(sum[:12]) + `"`
		if !strings.HasPrefix(a.Type, "image/png") && !strings.HasPrefix(a.Type, "font/") && len(body) >= 512 {
			if packed := pack(body); len(packed) < len(body)*9/10 {
				a.Packed = packed
			}
		}
		at := "/" + name
		if page, ok := strings.CutSuffix(name, ".html"); ok {
			if a.Policy, e = policy(body); e != nil {
				return fmt.Errorf("%s: %w", name, e)
			}
			switch page {
			case "404":
				s.missing = a
				return nil
			case "index":
				at = "/"
			default:
				at = "/" + strings.TrimSuffix(page, "/index")
			}
		}
		s.assets[at] = a
		return nil
	})
	if e != nil {
		return nil, e
	}
	if s.Built() && s.missing == nil {
		return nil, errors.New("the exported pages have no 404.html")
	}
	return s, nil
}

func pack(body []byte) []byte {
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestCompression) // the level is a constant gzip knows
	_, _ = w.Write(body)                                  // a buffer takes whatever it is given
	_ = w.Close()
	return b.Bytes()
}

var (
	scriptTag = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	scriptSrc = regexp.MustCompile(`(?i)\ssrc\s*=`)
	opening   = regexp.MustCompile(`(?i)<script\b`)
)

// policy is the content security policy of one document: scripts of this
// origin, and the inline scripts it has, by their hashes.
//
// A document whose scripts cannot be told apart for certain is refused: a
// policy that leaves one out breaks the page, and that must show when the
// program is built, not in somebody's browser.
func policy(document []byte) (string, error) {
	found := scriptTag.FindAllSubmatch(document, -1)
	if len(found) != len(opening.FindAll(document, -1)) {
		return "", errors.New("a <script> in this document is not closed")
	}
	allowed := []string{"script-src 'self'"}
	seen := map[string]bool{}
	for _, m := range found {
		if scriptSrc.Match(m[1]) {
			continue
		}
		sum := sha256.Sum256(m[2])
		hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !seen[hash] {
			seen[hash] = true
			allowed = append(allowed, hash)
		}
	}
	return strings.Join([]string{
		"default-src 'none'",
		strings.Join(allowed, " "),
		"style-src 'self'",
		"img-src 'self' data: https://avatars.githubusercontent.com",
		"connect-src 'self'",
		"font-src 'self'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
		"form-action 'self'",
	}, "; "), nil
}

// Built reports whether the pages were there when the program was compiled.
func (s *Site) Built() bool { return s.assets["/"] != nil }

// Find returns what is served at an address, or nil.
func (s *Site) Find(address string) *Asset { return s.assets[address] }

// Missing is the page for an address that leads nowhere. It is nil when the
// pages were not built.
func (s *Site) Missing() *Asset { return s.missing }

// Pages are the addresses that are documents, in order.
func (s *Site) Pages() []string {
	var list []string
	for at, a := range s.assets {
		if a.Policy != "" {
			list = append(list, at)
		}
	}
	slices.Sort(list)
	return list
}

// ServePrivate sends the file with Cache-Control: no-store and skips 304 ETag
// revalidation so privileged pages and assets are never cached.
func (a *Asset) ServePrivate(w http.ResponseWriter, r *http.Request, status int) {
	head := w.Header()
	head.Set("Content-Type", a.Type)
	head.Set("Vary", "Accept-Encoding")
	head.Set("Cache-Control", "no-store")
	if a.Policy != "" {
		head.Set("Content-Security-Policy", a.Policy)
	}
	body := a.Body
	if a.Packed != nil && accepts(r.Header.Get("Accept-Encoding")) {
		body = a.Packed
		head.Set("Content-Encoding", "gzip")
	}
	head.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// Serve sends the file with the status given. Whatever headers apply to
// every answer of the server are set before; this sets the ones that depend
// on the file.
func (a *Asset) Serve(w http.ResponseWriter, r *http.Request, status int) {
	head := w.Header()
	head.Set("Content-Type", a.Type)
	head.Set("ETag", a.Tag)
	head.Set("Vary", "Accept-Encoding")
	if a.Policy != "" {
		head.Set("Content-Security-Policy", a.Policy)
	}
	switch {
	case status != http.StatusOK:
		head.Set("Cache-Control", "no-store")
	case a.Fixed:
		head.Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		// Kept, and asked about every time: a new version of the program is
		// seen at the next load, and an unchanged file is not sent again.
		head.Set("Cache-Control", "no-cache")
	}
	if status == http.StatusOK && matches(r.Header.Get("If-None-Match"), a.Tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := a.Body
	if a.Packed != nil && accepts(r.Header.Get("Accept-Encoding")) {
		body = a.Packed
		head.Set("Content-Encoding", "gzip")
	}
	head.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body) // the reader went away: there is nobody to tell
	}
}

func matches(header, tag string) bool {
	for t := range strings.SplitSeq(header, ",") {
		if t = strings.TrimSpace(t); t == tag || t == "W/"+tag || t == "*" {
			return true
		}
	}
	return false
}

// accepts reports whether a browser takes gzip. One that names it with a
// weight of zero does not.
func accepts(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if name = strings.TrimSpace(name); name != "gzip" && name != "*" {
			continue
		}
		q := strings.TrimSpace(params)
		if v, ok := strings.CutPrefix(q, "q="); ok {
			if f, e := strconv.ParseFloat(strings.TrimSpace(v), 64); e == nil && f == 0 {
				return false
			}
		}
		return true
	}
	return false
}
