package integration

import (
	"os"
	"testing"

	"whalebridge/internal/orca"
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
