package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
)

// noOrca is where every test finds Orca's command line unless it puts a
// pretend one in its place: a path with nothing at it.
const noOrca = "/nonexistent/whalebridge-test/orca"

// TestMain keeps the tests away from the Orca of the computer they run on.
// whale pair hands an address to whatever orca.Command finds, and on a
// developer's computer that is the real thing: asking it makes a real access
// link and may change which interfaces Orca listens on. A test that means to
// see Orca asked uses orcaStub; one that forgets gets a command that does not
// exist, and is told that Orca made no link.
func TestMain(m *testing.M) {
	if os.Getenv("WHALE_ORCA") == "" {
		if e := os.Setenv("WHALE_ORCA", noOrca); e != nil {
			panic(e)
		}
	}
	os.Exit(m.Run())
}

// The guard holds for a test that sits down at a computer and never thinks
// of Orca: what it would run is not there.
func TestNoTestFindsTheRealOrca(t *testing.T) {
	sit(t, "mini")
	found := orca.Command()
	if found == "" {
		t.Fatal("测试里 Orca 的命令行应当指向一个不存在的路径，而不是去找本机的")
	}
	if _, e := os.Stat(found); e == nil {
		t.Fatalf("测试找到了一个真实存在的 Orca 命令行：%s", found)
	}
}

// Nor does a test reach the real hub by leaving the address out: the hub a
// command goes to when none is named is, inside a test, an address on this
// computer that nothing answers at. Every command that has such a default is
// asked.
func TestNoTestReachesTheOfficialHub(t *testing.T) {
	if agent.OfficialHub != agent.NoHub || !strings.HasPrefix(agent.NoHub, "http://127.0.0.1:") {
		t.Fatalf("测试里的默认门户应当是本机上一个没有人应答的地址，现在是 %s", agent.OfficialHub)
	}
	sit(t, "mini")
	t.Setenv("WHALE_KEY", "wbk_00000000_"+strings.Repeat("x", 43))
	for _, args := range [][]string{{"login", "--no-service"}, {"up", "--no-service"}} {
		code, out, said := typed(t, args...)
		if code != exit.Offline || !strings.Contains(said, "连不上门户 "+agent.NoHub) {
			t.Fatalf("没有写门户的 whale %s 在测试里应当哪里都连不上：%d %q %q", strings.Join(args, " "), code, out, said)
		}
	}
	if code, out, said := typed(t, "update", "--check"); code == 0 || !strings.Contains(said, "下载没有成功") {
		t.Fatalf("没有写门户的 whale update --check 在测试里应当拿不到清单：%d %q %q", code, out, said)
	}
	if code, out, _ := typed(t, "netcheck"); code == 0 || !strings.Contains(out, agent.NoHub) {
		t.Fatalf("没有写门户的 whale netcheck 在测试里应当去查那个本机地址：%d %q", code, out)
	}
	if dir, _ := platform.StateDir(); platform.Exists(filepath.Join(dir, agent.StateName)) {
		t.Fatal("哪里都没连上，不应留下登记")
	}
}
