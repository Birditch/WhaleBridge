package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// released runs a program of an earlier release the way a person would, in a
// home of its own, and returns what it printed and how it ended.
func released(t *testing.T, program, home string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "WHALE_HOME=" + filepath.Join(home, "state"), "NO_COLOR=1"}, env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	e := cmd.Run()
	if _, exited := e.(*exec.ExitError); e != nil && !exited {
		t.Fatalf("%s %v 没能运行：%v", program, args, e)
	}
	return out.String(), cmd.ProcessState.ExitCode()
}

// The programs of earlier releases, as they were published, go on pairing
// with Orca after the hub has moved: they asked at the old address when they
// signed in and still do, and hand Orca only an address under it. This is
// what a release of the hub must not break, and nothing built from today's
// source can show it.
//
// WHALE_RELEASED names a directory of such programs, each a file of its own
// that runs on this system, from releases up to 0.6.0: a later one goes by
// the hub's new address by itself, see TestPairWhileTheHubMoves. Without it
// the test has nothing to run.
func TestReleasedProgramsPairAfterTheHubMoved(t *testing.T) {
	dir := os.Getenv("WHALE_RELEASED")
	if dir == "" {
		t.Skip("WHALE_RELEASED 没有设置：没有发布过的程序可以运行")
	}
	programs, e := filepath.Glob(filepath.Join(dir, "*"))
	must(t, e)
	if len(programs) == 0 {
		t.Fatalf("%s 里没有程序", dir)
	}
	for _, program := range programs {
		t.Run(filepath.Base(program), func(t *testing.T) {
			r := hubStage(t, nil)
			alice := browser()
			r.signIn(alice, 2001, "alice", "")
			home := t.TempDir()
			seen := filepath.Join(home, "orca.args")
			orca := filepath.Join(home, named("orca"))
			must(t, os.WriteFile(orca, []byte(standIn(act{Record: seen, Say: envelope(map[string]any{"available": true, "scope": "runtime", "pairingUrl": pairLink})})), 0755))
			called := func() string {
				raw, _ := os.ReadFile(seen)
				os.Remove(seen)
				return string(raw)
			}
			run := func(want int, env []string, args ...string) string {
				t.Helper()
				out, code := released(t, program, home, env, args...)
				if code != want {
					t.Fatalf("%v 应当以 %d 结束，实际是 %d：\n%s", args, want, code, out)
				}
				return out
			}
			said := run(0, nil, "version")
			t.Logf("发布过的程序：%s", strings.TrimSpace(said))
			run(0, []string{"WHALE_KEY=" + r.newKey(alice)}, "login", "--hub", r.base, "--no-service", "--name", "mini")
			run(0, nil, "service", "add", "orca", r.echo.Addr().String())
			before, after := r.base, r.elsewhere()
			run(0, []string{"WHALE_ORCA=" + orca}, "pair")
			var address string
			for _, line := range strings.Split(called(), "\n") {
				if strings.HasPrefix(line, "ws://") {
					address = line
				}
			}
			if address == "" || address != under(before, address) {
				t.Fatalf("搬家之前交给 Orca 的应当是门户地址下面的：%q", address)
			}

			r.moved(after, before)
			out := run(0, []string{"WHALE_ORCA=" + orca}, "pair")
			if got := called(); !strings.Contains(got, "\n"+address+"\n") || strings.Contains(out, "没有交给 Orca") {
				t.Fatalf("门户搬家之后，发布过的程序应当照常把它认得的地址交给 Orca：%q\n%s", got, out)
			}
			if out = run(0, nil, "status"); !strings.Contains(out, address) || strings.Contains(out, under(after, address)) {
				t.Fatalf("它看到的服务地址应当还在它登录的那个地址下面：\n%s", out)
			}
		})
	}
}
