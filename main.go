package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"syscall"
)

var version = "0.4.0"

// revision names the source a release was built from. The build fills it in.
var revision = ""

func main() {
	setupLog()
	os.Exit(finish(execute(os.Args[1:]), os.Stderr))
}

// errSaid ends a command that has already told the person what went wrong.
var errSaid = errors.New("已经说明")

// finish turns the outcome of a command into the exit status of the process.
// Asking for help is not a failure. What the status means is in cli.go.
func finish(e error, w io.Writer) int {
	var told *said
	switch {
	case e == nil, errors.Is(e, flag.ErrHelp):
		return 0
	case errors.Is(e, errSaid):
		return exitFailed
	case errors.As(e, &told):
		return told.status
	}
	_, _ = fmt.Fprintln(w, e)
	return exitStatus(e)
}

// parse reads the options of a command. Asked for help it prints what the
// command is for and what it takes, and reports flag.ErrHelp, which nothing
// treats as a failure.
func parse(f *flag.FlagSet, args []string) error {
	f.SetOutput(io.Discard)
	e := f.Parse(args)
	switch {
	case errors.Is(e, flag.ErrHelp):
		f.SetOutput(os.Stdout)
		if g, ok := guides[f.Name()]; ok {
			fmt.Printf("用法：whale %s\n\n%s。\n", g.use, g.about)
			if g.more != "" {
				fmt.Println(g.more)
			}
		} else {
			fmt.Printf("用法：whale %s [选项]\n", f.Name())
		}
		any := false
		f.VisitAll(func(*flag.Flag) { any = true })
		if any {
			fmt.Println("\n选项：")
			f.PrintDefaults()
		}
		return flag.ErrHelp
	case e != nil:
		return misuse("选项不对：%v\n查看可用的选项：whale %s -h", e, f.Name())
	}
	return nil
}

// banner is the line "version" prints. Scripts read the first two words.
func banner() string {
	s := "WhaleBridge " + version
	if revision != "" {
		s += " (" + revision + ")"
	}
	return s + " " + runtime.GOOS + " " + runtime.GOARCH + " " + runtime.Version()
}

func execute(args []string) error {
	if args = takeScope(args); len(args) == 0 {
		return misuse("%s", usageText())
	}
	switch cmd := args[0]; {
	case cmd == "--version" || cmd == "-v":
		fmt.Println(banner())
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
		fmt.Println(banner())
		return nil
	case cmd == "help" || cmd == "--help" || cmd == "-h":
		if len(args) > 1 {
			// "whale help service add" is "whale service add -h".
			return execute(append(slices.Clone(args[1:]), "-h"))
		}
		fmt.Println(usageText())
		return nil
	case cmd == "doctor" || managed(cmd):
		// Asking for help changes nothing and is allowed to everybody.
		if !slices.ContainsFunc(args[1:], func(a string) bool { return a == "-h" || a == "--help" || a == "-help" }) {
			if e := enterScope(cmd == "daemon" && !slices.Contains(args[1:], "--check")); e != nil {
				return e
			}
		}
		return command(args)
	case cmd == "join":
		return misuse("whale join 在 0.4 里没有了：它只存在于没有发布过的 0.3 开发版。\n现在两台电脑都用 whale login 登录；提供服务的一台运行 whale service add，访问的一台运行 whale connect")
	}
	return byHand(args)
}

// byHand runs the commands that work on a configuration somebody keeps
// themselves: a relay of their own, or a tunnel set up with certificates they
// issued. They are what 0.2 had, and they take the same files.
func byHand(args []string) error {
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	cmd := args[0]
	var o options
	if cmd == "init" || cmd == "issue" {
		f.StringVar(&o.dir, "dir", "kit", "新目录")
		f.StringVar(&o.server, "server", "127.0.0.1:24443", "中继域名或 IP 加端口")
		f.StringVar(&o.local, "local", "127.0.0.1:17681", "接入端监听地址")
		f.StringVar(&o.target, "target", "", "被连接的电脑批准的固定服务 host:port")
		f.StringVar(&o.route, "route", "orca", "隧道 ID")
		f.StringVar(&o.alt, "alt", "", "relay 证书额外包含的域名或 IP，逗号分隔")
		if cmd == "init" {
			f.StringVar(&o.listen, "listen", "127.0.0.1:24443", "中继监听地址")
			f.StringVar(&o.admin, "admin", "127.0.0.1:19441", "管理回环地址")
			f.StringVar(&o.hub, "hub", "", "带门户的中继：门户的访问地址，例如 https://bridge.example.com")
			f.StringVar(&o.web, "web", "127.0.0.1:19480", "带门户的中继：门户监听的回环地址")
		} else {
			f.StringVar(&o.id, "id", "", "新身份 ID")
			f.StringVar(&o.ca, "ca", "", "离线 CA 目录")
			f.StringVar(&o.role, "role", "", "device、access 或 relay")
		}
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("多余参数，请查看 -h")
		}
		if cmd == "init" && o.hub != "" {
			return initializeHub(o)
		}
		if cmd == "init" {
			return initialize(o)
		}
		if o.ca == "" {
			return errors.New("ca 需要指定离线 CA 目录")
		}
		ca, e := openCA(o.ca)
		if e != nil {
			return e
		}
		p, e := issue(o, ca)
		if e == nil {
			fmt.Printf("pins.%s = %s\n", o.id, p)
		}
		return e
	}
	if !slices.Contains([]string{"doctor", "probe", "check", "health", "diagnose", "run"}, cmd) {
		return misuse("没有 %s 这个命令。\n\n%s", plain(cmd), usageText())
	}
	path := f.String("config", "bridge.yaml", "配置文件")
	container := f.Bool("container", false, "仅限专用 Docker bridge 网络的中继")
	if e := parse(f, args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("多余参数，请查看 -h")
	}
	s, e := load(*path)
	if e != nil {
		return e
	}
	switch cmd {
	case "doctor":
		return doctor(s)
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
			fmt.Printf("routes[%d] TCP 可达\n", i)
		}
		return nil
	case "check":
		fmt.Printf("配置有效，角色 %s，隧道 %d，证书到期 %s\n", s.Role, len(s.Routes), s.leaf.NotAfter.Format("2006-01-02"))
		if p := s.portal; p != nil {
			sign, store := "未配置（填好 github.client_id 和 github.secret 后才能登录）", "自带 SQLite"
			if p.secret != "" {
				sign = "已配置"
			}
			if p.dsn != "" {
				store = "PostgreSQL"
			}
			fmt.Printf("门户 %s，监听 %s，GitHub 登录%s，数据库 %s\n", p.origin, p.Listen, sign, store)
		}
		return nil
	case "health", "diagnose":
		return inspect(s, cmd)
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return run(ctx, s, *path, *container)
	}
	return misuse("%s", usageText())
}
