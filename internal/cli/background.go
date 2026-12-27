package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/term"
)

// cmdSetup walks somebody through signing in and offering a first service.
// It asks, and then does exactly what the commands it names would do.
func cmdSetup(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("setup", flag.ContinueOnError)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale setup -h")
	}
	if !agent.Interactive() {
		return exit.Misuse("whale setup 需要在终端里一步一步回答。脚本里请直接用 whale login 和 whale service add")
	}
	in, p := bufio.NewReader(os.Stdin), term.For(os.Stdout)
	step := func(n, what string) { fmt.Println(p.Bold(n) + "：" + p.Prose(what)) }
	ask := func(question, fallback string) string {
		if fallback != "" {
			fmt.Printf("%s %s ", question, p.Accent("["+fallback+"]"))
		} else {
			fmt.Print(question + " ")
		}
		line, _ := in.ReadString('\n')
		if line = strings.TrimSpace(line); line == "" {
			return fallback
		}
		return line
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	step("第 1 步", "登录这台电脑。")
	if _, e = agent.OpenMachine(dir); e != nil {
		if !errors.Is(e, agent.ErrNotEnrolled) && !errors.Is(e, agent.ErrLoggedOut) {
			return e
		}
		var o agent.LoginOptions
		telling(&o, os.Stdout)
		if _, e = agent.Login(ctx, o); e != nil {
			return e
		}
	} else {
		fmt.Println("  " + p.OK("已经登录") + "，跳过。")
	}
	fmt.Println()
	step("第 2 步", "把这台电脑上的一个服务接出去。可用的模板：")
	for _, t := range templates.All {
		fmt.Printf("  %s %s\n", p.Bold(fmt.Sprintf("%-6s", t.Name)), t.About)
	}
	name := ask("\n要接出哪一种？直接回车跳过：", "")
	if name == "" {
		say(term.Plain, "没有添加服务。之后随时可以运行 whale service add <模板>。")
		return nil
	}
	if !templates.Known(name) {
		return exit.Misuse("没有 %s 这个模板", platform.Plain(name))
	}
	t := templates.Of(name)
	hint := ""
	if t.Port != 0 {
		hint = fmt.Sprint(t.Port)
	}
	target := ask("它在这台电脑上的端口：", hint)
	if target == hint {
		target = "" // the usual port: looked at before it is taken, as "service add" does
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	opts := AddOptions{Template: t.Name, Target: target}
	if e = opts.Aim(); e != nil {
		return e
	}
	added, e := AddService(ctx, m, opts)
	if e != nil {
		return e
	}
	added.Await(ctx, m)
	fmt.Println()
	added.print(os.Stdout)
	fmt.Println()
	step("第 3 步", "检查。运行 whale status 看状态，whale doctor 逐层检查。")
	return nil
}

func cmdStart(ctx context.Context, args []string) error {
	if e := noArgs("start", args); e != nil {
		return e
	}
	dir, e := platform.StateDir()
	if e != nil {
		return e
	}
	m, e := agent.OpenMachine(dir)
	if e != nil {
		return e
	}
	if e = agent.Certified(ctx, m, term.For(os.Stdout), func(format string, a ...any) { fmt.Printf(format+"\n", a...) }); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	agent.Park(dir, "")
	if e = b.Ensure(); e != nil {
		if errors.Is(e, platform.ErrNoService) {
			return fmt.Errorf("%w。\n请让下面这条命令一直运行（例如放进你自己的服务管理器）：\n  %s daemon", e, platform.Quoted(b.Exe))
		}
		return e
	}
	say(term.OK, "后台服务已经在运行，%s自动启动。", startsWhen(b))
	return nil
}

// startsWhen names the moment a system starts this service by itself: the
// machine's own with the machine, a person's when that person signs in.
func startsWhen(b *platform.Background) string {
	if b.Machine() {
		return "开机时"
	}
	return "登录系统时"
}

func cmdStop(_ context.Context, args []string) error {
	name := "stop"
	if e := noArgs(name, args); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	// Remembered, so that a later command does not start it again.
	dir, _ := platform.StateDir()
	if dir != "" && (platform.Exists(filepath.Join(dir, agent.StateName)) || platform.Exists(filepath.Join(dir, "join.json"))) {
		agent.Park(dir, agent.ParkedStopped)
	}
	// A whale daemon somebody runs by hand is not this command's to stop, and
	// the computer stays connected through it. That is said, and is not passed
	// off as done.
	byHand := "这台设备还在线：有一个手动运行的 whale daemon，它不归后台服务管。请在运行它的地方结束它（例如按 Ctrl-C；由 Homebrew 启动的用 brew services stop whalebridge）"
	installed, running, _ := b.State()
	gone, e := b.Remove(false)
	// Said only once it is true: the service manager is asked again.
	if still, alive, _ := b.State(); e == nil && (still || alive) {
		e = errors.New("后台服务还在，没有停掉。请再运行一次 whale stop")
	}
	if e != nil {
		for _, f := range gone {
			fmt.Println("已删除 " + f)
		}
		return fmt.Errorf("后台服务没有完全停止：\n%w", e)
	}
	if !installed && !running {
		if agent.Working(dir) {
			return errors.New("这台电脑没有装后台服务，没有需要停止的。" + byHand)
		}
		if !signedInHere() {
			say(term.Plain, "后台服务本来就没有安装，没有需要停止的。")
			if note := platform.MachineNote(); note != "" {
				say(term.Plain, "%s", note)
			}
			return nil
		}
		say(term.Plain, "后台服务本来就没有安装，没有需要停止的。登录还在，whale start 随时恢复。")
		return nil
	}
	say(term.OK, "已停止后台服务，%s也不再自动启动。登录还在，whale start 随时恢复。", startsWhen(b))
	if agent.Working(dir) {
		return errors.New(byHand)
	}
	return nil
}

func cmdRestart(ctx context.Context, args []string) error {
	if e := noArgs("restart", args); e != nil {
		return e
	}
	if _, e := signedIn(); e != nil {
		return e
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	if e = b.Restart(); e != nil {
		return e
	}
	dir, _ := platform.StateDir()
	agent.Park(dir, "")
	say(term.OK, "后台服务已经重新启动。")
	return nil
}

func cmdLogs(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("logs", flag.ContinueOnError)
	n := f.Int("n", 80, "显示最后多少行")
	follow := f.Bool("f", false, "持续显示新写入的内容，Ctrl-C 结束")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 || *n < 0 || *n > 100000 {
		return exit.Misuse("请查看 whale logs -h")
	}
	b, e := platform.NewBackground()
	if e != nil {
		return e
	}
	if b.System == "linux" || b.System == "linux-system" {
		// The journal keeps the log there, and its own tool reads it best.
		argv := []string{"--user", "-u", platform.ServiceUnit, "-n", fmt.Sprint(*n), "--no-pager"}
		if b.Machine() {
			argv = argv[1:]
		}
		if *follow {
			argv = append(argv, "-f")
		}
		journalBin := "journalctl"
		if platform.Elevate != nil {
			journalBin = platform.SystemBin("journalctl")
		}
		cmd := exec.CommandContext(ctx, journalBin, argv...) //nolint:gosec // G204: the system's journal reader, resolved from fixed system paths when elevated, with arguments this program composes
		if platform.Elevate != nil {
			platform.Elevate(cmd)
		}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if e = cmd.Run(); e != nil && ctx.Err() == nil {
			return errors.New("没能读取日志。可以直接运行：" + b.Logs())
		}
		return nil
	}
	path := platform.LogPathFor(b.Dir)
	file, e := os.Open(path)
	if errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("还没有日志（%s）。后台服务启动过之后才会有", path)
	}
	if e != nil {
		return fmt.Errorf("日志 %s 无法读取", path)
	}
	defer file.Close()
	if e = tail(file, os.Stdout, *n); e != nil || !*follow {
		return e
	}
	// The service cuts its log back when it grows too long. A file that got
	// shorter is read from its start again.
	at, _ := file.Seek(0, io.SeekCurrent)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
		st, e := file.Stat()
		if e != nil {
			return nil
		}
		if st.Size() < at {
			at, _ = file.Seek(0, io.SeekStart)
		}
		copied, _ := io.Copy(os.Stdout, file)
		at += copied
	}
}

// tail copies the last n lines of a file and leaves it positioned at its end.
func tail(file *os.File, w io.Writer, n int) error {
	st, e := file.Stat()
	if e != nil {
		return e
	}
	if n == 0 {
		_, e = file.Seek(0, io.SeekEnd)
		return e
	}
	const chunk = 64 << 10
	var parts [][]byte
	lineCount, total := 0, 0
	for at := st.Size(); at > 0 && lineCount <= n; {
		step := min(int64(chunk), at)
		at -= step
		part := make([]byte, step)
		if _, e = file.ReadAt(part, at); e != nil && !errors.Is(e, io.EOF) {
			return e
		}
		lineCount += bytes.Count(part, []byte{'\n'})
		total += len(part)
		parts = append(parts, part)
	}
	buf := make([]byte, 0, total)
	for i := len(parts) - 1; i >= 0; i-- {
		buf = append(buf, parts[i]...)
	}
	lines := strings.SplitAfter(string(buf), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	_, e = io.WriteString(w, strings.Join(lines, ""))
	_, _ = file.Seek(0, io.SeekEnd)
	return e
}
