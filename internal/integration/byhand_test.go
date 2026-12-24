package integration

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/platform"
)

// A whale daemon somebody runs by hand is not the background service. stop
// does not claim to have stopped it: the computer is still connected.
func TestDaemonRunByHand(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	ctx := context.Background()
	online := func() bool { return agent.Survey(ctx, dir).Online }
	if agent.Working(dir) || platform.Exists(filepath.Join(dir, "daemon.lock")) {
		t.Fatal("还没有人运行过后台服务，询问也不应留下锁文件")
	}
	d.tune()
	s := d.start()
	eventually(t, online)
	if !agent.Working(dir) {
		t.Fatal("手动运行的 whale daemon 应当看得出来")
	}
	// status knows it is there: nothing is asked to be started, and the
	// service is not said to be missing.
	now := agent.Survey(ctx, dir)
	if !now.Agent.ByHand || now.Agent.Running || !strings.Contains(asText(now), `"byHand":true`) {
		t.Fatalf("状态里应当有手动运行的 whale daemon：%s", asText(now))
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "后台服务  手动运行中") || strings.Contains(out, "没有安装") || strings.Contains(out, "运行 whale start 启动") {
		t.Fatalf("手动运行着 whale daemon 时状态不应说没有后台服务：%q", out)
	}
	// Not connected yet, it is still at work: nobody is told to start one.
	waiting := *now
	waiting.Online = false
	told := &strings.Builder{}
	if waiting.Print(told); !strings.Contains(told.String(), "没有连上中继") || !strings.Contains(told.String(), "正在重试") || strings.Contains(told.String(), "等你运行 whale daemon") {
		t.Fatalf("手动运行的 whale daemon 还没连上时，不应再叫人去运行它：%q", told)
	}
	code, out, said := typed(t, "stop")
	if code != 1 || strings.Contains(out, "已停止") || !strings.Contains(said, "没有装后台服务") || !strings.Contains(said, "手动运行的 whale daemon") || !strings.Contains(said, "Ctrl-C") {
		t.Fatalf("手动运行的 whale daemon 不是 whale stop 停得了的，应当如实说明：%d %q %q", code, out, said)
	}
	if s.exited() || !online() {
		t.Fatal("whale stop 不应碰手动运行的 whale daemon")
	}
	// The service is installed as well, and the one run by hand goes on after
	// it is stopped: that is said too.
	d.live = true
	if code, out, said = typed(t, "stop"); code != 1 || !strings.Contains(out, "已停止后台服务") || !strings.Contains(said, "这台设备还在线") || !strings.Contains(said, "手动运行的 whale daemon") {
		t.Fatalf("后台服务停了而手动运行的还在，应当两样都说：%d %q %q", code, out, said)
	}
	// Ended by the person: there is nothing left to stop, and nothing to say
	// about a daemon.
	must(t, s.stop())
	if agent.Working(dir) {
		t.Fatal("whale daemon 结束后不应再被当作在运行")
	}
	if code, out, said = typed(t, "stop"); code != 0 || said != "" || !strings.Contains(out, "本来就没有安装") {
		t.Fatalf("没有后台服务也没有手动运行的 whale daemon：%d %q %q", code, out, said)
	}
	if _, out, _ = typed(t, "status"); strings.Contains(out, "手动运行中") || strings.Contains(asText(agent.Survey(ctx, dir)), "byHand") {
		t.Fatalf("whale daemon 结束后状态里不应再说它在运行：%q", out)
	}
	// The service the system keeps holds the same lock, and is not taken for
	// one run by hand.
	d.start()
	eventually(t, online)
	d.live = true
	if now = agent.Survey(ctx, dir); now.Agent.ByHand || !now.Agent.Running {
		t.Fatalf("系统管理的后台服务在运行时不应被当作手动运行：%s", asText(now))
	}
}
