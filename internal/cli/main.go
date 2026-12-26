package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/hub"
	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

func Main() {
	logs.Setup()
	if !term.Known(os.Getenv("WHALE_COLOR")) {
		log.Print("[warn] 环境变量 WHALE_COLOR 请填 auto、always 或 never，现在按 auto 处理")
	}
	os.Exit(Finish(Execute(os.Args[1:]), os.Stderr))
}

// Finish turns the outcome of a command into the exit status of the process.
// Asking for help is not a failure. What the status means is in exit.go.
func Finish(e error, w io.Writer) int {
	var told *exit.Said
	var lost *misread
	p := term.For(w)
	switch {
	case e == nil, errors.Is(e, flag.ErrHelp):
		return 0
	case errors.Is(e, exit.ErrSaid):
		return exit.Failed
	case errors.As(e, &told):
		return told.Status
	case errors.As(e, &lost):
		_, _ = fmt.Fprintln(w, lost.text(p))
	default:
		_, _ = fmt.Fprintln(w, p.Lead(term.Bad, e.Error()))
	}
	// A command that finds nobody signed in may have been meant for the
	// machine's service, and run without the rights that takes.
	if note := platform.MachineNote(); note != "" && errors.Is(e, agent.ErrNotEnrolled) {
		_, _ = fmt.Fprintln(w, p.Prose(note))
	}
	return ExitStatus(e)
}

// misread is a command there is none of, answered with those there are. The
// list is laid out for the stream it goes to, which Finish knows.
type misread struct {
	what string // what was wrong, "" when nothing was written at all
	list func(term.Paint) string
}

func (e *misread) Error() string { return e.text(term.Paint{}) }

func (e *misread) text(p term.Paint) string {
	if e.what == "" {
		return e.list(p)
	}
	return p.Lead(term.Bad, e.what) + "\n\n" + e.list(p)
}

// parse reads the options of a command. Asked for help it prints what the
// command is for and what it takes, and reports flag.ErrHelp, which nothing
// treats as a failure.
func parse(f *flag.FlagSet, args []string) error {
	f.SetOutput(io.Discard)
	e := f.Parse(args)
	switch {
	case errors.Is(e, flag.ErrHelp):
		p := term.For(os.Stdout)
		if g, ok := guides[f.Name()]; ok {
			fmt.Printf("%s\n\n%s。\n", usage(p, g.use), g.about)
			if g.more != "" {
				fmt.Println(p.Prose(g.more))
			}
		} else {
			fmt.Println(usage(p, f.Name()+" [选项]"))
		}
		var list bytes.Buffer
		f.SetOutput(&list)
		if f.PrintDefaults(); list.Len() > 0 {
			fmt.Printf("\n%s：\n%s", p.Bold("选项"), options(p, list.String()))
		}
		return flag.ErrHelp
	case e != nil:
		return exit.Misuse("选项不对：%v\n查看可用的选项：whale %s -h", e, f.Name())
	}
	return nil
}

// leading reads the options that stand in front of the command, in any order.
func leading(args []string) ([]string, error) {
	for {
		rest, e := term.Take(platform.TakeScope(args))
		if e != nil || len(rest) == len(args) {
			return rest, e
		}
		args = rest
	}
}

func Execute(args []string) error {
	args, e := leading(args)
	if e != nil {
		return e
	}
	if len(args) == 0 {
		return &misread{"", usageText}
	}
	// What these two say goes into a log sooner or later, whatever the
	// environment they are started in asks of programs people look at.
	if args[0] == "daemon" || args[0] == "run" {
		term.Asked = term.Never
	}
	switch cmd := args[0]; {
	case cmd == "--version" || cmd == "-v":
		showVersion()
		return nil
	case cmd == "version":
		f := flag.NewFlagSet("version", flag.ContinueOnError)
		asJSON := f.Bool("json", false, "以 JSON 输出")
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if *asJSON {
			return emit(versionInfo())
		}
		showVersion()
		return nil
	case cmd == "help" || cmd == "--help" || cmd == "-h":
		if len(args) > 1 {
			// "whale help service add" is "whale service add -h".
			return Execute(append(slices.Clone(args[1:]), "-h"))
		}
		fmt.Println(usageText(term.For(os.Stdout)))
		return nil
	case cmd == "doctor" || managed(cmd):
		// Asking for help changes nothing and is allowed to everybody.
		if !slices.ContainsFunc(args[1:], func(a string) bool { return a == "-h" || a == "--help" || a == "-help" }) {
			if e := platform.EnterScope(cmd == "daemon" && !slices.Contains(args[1:], "--check")); e != nil {
				return e
			}
			defer platform.LeaveScope()
		}
		return command(args)
	case cmd == "join":
		return exit.Misuse("whale join 在 0.4 里没有了：它只存在于没有发布过的 0.3 开发版。\n现在两台电脑都用 whale login 登录；提供服务的一台运行 whale service add，访问的一台运行 whale connect")
	}
	return byHand(args)
}

