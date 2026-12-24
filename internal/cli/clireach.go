package cli

import (
	"context"
	"crypto/tls"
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
	"whalebridge/internal/exit"
	"whalebridge/internal/logs"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
	"whalebridge/internal/wire"
)

// Reaching a service, and finding out why one cannot be reached.
//
// The checks here go as far as the thing they are about. That the relay
// answers says the relay answers; whether a service works is found out by
// asking for a connection to its target, all the way through, and by nothing
// short of that.

// --- the relay, measured from here ---------------------------------------------------------------

type relayCheck struct {
	Address   string   `json:"address"`
	Resolved  []string `json:"resolved,omitempty"`
	ConnectMs float64  `json:"connectMs,omitempty"` // TCP connection set-up: about one round trip
	SecureMs  float64  `json:"secureMs,omitempty"`  // TCP and TLS 1.3 together
	Protocol  string   `json:"protocol,omitempty"`  // what the relay agreed to speak
	Accepted  bool     `json:"accepted"`            // it took this computer's certificate
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"`
}

func ms(d time.Duration) float64 {
	return float64(d.Round(100*time.Microsecond)) / float64(time.Millisecond)
}

// measureRelay connects to the relay once the way a tunnel would, with this
// computer's certificate, and says how far it got and how long each step took.
func measureRelay(ctx context.Context, m *agent.Machine) (r relayCheck) {
	r.Address = m.State.Relay
	host, _, _ := net.SplitHostPort(r.Address)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if net.ParseIP(host) == nil {
		found, e := net.DefaultResolver.LookupHost(ctx, host)
		if e != nil {
			r.Error = "解析不了中继的域名 " + host + "，请检查本机的 DNS"
			return r
		}
		r.Resolved = found
	}
	if !m.Usable(time.Now()) {
		r.Error = "这台电脑的证书不在有效期内，中继不会接纳它。后台服务会自动续期；也可以运行 whale login"
		return r
	}
	secure, e := m.Secure()
	if e != nil {
		r.Error = e.Error()
		return r
	}
	start := time.Now()
	raw, e := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", r.Address)
	if e != nil {
		r.Error = "连不上中继 " + r.Address + "：端口没有回应。检查本机网络和防火墙是否放行出站连接"
		return r
	}
	defer raw.Close()
	r.ConnectMs = ms(time.Since(start))
	c := tls.Client(raw, secure)
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if e = c.HandshakeContext(ctx); e != nil {
		var ce *tls.CertificateVerificationError
		if errors.As(e, &ce) {
			r.Error = "中继的证书没有通过校验。请检查系统时间；如果时间没错，这个地址上的可能不是鲸桥中继"
		} else {
			r.Error = "和中继的 TLS 握手没有完成：这个端口上的可能不是鲸桥中继，或者途中有设备拦截"
		}
		return r
	}
	r.SecureMs, r.Protocol = ms(time.Since(start)), c.ConnectionState().NegotiatedProtocol
	// A relay that does not accept the certificate says so only after the
	// handshake has ended on this side. Silence means it is waiting to hear
	// who is calling.
	_ = c.SetDeadline(time.Now().Add(agent.KnockWait))
	var first [1]byte
	_, e = c.Read(first[:])
	var op *net.OpError
	if errors.As(e, &op) && op.Op == "remote error" {
		r.Error = "中继不接受这台电脑的证书。它可能已经被吊销：运行 whale status 看门户怎么说"
		return r
	}
	r.Accepted, r.OK = true, true
	return r
}

func (r relayCheck) print(w io.Writer) {
	_, _ = fmt.Fprintf(w, "中继 %s\n", r.Address)
	if len(r.Resolved) > 0 {
		_, _ = fmt.Fprintf(w, "  解析    %s\n", strings.Join(r.Resolved, "、"))
	}
	if r.ConnectMs > 0 {
		_, _ = fmt.Fprintf(w, "  TCP     %.1f ms（约等于一次往返）\n", r.ConnectMs)
	}
	if r.SecureMs > 0 {
		_, _ = fmt.Fprintf(w, "  TLS 1.3 %.1f ms（含 TCP），协议 %s\n", r.SecureMs, r.Protocol)
	}
	if r.OK {
		_, _ = fmt.Fprintln(w, "  证书    中继接受这台电脑的证书")
	} else {
		_, _ = fmt.Fprintln(w, "  ✗ "+r.Error)
	}
}

