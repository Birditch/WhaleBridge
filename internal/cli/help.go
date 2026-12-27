package cli

import (
	"fmt"
	"strings"

	"whalebridge/internal/term"
)

// guide is what a command says about itself when asked.
type guide struct {
	use   string // how it is written, after "whale"
	about string // what it does, in a line
	more  string // what else is worth knowing
}

var guides = map[string]guide{
	"login":     {"login [选项]", "把这台电脑登录到门户，并让它在后台保持连接", "第一次会打开浏览器，用 GitHub 登录并确认。没有浏览器的机器会给出一个地址，用别的设备打开即可。\n脚本里可以把 API 密钥放进环境变量 WHALE_KEY（需要 enroll 权限），不必打开浏览器。\n登录时会把这台电脑的基本情况（系统、版本、时区等）告诉门户，出了问题好查原因。想先看发的是什么，运行 whale facts。"},
	"up":        {"up [模板] [端口|主机:端口] [选项]", "登录、保持连接，并可顺带接出一个服务", "不带参数时和 whale login 一样。带模板时，登录后把那个服务接出去，例如：\n  whale up orca\n  whale up web 3000\n已经有用这个模板接出的服务时不重复添加。写的目标和它不一样时不改动它，说明该用哪条命令，并以 7 退出。"},
	"logout":    {"logout [--force]", "退出登录：吊销这台电脑的密钥，设备和服务留在账号里", "本机只删除密钥。各个服务接到哪里的设置留着，重新 whale login 之后接着用。\n要把设备从账号里彻底移除并清理本机，用 whale uninstall。"},
	"setup":     {"setup", "一步一步完成登录和第一个服务", ""},
	"status":    {"status [--json]", "这台设备和它提供的服务现在怎么样", "状态取自门户：它反映的是中继实际看到的情况，而不只是本机进程是否在运行。"},
	"facts":     {"facts [--json]", "这台电脑会告诉门户哪些关于它自己的情况", "登录时发送，以后有变化时由后台服务再发，用来在出问题时查原因。这条命令只是显示，不发送任何东西，没有登录也能用。\n--json 输出的就是发给门户的那一份。"},
	"doctor":    {"doctor [--json]", "逐层检查：后台服务、登录、门户、中继、每个服务的目标和端到端通路", "有一项不通过时退出状态非 0。给手工配置的接入端用：whale doctor -config <文件>"},
	"netcheck":  {"netcheck [--json]", "检查这台电脑到门户和中继的网络：DNS、TCP、TLS、时钟、IPv4/IPv6", "不需要登录。登录后还会用这台电脑的证书和中继握手一次。"},
	"ping":      {"ping <服务> [-c 次数] [--json]", "端到端探测一个服务：经过中继、对方设备，直到它的目标端口", "服务可以写名字、设备名/名字，或服务 ID。探测不传输任何业务数据。\n对自己提供的服务，由中继发起探测；对别的设备提供的服务，从这台电脑发起，和 whale connect 走同一条路。"},
	"connect":   {"connect <服务> [--listen 地址 [--pool 数量] | --stdio] [--direct auto|off|only]", "接上账号里另一台设备提供的私有服务", "默认在本机开一个回环端口，连它就是连那个服务：\n  whale connect db --listen 127.0.0.1:5432\nUDP 服务也一样，开的是 UDP 端口，往它发数据报就是发给那个服务。\n--stdio 把这一条连接接到标准输入输出，给 ssh 的 ProxyCommand 用：\n  ssh -o ProxyCommand='whale connect ssh --stdio' user@host\n--pool 是预先连到中继、随时可用的连接数，默认 4，最多 16。同时新建的连接不超过它时，不用等现连；\n对方设备为这个服务预先保持多少条，由它那一边的 whale service add --pool 决定。\n两台电脑之间打得通时会自动直连，数据不再经过中继；打不通就经中继，用法不变。\n--direct off 只经中继，--direct only 只走直连（直连不成就连不上）。\n只有被服务列进允许名单的设备才接得上，中继逐条连接核对；直连也是先经它核对才安排的。"},
	"pair":      {"pair [--mobile] [-- 传给 orca 的选项]", "让 Orca 生成带有这台电脑地址的访问链接（Orca 模板的辅助命令）", ""},
	"start":     {"start", "启动后台服务，并让它以后自动启动", "你自己的后台服务在你登录系统时启动，系统级的（whale --system start）在开机时启动。"},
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
	"service add":       {"service add <模板> [端口|主机:端口] [选项]", "把这台电脑上的一个服务接出去", "模板决定协议和默认的访问方式，见 whale service templates。例如：\n  whale service add ssh\n  whale service add ssh 2222\n  whale service add web 3000\n  whale service add tcp 5432 --name db\n不写端口时用模板的常用端口（SSH 是 22），接出之前先连一下那个端口：是这种服务就直接接出；没有程序或者是别的程序，\n在终端里会问你它在哪个端口。脚本里和加了 --json 时不问，照常接出并说明怎么改。写明了端口的照写的接出，不检查。\n目标默认只能是这台电脑自己（127.0.0.1）。确实要接局域网里另一台设备上的服务，加 --allow-lan；\n公网地址、链路本地地址永远不行。鲸桥不会扫描或自动发现任何服务，只接你写明的这一个。\n访问方式：private 私有（默认）；login 只有你自己，在浏览器里登录后打开；link 凭地址访问；public 公开，需要 --yes 确认。"},
	"service list":      {"service list [--all] [--json]", "列出这台设备提供的服务；--all 列出账号里所有设备的", ""},
	"service info":      {"service info <服务> [--json]", "一个服务的详细情况", ""},
	"service update":    {"service update <服务> [选项]", "修改一个服务：名字、访问方式、允许名单、目标", "放宽访问方式、放宽允许名单只能在提供它的设备上做，控制台和 API 密钥只能收紧。"},
	"service enable":    {"service enable <服务>", "恢复一个暂停的服务", ""},
	"service disable":   {"service disable <服务>", "暂停一个服务：进行中的连接断开，地址保留", ""},
	"service remove":    {"service remove <服务> [--yes]", "移除一个服务，它的地址随之作废", ""},
	"service address":   {"service address <服务> [--renew] [--yes] [--json]", "显示一个服务的地址；--renew 换一个新的，旧的立刻作废", ""},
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
	{"诊断", []string{"doctor", "netcheck", "facts", "relay list", "relay status"}},
	{"维护", []string{"update", "uninstall", "version"}},
}

