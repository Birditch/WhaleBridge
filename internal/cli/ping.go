package cli

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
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
	Formerly  string   `json:"formerly,omitempty"` // the relay this computer still has written down: the hub has another one for it by now
}

func ms(d time.Duration) float64 {
	return float64(d.Round(100*time.Microsecond)) / float64(time.Millisecond)
}

// measureRelay connects to the relay once the way a tunnel would, with this
// computer's certificate, and says how far it got and how long each step took.
// When the relay this computer has written down cannot be reached and the hub
// has another one for it by now, that one is measured: the old address says
// nothing about the network any more.
func measureRelay(ctx context.Context, m *agent.Machine) relayCheck {
	r := reachRelay(ctx, m)
	if r.OK {
		return r
	}
	if there := m.Elsewhere(ctx); there != nil {
		r = reachRelay(ctx, there)
		r.Formerly = m.State.Relay
	}
	return r
}

func reachRelay(ctx context.Context, m *agent.Machine) (r relayCheck) {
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
	p := term.For(w)
	_, _ = fmt.Fprintf(w, "%s %s\n", p.Bold("中继"), r.Address)
	if r.Formerly != "" {
		_, _ = fmt.Fprintf(w, "  %s  门户已经把这台电脑换到这里，本机记的还是 %s。后台服务会自己换过去，也可以运行 whale login 马上换\n", p.Warn("换地址"), r.Formerly)
	}
	if len(r.Resolved) > 0 {
		_, _ = fmt.Fprintf(w, "  %s  %s\n", p.Dim("解析  "), strings.Join(r.Resolved, "、"))
	}
	if r.ConnectMs > 0 {
		_, _ = fmt.Fprintf(w, "  %s %.1f ms（约等于一次往返）\n", p.Dim("TCP    "), r.ConnectMs)
	}
	if r.SecureMs > 0 {
		_, _ = fmt.Fprintf(w, "  %s %.1f ms（含 TCP），协议 %s\n", p.Dim("TLS 1.3"), r.SecureMs, r.Protocol)
	}
	if r.OK {
		_, _ = fmt.Fprintln(w, "  "+p.Dim("证书  ")+"  "+p.OK("中继接受这台电脑的证书"))
	} else {
		_, _ = fmt.Fprintln(w, "  "+p.Lead(term.Bad, "✗ "+r.Error))
	}
}

// --- probing a service end to end --------------------------------------------------------------

// AccessTo makes the access side of one route with this computer's
// certificate, with one connection kept ready at the relay: what a probe or a
// single stream needs. local is where it would listen; a probe never does.
func AccessTo(m *agent.Machine, route, local string) (*tunnel.Settings, error) {
	return AccessWith(m, tunnel.Route{Name: route, Local: local}, 1)
}

// AccessWith is AccessTo with a say in how many connections are kept ready.
// Each of them is one the relay holds open for nothing until a request comes,
// out of a number it has for everybody.
func AccessWith(m *agent.Machine, r tunnel.Route, pool int) (*tunnel.Settings, error) {
	secure, e := m.Secure()
	if e != nil {
		return nil, e
	}
	if r.Local == "" {
		r.Local = "127.0.0.1:1"
	}
	return m.SettingsFor(secure, "access", r, pool)
}

// Resolved asks the hub where a service is reached from this device.
func Resolved(ctx context.Context, m *agent.Machine, ref string) (*agent.ServiceSeen, error) {
	var s agent.ServiceSeen
	if e := m.Call(ctx, "/api/v1/device/resolve", map[string]any{"service": ref, "udp": true}, &s); e != nil {
		return nil, e
	}
	if !tunnel.ValidID.MatchString(s.Route) {
		return nil, errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	if s.Server != "" && s.Server != m.State.Relay {
		// Before the service is taken for one on a relay of its own: it may be
		// this computer that has not heard of the relay's new address.
		if v, e := m.Status(ctx); e == nil {
			_, _ = m.Handed(v)
		}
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
	p := term.For(os.Stdout)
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
				fmt.Printf("%s/%s：%s，%.1f ms\n", d.Name, s.Name, p.OK("通"), t.Ms)
			} else {
				fmt.Printf("%s/%s：%s，%s\n", d.Name, s.Name, p.Bad("不通"), p.Prose(t.Error))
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
		fmt.Println(p.Dim("（探测由中继发起：中继 → 这台设备 → 目标端口。耗时是这一段的，不含访问者到中继的路程）"))
	} else {
		fmt.Println(p.Dim("（探测从这台电脑发起：这里 → 中继 → 对方设备 → 目标端口，包含 TCP 和 TLS 建立）"))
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