// --- probing a service end to end --------------------------------------------------------------

// AccessTo makes the access side of one route with this computer's
// certificate. local is where it would listen; a probe never does.
func AccessTo(m *agent.Machine, route, local string) (*tunnel.Settings, error) {
	secure, e := m.Secure()
	if e != nil {
		return nil, e
	}
	if local == "" {
		local = "127.0.0.1:1"
	}
	return m.SettingsFor(secure, "access", tunnel.Route{Name: route, Local: local}, 1)
}

// Resolved asks the hub where a service is reached from this device.
func Resolved(ctx context.Context, m *agent.Machine, ref string) (*agent.ServiceSeen, error) {
	var s agent.ServiceSeen
	if e := m.Call(ctx, "/api/v1/device/resolve", map[string]string{"service": ref}, &s); e != nil {
		return nil, e
	}
	if !tunnel.ValidID.MatchString(s.Route) {
		return nil, errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	if s.Server != "" && s.Server != m.State.Relay {
		return nil, fmt.Errorf("服务 %s 在另一台中继上（%s），这个版本还不能跨中继连接", s.Name, s.Server)
	}
	return &s, nil
}

// ProbeRoute asks the relay for a connection to the target of a route, as a
// visitor would, and gives it up the moment the device has confirmed that the
// target took it. No byte of anybody's data is involved.
func ProbeRoute(ctx context.Context, cfg *tunnel.Settings) (time.Duration, error) {
	g := tunnel.NewEngine(cfg)
	defer g.Stop(false)
	start := time.Now()
	raw, e := g.DialTCP(ctx, g.Server)
	if e != nil {
		return 0, &agent.OfflineError{Text: "连不上中继 " + g.Server}
	}
	c := tls.Client(raw, g.TLS)
	defer c.Close()
	tunnel.Timeout(c, g.Handshake)
	if e = c.HandshakeContext(ctx); e != nil {
		return 0, &agent.OfflineError{Text: "和中继 " + g.Server + " 的握手没有成功"}
	}
	tunnel.Timeout(c, cfg.Wait+cfg.Dial+cfg.Handshake)
	_, e = c.Write(wire.Preface(wire.RoleProbe, cfg.Routes[0].Name))
	var b byte
	if e == nil {
		b, e = tunnel.One(c)
	}
	switch {
	case e != nil:
		return 0, &agent.APIError{Status: 403, Code: "forbidden", Message: "中继没有受理：这台设备不在这个服务的允许名单里，或者服务刚被移除"}
	case b != wire.CtlReady:
		return 0, errors.New(wire.Reason(b))
	}
	return time.Since(start), nil
}

func cmdPing(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("ping", flag.ContinueOnError)
	count := f.Int("c", 3, "探测几次")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 || *count < 1 || *count > 100 {
		return exit.Misuse("请写明要探测哪个服务，例如 whale ping ssh；-c 可以是 1 到 100")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	list, e := devicesOf(ctx, m)
	if e != nil {
		return e
	}
	s, d, e := lookup(list, rest[0])
	if e != nil {
		return e
	}
	var cfg *tunnel.Settings
	if !d.Self {
		where, e := Resolved(ctx, m, s.ID)
		if e != nil {
			return e
		}
		if cfg, e = AccessTo(m, where.Route, ""); e != nil {
			return e
		}
	}
	type try struct {
		OK    bool    `json:"ok"`
		Ms    float64 `json:"ms,omitempty"`
		Error string  `json:"error,omitempty"`
	}
	var tries []try
	failed := 0
	var last error
	for i := 0; i < *count; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return agent.ErrStopped
			case <-time.After(time.Second):
			}
		}
		var t try
		if d.Self {
			// This device offers it: the relay asks for the connection, and the
			// answer comes back through the hub.
			var p agent.ProbeSeen
			if e = m.Call(ctx, "/api/v1/device/probe", map[string]string{"service": s.ID}, &p); e != nil {
				return e
			}
			t = try{OK: p.State == "ok", Ms: p.Ms, Error: platform.Plain(p.Error)}
			if !t.OK {
				last = errors.New(t.Error)
			}
		} else {
			took, e := ProbeRoute(ctx, cfg)
			if t = (try{OK: e == nil, Ms: ms(took)}); e != nil {
				t.Error, last = e.Error(), e
			}
		}
		tries = append(tries, t)
		if !t.OK {
			failed++
		}
		if !*asJSON {
			if t.OK {
				fmt.Printf("%s/%s：通，%.1f ms\n", d.Name, s.Name, t.Ms)
			} else {
				fmt.Printf("%s/%s：不通，%s\n", d.Name, s.Name, t.Error)
			}
		}
	}
	if *asJSON {
		how := "from_this_device"
		if d.Self {
			how = "from_relay"
		}
		if e = emit(map[string]any{"service": s.Name, "device": d.Name, "path": how, "sent": len(tries), "failed": failed, "tries": tries}); e != nil {
			return e
		}
	} else if d.Self {
		fmt.Println("（探测由中继发起：中继 → 这台设备 → 目标端口。耗时是这一段的，不含访问者到中继的路程）")
	} else {
		fmt.Println("（探测从这台电脑发起：这里 → 中继 → 对方设备 → 目标端口，包含 TCP 和 TLS 建立）")
	}
	if failed > 0 {
		if failed == len(tries) && last != nil {
			var off *agent.OfflineError
			if errors.As(last, &off) {
				return exit.SaidAs(exit.Offline)
			}
		}
		return exit.ErrSaid
	}
	return nil
}

