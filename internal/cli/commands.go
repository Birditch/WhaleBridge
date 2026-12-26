package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
)

// scan reads the options of a command wherever they stand among its
// arguments, and returns the arguments that are not options. Everything after
// a lone -- is left as it is.
func scan(f *flag.FlagSet, args []string) ([]string, error) {
	var opts, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		opts = append(opts, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		if fl := f.Lookup(name); fl != nil {
			if b, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				opts = append(opts, args[i])
			}
		}
	}
	if e := parse(f, opts); e != nil {
		return nil, e
	}
	return rest, nil
}

// say tells the person something on standard output: what it says first in a
// style, and the commands it goes on to name as what there is to type.
func say(s term.Style, format string, a ...any) {
	fmt.Println(term.For(os.Stdout).Lead(s, fmt.Sprintf(format, a...)))
}

// emit prints one JSON document.
func emit(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }

// confirm asks a yes-or-no question of the person at the terminal. Where
// there is nobody to ask, the answer is no and the caller says which option
// would have said yes.
func confirm(question string) bool {
	if !agent.Interactive() {
		return false
	}
	p := term.For(os.Stdout)
	fmt.Print(p.Bold(question) + " " + p.Accent("[y/N]") + " ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes"
}

// signedIn opens this computer for a command that needs it signed in.
func signedIn() (*agent.Machine, error) {
	dir, e := platform.StateDir()
	if e != nil {
		return nil, e
	}
	return agent.OpenMachine(dir)
}

// verb is one command: it is given what stands after its name.
type verb func(ctx context.Context, args []string) error

func verbs() map[string]verb {
	return map[string]verb{
		"login": cmdLogin, "up": cmdUp, "logout": cmdLogout, "setup": cmdSetup, "status": cmdStatus, "facts": cmdFacts,
		"start": cmdStart, "stop": cmdStop, "down": cmdStop, "restart": cmdRestart, "logs": cmdLogs,
		"doctor": cmdDoctor, "netcheck": cmdNetcheck, "ping": cmdPing, "connect": cmdConnect, "pair": cmdPair,
		"uninstall": cmdUninstall,
		"update": func(ctx context.Context, args []string) error {
			return updateCommand(ctx, flag.NewFlagSet("update", flag.ContinueOnError), args)
		},
		"daemon": func(ctx context.Context, args []string) error {
			// Not among the commands a person is shown: the running version asks
			// a new one this before it lets itself be replaced.
			if len(args) == 1 && args[0] == "--check" {
				return agent.SelfCheck(ctx)
			}
			f := flag.NewFlagSet("daemon", flag.ContinueOnError)
			wait := f.Bool("wait", false, "没有登录时不结束，等到登录为止：给不管有没有登录都会启动、结束了就重新启动它的服务管理器用")
			rest, e := scan(f, args)
			if e != nil {
				return e
			}
			if len(rest) != 0 {
				return exit.Misuse("多余参数，请查看 whale daemon -h")
			}
			return agent.Daemon(ctx, *wait)
		},
		"device list": cmdDeviceList, "device info": cmdDeviceInfo, "device rename": cmdDeviceRename, "device revoke": cmdDeviceRevoke,
		"service add": cmdServiceAdd, "service list": cmdServiceList, "service info": cmdServiceInfo, "service update": cmdServiceUpdate,
		"service enable":    func(ctx context.Context, a []string) error { return cmdServicePause(ctx, "service enable", a, false) },
		"service disable":   func(ctx context.Context, a []string) error { return cmdServicePause(ctx, "service disable", a, true) },
		"service remove":    cmdServiceRemove,
		"service address":   cmdServiceAddress,
		"service templates": cmdServiceTemplates,
		"relay list":        cmdRelayList, "relay status": cmdRelayStatus,
	}
}

// managed reports whether a word is one of the commands of a signed-in
// computer, as opposed to those that work on a configuration file.
func managed(cmd string) bool {
	if cmd == "device" || cmd == "service" || cmd == "relay" || cmd == "daemon" || cmd == "down" {
		return true
	}
	_, ok := guides[cmd]
	return ok
}

// command runs one of the commands of a signed-in computer.
func command(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, rest, table := args[0], args[1:], verbs()
	if cmd == "device" || cmd == "service" || cmd == "relay" {
		if len(rest) == 0 || rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
			fmt.Println(groupText(term.For(os.Stdout), cmd))
			if len(rest) == 0 {
				return exit.Misuse("请写明要做什么，例如 whale %s list", cmd)
			}
			return flag.ErrHelp
		}
		run := table[cmd+" "+rest[0]]
		if run == nil {
			return &misread{"没有 whale " + cmd + " " + platform.Plain(rest[0]) + " 这个命令。", func(p term.Paint) string { return groupText(p, cmd) }}
		}
		return run(ctx, rest[1:])
	}
	if run := table[cmd]; run != nil {
		return run(ctx, rest)
	}
	return &misread{"没有 " + platform.Plain(cmd) + " 这个命令。", usageText}
}

// noArgs is for a command that takes no arguments: it says so when there are
// some.
func noArgs(name string, args []string) error {
	rest, e := scan(flag.NewFlagSet(name, flag.ContinueOnError), args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale %s -h", name)
	}
	return nil
}