func usageText(p term.Paint) string {
	var b strings.Builder
	b.WriteString(p.Bold("鲸桥 WhaleBridge") + "：把一台电脑上的服务安全地接给你的其他设备。\n\n" + usage(p, "<命令> [参数]") + "\n")
	for _, g := range groups {
		b.WriteString("\n" + p.Bold(g.title) + "\n")
		for _, n := range g.names {
			b.WriteString(entry(p, strings.Fields(guides[n].use)[0]+subOf(n), n))
		}
	}
	b.WriteString("\n每条命令都可以加 -h 查看用法，多数可以加 --json 输出给程序读。\n")
	b.WriteString("不要颜色：" + p.Accent("whale --color=never <命令>") + "，或者设环境变量 NO_COLOR=1。\n")
	b.WriteString("自建中继与手工配置：whale init | issue | run | check | health | diagnose | probe（见文档）。\n")
	b.WriteString("文档：" + p.Accent("https://github.com/Birditch/WhaleBridge"))
	return b.String()
}

// usage is the line that says how a command is written.
func usage(p term.Paint, use string) string { return p.Bold("用法") + "：" + p.Accent("whale "+use) }

// entry is one command in a list of them: how it is called, in a column of
// its own, and what it does.
func entry(p term.Paint, called, name string) string {
	return "  " + p.Accent(fmt.Sprintf("whale %-22s", called)) + " " + guides[name].about + "\n"
}

// options styles the list of options the flag package lays out: the option
// is what there is to type, and what follows it says what it is for.
func options(p term.Paint, list string) string {
	lines := strings.Split(list, "\n")
	for i, line := range lines {
		if name, ok := strings.CutPrefix(line, "  -"); ok {
			name, about, tab := strings.Cut(name, "\t")
			if lines[i] = "  " + p.Accent("-"+name); tab {
				lines[i] += "\t" + about
			}
		}
	}
	return strings.Join(lines, "\n")
}

func subOf(name string) string {
	if _, sub, ok := strings.Cut(name, " "); ok {
		return " " + sub
	}
	return ""
}

func groupText(p term.Paint, group string) string {
	var b strings.Builder
	b.WriteString(usage(p, guides[group].use) + "\n" + guides[group].about + "\n\n")
	for _, g := range groups {
		for _, n := range g.names {
			if strings.HasPrefix(n, group+" ") {
				b.WriteString(entry(p, n, n))
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