// --- connect ----------------------------------------------------------------------------------

func cmdConnect(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("connect", flag.ContinueOnError)
	listen := f.String("listen", "", "本机监听地址，只能是回环地址，例如 127.0.0.1:2222；默认由系统挑一个空闲端口")
	stdio := f.Bool("stdio", false, "把一条连接接到标准输入输出（给 ssh 的 ProxyCommand 用）")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明要连哪个服务，例如 whale connect office-mac/ssh")
	}
	if *stdio && *listen != "" {
		return exit.Misuse("--stdio 和 --listen 只能用一个")
	}
	if *listen != "" && !tunnel.Addr(*listen, true) {
		return exit.Misuse("--listen 只能是这台电脑的回环地址，例如 127.0.0.1:2222。鲸桥不会把别人的私有服务开在你的局域网上")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	where, e := Resolved(ctx, m, rest[0])
	m.Hub.Client.CloseIdleConnections()
	if e != nil {
		return e
	}
	if *stdio {
		return connectStdio(ctx, m, where)
	}
	local := *listen
	if local == "" {
		// A port of the system's choosing, found by asking for one.
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			return errors.New("这台电脑上找不到可用的回环端口")
		}
		local = l.Addr().String()
		_ = l.Close()
	}
	cfg, e := AccessTo(m, where.Route, local)
	if e != nil {
		return e
	}
	svc, e := tunnel.Serve(cfg, false)
	if e != nil {
		return fmt.Errorf("%s 监听失败：端口可能已被占用，换一个 --listen", local)
	}
	defer svc.Close()
	fmt.Printf("已接上 %s/%s（%s）。连接本机的 %s 就是连接它。Ctrl-C 结束。\n", where.Device.Name, where.Name, where.Proto, local)
	if took, e := ProbeRoute(ctx, cfg); e != nil {
		fmt.Printf("注意：现在探测不通（%v）。这个端口会一直开着，对方恢复后就能用。\n", e)
	} else {
		fmt.Printf("端到端探测通过，%.0f ms。\n", ms(took))
	}
	<-ctx.Done()
	return nil
}

