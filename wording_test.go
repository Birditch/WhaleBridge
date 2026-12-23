package main

import (
	"context"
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

// Where a service is installed, status says where its log is, whatever state
// the service is in: connected, not connected yet, or not running.
func TestStatusSaysWhereTheLogIs(t *testing.T) {
	for name, o := range map[string]standing{"已连上": {Online: true, Orca: "reachable"}, "没有连上": {}, "没有在运行": {}} {
		o.log = "/somewhere/whale.log"
		o.Service.Installed, o.Service.Running, o.Service.PID = true, name != "没有在运行", 7
		if out := statusOf(o); !strings.Contains(out, "日志      /somewhere/whale.log\n") {
			t.Fatalf("后台服务%s时也应当给出日志位置：%q", name, out)
		}
	}
	if out := statusOf(standing{log: "/somewhere/whale.log"}); strings.Contains(out, "日志") {
		t.Fatalf("没有装后台服务时没有日志可看：%q", out)
	}
	// On a Mac it is a file, on Linux the journal has it.
	sit(t, "mini")
	b, e := newBackground()
	must(t, e)
	if b.logs() != logPathFor(b.dir) {
		t.Fatalf("macOS 上日志是一个文件：%q", b.logs())
	}
	if b.system = "linux"; b.logs() != "journalctl --user -u "+serviceUnit {
		t.Fatalf("Linux 上日志在 journal 里：%q", b.logs())
	}
	// And the command fills it in.
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	d.live = true
	if now := survey(context.Background(), dir, mustOpen(t, dir)); now.log != logPathFor(dir) {
		t.Fatalf("状态里应当带上日志位置：%q", now.log)
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "日志      "+logPathFor(dir)) {
		t.Fatalf("whale status 应当给出日志位置：%q", out)
	}
}
