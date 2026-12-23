package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fetch requests a path of the hub without following redirects.
func (r *hubRig) fetch(path string, header ...string) (*http.Response, string) {
	r.t.Helper()
	req, e := http.NewRequest("GET", r.base+path, nil)
	must(r.t, e)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, e := browser().Do(req)
	must(r.t, e)
	defer res.Body.Close()
	body, e := io.ReadAll(res.Body)
	must(r.t, e)
	return res, string(body)
}

// stock puts files on the hub's shelf and makes it look again.
func (r *hubRig) stock(files map[string]string) {
	r.t.Helper()
	dir := r.hub.shelf.dir
	must(r.t, os.MkdirAll(dir, 0755))
	for name, body := range files {
		must(r.t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0644))
	}
	r.hub.shelf.mu.Lock()
	r.hub.shelf.checked = time.Time{}
	r.hub.shelf.mu.Unlock()
}

func TestHubDownloads(t *testing.T) {
	r := hubStage(t, nil)
	const file = "whalebridge-darwin-arm64"

	// An empty shelf points at the release page.
	res, _ := r.fetch("/dl/" + file)
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hubRepo+"/releases/latest/download/"+file {
		t.Fatalf("没有文件时应指向发布页：%d %q", res.StatusCode, to)
	}
	res, _ = r.fetch("/dl/" + file + "?v=1.2.3")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hubRepo+"/releases/download/v1.2.3/"+file {
		t.Fatalf("指定版本时应指向那个版本：%d %q", res.StatusCode, to)
	}

	// Nothing but the listed names is ever looked up, whatever lies beside them.
	must(t, os.MkdirAll(r.hub.shelf.dir, 0755))
	must(t, os.WriteFile(filepath.Join(r.hub.shelf.dir, "notes.txt"), []byte("x"), 0644))
	for _, bad := range []string{"notes.txt", "hub.yaml", "..%2fhub.yaml", "%2e%2e%2fgithub.secret", "whalebridge-plan9-amd64", "SHA256SUMS.bak", "whalebridge-darwin-arm64%00", file + "?v=1.2", file + "?v=..%2f.."} {
		if res, _ := r.fetch("/dl/" + bad); res.StatusCode != 404 {
			t.Fatalf("%q 应为 404，得到 %d", bad, res.StatusCode)
		}
	}

	r.stock(map[string]string{file: "0123456789", "SHA256SUMS": "sums\n", "RELEASE.json": `{"version":"9.9.9","files":{}}`})
	// A directory with a listed name is not a file to serve.
	must(t, os.Mkdir(filepath.Join(r.hub.shelf.dir, "whalebridge-linux-arm64"), 0755))
	if res, _ := r.fetch("/dl/whalebridge-linux-arm64"); res.StatusCode != 302 {
		t.Fatalf("目录不应被当作文件：%d", res.StatusCode)
	}
	for _, path := range []string{"/dl/" + file, "/dl/" + file + "?v=9.9.9"} {
		if res, body := r.fetch(path); res.StatusCode != 200 || body != "0123456789" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s 应返回文件：%d %q", path, res.StatusCode, body)
		}
	}
	// An interrupted download can be resumed.
	if res, body := r.fetch("/dl/"+file, "Range", "bytes=4-"); res.StatusCode != 206 || body != "456789" {
		t.Fatalf("续传失败：%d %q", res.StatusCode, body)
	}
	// Another version than the one on the shelf comes from the release page.
	res, _ = r.fetch("/dl/" + file + "?v=9.9.8")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || !strings.HasSuffix(to, "/releases/download/v9.9.8/"+file) {
		t.Fatalf("版本不符时应指向发布页：%d %q", res.StatusCode, to)
	}

	res, script := r.fetch("/install.sh")
	if res.StatusCode != 200 || !strings.Contains(script, "hub='"+r.base+"'") || strings.Contains(script, "{{") {
		t.Fatalf("安装脚本没有填好门户地址：%d", res.StatusCode)
	}
}

