package orca

import (
	"os"
	"testing"
)

// noOrca is where the tests say Orca's command line is: nowhere.
const noOrca = "/nonexistent/whalebridge-test/orca"

// TestMain keeps the tests away from the Orca of the computer they run on.
// Pair runs Orca's command line when it finds one, and that makes a real
// pairing: no test may get that far with the real program.
func TestMain(m *testing.M) {
	if os.Getenv("WHALE_ORCA") == "" {
		if e := os.Setenv("WHALE_ORCA", noOrca); e != nil {
			panic(e)
		}
	}
	os.Exit(m.Run())
}

// The guard holds: what a test of this package would run is not there.
func TestNoTestFindsTheRealOrca(t *testing.T) {
	found := Command()
	if found == "" {
		t.Fatal("测试里 Orca 的命令行应当指向一个不存在的路径，而不是去找本机的")
	}
	if _, e := os.Stat(found); e == nil {
		t.Fatalf("测试找到了一个真实存在的 Orca 命令行：%s", found)
	}
}
