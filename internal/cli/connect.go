package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/logs"
	"whalebridge/internal/tunnel"
)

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
