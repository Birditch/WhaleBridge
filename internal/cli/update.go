package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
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
			fmt.Println("已关闭自动更新。需要时运行 whale update。")
		case brewed:
			fmt.Println(platform.UpgradeWith(platform.Packaging()))
		case !platform.Supervised():
			fmt.Println("这台电脑上没有后台服务，whale daemon 由你自己运行，所以不会自动更新。需要时运行 whale update。")
		default:
			fmt.Println("已打开自动更新：有新版本时，后台服务在空闲时自动换用。")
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
		fmt.Printf("已是最新版本 %s。\n", version.Current)
	case brewed:
		fmt.Printf("有新版本 %s。%s\n", r.Version, platform.UpgradeWith(platform.Packaging()))
	case *only:
		fmt.Printf("有新版本 %s（现在是 %s）。运行 whale update 安装。\n", r.Version, version.Current)
	default:
		note, e := agent.Upgrade(ctx, p, r, exe, dir, false)
		if e != nil {
			return e
		}
		if note != "" {
			fmt.Println(note)
		}
		if platform.Supervised() {
			fmt.Printf("已更新到 %s。后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。\n", r.Version)
		} else {
			fmt.Printf("已更新到 %s。正在运行的 whale daemon 会在没有人连接时结束，请再运行一次来换用新版本。\n", r.Version)
		}
		if m != nil {
			fmt.Printf("原来的 %s 先留着：新版本连上服务器后删除，一直连不上就自动换回。\n", version.Current)
		}
	}
	return nil
}
