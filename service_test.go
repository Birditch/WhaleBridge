package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// bootouts lists, in order, where the service was taken out of launchd.
func (d *desk) bootouts() (where []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.calls {
		if rest, ok := strings.CutPrefix(c, "launchctl bootout "); ok {
			kind, _, _ := strings.Cut(rest, "/")
			where = append(where, kind)
		}
	}
	return where
}

// The service is loaded where somebody is: at the screen, or in the domain a
// user has without one. Which of the two is asked, not found by trying, and
// what the system says about the one is not covered by the other.
func TestServiceIsLoadedWhereItBelongs(t *testing.T) {
	uid := strconv.Itoa(os.Getuid())
	ctx := context.Background()

	// Nobody at the screen: the user's own domain, and no attempt at the other.
	d := sit(t, "只用 SSH 的")
	d.blind = true
	b, e := newBackground()
	must(t, e)
	must(t, b.ensure())
	if !d.back || d.live || d.ran("launchctl bootstrap gui/") != 0 || d.ran("launchctl bootstrap user/"+uid) != 1 || d.ran("launchctl enable") != 0 {
		t.Fatalf("没有人在屏幕前登录时，服务应当装进用户自己的域：%v", d.calls)
	}
	if installed, running, pid := b.state(); !installed || !running || pid != 4343 {
		t.Fatal("装在用户域里的服务也应当显示为运行中")
	}
	// Somebody signs in at the screen, and the system starts the service there
	// as well. Nothing is loaded a second time, and both go when it is removed.
	d.blind, d.live = false, true
	must(t, b.ensure())
	if _, running, pid := b.state(); !running || pid != 4242 || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("两个域里都有时不应再加载一次：%v", d.calls)
	}
	gone, e := b.remove(false)
	must(t, e)
	if d.live || d.back || len(gone) != 1 || exists(b.plist()) || d.ran("launchctl bootout gui/") != 1 || d.ran("launchctl bootout user/") != 1 {
		t.Fatalf("两个域里的服务都应当停掉：%v", d.calls)
	}
	if installed, running, _ := b.state(); installed || running {
		t.Fatal("移除后应当显示为未安装")
	}

	// A refusal at the screen is reported as that. The other domain is not
	// tried in its place, and nothing is switched on there.
	d = sit(t, "被系统拒绝的")
	d.deny = "Bootstrap failed: 5: Input/output error"
	b, e = newBackground()
	must(t, e)
	e = b.ensure()
	if e == nil || !strings.Contains(e.Error(), "gui/"+uid) || !strings.Contains(e.Error(), "Bootstrap failed: 5") || !strings.Contains(e.Error(), "登录项与扩展") {
		t.Fatalf("屏幕前的域拒绝时应当原样报告：%v", e)
	}
	if d.ran("launchctl bootstrap gui/") != 3 || d.ran("launchctl bootstrap user/") != 0 || d.ran("launchctl enable gui/") != 1 || d.ran("launchctl enable user/") != 0 {
		t.Fatalf("不应改到另一个域里去试：%v", d.calls)
	}

	// Switched off in System Settings while it runs: status says so, in words
	// and in a field, and up switches it on again without a restart.
	d = sit(t, "被关掉过的")
	b, e = newBackground()
	must(t, e)
	must(t, b.ensure())
	dir, _ := stateDir()
	if now := survey(ctx, dir, nil); now.Service.Disabled || strings.Contains(asText(now), "disabled") {
		t.Fatalf("没有被关闭时不应这样报告：%s", asText(now))
	}
	d.off = true
	now := survey(ctx, dir, nil)
	now.Enrolled, now.Certificate = true, "2027-01-01"
	told := &bytes.Buffer{}
	if now.print(told); !now.Service.Disabled || !now.Service.Running || !strings.Contains(asText(now), `"disabled":true`) ||
		!strings.Contains(told.String(), "登录项与扩展") || !strings.Contains(told.String(), "下次登录不会自动启动") || !strings.Contains(told.String(), "whale up") {
		t.Fatalf("被系统设置关闭时状态里应当说明：%s\n%s", asText(now), told)
	}
	must(t, b.ensure())
	if d.off || d.ran("launchctl enable gui/") != 1 || d.ran("launchctl enable user/") != 0 || d.ran("launchctl bootstrap") != 1 {
		t.Fatalf("whale up 应当只在所用的域里重新打开，不必重启：%v", d.calls)
	}
	// After the next login it is not running at all.
	d.off, d.live = true, false
	now = survey(ctx, dir, nil)
	now.Enrolled, now.Certificate = true, "2027-01-01"
	told.Reset()
	if now.print(told); !now.Service.Disabled || now.Service.Running || !strings.Contains(told.String(), "所以没有运行") {
		t.Fatalf("被关闭而没有运行时应当说明原因：%s\n%s", asText(now), told)
	}
	must(t, b.ensure())
	if now = survey(ctx, dir, nil); d.off || !d.live || now.Service.Disabled || !now.Service.Running || d.ran("launchctl enable gui/") != 2 || d.ran("launchctl enable user/") != 0 {
		t.Fatalf("whale up 应当把被关闭的服务重新打开并启动：%v", d.calls)
	}

	// A service that ends as soon as it starts is not reported as started.
	d = sit(t, "一启动就退出的")
	d.flap = true
	b, e = newBackground()
	must(t, e)
	if e = b.ensure(); e == nil || !strings.Contains(e.Error(), "退出") || !strings.Contains(e.Error(), "whale.log") {
		t.Fatalf("启动后立刻退出的服务不应算作已启动：%v", e)
	}

	// The service removing itself leaves its own domain last, because that
	// ends it.
	for own, want := range map[string][]string{"gui": {"user", "gui"}, "user": {"gui", "user"}} {
		d = sit(t, "自己退场的")
		d.live, d.back, d.own = true, true, own
		b, e = newBackground()
		must(t, e)
		must(t, os.MkdirAll(filepath.Dir(b.plist()), 0755))
		must(t, os.WriteFile(b.plist(), []byte(b.launchAgent()), 0644))
		gone, e = b.remove(true)
		if e != nil || len(gone) != 1 || exists(b.plist()) || !slices.Equal(d.bootouts(), want) {
			t.Fatalf("自己所在的域（%s）应当最后退出：%v %v", own, d.bootouts(), e)
		}
	}
}
