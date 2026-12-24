package integration

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/platform"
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
	dir := r.hub.Shelf.Dir
	must(r.t, os.MkdirAll(dir, 0755))
	for name, body := range files {
		must(r.t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0644))
	}
	r.hub.Shelf.Mu.Lock()
	r.hub.Shelf.Checked = time.Time{}
	r.hub.Shelf.Mu.Unlock()
}

func TestHubDownloads(t *testing.T) {
	r := hubStage(t, nil)
	const file = "whalebridge-darwin-arm64"

	// An empty shelf points at the release page.
	res, _ := r.fetch("/dl/" + file)
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hub.Repo+"/releases/latest/download/"+file {
		t.Fatalf("没有文件时应指向发布页：%d %q", res.StatusCode, to)
	}
	res, _ = r.fetch("/dl/" + file + "?v=1.2.3")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hub.Repo+"/releases/download/v1.2.3/"+file {
		t.Fatalf("指定版本时应指向那个版本：%d %q", res.StatusCode, to)
	}

	// Nothing but the listed names is ever looked up, whatever lies beside them.
	must(t, os.MkdirAll(r.hub.Shelf.Dir, 0755))
	must(t, os.WriteFile(filepath.Join(r.hub.Shelf.Dir, "notes.txt"), []byte("x"), 0644))
	for _, bad := range []string{"notes.txt", "hub.yaml", "..%2fhub.yaml", "%2e%2e%2fgithub.secret", "whalebridge-plan9-amd64", "SHA256SUMS.bak", "whalebridge-darwin-arm64%00", file + "?v=1.2", file + "?v=..%2f.."} {
		if res, _ := r.fetch("/dl/" + bad); res.StatusCode != 404 {
			t.Fatalf("%q 应为 404，得到 %d", bad, res.StatusCode)
		}
	}

	r.stock(map[string]string{file: "0123456789", "SHA256SUMS": "sums\n", "RELEASE.json": `{"version":"9.9.9","files":{}}`})
	// A directory with a listed name is not a file to serve.
	must(t, os.Mkdir(filepath.Join(r.hub.Shelf.Dir, "whalebridge-linux-arm64"), 0755))
	// What the shelf lacks comes from the release it holds, not from the newest.
	res, _ = r.fetch("/dl/whalebridge-linux-arm64")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hub.Repo+"/releases/download/v9.9.9/whalebridge-linux-arm64" {
		t.Fatalf("目录不应被当作文件，缺的文件应指向同一个版本：%d %q", res.StatusCode, to)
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
	// The signature of SHA256SUMS is handed out like the rest: from the shelf
	// when it is there, and from the release page when this hub has none.
	res, _ = r.fetch("/dl/SHA256SUMS.sig")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || to != hub.Repo+"/releases/download/v9.9.9/SHA256SUMS.sig" {
		t.Fatalf("没有签名文件时应指向发布页上的同一个版本：%d %q", res.StatusCode, to)
	}
	r.stock(map[string]string{"SHA256SUMS.sig": "-----BEGIN SSH SIGNATURE-----\n"})
	if res, body := r.fetch("/dl/SHA256SUMS.sig"); res.StatusCode != 200 || body != "-----BEGIN SSH SIGNATURE-----\n" {
		t.Fatalf("签名文件应原样提供：%d %q", res.StatusCode, body)
	}
	// Another version than the one on the shelf comes from the release page.
	res, _ = r.fetch("/dl/" + file + "?v=9.9.8")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || !strings.HasSuffix(to, "/releases/download/v9.9.8/"+file) {
		t.Fatalf("版本不符时应指向发布页：%d %q", res.StatusCode, to)
	}

	// A manifest put in the place of another is the one that counts, also when the
	// two are of one size and carry the same time of change: two written within a
	// few milliseconds do on Linux.
	manifest := filepath.Join(r.hub.Shelf.Dir, "RELEASE.json")
	was, e := os.Stat(manifest)
	must(t, e)
	r.stock(map[string]string{"RELEASE.json": `{"version":"9.9.8","files":{}}`})
	must(t, os.Chtimes(manifest, was.ModTime(), was.ModTime()))
	if res, body := r.fetch("/dl/" + file + "?v=9.9.8"); res.StatusCode != 200 || body != "0123456789" {
		t.Fatalf("换上的清单改动时间与原来相同，也应当按它来：%d %q", res.StatusCode, body)
	}
	res, _ = r.fetch("/dl/" + file + "?v=9.9.9")
	if to := res.Header.Get("Location"); res.StatusCode != 302 || !strings.HasSuffix(to, "/releases/download/v9.9.9/"+file) {
		t.Fatalf("清单换过之后，原来的版本应指向发布页：%d %q", res.StatusCode, to)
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
	program := "#!/bin/sh\necho WhaleBridge 9.9.9 test\nif [ $# -gt 1 ]; then echo \"args: $*\"; for a in \"$@\"; do printf '<%s>' \"$a\"; done; echo; fi\n"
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

	// What follows "up" belongs to whale up and reaches it as it was typed,
	// spaces and all. A hub the person names is not named a second time.
	then := func(args ...string) (string, error) {
		cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(os.Environ(), "WHALE_BIN="+bin, "HOME="+t.TempDir())
		raw, e := cmd.CombinedOutput()
		return string(raw), e
	}
	if out, e := then("up", "--name", "书房的 Mac mini", "--no-service", "", "a'b\"c $HOME *"); e != nil ||
		!strings.Contains(out, "<up><--hub><"+r.base+"><--name><书房的 Mac mini><--no-service><><a'b\"c $HOME *>\n") {
		t.Fatalf("up 后面的参数应当原样传给 whale：%v\n%s", e, out)
	}
	for _, own := range [][]string{{"--hub", "https://other.example"}, {"--hub=https://other.example"}, {"-hub", "https://other.example"}} {
		want := "<up><" + strings.Join(own, "><") + "><--json>\n"
		if out, e := then(append(append([]string{"up"}, own...), "--json")...); e != nil || !strings.Contains(out, want) || strings.Contains(out, r.base+">") {
			t.Fatalf("自己指定了门户就不应再加一个：%v\n%s", e, out)
		}
	}
	// Anything else in the place of "up" is refused before a byte is fetched.
	fresh := filepath.Join(t.TempDir(), "bin")
	cmd = exec.Command("sh", "-s", "--", "pair")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(os.Environ(), "WHALE_BIN="+fresh, "HOME="+t.TempDir())
	if raw, e := cmd.CombinedOutput(); e == nil || !strings.Contains(string(raw), "不认识的参数 pair") || platform.Exists(fresh) {
		t.Fatalf("不认识的参数应当直接报告：%v\n%s", e, raw)
	}

	// The script does its work in one function called on its last line. A
	// download that breaks off anywhere before that installs nothing.
	lines := strings.SplitAfter(script, "\n")
	if last := strings.TrimSpace(lines[len(lines)-2]); last != `main "$@"` || lines[len(lines)-1] != "" {
		t.Fatalf("脚本的最后一行应当是对 main 的调用：%q", last)
	}
	for cut := 1; cut < len(lines)-1; cut++ {
		if cut%7 != 0 && cut != len(lines)-2 {
			continue
		}
		cmd := exec.Command("sh", "-s", "--", "up")
		cmd.Stdin = strings.NewReader(strings.Join(lines[:cut], ""))
		cmd.Env = append(os.Environ(), "WHALE_BIN="+fresh, "HOME="+t.TempDir())
		if raw, _ := cmd.CombinedOutput(); platform.Exists(fresh) || strings.Contains(string(raw), "WhaleBridge") {
			t.Fatalf("只下载到前 %d 行的脚本不应做任何事：\n%s", cut, raw)
		}
	}
	// The same holds when the last line arrives without its end.
	cmd = exec.Command("sh", "-s", "--", "up")
	cmd.Stdin = strings.NewReader(strings.TrimSuffix(script, "main \"$@\"\n") + "mai")
	cmd.Env = append(os.Environ(), "WHALE_BIN="+fresh, "HOME="+t.TempDir())
	if raw, _ := cmd.CombinedOutput(); platform.Exists(fresh) {
		t.Fatalf("最后一行不完整的脚本不应做任何事：\n%s", raw)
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
	block := "\n" + agent.ProfileBegin + "\nexport PATH=\"$HOME/.local/bin:$PATH\"\n" + agent.ProfileEnd + "\n"
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n"+block || !strings.Contains(out, home+"/.local/bin/whale up") {
		t.Fatalf("PATH 应当只加一小段：%q\n%s", text, out)
	}
	install()
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n"+block {
		t.Fatalf("重复安装不应再加一段：%q", text)
	}
	if !agent.Unprofile(rc) {
		t.Fatal("卸载应当认得安装时加的那一段")
	}
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n" {
		t.Fatalf("去掉之后应当和原来一样：%q", text)
	}
	install("WHALE_NO_PATH=1")
	if text, _ := os.ReadFile(rc); string(text) != "alias ll='ls -l'\n" {
		t.Fatalf("要求不改配置时不应改动：%q", text)
	}

	// A shell that did not say which it is: nothing is guessed, and the script
	// does not stop over the missing variable. bash fills the variable in by
	// itself, so this takes a shell that does not.
	if dash, e := exec.LookPath("dash"); e == nil {
		lone := t.TempDir()
		cmd = exec.Command(dash, "-s")
		cmd.Stdin = strings.NewReader(script)
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "SHELL=") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "HOME="+lone, "PATH=/usr/bin:/bin", "WHALE_BIN=", "ZDOTDIR=")
		if raw, e := cmd.CombinedOutput(); e != nil || !strings.Contains(string(raw), "还不在 PATH 里") || !platform.Exists(filepath.Join(lone, ".local", "bin", "whale")) {
			t.Fatalf("没有 SHELL 变量时也应当装得上：%v\n%s", e, raw)
		}
		if got := leftovers(lone); len(got) != 1 || got[0] != ".local" {
			t.Fatalf("不知道是哪种 shell 时不应新建配置文件：%v", got)
		}
	}

	// bash. On a Mac its login shell reads the first of three files that
	// exists and no other, so the block goes into that one: a new
	// .bash_profile would put an existing .profile out of use. Elsewhere it
	// is .bashrc.
	bash := func(existing ...string) (string, []string) {
		home = t.TempDir()
		for _, name := range existing {
			must(t, os.WriteFile(filepath.Join(home, name), []byte("# mine\n"), 0644))
		}
		install("SHELL=/bin/bash")
		var holding []string
		for _, name := range leftovers(home) {
			if text, _ := os.ReadFile(filepath.Join(home, name)); strings.Contains(string(text), agent.ProfileBegin) {
				holding = append(holding, name)
			}
		}
		return home, holding
	}
	cases := map[string][]string{".bashrc": {}, ".bashrc ": {".profile"}}
	if runtime.GOOS == "darwin" {
		cases = map[string][]string{".bash_profile": {}, ".profile": {".profile", ".bashrc"}, ".bash_login": {".bash_login", ".profile"}, ".bash_profile ": {".bash_profile", ".bash_login", ".profile"}}
	}
	for want, existing := range cases {
		want = strings.TrimSpace(want)
		home, holding := bash(existing...)
		if len(holding) != 1 || holding[0] != want {
			t.Fatalf("已有 %v 时，PATH 应当写进 %s：%v", existing, want, holding)
		}
		for _, name := range leftovers(home) {
			if name != ".local" && name != want && !slices.Contains(existing, name) {
				t.Fatalf("已有 %v 时不应新建 %s", existing, name)
			}
		}
		// Uninstalling finds the block wherever the script put it.
		found := false
		for _, f := range agent.Profiles(home) {
			found = agent.Unprofile(f) || found
		}
		if text, _ := os.ReadFile(filepath.Join(home, want)); !found || strings.Contains(string(text), agent.ProfileBegin) {
			t.Fatalf("卸载应当从 %s 里去掉那一段：%q", want, text)
		}
	}
}
