package integration

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
)

// A shell file that is a link stays one. What it points to is edited, in
// place of the link being replaced by a file, and nothing of the person's
// that lies beside it is used as scratch paper.
func TestProfileThatIsALink(t *testing.T) {
	home := t.TempDir()
	dotfiles := filepath.Join(home, "dotfiles")
	must(t, os.MkdirAll(dotfiles, 0755))
	must(t, os.Chmod(dotfiles, 0755))
	real, link := filepath.Join(dotfiles, "zshrc"), filepath.Join(home, ".zshrc")
	text := "alias ll='ls -l'\n\n" + agent.ProfileBegin + "\nexport PATH=\"$HOME/.local/bin:$PATH\"\n" + agent.ProfileEnd + "\nexport EDITOR=vi\n"
	const want = "alias ll='ls -l'\nexport EDITOR=vi\n"
	fill := func() {
		t.Helper()
		must(t, os.WriteFile(real, []byte(text), 0640))
		must(t, os.Chmod(real, 0640))
	}
	// Names an earlier version wrote its copy under. They may be the person's.
	must(t, os.WriteFile(link+".new", []byte("mine"), 0644))
	must(t, os.WriteFile(real+".new", []byte("mine too"), 0644))
	for _, target := range []string{real, filepath.Join("dotfiles", "zshrc")} {
		fill()
		os.Remove(link)
		must(t, os.Symlink(target, link))
		if !agent.Unprofile(link) {
			t.Fatalf("应当找到安装时加的那一段（链接指向 %s）", target)
		}
		if st, e := os.Lstat(link); e != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatal("符号链接不应被换成普通文件")
		}
		if to, _ := os.Readlink(link); to != target {
			t.Fatalf("链接不应改动：%s", to)
		}
		if st, _ := os.Stat(real); content(real) != want || !sameMode(st.Mode(), 0640) {
			t.Fatalf("链接指向的文件应当去掉那一段并保留权限：%q %v", content(real), st.Mode())
		}
		if content(link+".new") != "mine" || content(real+".new") != "mine too" {
			t.Fatal("旁边别人的文件不应被动到")
		}
		if got := names(t, home); !slices.Equal(got, []string{".zshrc", ".zshrc.new", "dotfiles"}) {
			t.Fatalf("主目录里不应多出文件：%v", got)
		}
		if got := names(t, dotfiles); !slices.Equal(got, []string{"zshrc", "zshrc.new"}) {
			t.Fatalf("链接指向的目录里不应多出文件：%v", got)
		}
	}
	// The directory takes no new file: the file itself is written. Permissions
	// do not make a directory such a one for root, nor for anybody on Windows.
	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		fill()
		must(t, os.Chmod(dotfiles, 0555))
		t.Cleanup(func() { os.Chmod(dotfiles, 0755) })
		if !agent.Unprofile(link) || content(real) != want {
			t.Fatalf("目录不可写时应当直接改写文件：%q", content(real))
		}
		if st, e := os.Lstat(link); e != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatal("符号链接不应被换成普通文件")
		}
		must(t, os.Chmod(dotfiles, 0755))
	}
	// A link that leads nowhere is left alone.
	must(t, os.Remove(real))
	if agent.Unprofile(link) {
		t.Fatal("指向不存在文件的链接没有可改的")
	}
	if _, e := os.Lstat(link); e != nil {
		t.Fatal("链接不应被删除")
	}
	// The files a login shell of bash reads on a Mac are looked into as well.
	for _, name := range []string{".zshrc", ".bash_profile", ".bash_login", ".profile", ".bashrc"} {
		if !slices.Contains(agent.Profiles(home), filepath.Join(home, name)) {
			t.Fatalf("卸载时应当查看 %s", name)
		}
	}
}

