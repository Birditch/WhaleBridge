package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/orca"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/version"
)

// The command line of a signed-in computer. Every command here does what its
// name says against the hub, the relay or this computer; none is a stub.
//
// What a command prints goes to standard output, what went wrong to standard
// error. With --json the output is one JSON document. The exit status says
// what kind of failure it was, so that a script need not read the words.

// ExitStatus turns the outcome of a command into the exit status of the
// process. Asking for help is not a failure.
func ExitStatus(e error) int {
	var use *exit.UsageError
	var fail *agent.APIError
	var off *agent.OfflineError
	var denied *platform.DeniedError
	switch {
	case e == nil, errors.Is(e, flag.ErrHelp):
		return 0
	case errors.As(e, &use):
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

// guide is what a command says about itself when asked.
type guide struct {
	use   string // how it is written, after "whale"
	about string // what it does, in a line
	more  string // what else is worth knowing
}

var guides = map[string]guide{
	"login":     {"login [选项]", "把这台电脑登录到门户，并让它在后台保持连接", "第一次会打开浏览器，用 GitHub 登录并确认。没有浏览器的机器会给出一个地址，用别的设备打开即可。\n脚本里可以把 API 密钥放进环境变量 WHALE_KEY（需要 enroll 权限），不必打开浏览器。"},
	"up":        {"up [模板] [端口|主机:端口] [选项]", "登录、保持连接，并可顺带接出一个服务", "不带参数时和 whale login 一样。带模板时，登录后把那个服务接出去（已经有了就不重复添加），例如：\n  whale up orca\n  whale up web 3000"},
	"logout":    {"logout [--force]", "退出登录：吊销这台电脑的密钥，设备和服务留在账号里", "本机只删除密钥。各个服务接到哪里的设置留着，重新 whale login 之后接着用。\n要把设备从账号里彻底移除并清理本机，用 whale uninstall。"},
	"setup":     {"setup", "一步一步完成登录和第一个服务", ""},
	"status":    {"status [--json]", "这台设备和它提供的服务现在怎么样", "状态取自门户：它反映的是中继实际看到的情况，而不只是本机进程是否在运行。"},
	"doctor":    {"doctor [--json]", "逐层检查：后台服务、登录、门户、中继、每个服务的目标和端到端通路", "有一项不通过时退出状态非 0。给手工配置的接入端用：whale doctor -config <文件>"},
	"netcheck":  {"netcheck [--json]", "检查这台电脑到门户和中继的网络：DNS、TCP、TLS、时钟、IPv4/IPv6", "不需要登录。登录后还会用这台电脑的证书和中继握手一次。"},
	"ping":      {"ping <服务> [-c 次数] [--json]", "端到端探测一个服务：经过中继、对方设备，直到它的目标端口", "服务可以写名字、设备名/名字，或服务 ID。探测不传输任何业务数据。\n对自己提供的服务，由中继发起探测；对别的设备提供的服务，从这台电脑发起，和 whale connect 走同一条路。"},
	"connect":   {"connect <服务> [--listen 地址 | --stdio]", "接上账号里另一台设备提供的私有服务", "默认在本机开一个回环端口，连它就是连那个服务：\n  whale connect db --listen 127.0.0.1:5432\n--stdio 把这一条连接接到标准输入输出，给 ssh 的 ProxyCommand 用：\n  ssh -o ProxyCommand='whale connect ssh --stdio' user@host\n只有被服务列进允许名单的设备才接得上，中继逐条连接核对。"},
	"pair":      {"pair [--mobile] [-- 传给 orca 的选项]", "让 Orca 生成带有这台电脑地址的访问链接（Orca 模板的辅助命令）", ""},
	"start":     {"start", "启动后台服务，并让它在登录系统时自动启动", ""},
	"stop":      {"stop", "停止后台服务，取消自动启动（登录保留）", "whale down 是它的别名。"},
	"restart":   {"restart", "重新启动后台服务", "进行中的连接会断开一次。"},
	"logs":      {"logs [-n 行数] [-f]", "查看后台服务的日志", ""},
	"update":    {"update [--check] [--auto on|off]", "更新到最新版本，或设置是否自动更新", ""},
	"uninstall": {"uninstall [--yes]", "把这台设备从账号里移除，并删除本程序在这台电脑上的全部文件", ""},
	"version":   {"version [--json]", "显示版本", ""},

	"device":        {"device <list|info|rename|revoke>", "账号里的设备", ""},
	"device list":   {"device list [--json]", "列出账号里的全部设备和它们提供的服务", ""},
	"device info":   {"device info [设备] [--json]", "一台设备的详细情况，默认是这一台", ""},
	"device rename": {"device rename <新名字>", "给这台设备改名", "名字是账号里用来指代设备的，例如 whale connect 设备名/服务名。"},
	"device revoke": {"device revoke [设备] [--yes]", "吊销一台设备的密钥：它立刻断开，设备和服务留在账号里等待重新登录", "不写设备时吊销的是这一台，等同于 whale logout。\n吊销别的设备需要账号的凭据：把带 manage 权限的 API 密钥放进环境变量 WHALE_KEY，或者在控制台里操作。\n一台设备的密钥证明不了账号主人的意图，所以设备之间不能互相吊销。"},

	"service":           {"service <add|list|info|update|enable|disable|remove|address|templates>", "这台设备提供的服务", ""},
	"service add":       {"service add <模板> [端口|主机:端口] [选项]", "把这台电脑上的一个服务接出去", "模板决定协议和默认的访问方式，见 whale service templates。例如：\n  whale service add ssh\n  whale service add web 3000\n  whale service add tcp 5432 --name db\n目标默认只能是这台电脑自己（127.0.0.1）。确实要接局域网里另一台设备上的服务，加 --allow-lan；\n公网地址、链路本地地址永远不行。鲸桥不会扫描或自动发现任何服务，只接你写明的这一个。\n访问方式：private 私有（默认）；login 浏览器登录后访问；link 凭地址访问；public 公开，需要 --yes 确认。"},
	"service list":      {"service list [--all] [--json]", "列出这台设备提供的服务；--all 列出账号里所有设备的", ""},
	"service info":      {"service info <服务> [--json]", "一个服务的详细情况", ""},
	"service update":    {"service update <服务> [选项]", "修改一个服务：名字、访问方式、允许名单、目标", "放宽访问方式、放宽允许名单只能在提供它的设备上做，控制台和 API 密钥只能收紧。"},
	"service enable":    {"service enable <服务>", "恢复一个暂停的服务", ""},
	"service disable":   {"service disable <服务>", "暂停一个服务：进行中的连接断开，地址保留", ""},
	"service remove":    {"service remove <服务> [--yes]", "移除一个服务，它的地址随之作废", ""},
	"service address":   {"service address <服务> [--renew]", "显示一个服务的地址；--renew 换一个新的，旧的立刻作废", ""},
	"service templates": {"service templates [--json]", "列出可用的模板", ""},

	"relay":        {"relay <list|status>", "中继节点", ""},
	"relay list":   {"relay list [--json]", "列出门户交给这台设备使用的中继", "现在每个门户只有一台中继，就是门户所在的那一台。列表是为多节点预留的形状。"},
	"relay status": {"relay status [--json]", "从这台电脑测量到中继的连接：TCP、TLS、往返时间", ""},
}

// groups is the order the commands are shown in.
var groups = []struct {
	title string
	names []string
}{
	{"开始", []string{"login", "up", "setup", "logout"}},
	{"服务", []string{"service add", "service list", "service info", "service update", "service enable", "service disable", "service remove", "service address", "service templates"}},
	{"访问", []string{"connect", "ping", "pair"}},
	{"设备", []string{"device list", "device info", "device rename", "device revoke"}},
	{"后台服务", []string{"start", "stop", "restart", "logs", "status"}},
	{"诊断", []string{"doctor", "netcheck", "relay list", "relay status"}},
	{"维护", []string{"update", "uninstall", "version"}},
}

func usageText() string {
	var b strings.Builder
	b.WriteString("鲸桥 WhaleBridge：把一台电脑上的服务安全地接给你的其他设备。\n\n用法：whale <命令> [参数]\n")
	for _, g := range groups {
		b.WriteString("\n" + g.title + "\n")
		for _, n := range g.names {
			fmt.Fprintf(&b, "  whale %-22s %s\n", strings.Fields(guides[n].use)[0]+subOf(n), guides[n].about)
		}
	}
	b.WriteString("\n每条命令都可以加 -h 查看用法，多数可以加 --json 输出给程序读。\n")
	b.WriteString("自建中继与手工配置：whale init | issue | run | check | health | diagnose | probe（见文档）。\n")
	b.WriteString("文档：https://github.com/Birditch/WhaleBridge")
	return b.String()
}

func subOf(name string) string {
	if _, sub, ok := strings.Cut(name, " "); ok {
		return " " + sub
	}
	return ""
}

func groupText(group string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "用法：whale %s\n%s\n\n", guides[group].use, guides[group].about)
	for _, g := range groups {
		for _, n := range g.names {
			if strings.HasPrefix(n, group+" ") {
				fmt.Fprintf(&b, "  whale %-22s %s\n", n, guides[n].about)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// scan reads the options of a command wherever they stand among its
// arguments, and returns the arguments that are not options. Everything after
// a lone -- is left as it is.
func scan(f *flag.FlagSet, args []string) ([]string, error) {
	var opts, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		opts = append(opts, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		if fl := f.Lookup(name); fl != nil {
			if b, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				opts = append(opts, args[i])
			}
		}
	}
	if e := parse(f, opts); e != nil {
		return nil, e
	}
	return rest, nil
}

// emit prints one JSON document.
func emit(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }

// confirm asks a yes-or-no question of the person at the terminal. Where
// there is nobody to ask, the answer is no and the caller says which option
// would have said yes.
func confirm(question string) bool {
	if !agent.Interactive() {
		return false
	}
	fmt.Print(question + " [y/N] ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes"
}

// signedIn opens this computer for a command that needs it signed in.
func signedIn() (*agent.Machine, error) {
	dir, e := platform.StateDir()
	if e != nil {
		return nil, e
	}
	return agent.OpenMachine(dir)
}

// verb is one command: it is given what stands after its name.
type verb func(ctx context.Context, args []string) error

func verbs() map[string]verb {
	return map[string]verb{
		"login": cmdLogin, "up": cmdUp, "logout": cmdLogout, "setup": cmdSetup, "status": cmdStatus,
		"start": cmdStart, "stop": cmdStop, "down": cmdStop, "restart": cmdRestart, "logs": cmdLogs,
		"doctor": cmdDoctor, "netcheck": cmdNetcheck, "ping": cmdPing, "connect": cmdConnect, "pair": cmdPair,
		"uninstall": cmdUninstall,
		"update": func(ctx context.Context, args []string) error {
			return updateCommand(ctx, flag.NewFlagSet("update", flag.ContinueOnError), args)
		},
		"daemon": func(ctx context.Context, args []string) error {
			// Not among the commands a person is shown: the running version asks
			// a new one this before it lets itself be replaced.
			if len(args) == 1 && args[0] == "--check" {
				return agent.SelfCheck(ctx)
			}
			if e := parse(flag.NewFlagSet("daemon", flag.ContinueOnError), args); e != nil {
				return e
			}
			return agent.Daemon(ctx)
		},
		"device list": cmdDeviceList, "device info": cmdDeviceInfo, "device rename": cmdDeviceRename, "device revoke": cmdDeviceRevoke,
		"service add": cmdServiceAdd, "service list": cmdServiceList, "service info": cmdServiceInfo, "service update": cmdServiceUpdate,
		"service enable":    func(ctx context.Context, a []string) error { return cmdServicePause(ctx, "service enable", a, false) },
		"service disable":   func(ctx context.Context, a []string) error { return cmdServicePause(ctx, "service disable", a, true) },
		"service remove":    cmdServiceRemove,
		"service address":   cmdServiceAddress,
		"service templates": cmdServiceTemplates,
		"relay list":        cmdRelayList, "relay status": cmdRelayStatus,
	}
}

// managed reports whether a word is one of the commands of a signed-in
// computer, as opposed to those that work on a configuration file.
func managed(cmd string) bool {
	if cmd == "device" || cmd == "service" || cmd == "relay" || cmd == "daemon" || cmd == "down" {
		return true
	}
	_, ok := guides[cmd]
	return ok
}

// command runs one of the commands of a signed-in computer.
func command(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, rest, table := args[0], args[1:], verbs()
	if cmd == "device" || cmd == "service" || cmd == "relay" {
		if len(rest) == 0 || rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
			fmt.Println(groupText(cmd))
			if len(rest) == 0 {
				return exit.Misuse("请写明要做什么，例如 whale %s list", cmd)
			}
			return flag.ErrHelp
		}
		run := table[cmd+" "+rest[0]]
		if run == nil {
			return exit.Misuse("没有 whale %s %s 这个命令。\n\n%s", cmd, platform.Plain(rest[0]), groupText(cmd))
		}
		return run(ctx, rest[1:])
	}
	if run := table[cmd]; run != nil {
		return run(ctx, rest)
	}
	return exit.Misuse("没有 %s 这个命令。\n\n%s", platform.Plain(cmd), usageText())
}

// --- signing in and out ---------------------------------------------------------------------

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

func cmdPair(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("pair", flag.ContinueOnError)
	mobile := f.Bool("mobile", false, "给手机生成二维码")
	if e := parse(f, args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return e
		}
		// An option this command does not have was most likely meant for
		// orca. Which ones orca has is not for this program to know: it only
		// says where they go.
		own, rest := []string{"whale", "pair"}, []string{"--"}
		for _, a := range args {
			switch a {
			case "-mobile", "--mobile":
				own = append(own, a)
			case "--":
			default:
				rest = append(rest, platform.Plain(a))
			}
		}
		return exit.Misuse("%v\n要传给 orca 的选项请写在 -- 之后：%s", e, strings.Join(append(own, rest...), " "))
	}
	return orca.Pair(ctx, *mobile, f.Args())
}

func cmdUninstall(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	yes := f.Bool("yes", false, "不询问，直接卸载")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale uninstall -h")
	}
	if !*yes {
		if !agent.Interactive() {
			return exit.Misuse("卸载会把这台设备从账号里移除，它提供的服务和地址全部作废。确认要继续，请加 --yes")
		}
		if !confirm("这会把这台设备从账号里移除（它提供的服务和地址全部作废），并删除本程序的全部文件。继续吗？") {
			return errors.New("已取消，什么都没有改动")
		}
	}
	done, trouble, next := agent.Purge(ctx, false)
	for _, line := range done {
		fmt.Println(line)
	}
	if len(done) == 0 && len(trouble) == 0 {
		fmt.Println("这台电脑上没有需要清理的东西。")
	}
	for _, line := range trouble {
		fmt.Println("没有完成：" + line)
	}
	for _, line := range next {
		fmt.Println("下一步：" + line)
	}
	if len(trouble) > 0 {
		// Each line has said what is left. The command still did not do all it
		// was asked to.
		return exit.ErrSaid
	}
	return nil
}

// cmdSetup walks somebody through signing in and offering a first service.
// It asks, and then does exactly what the commands it names would do.
func cmdSetup(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("setup", flag.ContinueOnError)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale setup -h")
	}
	if !agent.Interactive() {
		return exit.Misuse("whale setup 需要在终端里一步一步回答。脚本里请直接用 whale login 和 whale service add")
	}
	in := bufio.NewReader(os.Stdin)
	ask := func(question, fallback string) string {
		if fallback != "" {
			fmt.Printf("%s [%s] ", question, fallback)
		} else {
			fmt.Print(question + " ")
		}
		line, _ := in.ReadString('\n')
		if line = strings.TrimSpace(line); line == "" {
			return fallback
		}
		return line
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	fmt.Println("第 1 步：登录这台电脑。")
	if _, e = agent.OpenMachine(dir); e != nil {
		if !errors.Is(e, agent.ErrNotEnrolled) && !errors.Is(e, agent.ErrLoggedOut) {
			return e
		}
		if _, e = agent.Login(ctx, agent.LoginOptions{Say: func(format string, a ...any) { fmt.Printf(format+"\n", a...) }}); e != nil {
			return e
		}
	} else {
		fmt.Println("  已经登录，跳过。")
	}
	fmt.Println("\n第 2 步：把这台电脑上的一个服务接出去。可用的模板：")
	for _, t := range templates.All {
		fmt.Printf("  %-6s %s\n", t.Name, t.About)
	}
	name := ask("\n要接出哪一种？直接回车跳过：", "")
	if name == "" {
		fmt.Println("没有添加服务。之后随时可以运行 whale service add <模板>。")
		return nil
	}
	if !templates.Known(name) {
		return exit.Misuse("没有 %s 这个模板", platform.Plain(name))
	}
	t := templates.Of(name)
	hint := ""
	if t.Port != 0 {
		hint = fmt.Sprint(t.Port)
	}
	target := ask("它在这台电脑上的端口：", hint)
	m, e := signedIn()
	if e != nil {
		return e
	}
	added, e := AddService(ctx, m, AddOptions{Template: t.Name, Target: target})
	if e != nil {
		return e
	}
	fmt.Println()
	added.print(os.Stdout)
	fmt.Println("\n第 3 步：检查。运行 whale status 看状态，whale doctor 逐层检查。")
	return nil
}

// --- the background service ---------------------------------------------------------------------

func cmdStart(ctx context.Context, args []string) error {
	if e := noArgs("start", args); e != nil {
		return e
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	m, e := agent.OpenMachine(dir)
	if e != nil {
		return e
	}
	if e = agent.Certified(ctx, m, func(format string, a ...any) { fmt.Printf(format+"\n", a...) }); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	agent.Park(dir, "")
	if e = b.Ensure(); e != nil {
		if errors.Is(e, platform.ErrNoService) {
			return fmt.Errorf("%w。\n请让下面这条命令一直运行（例如放进你自己的服务管理器）：\n  %s daemon", e, platform.Quoted(b.Exe))
		}
		return e
	}
	fmt.Println("后台服务已经在运行，登录系统时自动启动。")
	return nil
}

func cmdStop(_ context.Context, args []string) error {
	name := "stop"
	if e := noArgs(name, args); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	// Remembered, so that a later command does not start it again.
	dir, _ := platform.StateDir()
	if dir != "" && (platform.Exists(filepath.Join(dir, agent.StateName)) || platform.Exists(filepath.Join(dir, "join.json"))) {
		agent.Park(dir, agent.ParkedStopped)
	}
	// A whale daemon somebody runs by hand is not this command's to stop, and
	// the computer stays connected through it. That is said, and is not passed
	// off as done.
	byHand := "这台设备还在线：有一个手动运行的 whale daemon，它不归后台服务管。请在运行它的地方结束它（例如按 Ctrl-C）"
	installed, running, _ := b.State()
	gone, e := b.Remove(false)
	// Said only once it is true: the service manager is asked again.
	if still, alive, _ := b.State(); e == nil && (still || alive) {
		e = errors.New("后台服务还在，没有停掉。请再运行一次 whale stop")
	}
	if e != nil {
		for _, f := range gone {
			fmt.Println("已删除 " + f)
		}
		return fmt.Errorf("后台服务没有完全停止：\n%w", e)
	}
	if !installed && !running {
		if agent.Working(dir) {
			return errors.New("这台电脑没有装后台服务，没有需要停止的。" + byHand)
		}
		fmt.Println("后台服务本来就没有安装，没有需要停止的。登录还在，whale start 随时恢复。")
		return nil
	}
	fmt.Println("已停止后台服务，并取消登录时自动启动。登录还在，whale start 随时恢复。")
	if agent.Working(dir) {
		return errors.New(byHand)
	}
	return nil
}

func cmdRestart(ctx context.Context, args []string) error {
	if e := noArgs("restart", args); e != nil {
		return e
	}
	if _, e := signedIn(); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	if e = b.Restart(); e != nil {
		return e
	}
	dir, _ := platform.StateDir()
	agent.Park(dir, "")
	fmt.Println("后台服务已经重新启动。")
	return nil
}

func noArgs(name string, args []string) error {
	rest, e := scan(flag.NewFlagSet(name, flag.ContinueOnError), args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale %s -h", name)
	}
	return nil
}

func cmdLogs(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("logs", flag.ContinueOnError)
	n := f.Int("n", 80, "显示最后多少行")
	follow := f.Bool("f", false, "持续显示新写入的内容，Ctrl-C 结束")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 || *n < 0 || *n > 100000 {
		return exit.Misuse("请查看 whale logs -h")
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	if b.System == "linux" || b.System == "linux-system" {
		// The journal keeps the log there, and its own tool reads it best.
		argv := []string{"--user", "-u", platform.ServiceUnit, "-n", fmt.Sprint(*n), "--no-pager"}
		if b.Machine() {
			argv = argv[1:]
		}
		if *follow {
			argv = append(argv, "-f")
		}
		cmd := exec.CommandContext(ctx, "journalctl", argv...) //nolint:gosec // G204: the system's journal reader, by name, with arguments this program composes
		if platform.Elevate != nil {
			platform.Elevate(cmd)
		}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if e = cmd.Run(); e != nil && ctx.Err() == nil {
			return errors.New("没能读取日志。可以直接运行：" + b.Logs())
		}
		return nil
	}
	path := platform.LogPathFor(b.Dir)
	file, e := os.Open(path)
	if errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("还没有日志（%s）。后台服务启动过之后才会有", path)
	}
	if e != nil {
		return fmt.Errorf("日志 %s 无法读取", path)
	}
	defer file.Close()
	if e = tail(file, os.Stdout, *n); e != nil || !*follow {
		return e
	}
	// The service cuts its log back when it grows too long. A file that got
	// shorter is read from its start again.
	at, _ := file.Seek(0, io.SeekCurrent)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
		st, e := file.Stat()
		if e != nil {
			return nil
		}
		if st.Size() < at {
			at, _ = file.Seek(0, io.SeekStart)
		}
		copied, _ := io.Copy(os.Stdout, file)
		at += copied
	}
}

// tail copies the last n lines of a file and leaves it positioned at its end.
func tail(file *os.File, w io.Writer, n int) error {
	st, e := file.Stat()
	if e != nil {
		return e
	}
	const chunk = 64 << 10
	var buf []byte
	for at := st.Size(); at > 0 && strings.Count(string(buf), "\n") <= n; {
		step := min(int64(chunk), at)
		at -= step
		part := make([]byte, step)
		if _, e = file.ReadAt(part, at); e != nil && !errors.Is(e, io.EOF) {
			return e
		}
		buf = append(part, buf...)
	}
	lines := strings.SplitAfter(string(buf), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	_, e = io.WriteString(w, strings.Join(lines, ""))
	_, _ = file.Seek(0, io.SeekEnd)
	return e
}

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
		fmt.Printf("已更新到 %s。后台服务会在没有人连接时自动换用新版本，通常在一两分钟内。\n", r.Version)
		if m != nil {
			fmt.Printf("原来的 %s 先留着：新版本连上服务器后删除，一直连不上就自动换回。\n", version.Current)
		}
	}
	return nil
}