// connectStdio carries one connection between this process's standard input
// and output and the service. Nothing but the stream goes to standard output.
func connectStdio(ctx context.Context, m *agent.Machine, where *agent.ServiceSeen) error {
	logs.SendTo(io.Discard) // standard error belongs to whoever started this
	cfg, e := AccessTo(m, where.Route, "")
	if e != nil {
		return e
	}
	g := tunnel.NewEngine(cfg)
	g.Log = logs.NewJournal()
	g.Start()
	defer g.Stop(false)
	near, far := tunnel.Duplex()
	g.Accept(far, where.Route)
	go func() {
		_, _ = io.Copy(near, os.Stdin)
		_ = near.CloseWrite()
	}()
	done := make(chan int64, 1)
	go func() {
		n, _ := io.Copy(os.Stdout, near)
		done <- n
	}()
	select {
	case <-ctx.Done():
		return nil
	case n := <-done:
		if n > 0 {
			return nil
		}
	}
	// Not one byte came back. Why not is asked in a way that gets an answer.
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, e = ProbeRoute(check, cfg); e != nil {
		return fmt.Errorf("没能接上 %s/%s：%w", where.Device.Name, where.Name, e)
	}
	return nil
}

// --- netcheck -----------------------------------------------------------------------------------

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

// --- doctor -----------------------------------------------------------------------------------

