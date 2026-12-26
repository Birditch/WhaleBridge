package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// statusOf is what status prints for a computer in the given state.
func statusOf(o agent.Standing) string {
	o.Version, o.Enrolled, o.Name, o.Certificate = version.Current, true, "mini", "2027-01-01"
	out := &strings.Builder{}
	o.Print(out)
	return out.String()
}

// A service is only said to be reachable when the hub says so. While nothing
// is known about it, that is what status says.
func TestStatusDoesNotGuessAboutServices(t *testing.T) {
	for _, c := range []struct{ state, local, want string }{
		{"ready", "reachable", "可以访问"},
		{"target_down", "unreachable", "目标没有在运行（127.0.0.1:6768 连不上）"},
		{"no_slots", "reachable", "已连上，暂时没有空闲的连接"},
		{"not_served", "reachable", "这台电脑还没有把它接上"},
		{"device_offline", "reachable", "这台设备没有连上中继"},
		{"new", "reachable", "这台设备没有连上中继"},
		{"paused", "reachable", "已暂停（whale service enable orca 恢复）"},
		{"quota", "reachable", "账号本月的流量额度已经用完"},
		{"", "reachable", "状态未知（门户没有回答）"},
		{"", "unreachable", "目标没有在运行（127.0.0.1:6768 连不上）"},
		{"something-new", "reachable", "something-new"},
	} {
		out := statusOf(agent.Standing{Online: true, Relay: "relay.example:443", Services: []agent.Offered{{Name: "orca", Proto: "ws", Mode: "link", State: c.state, Local: c.local, Target: "127.0.0.1:6768"}}})
		if !strings.Contains(out, "已连上中继 relay.example:443") || !strings.Contains(out, "状态  "+c.want) || c.state != "ready" && strings.Contains(out, "可以访问") {
			t.Fatalf("服务的状态是 %q（目标 %s）时应当显示 %q：%q", c.state, c.local, c.want, out)
		}
	}
	// A service this computer does not know the target of says what is missing.
	if out := statusOf(agent.Standing{Online: true, Services: []agent.Offered{{Name: "db", Proto: "tcp", State: "not_served"}}}); !strings.Contains(out, "whale service update db --target") || strings.Contains(out, "目标  ") {
		t.Fatalf("不知道接到哪里的服务应当说明怎么补上：%q", out)
	}
	// None at all is not a fault of anything.
	if out := statusOf(agent.Standing{Online: true}); !strings.Contains(out, "whale service add") || strings.Contains(out, "可以访问") {
		t.Fatalf("还没有服务时应当说明怎么添加：%q", out)
	}
}

// What an account may still use is said as the hub gave it for this account:
// its plan and until when, the month's traffic, and what its packs hold. With
// no limit and no pack there is nothing to run out of, and nothing is said.
func TestStatusSaysWhatTheAccountMayStillUse(t *testing.T) {
	for _, c := range []struct {
		usage       string
		want, never []string
	}{
		{`{"period":"2026-12","bytes":1073741824,"quota":107374182400}`, []string{"额度      2026-12 已用 1.0 GB，共 100.0 GB\n"}, []string{"套餐", "流量包"}},
		{`{"period":"2026-12","bytes":1073741824,"quota":0}`, nil, []string{"额度", "套餐", "流量包"}},
		{`{"period":"2026-12","bytes":1073741824,"quota":0,"spare":2147483648}`, []string{"已用 1.0 GB，每月不限；流量包还剩 2.0 GB"}, []string{"套餐"}},
		{`{"period":"2026-12","bytes":0,"quota":1048576,"spare":2097152,"plan":"进阶版","planUntil":"2027-03-01T12:00:00Z"}`,
			[]string{"套餐      进阶版，到 2027-03-0", "共 1.0 MB；流量包还剩 2.0 MB，本月的用完后接着用"}, []string{"长期"}},
		{`{"period":"2026-12","bytes":0,"quota":0,"plan":"专业版"}`, []string{"套餐      专业版，长期有效\n"}, []string{"额度", "流量包"}},
	} {
		o := agent.Standing{}
		must(t, json.Unmarshal([]byte(`{"online":true,"usage":`+c.usage+`}`), &o))
		out := statusOf(o)
		for _, want := range c.want {
			if !strings.Contains(out, want) {
				t.Fatalf("%s 时应当显示 %q：%q", c.usage, want, out)
			}
		}
		for _, never := range c.never {
			if strings.Contains(out, never) {
				t.Fatalf("%s 时不应当出现 %q：%q", c.usage, never, out)
			}
		}
	}
}

