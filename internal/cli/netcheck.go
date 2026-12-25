package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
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
	Relay   *relayCheck `json:"relay,omitempty"`
	IPv4    bool        `json:"ipv4"` // this computer has a routable IPv4 address
	IPv6    bool        `json:"ipv6"`
	Proxied bool        `json:"proxy"` // the environment names an HTTP proxy; tunnels do not use it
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
	}
	if *asJSON {
		if e = emit(r); e != nil {
			return e
		}
	} else {
		fmt.Printf("门户 %s\n", r.Hub.Address)
		if len(r.Hub.Resolved) > 0 {
			fmt.Printf("  解析    %s\n", strings.Join(r.Hub.Resolved, "、"))
		}
		if r.Hub.OK {
			fmt.Printf("  HTTPS   通，%.0f ms（含连接建立）\n", r.Hub.Ms)
			if skew := r.Hub.SkewSec; skew > 60 || skew < -60 {
				fmt.Printf("  ✗ 时钟  这台电脑的时间和门户相差约 %.0f 秒。相差几分钟以上时门户不认可请求，请校准系统时间\n", skew)
			} else {
				fmt.Println("  时钟    和门户一致")
			}
		} else {
			fmt.Println("  ✗ " + r.Hub.Error)
		}
		switch {
		case r.Relay != nil:
			r.Relay.print(os.Stdout)
		case errors.Is(opened, agent.ErrNotEnrolled) || errors.Is(opened, agent.ErrLoggedOut):
			fmt.Println("中继\n  这台电脑还没有登录，登录后才知道它用哪台中继、才有证书可以握手。")
		default:
			fmt.Println("中继\n  ✗ " + opened.Error())
		}
		fmt.Printf("本机网络\n  IPv4 %s，IPv6 %s\n", has(r.IPv4), has(r.IPv6))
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
