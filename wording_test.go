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

// The hub turns a computer away for good when it was removed, when its
// enrolment was revoked, or when another computer took its place. It does not
// do so for a certificate that ran out, and an address is not always lost
// with it: neither is claimed.
func TestStatusOfAnEnrolmentThatEnded(t *testing.T) {
	out := statusOf(standing{Reason: "machine_removed", Problem: "x"})
	for _, want := range []string{"登记已经失效", "被移除", "被吊销", "--replace", "运行 whale up 重新登记"} {
		if !strings.Contains(out, want) {
			t.Fatalf("登记失效时应当说明可能的原因，缺少 %q：%q", want, out)
		}
	}
	// The line about the certificate further down is another matter.
	state, _, _ := strings.Cut(out, "后台服务")
	if strings.Contains(state, "过期") || strings.Contains(state, "地址已经失效") {
		t.Fatalf("门户不会因为证书过期而移除登记，地址也不一定失效：%q", state)
	}
}
