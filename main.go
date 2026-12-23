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

var version = "0.3.0"

// revision names the source a release was built from. The build fills it in.
var revision = ""

func main() { os.Exit(finish(execute(os.Args[1:]), os.Stderr)) }

// errSaid ends a command that has already told the person what went wrong.
var errSaid = errors.New("已经说明")

// finish turns the outcome of a command into the exit status of the process.
// Asking for help is not a failure.
func finish(e error, w io.Writer) int {
	switch {
	case e == nil, errors.Is(e, flag.ErrHelp):
		return 0
	case errors.Is(e, errSaid):
		return 1
	}
	_, _ = fmt.Fprintln(w, e)
	return 1
}

// parse reads the options of a command. Asked for help it prints them and
// reports flag.ErrHelp, which nothing treats as a failure.
func parse(f *flag.FlagSet, args []string) error {
	f.SetOutput(io.Discard)
	e := f.Parse(args)
	switch {
	case errors.Is(e, flag.ErrHelp):
		f.SetOutput(os.Stdout)
		fmt.Printf("用法：whale %s [选项]\n", f.Name())
		f.PrintDefaults()
		return flag.ErrHelp
	case e != nil:
		return fmt.Errorf("选项不对：%w\n查看可用的选项：whale %s -h", e, f.Name())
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
	if len(args) == 0 {
		return errors.New(usage)
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	cmd := args[0]
	var o options
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println(banner())
		return nil
	case "help", "--help", "-h":
		fmt.Println(usage)
		return nil
	case "up", "pair", "status", "down", "update", "uninstall", "daemon":
		return command(args)
	}
	if cmd == "join" {
		var j joinOptions
		f.StringVar(&j.hub, "hub", "", "门户地址，例如 https://bridge.example.com")
		f.StringVar(&j.bridge, "bridge", "", "隧道名称，没有会自动创建")
		f.StringVar(&j.role, "role", "", "device（被访问的电脑）或 access（发起访问的电脑）")
		f.StringVar(&j.target, "target", "", "device：本机要接出去的固定服务 host:port")
		f.StringVar(&j.local, "local", "127.0.0.1:17681", "access：本机监听地址")
		f.StringVar(&j.dir, "dir", "", "配置目录，默认 ~/.config/whalebridge/<角色>")
		f.StringVar(&j.label, "label", "", "这台电脑在面板里显示的名字，默认取主机名")
		f.BoolVar(&j.replace, "replace", false, "替换隧道上已有的设备端，或同名的接入端；旧的立即失效")
		if e := parse(f, args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("多余参数，请查看 -h")
		}
		return join(j)
	}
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
		return errors.New("没有 " + plain(cmd) + " 这个命令。\n\n" + usage)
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
	return errors.New(usage)
}
