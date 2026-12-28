package integration

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// brewery is a pretend Homebrew with whale installed from it. Its brew writes
// down what it was told, and does to the formula what the test wants of it.
type brewery struct {
	t      *testing.T
	d      *desk
	prefix string
}

// tapped installs the current program from a pretend Homebrew on the desk d,
// the way it is on Apple silicon: the prefix has an "opt" of its own in front
// of the one that holds the link to the formula.
func tapped(t *testing.T, d *desk) *brewery {
	t.Helper()
	b := &brewery{t: t, d: d, prefix: filepath.Join(d.home, "opt", "homebrew")}
	must(t, os.MkdirAll(filepath.Join(b.prefix, "bin"), 0755))
	must(t, os.MkdirAll(filepath.Join(b.prefix, "opt"), 0755))
	b.install(version.Current)
	return b
}

// install puts version v of the program where Homebrew keeps it, as the only
// one there is, and the desk runs that one.
func (b *brewery) install(v string) {
	b.t.Helper()
	must(b.t, os.RemoveAll(filepath.Join(b.prefix, "Cellar")))
	keg := filepath.Join(b.prefix, "Cellar", "whalebridge", v)
	must(b.t, os.MkdirAll(filepath.Join(keg, "bin"), 0755))
	must(b.t, os.WriteFile(filepath.Join(keg, "bin", "whale"), []byte(saying(v)), 0755))
	_ = os.Remove(b.link())
	must(b.t, os.Symlink(keg, b.link()))
	b.d.exe = filepath.Join(keg, "bin", "whale")
}

func (b *brewery) link() string { return filepath.Join(b.prefix, "opt", "whalebridge") }

// brew makes the brew of this Homebrew one that ends "brew update" with the
// status looked, and "brew upgrade" with the status upgraded after replacing
// the formula by version gives, where that is not empty.
func (b *brewery) brew(looked int, gives string, upgraded int) {
	b.t.Helper()
	quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	var s strings.Builder
	s.WriteString("#!/bin/sh\n")
	s.WriteString("printf '%s\\n' \"$*\" >> " + quoted(b.told()) + "\n")
	s.WriteString("case $1 in\n")
	s.WriteString("update)\n  echo '==> Updated 1 tap (birditch/tap).'\n  exit " + strconv.Itoa(looked) + "\n  ;;\n")
	s.WriteString("upgrade)\n")
	if gives != "" {
		keg := filepath.Join(b.prefix, "Cellar", "whalebridge", gives)
		s.WriteString("  echo '==> Upgrading birditch/tap/whalebridge'\n")
		s.WriteString("  rm -rf " + quoted(filepath.Join(b.prefix, "Cellar", "whalebridge")) + "\n")
		s.WriteString("  mkdir -p " + quoted(filepath.Join(keg, "bin")) + "\n")
		s.WriteString("  cp " + quoted(b.stock(gives)) + " " + quoted(filepath.Join(keg, "bin", "whale")) + "\n")
		s.WriteString("  rm -f " + quoted(b.link()) + "\n")
		s.WriteString("  ln -s " + quoted(keg) + " " + quoted(b.link()) + "\n")
	} else {
		s.WriteString("  echo 'Warning: birditch/tap/whalebridge already installed'\n")
	}
	s.WriteString("  exit " + strconv.Itoa(upgraded) + "\n  ;;\n")
	s.WriteString("esac\n")
	must(b.t, os.WriteFile(filepath.Join(b.prefix, "bin", "brew"), []byte(s.String()), 0755))
	_ = os.Remove(b.told())
}

// stock is the program of version v as the pretend Homebrew downloads it.
func (b *brewery) stock(v string) string {
	b.t.Helper()
	at := filepath.Join(b.prefix, "stock-"+v)
	must(b.t, os.WriteFile(at, []byte(saying(v)), 0755))
	return at
}

func (b *brewery) told() string { return filepath.Join(b.prefix, "told") }

