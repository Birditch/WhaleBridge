package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
)

// cmdFacts shows what this computer tells the hub about itself. It asks
// nobody and sends nothing, and works before signing in: a person can look
// first and decide then.
func cmdFacts(_ context.Context, args []string) error {
	f := flag.NewFlagSet("facts", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出，和发给门户的一字不差")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale facts -h")
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	s, e := agent.ReadState(dir)
	if e != nil && !errors.Is(e, agent.ErrNotEnrolled) {
		return e
	}
	all := agent.Facts(s, agent.Parked(dir) == agent.ParkedManual)
	if *asJSON {
		return emit(all)
	}
	PrintFacts(os.Stdout, all)
	return nil
}

// word puts one of the values the facts are made of into the reader's words.
func word(v string, words map[string]string) string {
	if w := words[v]; w != "" {
		return w
	}
	return v
}

// PrintFacts lists what a computer tells the hub about itself, for a person
// to read. What it could not find out is said to be that, each on its own:
// a time zone without a name still has its distance from UTC.
func PrintFacts(w io.Writer, f hubapi.Facts) {
	p := term.For(w)
	line := func(k, v string) {
		if v = platform.Plain(v); v == "" {
			v = p.Dim("看不出来")
		}
		_, _ = fmt.Fprintf(w, "  %s  %s\n", p.Dim(k), v)
	}
	_, _ = fmt.Fprintln(w, p.Bold("这台电脑会告诉门户的全部情况")+"：")
	line("系统      ", f.Release)
	line("系统类型  ", f.System)
	line("内核      ", f.Kernel)
	line("处理器    ", fmt.Sprintf("%s，%d 个", f.Arch, f.CPUs))
	memory := ""
	if f.MemoryGiB > 0 {
		memory = strconv.Itoa(f.MemoryGiB) + " GiB"
	}
	line("内存      ", memory)
	line("虚拟环境  ", word(f.Virtual, map[string]string{"none": "没有发现虚拟机或容器", "container": "在容器里", "vm": "在虚拟机里", "wsl": "在 WSL 里"}))
	line("时区      ", f.Zone)
	offset := ""
	if f.Offset != "" {
		offset = "UTC" + f.Offset
	}
	line("时差      ", offset)
	line("语言      ", f.Locale)
	line("鲸桥版本  ", f.Version)
	line("安装方式  ", word(f.Package, map[string]string{"homebrew": "Homebrew", "scoop": "Scoop", "deb": "deb 包", "rpm": "rpm 包", "msi": "MSI 安装包", "script": "安装脚本", "file": "直接放在那里的程序文件"}))
	line("服务归谁  ", word(f.Scope, map[string]string{"user": "你自己的后台服务", "system": "系统级的后台服务"}))
	line("服务由谁管", word(f.Manager, map[string]string{"windows": "Windows 服务管理器", "none": "没有，自己运行 whale daemon"}))
	line("直连      ", word(f.Direct, map[string]string{"on": "允许", "off": "已关闭"}))
	line("自动更新  ", word(f.Update, map[string]string{"on": "开着", "off": "没有开"}))
	_, _ = fmt.Fprint(w, `
登录时发送一次，以后有变化时由后台服务再发。看得到的人：你自己（控制台里这台设备的页面）和门户的管理员。
另外，两台电脑直连时，后台服务会告诉门户每个服务直连传了多少字节：只有数字，没有内容。
不会发送：硬件序列号、网卡地址、系统用户名、任何路径、装了或开着什么程序，以及服务接到哪里。
设备在账号里的名字默认取自电脑名，登录时可以用 --name 换一个。
`)
}