// finding is one thing doctor looked at.
type finding struct {
	Check  string `json:"check"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// examineAll goes through everything a working service depends on, from this
// computer outwards, and stops going deeper where a layer does not hold: what
// lies behind a relay that cannot be reached cannot be told from here.
func examineAll(ctx context.Context) (list []finding) {
	add := func(check string, ok bool, detail, fix string) {
		if ok {
			fix = ""
		}
		list = append(list, finding{check, ok, detail, fix})
	}
	add("程序", true, version.Banner(), "")
	dir, e := platform.StateDir()
	if e != nil {
		add("状态目录", false, e.Error(), "")
		return list
	}
	m, e := agent.OpenMachine(dir)
	if e != nil {
		add("登录", false, e.Error(), "whale login")
		return list
	}
	defer m.Hub.Client.CloseIdleConnections()
	add("登录", true, "已登录为 "+platform.Plain(m.State.Device.Name)+"，门户 "+m.State.Hub, "")
	if keys := m.State.Unknown(); len(keys) > 0 {
		add("状态文件", true, agent.StateName+" 里有这个版本不认识的设置（原样保留，不起作用）："+platform.Plain(strings.Join(keys, "、")), "")
	}
	now := time.Now()
	switch {
	case now.Before(m.Leaf.NotBefore):
		add("证书", false, "证书从 "+m.Leaf.NotBefore.Local().Format("2006-01-02")+" 起才有效，系统时间多半不对", "校准系统时间")
	case !now.Before(m.Leaf.NotAfter):
		add("证书", false, "证书已于 "+m.Leaf.NotAfter.UTC().Format("2006-01-02")+" 过期", "后台服务会自动续期；也可以运行 whale login")
	default:
		add("证书", true, m.Leaf.NotAfter.UTC().Format("2006-01-02")+" 到期", "")
	}
	installed, running, pid := agentState()
	byHand := !running && agent.Working(dir)
	switch {
	case running:
		add("后台服务", true, fmt.Sprintf("运行中（进程 %d）", pid), "")
	case byHand:
		add("后台服务", true, "有一个手动运行的 whale daemon 在工作", "")
	case installed:
		add("后台服务", false, "已安装，但没有在运行", "whale logs 看原因，whale restart 重启")
	default:
		add("后台服务", false, "没有在运行", "whale start")
	}
	v, e := m.Status(ctx)
	if e != nil {
		fix := ""
		switch agent.ReasonOf(e) {
		case "unreachable":
			fix = "检查网络；whale netcheck 看卡在哪里"
		case "device_removed", "device_revoked":
			fix = "whale login"
		case "clock":
			fix = "校准系统时间"
		case "upgrade_required":
			fix = "whale update"
		}
		add("门户", false, e.Error(), fix)
	} else {
		add("门户", true, "门户认可这台设备，账号 "+platform.Plain(v.Account), "")
	}
	relay := measureRelay(ctx, m)
	if !relay.OK {
		add("中继", false, relay.Error, "whale netcheck")
		return list
	}
	add("中继", true, fmt.Sprintf("%s 可达，接受这台电脑的证书（TCP %.0f ms，TLS %.0f ms）", relay.Address, relay.ConnectMs, relay.SecureMs), "")
	if v == nil {
		return list
	}
	add("设备在线", v.Device.Online, map[bool]string{true: "中继上有这台设备的连接", false: "中继上没有这台设备的连接"}[v.Device.Online], "后台服务在运行的话稍等几秒；否则 whale start")
	if len(v.Device.Services) == 0 {
		add("服务", true, "这台设备还没有提供服务（whale service add）", "")
	}
	for _, r := range v.Device.Services {
		what := "服务 " + platform.Plain(r.Name)
		l := m.State.Find(r.ID)
		switch {
		case l == nil || l.Target == "":
			add(what, false, "这台电脑没有记着它接到哪里", "whale service update "+r.Name+" --target 主机:端口")
			continue
		case r.Paused || r.State == "paused":
			add(what, false, "已暂停", "whale service enable "+r.Name)
			continue
		case r.State == "quota":
			add(what, false, "账号本月的流量额度已经用完", "下个月自动恢复")
			continue
		}
		if agent.Answers(*l) != "reachable" {
			add(what, false, "目标 "+l.Target+" 连不上：那个程序没有在运行，或者不在这个端口上", "启动它，或 whale service update "+r.Name+" --target 改到对的端口")
			continue
		}
		if !v.Device.Online {
			add(what, false, "目标 "+l.Target+" 在运行，但这台设备没有连上中继", "")
			continue
		}
		// The whole way: the relay asks this device for a connection to the
		// target, as it would for a visitor.
		var p agent.ProbeSeen
		if e = m.Call(ctx, "/api/v1/device/probe", map[string]string{"service": r.ID}, &p); e != nil {
			add(what, false, "没能发起端到端探测："+e.Error(), "")
			continue
		}
		if p.State != "ok" {
			add(what, false, "端到端探测不通（中继 → 这台设备 → "+l.Target+"）："+platform.Plain(p.Error), "whale logs 看这台设备这边的记录")
			continue
		}
		add(what, true, fmt.Sprintf("端到端探测通过（中继 → 这台设备 → %s，%.0f ms），%s", l.Target, p.Ms, modeWord(r.Mode)), "")
	}
	return list
}

func cmdDoctor(ctx context.Context, args []string) error {
	// With a configuration file it is the check of a hand-made access side.
	for _, a := range args {
		if a == "-config" || a == "--config" || strings.HasPrefix(a, "-config=") || strings.HasPrefix(a, "--config=") {
			return byHand(append([]string{"doctor"}, args...))
		}
	}
	f := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale doctor -h")
	}
	list := examineAll(ctx)
	bad := 0
	for _, x := range list {
		if !x.OK {
			bad++
		}
	}
	if *asJSON {
		if e = emit(map[string]any{"ok": bad == 0, "checks": list}); e != nil {
			return e
		}
	} else {
		for _, x := range list {
			mark := "✓"
			if !x.OK {
				mark = "✗"
			}
			fmt.Printf("%s %s：%s\n", mark, x.Check, x.Detail)
			if x.Fix != "" {
				fmt.Printf("    → %s\n", x.Fix)
			}
		}
		if bad == 0 {
			fmt.Println("\n全部通过。")
		} else {
			fmt.Printf("\n有 %d 项没有通过。\n", bad)
		}
	}
	if bad > 0 {
		return exit.ErrSaid
	}
	return nil
}