// A program Homebrew installed is updated by Homebrew, and "whale update" has
// it do that: it is told to look for new versions first and to upgrade this
// formula and no other. What came of it is read off the program that is
// there afterwards, whatever Homebrew said and however it ended.
func TestUpdateOfAHomebrewInstallation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上没有 Homebrew")
	}
	r := hubStage(t, nil)
	d, _, m := enrolDesk(t, r, "mini")
	newPress(t, r).publish("9.9.9", pretend("9.9.9", "ok", 0))
	was := platform.Root
	platform.Root = func() bool { return false }
	t.Cleanup(func() { platform.Root = was })
	b := tapped(t, d)
	asked := "update\nupgrade whalebridge\n"
	runs := func() string {
		raw, _ := os.ReadFile(filepath.Join(b.link(), "bin", "whale"))
		return string(raw)
	}

	// Looking is not updating: Homebrew is left alone, and the person is told
	// what will happen when they do update.
	b.brew(0, "9.9.9", 0)
	for _, args := range [][]string{{"update", "--check"}, {"status"}, {"update", "--auto", "on"}} {
		code, out, said := typed(t, args...)
		if code != 0 || said != "" || !strings.Contains(out, "运行 whale update 就会让 Homebrew 来更新") || content(b.told()) != "" || runs() != saying(version.Current) {
			t.Fatalf("%v 不应当动 Homebrew，只说明怎么更新：%d %q %q，brew 收到 %q", args, code, out, said, content(b.told()))
		}
		if args[0] == "update" && len(args) == 3 && !strings.Contains(out, "不会在后台自己更新") {
			t.Fatalf("打开自动更新时应当说明它在这里不起作用：%q", out)
		}
		if len(args) < 3 && !strings.Contains(out, "有新版本 9.9.9") {
			t.Fatalf("%v 应当说有新版本：%q", args, out)
		}
	}

	// Homebrew has the new version: it is asked to look, then to upgrade this
	// one formula, and what it says is passed on. The service, which was
	// started through the link Homebrew keeps to the formula, finds another
	// program behind it and takes that up once nobody is connected.
	ctx, start := context.Background(), time.Now()
	path, brewed, e := platform.Program()
	must(t, e)
	k := keeps(t, m, path, brewed)
	if !brewed || path != filepath.Join(b.link(), "bin", "whale") || k.Tick(ctx, start) {
		t.Fatalf("Homebrew 装的程序应当经由 opt 链接启动，没有变化时不重启：%s %v", path, brewed)
	}
	code, out, said := typed(t, "update")
	if code != 0 || said != "" || content(b.told()) != asked || runs() != saying("9.9.9") {
		t.Fatalf("应当让 Homebrew 更新到 9.9.9：%d %q %q，brew 收到 %q", code, out, said, content(b.told()))
	}
	for _, want := range []string{"有新版本 9.9.9（现在是 " + version.Current + "）", "交给它来更新", "运行 brew update\n", "运行 brew upgrade whalebridge\n", "==> Updated 1 tap", "==> Upgrading birditch/tap/whalebridge", "已由 Homebrew 更新到 9.9.9。后台服务会在没有人连接时自动换用新版本"} {
		if !strings.Contains(out, want) {
			t.Fatalf("更新时应当说 %q：%q", want, out)
		}
	}
	if strings.Contains(out, "还没有到 Homebrew") {
		t.Fatalf("已经是门户上最新的版本，不应当说还差一截：%q", out)
	}
	if k.Tick(ctx, start.Add(21*time.Second)) || k.Wanted.IsZero() {
		t.Fatal("Homebrew 换了程序之后，后台服务应当发现，并等到空闲再换用")
	}
	if !k.Tick(ctx, start.Add(62*time.Second)) {
		t.Fatal("空闲满一分钟后，后台服务应当重新启动来换用新版本")
	}

	// Looking for new versions ended badly, over some other tap for all this
	// program knows. The upgrade went through, and that is what counts.
	b.install(version.Current)
	b.brew(1, "9.9.9", 0)
	if code, out, said = typed(t, "update"); code != 0 || said != "" || content(b.told()) != asked || runs() != saying("9.9.9") || !strings.Contains(out, "已由 Homebrew 更新到 9.9.9") {
		t.Fatalf("brew update 没有成功而升级成了，应当算更新成功：%d %q %q", code, out, said)
	}

	// The release has not reached Homebrew yet. Homebrew ends well, having
	// nothing to do, and the command does not call that an update.
	b.install(version.Current)
	b.brew(0, "", 0)
	if code, out, said = typed(t, "update"); code != 1 || said != "" || content(b.told()) != asked || runs() != saying(version.Current) ||
		!strings.Contains(out, "Homebrew 那里还没有 9.9.9，它能给的最新版本就是现在的 "+version.Current) || !strings.Contains(out, "请稍后再运行 whale update") || strings.Contains(out, "已由 Homebrew 更新") {
		t.Fatalf("Homebrew 还没有新版本时应当照实说，并以失败结束：%d %q %q", code, out, said)
	}

	// Homebrew has a version between the two: that one is installed, and the
	// person is told that there is a newer one still to come.
	b.brew(0, "9.9.8", 0)
	if code, out, said = typed(t, "update"); code != 0 || said != "" || runs() != saying("9.9.8") ||
		!strings.Contains(out, "已由 Homebrew 更新到 9.9.8") || !strings.Contains(out, "门户上最新的是 9.9.9，它还没有到 Homebrew") {
		t.Fatalf("Homebrew 给的版本比门户上的旧时，应当说装上了哪个、还差哪个：%d %q %q", code, out, said)
	}

	// Homebrew could not upgrade: its own words say why, and nothing changed.
	b.install(version.Current)
	b.brew(0, "", 1)
	if code, out, said = typed(t, "update"); code != 1 || said != "" || runs() != saying(version.Current) ||
		!strings.Contains(out, "Homebrew 没有更新成") || !strings.Contains(out, "现在还是 "+version.Current) || strings.Contains(out, "已由 Homebrew 更新") {
		t.Fatalf("Homebrew 升级失败时应当说没有更新成：%d %q %q", code, out, said)
	}

	// Homebrew does not run for the administrator, and is not started to say so.
	b.brew(0, "9.9.9", 0)
	platform.Root = func() bool { return true }
	if code, out, said = typed(t, "update"); code != 1 || said != "" || content(b.told()) != "" || !strings.Contains(out, "请不加 sudo 再运行一次 whale update") {
		t.Fatalf("以管理员身份运行时不应当启动 Homebrew：%d %q %q", code, out, said)
	}
	platform.Root = func() bool { return false }

	// The brew of this prefix is gone. Another one on the PATH knows nothing
	// of this formula and is not asked: the person gets the commands to run.
	other := filepath.Join(d.home, "elsewhere")
	must(t, os.MkdirAll(other, 0755))
	must(t, os.Rename(filepath.Join(b.prefix, "bin", "brew"), filepath.Join(other, "brew")))
	t.Setenv("PATH", other+string(os.PathListSeparator)+os.Getenv("PATH"))
	if code, out, said = typed(t, "update"); code != 1 || said != "" || content(b.told()) != "" || runs() != saying(version.Current) ||
		!strings.Contains(out, "没有找到 brew 命令") || !strings.Contains(out, "brew update && brew upgrade whalebridge") {
		t.Fatalf("找不到这份 Homebrew 的 brew 时应当给出要运行的命令：%d %q %q", code, out, said)
	}
}

