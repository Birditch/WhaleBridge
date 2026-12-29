package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/direct"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/version"
)

type netReport struct {
	Hub struct {
		Address  string   `json:"address"`
		Resolved []string `json:"resolved,omitempty"`
		Ms       float64  `json:"ms,omitempty"`
		Version  string   `json:"version,omitempty"`
		SkewSec  float64  `json:"clockSkewSeconds"`
		OK       bool     `json:"ok"`
		Error    string   `json:"error,omitempty"`
	} `json:"hub"`
	Relay   *relayCheck  `json:"relay,omitempty"`
	Direct  *directCheck `json:"direct,omitempty"`
	IPv4    bool         `json:"ipv4"` // this computer has a routable IPv4 address
	IPv6    bool         `json:"ipv6"`
	Proxied bool         `json:"proxy"` // the environment names an HTTP proxy; tunnels do not use it
}

// directCheck is what can be told from one computer about connecting to
// another without the relay in between: whether the relay answers on UDP,
// which is how either end learns where its datagrams come from. Whether two
// computers then reach each other depends on both their networks, and is
// found out when they try. None of this is a fault: without a direct
// connection the data goes through the relay.
type directCheck struct {
	Off    bool     `json:"off,omitempty"`    // whale.yaml says direct: off
	OK     bool     `json:"ok"`               // the relay answered on UDP
	Seen   []string `json:"seen,omitempty"`   // where the relay saw this computer's datagrams come from
	Public bool     `json:"public,omitempty"` // an address of this computer itself: nothing translates addresses in between
	Same   bool     `json:"same,omitempty"`   // the relay runs on this computer
}

// reflectWait is how long the relay is given to answer on UDP.
const reflectWait = 1500 * time.Millisecond

func measureDirect(ctx context.Context, m *agent.Machine, relay string) *directCheck {
	d := &directCheck{Off: m.State.Direct == "off"}
	if d.Off {
		return d
	}
	ep, e := direct.Open("")
	if e != nil {
		return d
	}
	defer ep.Close()
	own := interfaceAddrs()
	for _, at := range ep.Reflexive(ctx, relay, reflectWait) {
		d.OK = true
		d.Seen = append(d.Seen, at.String())
		d.Same = d.Same || at.Addr().IsLoopback()
		for _, ip := range own {
			d.Public = d.Public || ip.Equal(at.Addr().AsSlice())
		}
	}
	return d
}

func (d *directCheck) print(w io.Writer) {
	p := term.For(w)
	_, _ = fmt.Fprintln(w, p.Bold("直连")+"（两台电脑之间的数据不经过中继）")
	switch {
	case d.Off:
		_, _ = fmt.Fprintln(w, "  "+p.Warn("已关闭")+"  whale.yaml 里写了 direct: off，这台电脑的数据都经中继")
	case !d.OK:
		_, _ = fmt.Fprintln(w, "  "+p.Dim("UDP   ")+"  "+p.Warn("中继没有回应")+"：这个网络不放行 UDP，或者中继没有开放 UDP 端口")
		_, _ = fmt.Fprintln(w, "          同一个局域网里的两台电脑仍然可以直连；其余情况数据经中继转发，不影响使用")
	default:
		_, _ = fmt.Fprintf(w, "  %s  %s，它看到这台电脑的地址是 %s\n", p.Dim("UDP   "), p.OK("中继有回应"), strings.Join(d.Seen, "、"))
		switch {
		case d.Same:
			_, _ = fmt.Fprintln(w, "          中继就在这台电脑上")
		case d.Public:
			_, _ = fmt.Fprintln(w, "          这是这台电脑自己的地址，中间没有地址转换。防火墙放行 UDP 的话，别的电脑可以直接连进来")
		default:
			_, _ = fmt.Fprintln(w, "          这台电脑在路由器后面。和另一台电脑能不能直连还要看对方的网络；连不成时数据经中继，不影响使用")
		}
	}
}

