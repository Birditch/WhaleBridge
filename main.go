package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime"
	"syscall"
)

var version = "0.2.0"

func main() {
	if e := execute(os.Args[1:]); e != nil {
		log.Print(e)
		os.Exit(1)
	}
}
func execute(args []string) error {
	if len(args) == 0 {
		return errors.New("用法 whalebridge init|issue|check|probe|doctor|run|health|diagnose|version [-h]")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	cmd := args[0]
	var o options
	if cmd == "version" {
		fmt.Println("WhaleBridge", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return nil
	}
	if cmd == "init" || cmd == "issue" {
		f.StringVar(&o.dir, "dir", "kit", "新目录")
		f.StringVar(&o.server, "server", "127.0.0.1:24443", "中继域名或 IP 加端口")
		f.StringVar(&o.local, "local", "127.0.0.1:17681", "国内接入地址")
		f.StringVar(&o.target, "target", "", "日本设备批准的固定服务 host:port")
		f.StringVar(&o.route, "route", "orca", "隧道 ID")
		if cmd == "init" {
			f.StringVar(&o.listen, "listen", "127.0.0.1:24443", "中继监听地址")
			f.StringVar(&o.admin, "admin", "127.0.0.1:19441", "管理回环地址")
		} else {
			f.StringVar(&o.id, "id", "", "新身份 ID")
			f.StringVar(&o.ca, "ca", "", "离线 CA 目录")
			f.StringVar(&o.role, "role", "", "device、access 或 relay")
		}
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("多余参数，请查看 -h")
		}
		if cmd == "init" {
			return initialize(o)
		}
		if o.ca == "" {
			return errors.New("ca 需要指定离线 CA 目录")
		}
		ca, e := openCA(o.ca)
		if e != nil {
			return e
		}
		p, e := issue(o, ca)
		if e == nil {
			fmt.Printf("pins.%s = %s\n", o.id, p)
		}
		return e
	}
	path := f.String("config", "bridge.yaml", "配置文件")
	container := f.Bool("container", false, "仅限专用 Docker bridge 网络的中继")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("多余参数，请查看 -h")
	}
	s, e := load(*path)
	if e != nil {
		return e
	}
	switch cmd {
	case "doctor":
		return doctor(s)
	case "probe":
		if s.Role != "device" {
			return errors.New("probe 仅使用 device 的固定目标")
		}
		for i, r := range s.Routes {
			c, e := net.DialTimeout("tcp", r.Target, s.Dial)
			if e != nil {
				return fmt.Errorf("routes[%d].target 不可达，请检查服务、端口和网络命名空间", i)
			}
			c.Close()
			fmt.Printf("routes[%d] TCP 可达\n", i)
		}
		return nil
	case "check":
		fmt.Printf("配置有效，角色 %s，隧道 %d，证书到期 %s\n", s.Role, len(s.Routes), s.leaf.NotAfter.Format("2006-01-02"))
		return nil
	case "health", "diagnose":
		return inspect(s, cmd)
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return run(ctx, s, *path, *container)
	}
	return errors.New("未知命令，请运行 whalebridge 查看用法")
}
