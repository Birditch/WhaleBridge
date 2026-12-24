package cli

import (
	"net"
	"slices"
	"strconv"
	"strings"

	"whalebridge/internal/exit"
)

// A template is a shorthand for offering a kind of program: which protocol
// it speaks, where it usually listens, and how it is reached unless its owner
// says otherwise. That is all a template is. Nothing in the relay, the wire
// protocol or the hub knows the name of any program, and a service made from
// a template is a service like any other.
//
// The default way of reaching a service is always one that needs a proof of
// who is asking. Nothing here opens anything to the public: that takes
// --mode public, written out.
type template struct {
	name  string
	about string
	proto string // tcp, http or ws
	mode  string // how it is reached unless said otherwise
	port  int    // where the program usually listens on its own computer, 0 when that has to be said
	pool  int    // connections kept ready at the relay
	next  string // what to do with the service once it is there; {name} and {device} are filled in
}

var templates = []template{
	{name: "ssh", about: "SSH 登录（端口 22）", proto: "tcp", mode: "private", port: 22, pool: 2,
		next: "在另一台登录了同一账号的设备上：\n  ssh -o ProxyCommand='whale connect {device}/{name} --stdio' 用户名@{device}"},
	{name: "web", about: "网页应用、开发服务器（HTTP）", proto: "http", mode: "login", pool: 4},
	{name: "api", about: "给程序调用的 HTTP 接口", proto: "http", mode: "private", pool: 4},
	{name: "ws", about: "WebSocket 服务", proto: "ws", mode: "private", pool: 4},
	{name: "nas", about: "NAS、路由器等设备的管理页面（HTTP）", proto: "http", mode: "login", pool: 4},
	{name: "rdp", about: "Windows 远程桌面（端口 3389）", proto: "tcp", mode: "private", port: 3389, pool: 2},
	{name: "vnc", about: "VNC、macOS 屏幕共享（端口 5900）", proto: "tcp", mode: "private", port: 5900, pool: 2},
	{name: "tcp", about: "任何 TCP 服务：数据库、游戏服务器、自己写的程序", proto: "tcp", mode: "private", pool: 4},
	{name: "orca", about: "Orca 的远程访问（WebSocket，端口 6768）", proto: "ws", mode: "link", port: 6768, pool: 8,
		next: "让 Orca 生成访问链接：\n  whale pair            给另一台电脑\n  whale pair --mobile   给手机（二维码）"},
}

// planned are kinds of service that are asked for and not there yet. They are
// named so that asking for one gets a straight answer.
var planned = map[string]string{
	"udp": "UDP 服务还没有实现：现在的隧道只承载 TCP 字节流。它在路线图里，见文档的“后续计划”",
}

// templateOf returns the template of that name. An unknown or empty name
// gives the plain TCP one: private, and nothing assumed about the port.
func templateOf(name string) template {
	for _, t := range templates {
		if t.name == name {
			return t
		}
	}
	return template{proto: "tcp", mode: "private", pool: 4}
}

func knownTemplate(name string) bool {
	return slices.ContainsFunc(templates, func(t template) bool { return t.name == name })
}

// targetFrom reads where a service leads from what was typed: a port, which
// means this computer, or a host and a port. Without either the template's
// usual port is taken, where it has one.
func targetFrom(written string, t template) (string, error) {
	written = strings.TrimSpace(written)
	switch {
	case written == "" && t.port == 0:
		return "", exit.Misuse("请写明它在这台电脑上的端口，例如 3000 或 127.0.0.1:3000")
	case written == "":
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(t.port)), nil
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

// hint fills a template's advice in for one service.
func (t template) hint(name, device string) string {
	return strings.NewReplacer("{name}", name, "{device}", device).Replace(t.next)
}