func cmdNetcheck(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("netcheck", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale netcheck -h")
	}
	var r netReport
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	m, opened := agent.OpenMachine(dir)
	address := os.Getenv("WHALE_HUB")
	if s, e := agent.ReadState(dir); e == nil {
		address = s.Hub
	}
	if address == "" {
		address = agent.OfficialHub
	}
	p, e := agent.NewPortal(address)
	if e != nil {
		return e
	}
	defer p.Client.CloseIdleConnections()
	r.Hub.Address = p.Base
	if u, e := url.Parse(p.Base); e == nil && net.ParseIP(u.Hostname()) == nil {
		look, cancel := context.WithTimeout(ctx, 8*time.Second)
		r.Hub.Resolved, _ = net.DefaultResolver.LookupHost(look, u.Hostname())
		cancel()
	}
	for _, a := range interfaceAddrs() {
		if ip := a.To4(); ip != nil {
			r.IPv4 = r.IPv4 || !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
		} else {
			r.IPv6 = r.IPv6 || a.IsGlobalUnicast() && !a.IsPrivate()
		}
	}
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		r.Proxied = r.Proxied || os.Getenv(k) != ""
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", p.Base+"/healthz", nil)
	req.Header.Set("User-Agent", "whale/"+version.Current)
	start := time.Now()
	res, e := p.Client.Do(req)
	switch {
	case e != nil:
		r.Hub.Error = "连不上门户 " + p.Base + "，请检查网络和 DNS"
	case res.StatusCode != 200:
		_ = res.Body.Close()
		r.Hub.Error = fmt.Sprintf("门户返回 HTTP %d：这个地址上的可能不是鲸桥门户", res.StatusCode)
	default:
		_ = res.Body.Close()
		r.Hub.OK, r.Hub.Ms = true, ms(time.Since(start))
		if at, e := http.ParseTime(res.Header.Get("Date")); e == nil {
			// The header has whole seconds, and half the request's time is the way back.
			r.Hub.SkewSec = time.Since(at).Seconds() - time.Since(start).Seconds()/2
		}
	}
	if opened == nil {
		check := measureRelay(ctx, m)
		r.Relay = &check
		if check.OK {
			r.Direct = measureDirect(ctx, m, check.Address)
		}
	}
	if *asJSON {
		if e = emit(r); e != nil {
			return e
		}
	} else {
		p := term.For(os.Stdout)
		fmt.Printf("%s %s\n", p.Bold("门户"), r.Hub.Address)
		if len(r.Hub.Resolved) > 0 {
			fmt.Printf("  %s  %s\n", p.Dim("解析  "), strings.Join(r.Hub.Resolved, "、"))
		}
		if r.Hub.OK {
			fmt.Printf("  %s  %s，%.0f ms（含连接建立）\n", p.Dim("HTTPS "), p.OK("通"), r.Hub.Ms)
			if skew := r.Hub.SkewSec; skew > 60 || skew < -60 {
				fmt.Printf("  %s  这台电脑的时间和门户相差约 %.0f 秒。相差几分钟以上时门户不认可请求，请校准系统时间\n", p.Bad("✗ 时钟"), skew)
			} else {
				fmt.Println("  " + p.Dim("时钟  ") + "  " + p.OK("和门户一致"))
			}
		} else {
			fmt.Println("  " + p.Lead(term.Bad, "✗ "+r.Hub.Error))
		}
		switch {
		case r.Relay != nil:
			r.Relay.print(os.Stdout)
			if r.Direct != nil {
				r.Direct.print(os.Stdout)
			}
		case errors.Is(opened, agent.ErrNotEnrolled) || errors.Is(opened, agent.ErrLoggedOut):
			fmt.Println(p.Bold("中继") + "\n  这台电脑还没有登录，登录后才知道它用哪台中继、才有证书可以握手。")
		default:
			fmt.Println(p.Bold("中继") + "\n  " + p.Lead(term.Bad, "✗ "+opened.Error()))
		}
		fmt.Printf("%s\n  %s %s，%s %s\n", p.Bold("本机网络"), p.Dim("IPv4"), has(r.IPv4), p.Dim("IPv6"), has(r.IPv6))
		if r.Proxied {
			fmt.Println("  环境变量里设置了代理。访问门户会经过它；到中继的隧道是直连的 TLS，不走代理")
		}
	}
	if !r.Hub.OK || r.Relay != nil && !r.Relay.OK {
		return exit.SaidAs(exit.Offline)
	}
	return nil
}

func has(yes bool) string {
	if yes {
		return "有可用地址"
	}
	return "没有可用地址"
}

// interfaceAddrs lists the addresses of this computer's network interfaces
// that are up.
func interfaceAddrs() (out []net.IP) {
	list, _ := net.Interfaces()
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				out = append(out, n.IP)
			}
		}
	}
	return out
}