// Where the program is and what its formula is called decide which brew is
// run and what it is told to upgrade.
func TestBrewOfAnInstallation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上没有 Homebrew")
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	must(t, e)
	prefix := filepath.Join(root, "home", "linuxbrew", ".linuxbrew")
	must(t, os.MkdirAll(filepath.Join(prefix, "bin"), 0755))
	keg, opt := filepath.Join(prefix, "Cellar", "whale-next", "1.2.3", "bin", "whale"), filepath.Join(prefix, "opt", "whale-next", "bin", "whale")
	for _, exe := range []string{keg, opt} {
		if _, formula, _, ok := platform.Brew(exe); ok || formula != "whale-next" {
			t.Fatalf("目录里没有 brew 时不算找到，但公式的名字照样认得出：%q %v", formula, ok)
		}
	}
	must(t, os.Mkdir(filepath.Join(prefix, "bin", "brew"), 0755))
	if _, _, _, ok := platform.Brew(keg); ok {
		t.Fatal("叫 brew 的目录不是 brew 命令")
	}
	must(t, os.Remove(filepath.Join(prefix, "bin", "brew")))
	must(t, os.WriteFile(filepath.Join(prefix, "bin", "brew"), []byte("#!/bin/sh\n"), 0755))
	for _, exe := range []string{keg, opt} {
		if brew, formula, link, ok := platform.Brew(exe); !ok || brew != filepath.Join(prefix, "bin", "brew") || formula != "whale-next" || link != opt {
			t.Fatalf("%s 应当找到它自己那份 Homebrew：%q %q %q %v", exe, brew, formula, link, ok)
		}
	}
	for _, exe := range []string{"/usr/bin/whale", "/usr/local/bin/whale", "/home/someone/.local/bin/whale", "whale"} {
		if brew, formula, link, ok := platform.Brew(exe); ok || brew != "" || formula != "" || link != "" {
			t.Fatalf("%s 不是 Homebrew 装的：%q %q %q", exe, brew, formula, link)
		}
	}
}