// A program that is started through a link is uninstalled with the link: no
// link is left pointing at nothing, and no link of somebody else's is taken.
func TestUninstallTakesTheLinksAlong(t *testing.T) {
	ctx := context.Background()
	d := sit(t, "mini")
	whale := named("whale")
	real := filepath.Join(d.home, "opt", "whale", whale)
	between := filepath.Join(d.home, ".local", "bin", whale)
	must(t, os.MkdirAll(filepath.Dir(real), 0755))
	must(t, os.MkdirAll(filepath.Dir(between), 0755))
	must(t, os.Rename(d.exe, real))
	// ~/bin/whale leads to ~/.local/bin/whale, which leads to the program.
	must(t, os.Symlink(real, between))
	must(t, os.Symlink(filepath.Join("..", ".local", "bin", whale), d.exe))
	// First on PATH is a link of the same name that is not this program's.
	other := filepath.Join(d.home, "tools", whale)
	must(t, os.MkdirAll(filepath.Dir(other), 0755))
	stranger := filepath.Join(d.home, "tools", named("another"))
	must(t, os.WriteFile(stranger, []byte(standIn()), 0755))
	must(t, os.Symlink(stranger, other))
	t.Setenv("PATH", filepath.Dir(other)+string(os.PathListSeparator)+os.Getenv("PATH"))
	exe, _, e := platform.Program()
	if e != nil || exe != real {
		t.Fatalf("程序的位置应当是链接指向的文件：%s %v", exe, e)
	}
	done, trouble, _ := agent.Purge(ctx, false)
	said := strings.Join(done, "\n")
	if len(trouble) != 0 || platform.Exists(real) || platform.Exists(between) || platform.Exists(d.exe) {
		t.Fatalf("程序和通向它的链接都应当删除：%v / %v", done, trouble)
	}
	if !strings.Contains(said, "已删除指向程序的链接 "+d.exe) || !strings.Contains(said, "已删除指向程序的链接 "+between) || !strings.Contains(said, "已删除程序 "+real) {
		t.Fatalf("删了什么应当说清楚：%v", done)
	}
	if !platform.Exists(other) {
		t.Fatal("不是通向本程序的链接不应删除")
	}

	// The process knows only the file itself, as on Linux: the link is found
	// under the name the shell would use.
	d = sit(t, "mini")
	real = filepath.Join(d.home, "opt", "whale", whale)
	must(t, os.MkdirAll(filepath.Dir(real), 0755))
	must(t, os.Rename(d.exe, real))
	must(t, os.Symlink(real, d.exe))
	named := d.exe
	d.exe = real
	t.Setenv("PATH", filepath.Dir(named)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if done, trouble, _ = agent.Purge(ctx, false); len(trouble) != 0 || platform.Exists(real) || platform.Exists(named) {
		t.Fatalf("按名字找得到的链接也应当删除：%v / %v", done, trouble)
	}
}

// Uninstalling takes the directory the install script made along once it is
// empty, and leaves it where somebody else keeps something in it.
func TestUninstallTakesTheEmptyInstallDirectoryAlong(t *testing.T) {
	for _, shared := range []bool{false, true} {
		d := sit(t, "mini")
		place := filepath.Join(d.home, ".local", "bin")
		if runtime.GOOS == "windows" {
			place = filepath.Join(d.home, "AppData", "Local", "Programs", "WhaleBridge")
		}
		must(t, os.MkdirAll(place, 0755))
		moved := filepath.Join(place, named("whale"))
		must(t, os.Rename(d.exe, moved))
		d.exe = moved
		note := filepath.Join(place, "somebody-else")
		if shared {
			must(t, os.WriteFile(note, []byte("x"), 0644))
		}
		done, trouble, _ := agent.Purge(context.Background(), false)
		said := strings.Contains(strings.Join(done, "\n"), "已删除安装时用的空目录 "+place)
		if len(trouble) != 0 || platform.Exists(moved) || platform.Exists(place) != shared || said == shared || platform.Exists(note) != shared {
			t.Fatalf("安装目录里还有别的（%v）：%v / %v", shared, done, trouble)
		}
	}
}
