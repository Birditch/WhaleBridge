package platform

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Only the directory the install script makes is taken away, and only once
// there is nothing in it.
func TestLeavingTheInstallDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LocalAppData", filepath.Join(home, "AppData", "Local"))
	ours := installDirs(home)
	fill := func(dir string) {
		t.Helper()
		if e := os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
	}

	fill(ours[0])
	note := filepath.Join(ours[0], "somebody-else")
	if e := os.WriteFile(note, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if gone, _ := LeaveInstallDir(home, ours[0]); len(gone) != 0 || !Exists(note) {
		t.Fatalf("里面还有别的文件，目录应当留着：%v", gone)
	}
	if e := os.Remove(note); e != nil {
		t.Fatal(e)
	}
	if gone, _ := LeaveInstallDir(home, ours[0]); !slices.Equal(gone, ours) || Exists(ours[0]) || !Exists(home) {
		t.Fatalf("安装时用的空目录应当删除：%v", gone)
	}

	// The directory above has something in it: only the inner one goes.
	if len(ours) > 1 {
		fill(ours[0])
		fill(filepath.Join(ours[1], "share"))
		if gone, _ := LeaveInstallDir(home, ours[0]); !slices.Equal(gone, ours[:1]) || !Exists(ours[1]) {
			t.Fatalf("上一级目录里还有东西，应当留着：%v", gone)
		}
	}

	// Somebody else's directory, empty as it may be.
	other := filepath.Join(home, "bin")
	fill(other)
	if gone, _ := LeaveInstallDir(home, other); len(gone) != 0 || !Exists(other) {
		t.Fatalf("不是安装脚本建的目录不应删除：%v", gone)
	}
	if gone, _ := LeaveInstallDir("", other); len(gone) != 0 {
		t.Fatalf("不知道主目录在哪里时什么都不应删除：%v", gone)
	}
}

func TestPathWithoutADirectory(t *testing.T) {
	const dir = `C:\Users\me\AppData\Local\Programs\WhaleBridge`
	expand := func(s string) string { return strings.ReplaceAll(s, "%LOCALAPPDATA%", `C:\Users\me\AppData\Local`) }
	for _, c := range []struct {
		list, rest string
		found      bool
	}{
		{`%USERPROFILE%\bin;` + dir, `%USERPROFILE%\bin`, true},
		{dir + `\;C:\tools`, `C:\tools`, true},
		{`C:\a;%LOCALAPPDATA%\programs\whalebridge;C:\b;`, `C:\a;C:\b;`, true},
		{dir, "", true},
		{`C:\a;` + dir + `2;C:\b`, `C:\a;` + dir + `2;C:\b`, false},
		{"", "", false},
	} {
		if rest, found := without(c.list, dir, expand); rest != c.rest || found != c.found {
			t.Errorf("%q 去掉之后是 %q（%v），应当是 %q（%v）", c.list, rest, found, c.rest, c.found)
		}
	}
}
