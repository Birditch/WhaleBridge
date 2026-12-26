package integration

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"whalebridge/internal/version"
)

// act is one thing a stand-in for another program can do. It does the first
// that is meant for the way it was started, and nothing when none is.
type act struct {
	Args   []string // the arguments it has to be started with, from the first on
	Home   string   // the WHALE_HOME it has to be started with, where this is set
	Record string   // a file the arguments are added to, one on a line, each time it is started
	Say    string   // what it prints
	Code   int      // the status it ends with
	Dies   bool     // it is ended by force, in place of ending itself
}

// standIn is the contents of a program file that does what the acts say: a
// shell script, and on Windows a small program with the acts written behind
// its last byte. A file with these contents is started like any other program
// on the computer the tests run on, under a name as named gives it.
func standIn(acts ...act) string {
	if runtime.GOOS == "windows" {
		list, _ := json.Marshal(acts)
		return standInProgram + string(list) + string(binary.BigEndian.AppendUint64(nil, uint64(len(list)))) + "whalebridge-standin"
	}
	quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	var s strings.Builder
	s.WriteString("#!/bin/sh\n")
	for _, a := range acts {
		when := []string{":"}
		for i, want := range a.Args {
			when = append(when, fmt.Sprintf("[ \"$%d\" = %s ]", i+1, quoted(want)))
		}
		if a.Home != "" {
			when = append(when, `[ "$WHALE_HOME" = `+quoted(a.Home)+" ]")
		}
		fmt.Fprintf(&s, "if %s; then\n", strings.Join(when, " && "))
		if a.Record != "" {
			fmt.Fprintf(&s, "  printf '%%s\\n' \"$@\" >> %s\n", quoted(a.Record))
		}
		fmt.Fprintf(&s, "  printf '%%s' %s\n", quoted(a.Say))
		if a.Dies {
			s.WriteString("  kill -9 $$\n")
		}
		fmt.Fprintf(&s, "  exit %d\nfi\n", a.Code)
	}
	return s.String()
}

// standInProgram is the program standIn writes its acts behind. TestMain has
// it built where it is needed.
var standInProgram string

func buildStandIn() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	dir, e := os.MkdirTemp("", "whale-standin-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	exe := filepath.Join(dir, "standin.exe")
	if out, e := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, "./testdata/standin").CombinedOutput(); e != nil {
		return fmt.Errorf("%w\n%s", e, out)
	}
	raw, e := os.ReadFile(exe)
	standInProgram = string(raw)
	return e
}

// saying is a stand-in for whale that knows one thing, its version.
func saying(v string) string { return standIn(act{Say: "WhaleBridge " + v + " (test) x y z\n"}) }

// ordinary is the program every desk begins with.
func ordinary() string { return saying(version.Current) }

// named is what the file of a program is called on this system.
func named(program string) string {
	if runtime.GOOS == "windows" {
		return program + ".exe"
	}
	return program
}

// sameMode compares the permissions of a file with those it should have. On
// Windows a file has one of them, whether it may be written: who may open it
// is a matter of access lists there, see secret.
func sameMode(got, want fs.FileMode) bool {
	if runtime.GOOS == "windows" {
		got, want = got&0200, want&0200
	}
	return got.Perm() == want.Perm()
}

// The stand-in does what it is told to, whichever kind it is on this system.
// Everything the tests of updating and pairing conclude rests on that.
func TestStandIn(t *testing.T) {
	dir := t.TempDir()
	file, seen := filepath.Join(dir, named("it's a program")), filepath.Join(dir, "seen")
	must(t, os.WriteFile(file, []byte(standIn(
		act{Args: []string{"record"}, Record: seen},
		act{Args: []string{"fail", "now"}, Say: "it's\n\x1b[31mred\n", Code: 7},
		act{Args: []string{"home"}, Home: dir, Say: "at home"},
		act{Args: []string{"home"}, Say: "elsewhere"},
		act{Args: []string{"die"}, Say: "last words", Dies: true},
		act{Say: "anything else"},
	)), 0755))
	t.Setenv("WHALE_HOME", "")
	run := func(args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command(file, args...)
		out, e := cmd.Output()
		if cmd.ProcessState == nil {
			t.Fatalf("替身程序没有运行：%v", e)
		}
		return string(out), cmd.ProcessState.ExitCode()
	}
	if out, code := run("record", "a b", "", "$HOME"); out != "" || code != 0 || content(seen) != "record\na b\n\n$HOME\n" {
		t.Fatalf("参数应当原样记下：%q %d %q", out, code, content(seen))
	}
	if run("record", "again"); content(seen) != "record\na b\n\n$HOME\nrecord\nagain\n" {
		t.Fatalf("每次启动都应当记下，后一次不盖掉前一次：%q", content(seen))
	}
	if out, code := run("fail", "now"); out != "it's\n\x1b[31mred\n" || code != 7 {
		t.Fatalf("应当照样说话并以 7 结束：%q %d", out, code)
	}
	if out, _ := run("fail"); out != "anything else" {
		t.Fatalf("参数不全的不算：%q", out)
	}
	if out, _ := run("home"); out != "elsewhere" {
		t.Fatalf("WHALE_HOME 不是那一个：%q", out)
	}
	t.Setenv("WHALE_HOME", dir)
	if out, _ := run("home"); out != "at home" {
		t.Fatalf("WHALE_HOME 就是那一个：%q", out)
	}
	if out, code := run("die"); out != "last words" || code == 0 {
		t.Fatalf("应当被强行结束：%q %d", out, code)
	}
	must(t, os.WriteFile(file, []byte(standIn()), 0755))
	if out, code := run("x"); out != "" || code != 0 {
		t.Fatalf("没有要做的事时什么都不做：%q %d", out, code)
	}
}
