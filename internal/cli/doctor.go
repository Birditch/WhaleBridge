package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

// finding is one thing doctor looked at.
type finding struct {
	Check  string `json:"check"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// examineAll goes through everything a working service depends on, from this
// computer outwards, and stops going deeper where a layer does not hold: what
// lies behind a relay that cannot be reached cannot be told from here.
func examineAll(ctx context.Context) (list []finding) {
	add := func(check string, ok bool, detail, fix string) {
		if ok {
			fix = ""
		}
		list = append(list, finding{check, ok, detail, fix})
	}
	add("程序", true, version.Banner(), "")
	dir, e := platform.StateDir()
	if e != nil {
		add("状态目录", false, e.Error(), "")
		return list
	}
	m, e := agent.OpenMachine(dir)
	if e != nil {
		add("登录", false, e.Error(), "whale login")
		return list
	}
	defer m.Hub.Client.CloseIdleConnections()
	add("登录", true, "已登录为 "+platform.Plain(m.State.Device.Name)+"，门户 "+m.State.Hub, "")
	if keys := m.State.Unknown(); len(keys) > 0 {
		add("状态文件", true, agent.StateName+" 里有这个版本不认识的设置（原样保留，不起作用）："+platform.Plain(strings.Join(keys, "、")), "")
	}
	now := time.Now()
	switch {
	case now.Before(m.Leaf.NotBefore):
		add("证书", false, "证书从 "+m.Leaf.NotBefore.Local().Format("2006-01-02")+" 起才有效，系统时间多半不对", "校准系统时间")
	case !now.Before(m.Leaf.NotAfter):
		add("证书", false, "证书已于 "+m.Leaf.NotAfter.UTC().Format("2006-01-02")+" 过期", "后台服务会自动续期；也可以运行 whale login")
	default:
		add("证书", true, m.Leaf.NotAfter.UTC().Format("2006-01-02")+" 到期", "")
	}
	installed, running, pid := agentState()
	byHand := !running && agent.Working(dir)
	switch {
	case running:
		add("后台服务", true, fmt.Sprintf("运行中（进程 %d）", pid), "")
	case byHand:
		add("后台服务", true, "有一个手动运行的 whale daemon 在工作", "")
	case installed:
		add("后台服务", false, "已安装，但没有在运行", "whale logs 看原因，whale restart 重启")
	default:
		add("后台服务", false, "没有在运行", "whale start")
	}
	v, e := m.Status(ctx)
	if e != nil {
		fix := ""
		switch agent.ReasonOf(e) {
		case "unreachable":
			fix = "检查网络；whale netcheck 看卡在哪里"
		case "device_removed", "device_revoked":
			fix = "whale login"
		case "clock":
			fix = "校准系统时间"
		case "upgrade_required":
			fix = "whale update"
		}
		add("门户", false, e.Error(), fix)
	} else {
		add("门户", true, "门户认可这台设备，账号 "+platform.Plain(v.Account), "")
	}
	relay := measureRelay(ctx, m)
	if !relay.OK {
		add("中继", false, relay.Error, "whale netcheck")
		return list
	}
	add("中继", true, fmt.Sprintf("%s 可达，接受这台电脑的证书（TCP %.0f ms，TLS %.0f ms）", relay.Address, relay.ConnectMs, relay.SecureMs), "")
	if v == nil {
		return list
	}
	add("设备在线", v.Device.Online, map[bool]string{true: "中继上有这台设备的连接", false: "中继上没有这台设备的连接"}[v.Device.Online], "后台服务在运行的话稍等几秒；否则 whale start")
	if len(v.Device.Services) == 0 {
		add("服务", true, "这台设备还没有提供服务（whale service add）", "")
	}
	for _, r := range v.Device.Services {
		what := "服务 " + platform.Plain(r.Name)
		l := m.State.Find(r.ID)
		switch {
		case l == nil || l.Target == "":
			add(what, false, "这台电脑没有记着它接到哪里", "whale service update "+r.Name+" --target 主机:端口")
			continue
		case r.Paused || r.State == "paused":
			add(what, false, "已暂停", "whale service enable "+r.Name)
			continue
		case r.State == "quota":
			add(what, false, "账号本月的流量额度已经用完", "下个月自动恢复")
			continue
		}
		if agent.Answers(*l) != "reachable" {
			add(what, false, "目标 "+l.Target+" 连不上：那个程序没有在运行，或者不在这个端口上", "启动它，或 whale service update "+r.Name+" --target 改到对的端口")
			continue
		}
		if !v.Device.Online {
			add(what, false, "目标 "+l.Target+" 在运行，但这台设备没有连上中继", "")
			continue
		}
		// The whole way: the relay asks this device for a connection to the
		// target, as it would for a visitor.
		var p agent.ProbeSeen
		if e = m.Call(ctx, "/api/v1/device/probe", map[string]string{"service": r.ID}, &p); e != nil {
			add(what, false, "没能发起端到端探测："+e.Error(), "")
			continue
		}
		if p.State != "ok" {
			add(what, false, "端到端探测不通（中继 → 这台设备 → "+l.Target+"）："+platform.Plain(p.Error), "whale logs 看这台设备这边的记录")
			continue
		}
		add(what, true, fmt.Sprintf("端到端探测通过（中继 → 这台设备 → %s，%.0f ms），%s", l.Target, p.Ms, modeWord(r.Mode)), "")
	}
	return list
}

func cmdDoctor(ctx context.Context, args []string) error {
	// With a configuration file it is the check of a hand-made access side.
	for _, a := range args {
		if a == "-config" || a == "--config" || strings.HasPrefix(a, "-config=") || strings.HasPrefix(a, "--config=") {
			return byHand(append([]string{"doctor"}, args...))
		}
	}
	f := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale doctor -h")
	}
	list := examineAll(ctx)
	bad := 0
	for _, x := range list {
		if !x.OK {
			bad++
		}
	}
	if *asJSON {
		if e = emit(map[string]any{"ok": bad == 0, "checks": list}); e != nil {
			return e
		}
	} else {
		p := term.For(os.Stdout)
		for _, x := range list {
			mark := p.OK("✓")
			if !x.OK {
				mark = p.Bad("✗")
			}
			fmt.Printf("%s %s：%s\n", mark, p.Bold(x.Check), p.Prose(x.Detail))
			if x.Fix != "" {
				fmt.Printf("    %s %s\n", p.Accent("→"), p.Prose(x.Fix))
			}
		}
		if bad == 0 {
			fmt.Println("\n" + p.OK("全部通过") + "。")
		} else {
			fmt.Println("\n" + p.Bad(fmt.Sprintf("有 %d 项没有通过", bad)) + "。")
		}
	}
	if bad > 0 {
		return exit.ErrSaid
	}
	return nil
}
