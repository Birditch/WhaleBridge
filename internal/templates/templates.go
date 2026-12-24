// Package templates holds the service templates: shorthands for offering a
// kind of program. What this program knows about particular programs is the
// list here, and it is data. The relay, the wire protocol and the hub know
// the name of none of them.
package templates

import (
	"net"
	"slices"
	"strconv"
	"strings"

	"whalebridge/internal/exit"
)

// A Template is a shorthand for offering a kind of program: which protocol
// it speaks, where it usually listens, and how it is reached unless its owner
// says otherwise. That is all a template is. Nothing in the relay, the wire
// protocol or the hub knows the name of any program, and a service made from
// a template is a service like any other.
//
// The default way of reaching a service is always one that needs a proof of
// who is asking. Nothing here opens anything to the public: that takes
// --mode public, written out.
type Template struct {
	Name  string
	About string
	Proto string // tcp, http or ws
	Mode  string // how it is reached unless said otherwise
	Port  int    // where the program usually listens on its own computer, 0 when that has to be said
	Pool  int    // connections kept ready at the relay
	Next  string // what to do with the service once it is there; {name} and {device} are filled in
}

// All are the templates there are, in the order they are listed to a person.
var All = []Template{
	{Name: "ssh", About: "SSH 登录（端口 22）", Proto: "tcp", Mode: "private", Port: 22, Pool: 2,
		Next: "在另一台登录了同一账号的设备上：\n  ssh -o ProxyCommand='whale connect {device}/{name} --stdio' 用户名@{device}"},
	{Name: "web", About: "网页应用、开发服务器（HTTP）", Proto: "http", Mode: "login", Pool: 4},
	{Name: "api", About: "给程序调用的 HTTP 接口", Proto: "http", Mode: "private", Pool: 4},
	{Name: "ws", About: "WebSocket 服务", Proto: "ws", Mode: "private", Pool: 4},
	{Name: "nas", About: "NAS、路由器等设备的管理页面（HTTP）", Proto: "http", Mode: "login", Pool: 4},
	{Name: "rdp", About: "Windows 远程桌面（端口 3389）", Proto: "tcp", Mode: "private", Port: 3389, Pool: 2},
	{Name: "vnc", About: "VNC、macOS 屏幕共享（端口 5900）", Proto: "tcp", Mode: "private", Port: 5900, Pool: 2},
	{Name: "tcp", About: "任何 TCP 服务：数据库、游戏服务器、自己写的程序", Proto: "tcp", Mode: "private", Pool: 4},
	{Name: "orca", About: "Orca 的远程访问（WebSocket，端口 6768）", Proto: "ws", Mode: "link", Port: 6768, Pool: 8,
		Next: "让 Orca 生成访问链接：\n  whale pair            给另一台电脑\n  whale pair --mobile   给手机（二维码）"},
}

// Planned are kinds of service that are asked for and not there yet. They are
// named so that asking for one gets a straight answer.
var Planned = map[string]string{
	"udp": "UDP 服务还没有实现：现在的隧道只承载 TCP 字节流。它在路线图里，评估和前提见 docs/roadmap.md 的“UDP 服务”一节：\n  https://github.com/Birditch/WhaleBridge/blob/main/docs/roadmap.md",
}

// Of returns the template of that name. An unknown or empty name
// gives the plain TCP one: private, and nothing assumed about the port.
func Of(name string) Template {
	for _, t := range All {
		if t.Name == name {
			return t
		}
	}
	return Template{Proto: "tcp", Mode: "private", Pool: 4}
}

// Known reports whether there is a template of that name.
func Known(name string) bool {
	return slices.ContainsFunc(All, func(t Template) bool { return t.Name == name })
}

// TargetFrom reads where a service leads from what was typed: a port, which
// means this computer, or a host and a port. Without either the template's
// usual port is taken, where it has one.
func TargetFrom(written string, t Template) (string, error) {
	written = strings.TrimSpace(written)
	switch {
	case written == "" && t.Port == 0:
		return "", exit.Misuse("请写明它在这台电脑上的端口，例如 3000 或 127.0.0.1:3000")
	case written == "":
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(t.Port)), nil
	}
	if n, e := strconv.Atoi(strings.TrimPrefix(written, ":")); e == nil {
		if n < 1 || n > 65535 {
			return "", exit.Misuse("端口请写 1 到 65535 之间的数")
		}
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(n)), nil
	}
	host, port, e := net.SplitHostPort(written)
	if e != nil {
		return "", exit.Misuse("目标请写成 端口 或 主机:端口，例如 3000 或 127.0.0.1:3000")
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}

// Hint fills a template's advice in for one service.
func (t Template) Hint(name, device string) string {
	return strings.NewReplacer("{name}", name, "{device}", device).Replace(t.Next)
}