// byHand runs the commands that work on a configuration somebody keeps
// themselves: a relay of their own, or a tunnel set up with certificates they
// issued. They are what 0.2 had, and they take the same files.
func byHand(args []string) error {
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	cmd := args[0]
	var o tunnel.Options
	if cmd == "init" || cmd == "issue" {
		f.StringVar(&o.Dir, "dir", "kit", "新目录")
		f.StringVar(&o.Server, "server", "127.0.0.1:24443", "中继域名或 IP 加端口")
		f.StringVar(&o.Local, "local", "127.0.0.1:17681", "接入端监听地址")
		f.StringVar(&o.Target, "target", "", "被连接的电脑批准的固定服务 host:port")
		f.StringVar(&o.Route, "route", "orca", "隧道 ID")
		f.StringVar(&o.Alt, "alt", "", "relay 证书额外包含的域名或 IP，逗号分隔")
		if cmd == "init" {
			f.StringVar(&o.Listen, "listen", "127.0.0.1:24443", "中继监听地址")
			f.StringVar(&o.Admin, "admin", "127.0.0.1:19441", "管理回环地址")
			f.StringVar(&o.Hub, "hub", "", "带门户的中继：门户的访问地址，例如 https://bridge.example.com")
			f.StringVar(&o.Web, "web", "127.0.0.1:19480", "带门户的中继：门户监听的回环地址")
		} else {
			f.StringVar(&o.ID, "id", "", "新身份 ID")
			f.StringVar(&o.CA, "ca", "", "离线 CA 目录")
			f.StringVar(&o.Role, "role", "", "device、access 或 relay")
		}
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("多余参数，请查看 -h")
		}
		if cmd == "init" && o.Hub != "" {
			return hub.Initialize(o)
		}
		if cmd == "init" {
			return tunnel.Initialize(o)
		}
		if o.CA == "" {
			return errors.New("ca 需要指定离线 CA 目录")
		}
		ca, e := tunnel.OpenCA(o.CA)
		if e != nil {
			return e
		}
		p, e := tunnel.Issue(o, ca)
		if e == nil {
			fmt.Printf("pins.%s = %s\n", o.ID, p)
		}
		return e
	}
	if !slices.Contains([]string{"doctor", "probe", "check", "health", "diagnose", "run"}, cmd) {
		return &misread{"没有 " + platform.Plain(cmd) + " 这个命令。", usageText}
	}
	path := f.String("config", "bridge.yaml", "配置文件")
	container := f.Bool("container", false, "仅限专用 Docker bridge 网络的中继")
	if e := parse(f, args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("多余参数，请查看 -h")
	}
	s, e := tunnel.Load(*path)
	if e != nil {
		return e
	}
	switch cmd {
	case "doctor":
		return tunnel.Doctor(s)
	case "probe":
		if s.Role != "device" {
			return errors.New("probe 仅使用 device 的固定目标")
		}
		for i, r := range s.Routes {
			c, e := net.DialTimeout("tcp", r.Target, s.Dial)
			if e != nil {
				return fmt.Errorf("routes[%d].target 不可达，请检查服务、端口和网络命名空间", i)
			}
			c.Close()
			fmt.Printf("routes[%d] %s\n", i, term.For(os.Stdout).OK("TCP 可达"))
		}
		return nil
	case "check":
		fmt.Printf("%s，角色 %s，隧道 %d，证书到期 %s\n", term.For(os.Stdout).OK("配置有效"), s.Role, len(s.Routes), s.Leaf.NotAfter.Format("2006-01-02"))
		if p := hub.SettingsOf(s); p != nil {
			sign, store := "未配置（填好 github.client_id 和 github.secret 后才能登录）", "自带 SQLite"
			if p.Secret != "" {
				sign = "已配置"
			}
			if p.DSN != "" {
				store = "PostgreSQL"
			}
			fmt.Printf("门户 %s，监听 %s，GitHub 登录%s，数据库 %s\n", p.Origin, p.Listen, sign, store)
			if len(p.Aliases) > 0 {
				fmt.Printf("以前的地址 %s：登录过的电脑在这些地址上照常被认可，页面转到现在的地址\n", strings.Join(p.Aliases, "、"))
			}
			if open, plans, packs := p.Shop(); open || plans+packs > 0 {
				how := "没有接入支付平台：只能由管理员发给账号"
				if open {
					how = "已接入易支付：账号可以在网页上购买"
				}
				fmt.Printf("套餐 %d 个，流量包 %d 个，%s\n", plans, packs, how)
			}
		}
		return nil
	case "health", "diagnose":
		return tunnel.Inspect(s, cmd)
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return tunnel.Run(ctx, s, *path, *container)
	}
	return &misread{"", usageText}
}

// showVersion prints which version this is. Installers, the scripts that
// release and deploy, and an earlier version about to be replaced by this one
// run "whale version" in whatever environment the person is in, and take the
// line apart. So what the environment asks of every program does not count
// here: the line has a style where a terminal shows it, or where this very
// command was told so.
func showVersion() {
	line := version.Banner()
	if term.Asked == term.Always || platform.Terminal(os.Stdout) {
		p, name := term.For(os.Stdout), "WhaleBridge "+version.Current
		line = p.Bold(name) + p.Dim(strings.TrimPrefix(line, name))
	}
	fmt.Println(line)
}

// ExitStatus turns the outcome of a command into the exit status of the
// process. Asking for help is not a failure.
func ExitStatus(e error) int {
	var use *exit.UsageError
	var lost *misread
	var fail *agent.APIError
	var off *agent.OfflineError
	var denied *platform.DeniedError
	var own *exit.StatusError
	switch {
	case e == nil, errors.Is(e, flag.ErrHelp):
		return 0
	case errors.As(e, &own):
		return own.Status
	case errors.As(e, &use), errors.As(e, &lost):
		return exit.Usage
	case errors.As(e, &denied):
		return exit.Denied
	case errors.Is(e, agent.ErrNotEnrolled), errors.Is(e, agent.ErrLoggedOut):
		return exit.SignedOut
	case errors.As(e, &off):
		return exit.Offline
	case errors.As(e, &fail):
		switch fail.Status {
		case 401, 403:
			return exit.Denied
		case 404, 410:
			return exit.NotFound
		case 409:
			return exit.Conflict
		case 422:
			return exit.Usage
		case 429, 502, 503, 504:
			return exit.Offline
		}
	}
	return exit.Failed
}
