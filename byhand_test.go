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
}
