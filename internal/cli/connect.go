package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/logs"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
)

// ConnectPool is how many connections "whale connect" keeps ready at the relay
// when it is not told. A connection that arrives while none is ready waits for
// one to be made, which is a TCP and a TLS handshake with the relay: with one
// kept ready and 20 ms to the relay and back, clients that came four at a time
// each waited a fifth longer for their first byte than with four. Four is also
// what a device keeps ready for a service of the tcp, api and ws templates,
// and beyond what the device keeps ready a request waits for the device
// instead. The measurement is in docs/performance.md.
const ConnectPool = 4

// connectPoolMax is the most one "whale connect" may ask the relay to hold.
const connectPoolMax = 16

func cmdConnect(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("connect", flag.ContinueOnError)
	listen := f.String("listen", "", "本机监听地址，只能是回环地址，例如 127.0.0.1:2222；默认由系统挑一个空闲端口")
	stdio := f.Bool("stdio", false, "把一条连接接到标准输入输出（给 ssh 的 ProxyCommand 用）")
	pool := f.Int("pool", 0, "预先连到中继、随时可用的连接数，1 到 "+strconv.Itoa(connectPoolMax)+"，默认 "+strconv.Itoa(ConnectPool)+"。同时新建的连接比它多时，多出来的要现连")
	way := f.String("direct", "", "两台电脑之间能不能不经中继直接连：auto 能直连就直连（默认），off 只经中继，only 只走直连")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	switch *way {
	case "", "auto", "off", "only":
	default:
		return exit.Misuse("--direct 请填 auto、off 或 only")
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明要连哪个服务，例如 whale connect office-mac/ssh")
	}
	if *stdio && *listen != "" {
		return exit.Misuse("--stdio 和 --listen 只能用一个")
	}
	if *pool < 0 || *pool > connectPoolMax {
		return exit.Misuse("--pool 请填 1 到 %d，或不填", connectPoolMax)
	}
	if *stdio && *pool != 0 {
		return exit.Misuse("--pool 对 --stdio 没有用：它只接一条连接")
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
	datagrams := where.Proto == "udp"
	switch {
	case datagrams && *stdio:
		return exit.Misuse("%s/%s 是 UDP 服务，--stdio 接的是一条连接，用不上。请用 --listen", where.Device.Name, where.Name)
	case datagrams && *pool != 0:
		return exit.Misuse("--pool 对 UDP 服务没有用：全部数据报走同一条连接")
	}
	if *stdio {
		return connectStdio(ctx, m, where, *way)
	}
	local := *listen
	if local == "" {
		// A port of the system's choosing, found by asking for one.
		if local, e = freePort(datagrams); e != nil {
			return e
		}
	}
	route := tunnel.Route{Name: where.Route, Local: local}
	ready := cmp.Or(*pool, ConnectPool)
	if datagrams {
		route.Proto, ready = "udp", 1
	}
	cfg, e := AccessWith(m, route, ready)
	if e != nil {
		return e
	}
	directly(cfg, *way)
	svc, e := tunnel.Serve(cfg, false)
	if e != nil {
		return fmt.Errorf("%s 监听失败：端口可能已被占用，换一个 --listen", local)
	}
	defer func() { svc.Close() }()
	p := term.For(os.Stdout)
	taken := p.OK("已接上 " + where.Device.Name + "/" + where.Name)
	if datagrams {
		fmt.Printf("%s（udp）。发到本机 %s 的 UDP 数据报就是发给它的。Ctrl-C 结束。\n", taken, p.Accent(local))
	} else {
		fmt.Printf("%s（%s）。连接本机的 %s 就是连接它。Ctrl-C 结束。\n", taken, where.Proto, p.Accent(local))
	}
	if took, e := ProbeRoute(ctx, cfg); e != nil {
		say(term.Warn, "注意：现在探测不通（%v）。这个端口会一直开着，对方恢复后就能用。", e)
	} else {
		fmt.Printf("%s，%.0f ms。\n", p.OK("端到端探测通过"), ms(took))
	}
	if cfg.Direct == "only" {
		say(term.Bold, "只走直连：直连建立之前，连接会被直接关闭，不经中继。")
	}
	// The port stays open for as long as the command runs, and the relay may
	// get another address in that time. Then this end goes there too.
	for {
		t := svc.Engine().ByRoute[where.Route]
		here, leave := context.WithCancel(ctx)
		moved := make(chan bool, 1)
		go func() {
			defer leave()
			moved <- m.Astray(here, func() bool {
				// What goes directly to the other computer does not need the
				// relay, and is not cut for the sake of finding it. How many
				// connections there are says nothing: those that wait for a
				// relay which is gone are among them.
				st := t.Snapshot()
				return st.Online || st.DirectState == "up"
			})
		}()
		sayDirect(here, t)
		if !<-moved {
			return nil
		}
		say(term.Warn, "中继换了地址：%s。这个端口不变，接着用新的中继。", m.State.Relay)
		svc.Close()
		if cfg, e = AccessWith(m, route, ready); e != nil {
			return e
		}
		directly(cfg, *way)
		again, e := tunnel.Serve(cfg, false)
		if e != nil {
			return fmt.Errorf("%s 重新监听失败：端口可能已被占用，换一个 --listen", local)
		}
		svc = again
	}
}

// directly applies what --direct said to the access side about to start. A
// computer whose whale.yaml says direct: off stays off unless told here.
func directly(cfg *tunnel.Settings, way string) {
	switch way {
	case "auto":
		cfg.Direct = ""
	case "off", "only":
		cfg.Direct = way
	}
}

// sayDirect tells the person, until the command ends, which way their
// connections are going: each change once.
func sayDirect(ctx context.Context, t *tunnel.Tunnel) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	said := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		st := t.Snapshot()
		state := st.DirectState
		if state == "trying" || state == "waiting" {
			if said != "up" {
				continue // nothing to tell yet
			}
			state = "down"
		}
		if state == said || state == "" {
			continue
		}
		switch state {
		case "up":
			where := "跨公网"
			if st.DirectNear {
				where = "同一个网络内"
			}
			say(term.OK, "已直连（%s），往返 %.0f ms。之后的连接不经过中继。", where, st.DirectRTTms)
		case "down":
			say(term.Warn, "直连断开，之后的连接经中继；能直连时会自动换回来。")
		case "none":
			say(term.Warn, "没能直连：两端之间打不通。数据经中继转发，不影响使用。")
		case "off":
			say(term.Warn, "没有直连：%s。数据经中继转发。", st.DirectNote)
		}
		said = state
	}
}