// The hub turns a computer away for good when it was removed. When its key
// was taken away, or another computer took its place, the device and what it
// offers are still there. It does neither for a certificate that ran out.
// None of these is passed off as another.
func TestStatusOfAnEnrolmentThatEnded(t *testing.T) {
	for reason, c := range map[string]struct{ want, never []string }{
		"device_removed": {[]string{"已经从账号里移除", "运行 whale login 重新登录"}, []string{"都还在", "吊销"}},
		"device_revoked": {[]string{"被吊销", "被另一台电脑接替", "设备和服务都还在", "运行 whale login 重新登录"}, []string{"移除"}},
	} {
		out := statusOf(agent.Standing{Reason: reason, Problem: "x"})
		// The line about the certificate further down is another matter.
		state, _, _ := strings.Cut(out, "后台服务")
		for _, want := range c.want {
			if !strings.Contains(state, want) {
				t.Fatalf("%s 时应当说明原因和怎么办，缺少 %q：%q", reason, want, state)
			}
		}
		for _, never := range append(c.never, "过期", "地址已经失效") {
			if strings.Contains(state, never) {
				t.Fatalf("%s 时不应说 %q：%q", reason, never, state)
			}
		}
	}
	// Signed out by its owner: nothing went wrong, and what is kept is listed.
	out := statusOf(agent.Standing{SignedOut: true, Services: []agent.Offered{{Name: "db", Proto: "tcp", Target: "127.0.0.1:5432"}}})
	if !strings.Contains(out, "已经退出登录") || !strings.Contains(out, "whale login") || !strings.Contains(out, "目标  127.0.0.1:5432") || strings.Contains(out, "后台服务") {
		t.Fatalf("退出登录之后状态里应当还有留下的服务：%q", out)
	}
}

// The service of a whole machine comes with the package. Stopped or switched
// off, it is still installed: what status offers is switching it on again.
func TestStatusOfAMachineServiceThatIsOff(t *testing.T) {
	for _, c := range []struct {
		scope   string
		stopped bool
		want    string
	}{
		{"system", true, "已经停掉，开机不会自动启动。whale start 会重新启用并启动"},
		{"system", false, "没有启用（whale start 会启用并启动）"},
		{"user", true, "已经停掉，不会自动启动。whale start 会重新安装并启动"},
		{"user", false, "没有安装（whale start 会安装并启动）"},
	} {
		o := agent.Standing{Stopped: c.stopped}
		o.Agent.Scope = c.scope
		out := statusOf(o)
		if !strings.Contains(out, "后台服务  "+c.want+"\n") {
			t.Fatalf("%s 的后台服务停着时应当说“%s”：%q", c.scope, c.want, out)
		}
		if c.scope == "system" && strings.Contains(out, "安装") {
			t.Fatalf("系统级服务是安装包带来的，状态里不应说要安装它：%q", out)
		}
	}
}

// Where a service is installed, status says where its log is, whatever state
// the service is in: connected, not connected yet, or not running.
func TestStatusSaysWhereTheLogIs(t *testing.T) {
	for name, o := range map[string]agent.Standing{"已连上": {Online: true}, "没有连上": {}, "没有在运行": {}} {
		o.Log = "/somewhere/whale.log"
		o.Agent.Installed, o.Agent.Running, o.Agent.PID = true, name != "没有在运行", 7
		if out := statusOf(o); !strings.Contains(out, "日志      /somewhere/whale.log\n") {
			t.Fatalf("后台服务%s时也应当给出日志位置：%q", name, out)
		}
	}
	if out := statusOf(agent.Standing{Log: "/somewhere/whale.log"}); strings.Contains(out, "日志") {
		t.Fatalf("没有装后台服务时没有日志可看：%q", out)
	}
	// On a Mac it is a file, on Linux the journal has it.
	sit(t, "mini")
	b, e := platform.NewBackground()
	must(t, e)
	if b.Logs() != platform.LogPathFor(b.Dir) {
		t.Fatalf("macOS 上日志是一个文件：%q", b.Logs())
	}
	if b.System = "linux"; b.Logs() != "journalctl --user -u "+platform.ServiceUnit {
		t.Fatalf("Linux 上日志在 journal 里：%q", b.Logs())
	}
	// And the command fills it in.
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	d.live = true
	if now := agent.Survey(context.Background(), dir); now.Log != platform.LogPathFor(dir) {
		t.Fatalf("状态里应当带上日志位置：%q", now.Log)
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "日志      "+platform.LogPathFor(dir)) {
		t.Fatalf("whale status 应当给出日志位置：%q", out)
	}
}
