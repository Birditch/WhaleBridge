// Package orca is the Orca adapter. Everything this program knows about Orca
// is here and in one line of the templates: where Orca's own command line is
// found, and how it is asked to make an access link that carries an address.
// The relay, the hub and the wire protocol know nothing of it; to them the
// service made from the orca template is a WebSocket service like any other.
//
// The adapter gives Orca an address and nothing else. It does not read
// Orca's configuration, its pairing links or its keys, and who may use the
// link Orca prints is Orca's own business.
//
// Only the command line imports this package. A test that can reach it must
// keep it away from the Orca of the computer the tests run on, see TestMain.
package orca

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
)

// Command finds Orca's own command line. On Linux it is called orca-ide;
// plain "orca" there is the GNOME screen reader and is never run.
//
// Inside a test it finds only what WHALE_ORCA names. Running the Orca of the
// computer the tests happen to run on makes a real access link there, and no
// test may do that by forgetting to say otherwise.
func Command() string {
	if v := os.Getenv("WHALE_ORCA"); v != "" {
		return v
	}
	if testing.Testing() {
		return ""
	}
	name := "orca"
	if runtime.GOOS == "linux" {
		name = "orca-ide"
	}
	if p, e := exec.LookPath(name); e == nil {
		return p
	}
	if runtime.GOOS == "darwin" {
		if st, e := os.Stat("/usr/local/bin/orca"); e == nil && !st.IsDir() {
			return "/usr/local/bin/orca"
		}
	}
	return ""
}

// OwnAddress reports whether address is the address the hub this computer is
// signed in to gives a service that is reached by its link:
// ws(s)://<the hub's host>/t/<link>, and nothing before, between or after.
// What the hub answers is passed to another program as an argument, and is
// not taken on trust for that.
func OwnAddress(hub, address string) bool {
	var front string
	if host, ok := strings.CutPrefix(hub, "https://"); ok {
		front = "wss://" + host + "/t/"
	} else if host, ok := strings.CutPrefix(hub, "http://"); ok {
		front = "ws://" + host + "/t/"
	} else {
		return false
	}
	link, ok := strings.CutPrefix(address, front)
	return ok && hubapi.ValidLink.MatchString(link)
}

// Pair has Orca make an access link that carries the address of this
// computer's Orca service. The computer is only asked about: its background
// service is left as the person left it.
func Pair(ctx context.Context, mobile bool, extra []string) error {
	if platform.SystemScope() {
		return errors.New("whale pair 仅用于当前用户的桌面环境，不能在 --system 系统级模式下运行")
	}
	// Whoever asks for Orca's JSON gets that on standard output and nothing
	// else. What this program has to say goes to the other one.
	machine, words := asksForJSON(extra), os.Stdout
	if machine {
		words = os.Stderr
	}
	p := term.For(words)
	say := func(format string, args ...any) { _, _ = fmt.Fprintf(words, format+"\n", args...) }
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	if _, e = agent.OpenMachine(dir); e != nil {
		if errors.Is(e, agent.ErrNotEnrolled) {
			return fmt.Errorf("%w\n登录后接出 Orca：whale up orca", e)
		}
		return e
	}
	now := agent.Survey(ctx, dir)
	if now.Problem != "" {
		return errors.New("暂时无法从门户取得这台电脑的地址：" + now.Problem)
	}
	var svc *agent.Offered
	for i := range now.Services {
		if v := &now.Services[i]; v.Template == "orca" && (svc == nil || v.Name == "orca") {
			svc = v
		}
	}
	switch {
	case svc == nil:
		return errors.New("这台电脑还没有接出 Orca。先运行 whale service add orca（或 whale up orca）")
	case svc.Mode != "link":
		return fmt.Errorf("服务 %s 现在的访问方式是 %s，没有可以交给 Orca 的地址。改回来：whale service update %s --mode link", svc.Name, svc.Mode, svc.Name)
	case svc.Paused:
		return fmt.Errorf("服务 %s 已暂停。恢复它：whale service enable %s", svc.Name, svc.Name)
	case svc.Address == "":
		return errors.New("门户没有给出这个服务的地址，请稍后再试")
	case !OwnAddress(now.Hub, svc.Address):
		return fmt.Errorf("门户给出的地址不是 %s 上的鲸桥地址，没有交给 Orca：%s", now.Hub, platform.Plain(svc.Address))
	case svc.Local == "unreachable":
		return fmt.Errorf("Orca 没有在这台电脑上运行（%s 连不上）。请先打开 Orca，再运行 whale pair", svc.Target) //nolint:staticcheck // ST1005: the sentence begins with the name of a product
	}
	switch {
	case now.Online:
	case now.Manual:
		say("%s", p.Lead(term.Warn, "注意：这台电脑现在没有连上中继。后台服务由你自己运行：请让 whale daemon 一直开着，链接才打得开。\n"))
	case now.Stopped || !now.Agent.Running:
		say("%s", p.Lead(term.Warn, "注意：后台服务没有在运行，这台电脑现在连不上。链接照常生成，但要等你运行 whale start 之后才打得开。\n"))
	default:
		say("%s", p.Lead(term.Warn, "注意：这台电脑还没有连上中继，后台服务正在重试。连上之后链接才打得开。\n"))
	}
	address := platform.Plain(svc.Address)
	bin := Command()
	if bin == "" {
		say("没有找到 Orca 的命令行。请在这台电脑的 Orca 里手动生成链接：\n\n  Settings → Remote Orca Servers → This computer → Share\n  “Who will open the link” 选 Custom address，填入下面的地址，再点 Create link\n\n  %s\n\n生成之后，复制 Access link（访问链接），粘贴到另一台电脑的 Orca 里。\n不要用 Browser link（浏览器链接），它经过鲸桥打不开。\n\n给手机用的话，在“配对手机 → 添加自定义地址…”里填这个地址，填过一次 Orca 就会记住；\n上面的 Share 窗口不会，Orca 重启之后要重新填。", p.Accent(address))
		return nil
	}
	args := []string{"pair"}
	if mobile {
		args = append(args, "--mobile")
	}
	args = append(args, "--address", address)
	if !machine {
		args = append(args, "--json")
	}
	say("正在让 Orca 生成访问链接（通告地址是这台电脑的鲸桥地址）。\n%s，请只交给你自己的设备。\n", p.Warn("链接等同于密码"))
	cmd := exec.CommandContext(ctx, bin, append(args, extra...)...) //nolint:gosec // G204: Orca's own command line, found on this computer, with the options the person wrote; no shell reads them
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if machine {
		if cmd.Run() != nil {
			return errNoLink
		}
		return nil
	}
	// The answer is a credential, and is kept in memory only.
	var answer bytes.Buffer
	cmd.Stdout = &answer
	// Something Orca started may hold on to its output after it has ended.
	cmd.WaitDelay = time.Second
	e = cmd.Run()
	return tell(answer.Bytes(), address, mobile, e != nil && !errors.Is(e, exec.ErrWaitDelay))
}
