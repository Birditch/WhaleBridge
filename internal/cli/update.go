package cli

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

// versionInfo is what "version --json" prints.
func versionInfo() map[string]string {
	return map[string]string{"version": version.Current, "revision": version.Revision, "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version()}
}

func updateCommand(ctx context.Context, f *flag.FlagSet, args []string) error {
	auto := f.String("auto", "", "on 或 off：是否自动更新")
	only := f.Bool("check", false, "只检查，不安装")
	if e := parse(f, args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return exit.Misuse("多余参数，请查看 whale update -h")
	}
	if *auto != "" && *auto != "on" && *auto != "off" {
		return exit.Misuse("auto 请填 on 或 off")
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	// A computer that signed out still knows its hub and keeps its settings,
	// and is updated like any other.
	var known *agent.LocalState
	m, e := agent.OpenMachine(dir)
	switch {
	case e == nil:
		known = m.State
	case errors.Is(e, agent.ErrLoggedOut):
		if known, e = agent.ReadState(dir); e != nil {
			return e
		}
	case !errors.Is(e, agent.ErrNotEnrolled):
		return e
	}
	exe, brewed, e := platform.Program()
	if e != nil {
		return e
	}
	if *auto != "" {
		if known == nil {
			return agent.ErrNotEnrolled
		}
		want := ""
		if *auto == "off" {
			want = "off"
		}
		if e = agent.Amend(dir, func(st *agent.LocalState) (bool, error) {
			changed := st.Update != want
			st.Update = want
			return changed, nil
		}); e != nil {
			return e
		}
		switch {
		case *auto == "off":
			say(term.OK, "已关闭自动更新。需要时运行 whale update。")
		case brewed:
			say(term.Warn, "包管理器装的程序不会在后台自己更新。%s", platform.UpgradeWith(platform.Packaging()))
		case !platform.Supervised():
			say(term.Warn, "这台电脑上没有后台服务，whale daemon 由你自己运行，所以不会自动更新。需要时运行 whale update。")
		default:
			say(term.OK, "已打开自动更新：有新版本时，后台服务在空闲时自动换用。")
		}
		return nil
	}
	var p *agent.Portal
	if m != nil {
		p = m.Hub
	} else {
		address := os.Getenv("WHALE_HUB")
		if known != nil {
			address = known.Hub
		}
		if address == "" {
			address = agent.OfficialHub
		}
		if p, e = agent.NewPortal(address); e != nil {
			return e
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	r, e := agent.Latest(ctx, p)
	if e != nil {
		return e
	}
	switch {
	case !version.Newer(r.Version, version.Current):
		say(term.OK, "已是最新版本 %s。", version.Current)
	case brewed && platform.Packaging() == "homebrew" && !*only:
		return byHomebrew(ctx, exe, r.Version)
	case brewed:
		say(term.Accent, "有新版本 %s（现在是 %s）。%s", r.Version, version.Current, platform.UpgradeWith(platform.Packaging()))
	case *only:
		say(term.Accent, "有新版本 %s（现在是 %s）。运行 whale update 安装。", r.Version, version.Current)
	default:
		note, e := agent.Upgrade(ctx, p, r, exe, dir, false)
		if e != nil {
			return e
		}
		if note != "" {
			say(term.Warn, "%s", note)
		}
		if platform.Supervised() {
			say(term.OK, "已更新到 %s。后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。", r.Version)
		} else {
			say(term.OK, "已更新到 %s。正在运行的 whale daemon 会在没有人连接时结束，请再运行一次来换用新版本。", r.Version)
		}
		if m != nil {
			say(term.Plain, "原来的 %s 先留着：新版本连上服务器后删除，一直连不上就自动换回。", version.Current)
		}
	}
	return nil
}

// byHomebrew has Homebrew bring the program it installed up to date, in front
// of the person: what it prints is theirs to read. Homebrew looks for new
// versions by itself once a day at most, so it is told to look first. What
// came of it is judged by the program that is there afterwards, and not by
// what Homebrew said or how it ended: it ends badly over a tap that has
// nothing to do with this program, and well when it has nothing newer to give.
func byHomebrew(ctx context.Context, exe, offered string) error {
	brew, formula, link, ok := platform.Brew(exe)
	if formula == "" {
		formula = "whalebridge"
	}
	byHand := "brew update && brew upgrade " + formula
	switch {
	case !ok:
		say(term.Warn, "有新版本 %s（现在是 %s）。这份程序是 Homebrew 装的，但在它的目录里没有找到 brew 命令。请自己运行：%s", offered, version.Current, byHand)
		return exit.SaidAs(exit.Failed)
	case platform.Root():
		say(term.Warn, "有新版本 %s（现在是 %s）。这份程序是 Homebrew 装的，而 Homebrew 不肯以管理员（root）的身份运行。请不加 sudo 再运行一次 whale update。", offered, version.Current)
		return exit.SaidAs(exit.Failed)
	}
	say(term.Accent, "有新版本 %s（现在是 %s）。这份程序是 Homebrew 装的，交给它来更新。", offered, version.Current)
	clean := true
	for _, args := range [][]string{{"update"}, {"upgrade", formula}} {
		say(term.Plain, "运行 brew %s", strings.Join(args, " "))
		cmd := exec.CommandContext(ctx, brew, args...) //nolint:gosec // G204: the Homebrew this program was installed by, found in its own prefix, told to update the formula it installed
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if e := cmd.Run(); e != nil {
			clean = false
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	now := saidVersion(ctx, link)
	switch {
	case now == "":
		say(term.Warn, "Homebrew 运行完了，但没能确认现在装的是哪个版本。运行 whale version 看一下；还不是 %s 的话，自己运行：%s", offered, byHand)
		return exit.SaidAs(exit.Failed)
	case !version.Newer(now, version.Current) && !clean:
		say(term.Bad, "Homebrew 没有更新成，原因在上面它自己说的话里。现在还是 %s。解决之后再运行一次 whale update。", now)
		return exit.SaidAs(exit.Failed)
	case !version.Newer(now, version.Current):
		say(term.Warn, "Homebrew 那里还没有 %s，它能给的最新版本就是现在的 %s。新版本发布之后要过一会儿才到 Homebrew，请稍后再运行 whale update。", offered, now)
		return exit.SaidAs(exit.Failed)
	}
	after := "正在运行的 whale daemon 会在没有人连接时结束，请再运行一次来换用新版本。"
	if platform.Supervised() {
		after = "后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。"
	}
	say(term.OK, "已由 Homebrew 更新到 %s。%s", now, after)
	if version.Newer(offered, now) {
		say(term.Warn, "门户上最新的是 %s，它还没有到 Homebrew。过一会儿再运行 whale update。", offered)
	}
	return nil
}

// saidVersion asks the program at path which version it is. It is empty when
// the program is not there, does not run, or says something else.
func saidVersion(ctx context.Context, path string) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, e := exec.CommandContext(ctx, path, "version").Output() //nolint:gosec // G204: this same program, as its package manager has just installed it
	if e != nil {
		return ""
	}
	if said := strings.Fields(string(out)); len(said) >= 2 && said[0] == "WhaleBridge" {
		return said[1]
	}
	return ""
}
