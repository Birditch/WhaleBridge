package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The hub hands out the client program itself, so a machine needs nothing but
// this one address to get started, and a slow or blocked route to the release
// page does not stand in the way.

//go:embed install.sh
var hubInstaller string

var (
	validDownload = regexp.MustCompile(`^(?:whalebridge-(?:darwin|linux|windows)-(?:amd64|arm64)(?:\.exe)?|SHA256SUMS|RELEASE\.json|RELEASE\.json\.sig)$`)
	validVersion  = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})$`)
)

// manifest describes one published version. Clients accept it only with a
// valid signature; the hub reads it to learn which version it offers.
type manifest struct {
	Version string                  `json:"version"`
	Files   map[string]manifestFile `json:"files"`
}

type manifestFile struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// shelf is the directory of downloads beside the configuration.
type shelf struct {
	dir     string
	mu      sync.Mutex
	checked time.Time
	stamp   time.Time
	version string
}

// offered is the version of the programs on the shelf, empty when there is no
// readable manifest.
func (s *shelf) offered() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.checked) < 5*time.Second {
		return s.version
	}
	s.checked = time.Now()
	file := filepath.Join(s.dir, "RELEASE.json")
	st, e := os.Stat(file)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		s.version, s.stamp = "", time.Time{}
		return ""
	}
	if st.ModTime().Equal(s.stamp) {
		return s.version
	}
	s.version, s.stamp = "", st.ModTime()
	var r manifest
	if b, e := os.ReadFile(file); e == nil && json.Unmarshal(b, &r) == nil && validVersion.MatchString(r.Version) {
		s.version = r.Version
	}
	return s.version
}

// download serves one file from the shelf. A request may name the version it
// wants; when the shelf holds another one, or nothing, the answer points at
// the project's release page, so the same address works on every hub.
func (h *hub) download(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg.Load()
	secure(w, cfg)
	c := &hubCall{h: h, w: w, r: r, cfg: cfg, from: cfg.caller(r)}
	name, want := r.PathValue("name"), r.URL.Query().Get("v")
	if !validDownload.MatchString(name) || want != "" && !validVersion.MatchString(want) {
		c.fail(refusal(404, "not_found", "没有这个文件。"))
		return
	}
	if !h.meter.allow("dl/"+c.from, 120, time.Minute) {
		c.fail(refusal(429, "rate_limited", "请求过于频繁，请稍后再试。"))
		return
	}
	if want == "" || want == h.shelf.offered() {
		if f, e := os.Open(filepath.Join(h.shelf.dir, name)); e == nil {
			defer f.Close()
			if st, e := f.Stat(); e == nil && st.Mode().IsRegular() {
				// A large file to a slow reader outlives the limit set for API answers.
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute)) // without it the shorter limit applies
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeContent(w, r, "", st.ModTime(), f)
				return
			}
		}
	}
	if repo := strings.TrimRight(cfg.Repo, "/"); strings.HasPrefix(repo, "https://") {
		at := "/releases/latest/download/"
		if want != "" {
			at = "/releases/download/v" + want + "/"
		}
		w.Header().Set("Location", repo+at+name)
		w.WriteHeader(http.StatusFound)
		return
	}
	c.fail(refusal(404, "not_found", "这个门户没有提供下载。"))
}

// installer is the shell script behind "curl … | sh".
func (h *hub) installer(w http.ResponseWriter, r *http.Request) {
	cfg := h.cfg.Load()
	secure(w, cfg)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Write([]byte(strings.ReplaceAll(hubInstaller, "{{HUB}}", cfg.origin)))
}
