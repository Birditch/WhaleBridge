package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A whale daemon somebody runs by hand is not the background service. down
// does not claim to have stopped it: the computer is still connected.
func TestDaemonRunByHand(t *testing.T) {
	r := hubStage(t, nil)
	d, dir, _ := enrolDesk(t, r, "mini")
	ctx := context.Background()
	online := func() bool { return survey(ctx, dir, mustOpen(t, dir)).Online }
	if working(dir) || exists(filepath.Join(dir, "daemon.lock")) {
		t.Fatal("还没有人运行过后台服务，询问也不应留下锁文件")
	}
	d.tune()
	s := d.start()
	eventually(t, online)
	if !working(dir) {
		t.Fatal("手动运行的 whale daemon 应当看得出来")
	}
	// status knows it is there: nothing is asked to be started, and the
	// service is not said to be missing.
	now := survey(ctx, dir, mustOpen(t, dir))
	if !now.Service.ByHand || now.Service.Running || !strings.Contains(asText(now), `"byHand":true`) {
		t.Fatalf("状态里应当有手动运行的 whale daemon：%s", asText(now))
	}
	if _, out, _ := typed(t, "status"); !strings.Contains(out, "后台服务  手动运行中") || strings.Contains(out, "没有安装") || strings.Contains(out, "运行 whale up 启动") {
		t.Fatalf("手动运行着 whale daemon 时状态不应说没有后台服务：%q", out)
	}
	// Not connected yet, it is still at work: nobody is told to start one.
	waiting := *now
	waiting.Online = false
	told := &strings.Builder{}
	if waiting.print(told); !strings.Contains(told.String(), "没有连上服务器，正在重试") || strings.Contains(told.String(), "等你运行 whale daemon") {
		t.Fatalf("手动运行的 whale daemon 还没连上时，不应再叫人去运行它：%q", told)
	}
	code, out, said := typed(t, "down")
	if code != 1 || strings.Contains(out, "已停止") || !strings.Contains(said, "没有装后台服务") || !strings.Contains(said, "手动运行的 whale daemon") || !strings.Contains(said, "Ctrl-C") {
		t.Fatalf("手动运行的 whale daemon 不是 whale down 停得了的，应当如实说明：%d %q %q", code, out, said)
	}
	if s.exited() || !online() {
		t.Fatal("whale down 不应碰手动运行的 whale daemon")
	}
	// The service is installed as well, and the one run by hand goes on after
	// it is stopped: that is said too.
	d.live = true
	if code, out, said = typed(t, "down"); code != 1 || !strings.Contains(out, "已停止后台服务") || !strings.Contains(said, "这台电脑还在线") || !strings.Contains(said, "手动运行的 whale daemon") {
		t.Fatalf("后台服务停了而手动运行的还在，应当两样都说：%d %q %q", code, out, said)
	}
	// Ended by the person: there is nothing left to stop, and nothing to say
	// about a daemon.
	must(t, s.stop())
	if working(dir) {
		t.Fatal("whale daemon 结束后不应再被当作在运行")
	}
	if code, out, said = typed(t, "down"); code != 0 || said != "" || !strings.Contains(out, "本来就没有安装") {
		t.Fatalf("没有后台服务也没有手动运行的 whale daemon：%d %q %q", code, out, said)
	}
	if _, out, _ = typed(t, "status"); strings.Contains(out, "手动运行中") || strings.Contains(asText(survey(ctx, dir, mustOpen(t, dir))), "byHand") {
		t.Fatalf("whale daemon 结束后状态里不应再说它在运行：%q", out)
	}
	// The service the system keeps holds the same lock, and is not taken for
	// one run by hand.
	s = d.start()
	eventually(t, online)
	d.live = true
	if now = survey(ctx, dir, mustOpen(t, dir)); now.Service.ByHand || !now.Service.Running {
		t.Fatalf("系统管理的后台服务在运行时不应被当作手动运行：%s", asText(now))
	}
}