// freePort finds a loopback port of this computer that nobody listens on, for
// connections or for datagrams.
func freePort(datagrams bool) (string, error) {
	none := errors.New("这台电脑上找不到可用的回环端口")
	if datagrams {
		c, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			return "", none
		}
		defer c.Close()
		return c.LocalAddr().String(), nil
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return "", none
	}
	defer l.Close()
	return l.Addr().String(), nil
}

// StdioAsk is how long "whale connect --stdio" lets its connection wait for the
// relay to let it through before it asks why alongside. A relay lets a
// connection through within a round trip or two. One it keeps waiting is
// waiting for the device, as for a device that has just dropped off: asked
// only once that wait was over, the reason took the same wait a second time,
// and ssh sat for twice as long before it said anything.
var StdioAsk = time.Second

// connectStdio carries one connection between this process's standard input
// and output and the service. Nothing but the stream goes to standard output.
func connectStdio(ctx context.Context, m *agent.Machine, where *agent.ServiceSeen, way string) error {
	logs.SendTo(io.Discard) // standard error belongs to whoever started this
	cfg, e := AccessTo(m, where.Route, "")
	if e != nil {
		return e
	}
	directly(cfg, way)
	// This command carries one connection. It may wait for the direct
	// connection for a little less long than it waits before it asks why
	// nothing is happening. Where a direct connection could not be made a
	// while ago, on this network, it does not try: the attempt would cost the
	// connection its wait and gain it nothing. Asked for by name, it does.
	cfg.DirectGrace = StdioAsk * 4 / 5
	if cfg.Direct == "" && way == "" && !agent.DirectLikely(m.Dir, where.Route) {
		cfg.Direct = "off"
	}
	g := tunnel.NewEngine(cfg)
	g.Log = logs.NewJournal()
	g.Start()
	defer g.Stop(false)
	if cfg.Direct != "off" {
		defer func() {
			// What counts is the way this command's own connection went. One
			// that had to go through the relay although nothing declined the
			// meeting was not served by waiting, whether the direct connection
			// came too late or not at all.
			st := g.ByRoute[where.Route].Snapshot()
			switch {
			case st.DirectUp+st.DirectDown > 0:
				agent.RememberDirect(m.Dir, where.Route, true)
			case st.Up+st.Down > 0 && st.DirectState != "off" && st.DirectState != "waiting":
				agent.RememberDirect(m.Dir, where.Route, false)
			}
		}()
	}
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
	// Why nothing came back is asked in a way that gets an answer, once, and
	// by whichever of the two below comes first.
	var once sync.Once
	why := make(chan error, 1)
	ask := func() {
		once.Do(func() {
			go func() {
				check, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				_, e := ProbeRoute(check, cfg)
				why <- e
			}()
		})
	}
	// Still neither let through nor turned away after a while: see StdioAsk.
	// A connection that was let through is never asked about while it runs.
	t := g.ByRoute[where.Route]
	early := time.AfterFunc(StdioAsk, func() {
		if t.Streams.Load() == 0 && t.Snapshot().ErrorCode == "" {
			ask()
		}
	})
	defer early.Stop()
	select {
	case <-ctx.Done():
		return nil
	case n := <-done:
		if n > 0 {
			return nil
		}
	}
	// Not one byte came back.
	ask()
	select {
	case <-ctx.Done():
		return nil
	case e = <-why:
	}
	// An answer that only says the command was ended is not one.
	if e != nil && ctx.Err() == nil {
		return fmt.Errorf("没能接上 %s/%s：%w", where.Device.Name, where.Name, e)
	}
	return nil
}
