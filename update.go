package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A new version is taken only when its manifest carries a signature from one
// of the keys below. The hub, the release page and everything in between are
// places the files pass through, not places that are trusted: a manifest
// nobody signed, an older version, or a file whose digest differs is left
// alone.

// releaseKeys are the Ed25519 public keys that may sign a release manifest.
// A second key is listed for a while when the first is being replaced.
var releaseKeys = []string{"W0pNnr7t/dPO/ZMRtpBn9revPPmwTM17Zl053u7vzjU="}

// newer reports whether version a is later than b.
func newer(a, b string) bool {
	if !validVersion.MatchString(a) || !validVersion.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func assetName() string {
	name := "whalebridge-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// fetch downloads one of the hub's files into w, following the hub's pointer
// to the release page when it has no copy of its own.
func (p *portal) fetch(ctx context.Context, path string, limit int64, w io.Writer) error {
	client := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 6 || strings.HasPrefix(p.base, "https://") && req.URL.Scheme != "https" {
			return errors.New("下载被引到了不安全的地址")
		}
		return nil
	}}
	defer client.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, "GET", p.base+path, nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "whale/"+version)
	res, e := client.Do(req)
	if e != nil {
		return errors.New("下载没有成功，请检查网络")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("下载 %s 时服务器返回 HTTP %d", filepath.Base(path), res.StatusCode)
	}
	n, e := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if e != nil {
		return errors.New("下载中断，请重试")
	}
	if n > limit {
		return errors.New("下载的文件比声明的大")
	}
	return nil
}

type buffer struct{ b []byte }

func (b *buffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }

// latest reads the manifest of the newest published version and checks who
// signed it.
func latest(ctx context.Context, p *portal) (*manifest, error) {
	var text, sig buffer
	if e := p.fetch(ctx, "/dl/RELEASE.json", 1<<20, &text); e != nil {
		return nil, e
	}
	if e := p.fetch(ctx, "/dl/RELEASE.json.sig", 4096, &sig); e != nil {
		return nil, e
	}
	raw, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig.b)))
	signed := false
	for _, k := range releaseKeys {
		pub, ke := base64.StdEncoding.DecodeString(k)
		signed = signed || e == nil && ke == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, text.b, raw)
	}
	if !signed {
		return nil, errors.New("版本清单没有有效的签名，不予采用")
	}
	r := &manifest{}
	if json.Unmarshal(text.b, r) != nil || !validVersion.MatchString(r.Version) {
		return nil, errors.New("版本清单无法解析")
	}
	return r, nil
}

// upgrade replaces the program file with the version a signed manifest
// describes. The new program is checked against the manifest and run once
// before it takes the place of the old one, in a single step.
func upgrade(ctx context.Context, p *portal, r *manifest, exe string) error {
	f, ok := r.Files[assetName()]
	want, e := hex.DecodeString(f.SHA256)
	if !ok || e != nil || len(want) != sha256.Size || f.Size < 1 || f.Size > 256<<20 {
		return errors.New("这个版本没有适用于本机系统的程序")
	}
	tmp, e := os.CreateTemp(filepath.Dir(exe), ".whale-update-*")
	if e != nil {
		return errors.New("程序所在的目录不可写，无法自动更新：" + filepath.Dir(exe))
	}
	staged := tmp.Name()
	defer os.Remove(staged)
	sum := sha256.New()
	e = p.fetch(ctx, "/dl/"+assetName()+"?v="+r.Version, f.Size, io.MultiWriter(tmp, sum))
	size, _ := tmp.Seek(0, io.SeekCurrent)
	if ce := tmp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if size != f.Size || hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(f.SHA256) {
		return errors.New("下载的程序和签名清单不一致，已丢弃")
	}
	if e = os.Chmod(staged, 0755); e != nil {
		return e
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	out, e := exec.CommandContext(check, staged, "version").Output()
	cancel()
	if e != nil || !strings.HasPrefix(string(out), "WhaleBridge "+r.Version+" ") {
		return errors.New("新版本的程序在这台电脑上不能运行，已丢弃")
	}
	if runtime.GOOS == "windows" {
		// A running program cannot be overwritten there, but it can be moved.
		os.Remove(exe + ".old")
		if e = os.Rename(exe, exe+".old"); e != nil {
			return errors.New("不能替换正在运行的程序")
		}
	}
	if e = os.Rename(staged, exe); e != nil {
		return errors.New("新版本没能就位：" + filepath.Dir(exe) + " 不可写")
	}
	return nil
}

func updateCommand(f *flag.FlagSet, args []string) error {
	auto := f.String("auto", "", "on 或 off：是否自动更新")
	only := f.Bool("check", false, "只检查，不安装")
	if e := parse(f, args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("多余参数，请查看 whale update -h")
	}
	dir, e := stateDir()
	if e != nil {
		return e
	}
	m, e := openMachine(dir)
	if e != nil && !errors.Is(e, errNotEnrolled) {
		return e
	}
	exe, brewed, e := program()
	if e != nil {
		return e
	}
	if *auto != "" {
		if *auto != "on" && *auto != "off" {
			return errors.New("auto 请填 on 或 off")
		}
		if m == nil {
			return errNotEnrolled
		}
		if m.note.Update = ""; *auto == "off" {
			m.note.Update = "off"
		}
		text, _ := json.MarshalIndent(m.note, "", "  ")
		if e = writeFile(filepath.Join(dir, "join.json"), append(text, '\n'), 0600); e != nil {
			return errors.New("设置没能保存到 " + dir)
		}
		switch {
		case *auto == "off":
			fmt.Println("已关闭自动更新。需要时运行 whale update。")
		case brewed:
			fmt.Println("这份程序由 Homebrew 管理，更新请用 brew upgrade whalebridge。")
		default:
			fmt.Println("已打开自动更新：有新版本时，后台服务在空闲时自动换用。")
		}
		return nil
	}
	var p *portal
	if m != nil {
		p = m.hub
	} else {
		address := os.Getenv("WHALE_HUB")
		if address == "" {
			address = officialHub
		}
		if p, e = newPortal(address); e != nil {
			return e
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	r, e := latest(ctx, p)
	if e != nil {
		return e
	}
	switch {
	case !newer(r.Version, version):
		fmt.Printf("已是最新版本 %s。\n", version)
	case brewed:
		fmt.Printf("有新版本 %s。这份程序由 Homebrew 管理，请运行：brew upgrade whalebridge\n", r.Version)
	case *only:
		fmt.Printf("有新版本 %s（现在是 %s）。运行 whale update 安装。\n", r.Version, version)
	default:
		if e = upgrade(ctx, p, r, exe); e != nil {
			return e
		}
		fmt.Printf("已更新到 %s。后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。\n", r.Version)
	}
	return nil
}