// TestInstallScript runs the real script against the hub.
func TestInstallScript(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("安装脚本只用于 macOS 和 Linux")
	}
	for _, tool := range []string{"sh", "curl", "awk"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Skip("缺少 " + tool)
		}
	}
	r := hubStage(t, nil)
	file := "whalebridge-" + runtime.GOOS + "-" + runtime.GOARCH
	program := "#!/bin/sh\necho WhaleBridge 9.9.9 test\nif [ $# -gt 1 ]; then echo \"args: $*\"; fi\n"
	sums := func(body string) string {
		return fmt.Sprintf("%x  whalebridge-other\n%x  ./%s\n", sha256.Sum256([]byte("other")), sha256.Sum256([]byte(body)), file)
	}
	_, script := r.fetch("/install.sh")
	run := func(bin string) (string, error) {
		cmd := exec.Command("sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(os.Environ(), "WHALE_BIN="+bin, "HOME="+t.TempDir())
		out, e := cmd.CombinedOutput()
		return string(out), e
	}
	leftovers := func(bin string) []string {
		var names []string
		list, _ := os.ReadDir(bin)
		for _, f := range list {
			names = append(names, f.Name())
		}
		return names
	}

	// A file that does not match its checksum is never installed.
	r.stock(map[string]string{file: program, "SHA256SUMS": sums(program + "tampered")})
	bin := filepath.Join(t.TempDir(), "bin")
	if out, e := run(bin); e == nil || !strings.Contains(out, "校验不一致") || len(leftovers(bin)) != 0 {
		t.Fatalf("校验不一致时应失败且不留文件：%v %q %v", e, out, leftovers(bin))
	}

	r.stock(map[string]string{"SHA256SUMS": sums(program)})
	out, e := run(bin)
	if e != nil || !strings.Contains(out, "WhaleBridge 9.9.9 test") {
		t.Fatalf("安装失败：%v\n%s", e, out)
	}
	if got := leftovers(bin); len(got) != 1 || got[0] != "whale" {
		t.Fatalf("安装目录里应只有 whale：%v", got)
	}
	if st, e := os.Stat(filepath.Join(bin, "whale")); e != nil || st.Mode().Perm() != 0755 {
		t.Fatalf("whale 的权限不对：%v", e)
	}
	// Installing again replaces the program in place.
	if out, e := run(bin); e != nil || len(leftovers(bin)) != 1 {
		t.Fatalf("重复安装失败：%v\n%s", e, out)
	}
	if !strings.Contains(out, bin+"/whale up --hub "+r.base) {
		t.Fatalf("安装后应当给出下一步，并指向下载它的门户：\n%s", out)
	}

	// "sh -s -- up" goes straight on to signing in, and leaves no temporary
	// directory behind on the way.
	cmd := exec.Command("sh", "-s", "--", "up")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(os.Environ(), "WHALE_BIN="+bin, "HOME="+t.TempDir())
	if raw, e := cmd.CombinedOutput(); e != nil || !strings.Contains(string(raw), "args: up --hub "+r.base) || len(leftovers(bin)) != 1 {
		t.Fatalf("安装后应当接着运行 whale up：%v %v\n%s", e, leftovers(bin), raw)
	}

	// The default place is put on PATH with one marked block, once, and
	// uninstalling takes exactly that block out again.
	home := t.TempDir()
	rc := filepath.Join(home, ".zshrc")
	must(t, os.WriteFile(rc, []byte("alias ll='ls -l'\n"), 0644))
	install := func(extra ...string) string {
		cmd := exec.Command("sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(append(os.Environ(), "HOME="+home, "SHELL=/bin/zsh", "PATH=/usr/bin:/bin", "WHALE_BIN=", "ZDOTDIR="), extra...)
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("安装失败：%v\n%s", e, out)
		}
		return string(out)
	}
	out = install()
	block := "\n" + profileBegin + "\nexport PATH=\"$HOME/.local/bin:$PATH\"\n" + profileEnd + "\n"
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n"+block || !strings.Contains(out, home+"/.local/bin/whale up") {
		t.Fatalf("PATH 应当只加一小段：%q\n%s", text, out)
	}
	install()
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n"+block {
		t.Fatalf("重复安装不应再加一段：%q", text)
	}
	if !unprofile(rc) {
		t.Fatal("卸载应当认得安装时加的那一段")
	}
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n" {
		t.Fatalf("去掉之后应当和原来一样：%q", text)
	}
	install("WHALE_NO_PATH=1")
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n" {
		t.Fatalf("要求不改配置时不应改动：%q", text)
	}
}
