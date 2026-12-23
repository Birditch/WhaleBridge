package main

import (
	"strings"
	"testing"
)

// statusOf is what status prints for a computer in the given state.
func statusOf(o standing) string {
	o.Version, o.Enrolled, o.Name, o.Certificate = version, true, "mini", "2027-01-01"
	out := &strings.Builder{}
	o.print(out)
	return out.String()
}

// Orca is only said to be reachable when the hub says so. While nothing is
// known about it, that is what status says.
func TestStatusDoesNotGuessAboutOrca(t *testing.T) {
	for orca, want := range map[string]string{
		"reachable":   "已连上服务器，Orca 可以被访问",
		"unreachable": "Orca 没有在这台电脑上运行",
		"unknown":     "已连上服务器。Orca 能不能被访问还不知道",
		"":            "已连上服务器。Orca 能不能被访问还不知道",
	} {
		out := statusOf(standing{Online: true, Orca: orca, Target: "127.0.0.1:6768"})
		if !strings.Contains(out, want) || orca != "reachable" && strings.Contains(out, "可以被访问") {
			t.Fatalf("Orca 的状态是 %q 时应当显示 %q：%q", orca, want, out)
		}
	}
}
