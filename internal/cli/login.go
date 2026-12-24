package cli

import (
	"context"
	"flag"
	"fmt"
	"os"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
)

func loginFlags(f *flag.FlagSet, o *agent.LoginOptions) (asJSON *bool) {
	f.StringVar(&o.Name, "name", "", "这台设备在账号里叫什么，默认取电脑名")
	f.BoolVar(&o.Replace, "replace", false, "接替账号里同名的那台设备：它原来的密钥立刻失效，服务和地址不变")
	f.StringVar(&o.Hub, "hub", "", "门户地址，默认 "+agent.OfficialHub+"（也可以用环境变量 WHALE_HUB）")
	f.BoolVar(&o.Foreground, "no-service", false, "只登录，不安装后台服务；之后自行运行 whale daemon")
	f.BoolVar(&o.Sleep, "allow-sleep", false, "macOS：接着电源时也允许这台电脑闲置睡眠（睡着后连不上）")
	return f.Bool("json", false, "以 JSON 输出结果")
}

func runLogin(ctx context.Context, f *flag.FlagSet, o agent.LoginOptions, asJSON bool) (*agent.Standing, error) {
	f.Visit(func(given *flag.Flag) { o.SleepGiven = o.SleepGiven || given.Name == "allow-sleep" })
	o.Say = func(format string, a ...any) { fmt.Printf(format+"\n", a...) }
	if asJSON {
		o.Say = func(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }
	}
	return agent.Login(ctx, o)
}

func afterLogin(now *agent.Standing, o agent.LoginOptions) {
	fmt.Println()
	now.Print(os.Stdout)
	if o.Foreground && now.Agent.Installed {
		fmt.Println("\n注意：后台服务是之前装上的，--no-service 不会把它卸掉。要停掉它，请运行 whale stop")
	}
	self := agent.Invocation()
	if o.Foreground && !now.Online {
		fmt.Printf("\n下一步：让下面这条命令一直运行，这台设备才在线\n  %s daemon\n", self)
	}
}

func cmdLogin(ctx context.Context, args []string) error {
	var o agent.LoginOptions
	f := flag.NewFlagSet("login", flag.ContinueOnError)
	asJSON := loginFlags(f, &o)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale login -h")
	}
	now, e := runLogin(ctx, f, o, *asJSON)
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(now)
	}
	afterLogin(now, o)
	if len(now.Services) == 0 {
		fmt.Printf("\n下一步：把这台电脑上的一个服务接出去\n  %s service add ssh          SSH\n  %s service add web 3000     本机 3000 端口上的网页\n  %s service templates        全部模板\n", agent.Invocation(), agent.Invocation(), agent.Invocation())
	}
	return nil
}

func cmdUp(ctx context.Context, args []string) error {
	var o agent.LoginOptions
	f := flag.NewFlagSet("up", flag.ContinueOnError)
	asJSON := loginFlags(f, &o)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) > 2 {
		return exit.Misuse("多余参数，请查看 whale up -h")
	}
	if len(rest) > 0 && !templates.Known(rest[0]) {
		if why, ok := templates.Planned[rest[0]]; ok {
			return exit.Misuse("%s", why)
		}
		return exit.Misuse("没有 %s 这个模板。可用的模板见 whale service templates", platform.Plain(rest[0]))
	}
	now, e := runLogin(ctx, f, o, *asJSON)
	if e != nil {
		return e
	}
	var added *Addition
	if len(rest) > 0 {
		t := templates.Of(rest[0])
		have := false
		for _, v := range now.Services {
			have = have || v.Template == t.Name
		}
		if !have {
			written := ""
			if len(rest) == 2 {
				written = rest[1]
			}
			m, e := signedIn()
			if e != nil {
				return e
			}
			if added, e = AddService(ctx, m, AddOptions{Template: t.Name, Target: written}); e != nil {
				return e
			}
			dir, _ := platform.StateDir()
			now = agent.Survey(ctx, dir)
		}
	}
	if *asJSON {
		return emit(now)
	}
	afterLogin(now, o)
	if added != nil {
		fmt.Println()
		added.print(os.Stdout)
	} else if len(rest) > 0 {
		if t := templates.Of(rest[0]); t.Next != "" {
			fmt.Printf("\n下一步：%s\n", t.Hint(t.Name, now.Name))
		}
	} else if len(now.Services) == 0 {
		fmt.Printf("\n下一步：把这台电脑上的一个服务接出去，例如\n  %s service add ssh\n", agent.Invocation())
	}
	return nil
}

func cmdLogout(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("logout", flag.ContinueOnError)
	force := f.Bool("force", false, "门户联系不上时也删除本机的密钥")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale logout -h")
	}
	done, e := agent.Logout(ctx, *force)
	for _, line := range done {
		fmt.Println(line)
	}
	return e
}

func cmdStatus(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale status -h")
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	now := agent.Survey(ctx, dir)
	if *asJSON {
		return emit(now)
	}
	now.Print(os.Stdout)
	return nil
}
