package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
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
	telling(&o, os.Stdout)
	if asJSON {
		telling(&o, os.Stderr)
	}
	// Said before a second enrolment is made on a machine that was given a
	// service of its own, and only then: a person may well want their own.
	if note := platform.MachineNote(); note != "" && !signedInHere() {
		fmt.Fprintln(os.Stderr, term.For(os.Stderr).Lead(term.Warn, "提示：这条命令登录的是你自己的后台服务，它在你登录系统之后才运行。\n"+note+"\n"))
	}
	return agent.Login(ctx, o)
}

// telling has a login say on w what happens on the way.
func telling(o *agent.LoginOptions, w io.Writer) {
	o.Paint = term.For(w)
	o.Say = func(format string, a ...any) { _, _ = fmt.Fprintf(w, format+"\n", a...) }
}

// nextStep tells the person what to do now, below what a command has done.
func nextStep(format string, a ...any) {
	p := term.For(os.Stdout)
	fmt.Println("\n" + p.Bold("下一步") + "：" + p.Prose(fmt.Sprintf(format, a...)))
}

// signedInHere reports whether the directory this command acts on holds an
// enrolment, signed out or not.
func signedInHere() bool {
	dir, e := platform.StateDir()
	if e != nil {
		return false
	}
	_, e = agent.ReadState(dir)
	return !errors.Is(e, agent.ErrNotEnrolled)
}

func afterLogin(now *agent.Standing, o agent.LoginOptions) {
	fmt.Println()
	now.Print(os.Stdout)
	if o.Foreground && now.Agent.Installed {
		fmt.Println()
		say(term.Warn, "注意：后台服务是之前装上的，--no-service 不会把它卸掉。要停掉它，请运行 whale stop")
	}
	self := agent.Invocation()
	if o.Foreground && !now.Online {
		nextStep("让下面这条命令一直运行，这台设备才在线\n  %s daemon", self)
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
		self := platform.Administrator(agent.Invocation())
		nextStep("把这台电脑上的一个服务接出去\n  %s service add ssh          SSH\n  %s service add web 3000     本机 3000 端口上的网页\n  %s service templates        全部模板", self, self, self)
	}
	return nil
}

// leadsThere reports whether this computer has a service made from the
// template that leads to the target already.
func leadsThere(template, target string) bool {
	dir, e := platform.StateDir()
	if e != nil {
		return false
	}
	s, e := agent.ReadState(dir)
	return e == nil && slices.ContainsFunc(s.Services, func(v agent.LocalService) bool { return v.Template == template && v.Target == target })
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
	// What was written is read before anything is done, so that a command
	// with a mistake in it changes nothing.
	want := ""
	if len(rest) == 2 {
		t := templates.Of(rest[0])
		if want, e = templates.TargetFrom(rest[1], t); e != nil {
			return e
		}
		// Somewhere else than this computer is for "service add" to allow. A
		// service that leads there already is the same thing said twice.
		if e = tunnel.Permitted(want, tunnel.ScopeLoop); e != nil && !leadsThere(t.Name, want) {
			if tunnel.Permitted(want, tunnel.ScopeLAN) == nil {
				return exit.Misuse("这个目标不在本机上，whale up 只接本机（127.0.0.1）的服务。确实要接局域网里另一台设备上的服务，请用\n  %s service add %s %s --allow-lan", agent.Invocation(), t.Name, want)
			}
			return exit.Misuse("%s", e.Error())
		}
	}
	now, e := runLogin(ctx, f, o, *asJSON)
	if e != nil {
		return e
	}
	var added *Addition
	var other *agent.Offered // made from this template already, and leading somewhere else than was written
	if len(rest) > 0 {
		t := templates.Of(rest[0])
		var made []agent.Offered
		for _, v := range now.Services {
			if v.Template == t.Name {
				made = append(made, v)
			}
		}
		switch {
		case len(made) == 0:
			m, e := signedIn()
			if e != nil {
				return e
			}
			opts := AddOptions{Template: t.Name, Target: want, Quiet: *asJSON}
			if e = opts.Aim(); e != nil {
				return e
			}
			if added, e = AddService(ctx, m, opts); e != nil {
				return e
			}
			added.Await(ctx, m)
			dir, _ := platform.StateDir()
			now = agent.Survey(ctx, dir)
		case want != "" && !slices.ContainsFunc(made, func(v agent.Offered) bool { return v.Target == want }):
			other = &made[0]
		}
	}
	// A target that was asked for and not taken is said, and is no success:
	// the service that is there still leads where it led.
	var elsewhere error
	if other != nil {
		self := agent.Invocation()
		elsewhere = exit.Clash("没有按 %s 接出：这台电脑已经用 %s 模板接出了服务 %s，它通向 %s，这次没有改动。\n  改它的目标：%s service update %s --target %s\n  再接出一个：%s service add %s %s --name <另一个名字>",
			want, other.Template, platform.Plain(other.Name), platform.Plain(other.Target), self, platform.Plain(other.Name), want, self, other.Template, want)
	}
	if *asJSON {
		if e = emit(now); e != nil {
			return e
		}
		return elsewhere
	}
	afterLogin(now, o)
	switch {
	case added != nil:
		fmt.Println()
		added.print(os.Stdout)
	case elsewhere != nil:
		fmt.Println()
	case len(rest) > 0:
		if t := templates.Of(rest[0]); t.Next != "" {
			nextStep("%s", t.Hint(t.Name, now.Name))
		}
	case len(now.Services) == 0:
		nextStep("把这台电脑上的一个服务接出去，例如\n  %s service add ssh", agent.Invocation())
	}
	return elsewhere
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
		say(term.Plain, "%s", line)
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
