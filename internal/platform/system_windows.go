//go:build windows

package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"whalebridge/internal/exit"
	"whalebridge/internal/logs"
)

// The machine's service on Windows is a service of the system's own kind,
// named WhaleBridge. It runs as LocalService, the built-in account for
// services that need the network and nothing of the machine, and keeps its
// state in %ProgramData%\WhaleBridge, which only that account and
// administrators can open. This program registers the service when an
// administrator signs the machine in, and removes it when asked to.

const winService = "WhaleBridge"

var errNoSystemService = errors.New("这台机器上还没有登记鲸桥的 Windows 服务")

// stateACL gives the system and administrators everything in the state
// directory, the service's account what reading and writing take, and nobody
// else anything. What is made inside inherits it.
const stateACL = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;LS)"

func asService() bool {
	in, e := svc.IsWindowsService()
	return e == nil && in
}

func machineWide() bool { return asService() || windows.GetCurrentProcessToken().IsElevated() }

// machineService reports whether the machine has a service of its own. Its
// state directory is made when an administrator signs the machine in, and that
// it is there is all that others can see of it.
func machineService() bool { return Exists(SystemHome()) }

// DropState has nothing to do here: an administrator's command removes the
// state directory like any other.
func DropState() {}

// An administrator's terminal is one, whatever is typed into it.
const (
	asAdministrator = "在“以管理员身份运行”的终端里执行同样的命令"
	sudoPrefix      = ""
)

// mkState makes the state directory itself, its parent being there. That of
// the machine's service has its access list from the moment it exists.
func mkState(dir string) error {
	if !SystemScope() {
		return os.Mkdir(dir, 0700)
	}
	sd, e := windows.SecurityDescriptorFromString(stateACL)
	if e != nil {
		return e
	}
	name, e := windows.UTF16PtrFromString(dir)
	if e != nil {
		return e
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return windows.CreateDirectory(name, sa)
}

func SystemHome() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "WhaleBridge")
}

func enterSystem(bool) error {
	if asService() {
		return nil
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return &DeniedError{"系统级的后台服务由管理员管理：请在“以管理员身份运行”的终端里执行这个命令。\n不安装服务也可以使用：whale --user login，然后自己运行 whale --user daemon"}
	}
	dir, e := StateDir()
	if e != nil {
		return e
	}
	made, e := MakeStateDir(dir)
	if e != nil {
		return errors.New("不能创建状态目录 " + dir)
	}
	if made {
		fresh = dir
		return nil
	}
	// One that was there may have been made by something else.
	sd, e := windows.SecurityDescriptorFromString(stateACL)
	if e == nil {
		var list *windows.ACL
		if list, _, e = sd.DACL(); e == nil {
			e = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
		}
	}
	if e != nil {
		return errors.New("不能设置状态目录 " + dir + " 的访问权限：" + e.Error())
	}
	return nil
}

// withService opens the service manager and the service, nil when it is not
// registered.
func withService(use func(*mgr.Mgr, *mgr.Service) error) error {
	m, e := mgr.Connect()
	if e != nil {
		return errors.New("不能连接 Windows 的服务管理器（需要管理员权限）：" + e.Error())
	}
	defer func() { _ = m.Disconnect() }()
	s, e := m.OpenService(winService)
	if e != nil {
		// A service that cannot be opened is one that is not registered.
		return use(m, nil)
	}
	defer s.Close()
	return use(m, s)
}

func (b *Background) systemState() (installed, running bool, pid int) {
	_ = withService(func(_ *mgr.Mgr, s *mgr.Service) error {
		if s == nil {
			return nil
		}
		installed = true
		if st, e := s.Query(); e == nil {
			running, pid = st.State == svc.Running, int(st.ProcessId)
		}
		return nil
	})
	return installed, running, pid
}

// halt stops the service and waits for it to be stopped.
func halt(s *mgr.Service) error {
	// A service that cannot be asked is on its way out and counts as stopped.
	st, e := s.Query()
	if e != nil || st.State == svc.Stopped {
		return nil //nolint:nilerr // see above
	}
	if _, e = s.Control(svc.Stop); e != nil {
		return errors.New("没能停下 Windows 服务：" + e.Error())
	}
	for end := time.Now().Add(UnloadWait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if st, e = s.Query(); e != nil || st.State == svc.Stopped {
			return nil //nolint:nilerr // see above
		}
	}
	return errors.New("没能停下 Windows 服务。可以手动执行：sc stop " + winService)
}

func (b *Background) systemEnsure() error {
	if home := os.Getenv("USERPROFILE"); home != "" && strings.HasPrefix(strings.ToLower(b.Exe), strings.ToLower(home)+`\`) {
		return errors.New("鲸桥的 Windows 服务用 LocalService 账户运行，读不到用户目录里的程序（" + b.Exe + "）。\n请用 MSI 安装包把 whale 装到 Program Files，再在管理员终端里运行 whale login")
	}
	line := windows.ComposeCommandLine([]string{b.Exe, "--system", "daemon"})
	e := withService(func(m *mgr.Mgr, s *mgr.Service) error {
		if s == nil {
			made, e := m.CreateService(winService, b.Exe, mgr.Config{
				DisplayName: "WhaleBridge", Description: "鲸桥的后台服务：保持这台电脑与中继的连接，转发它接出的服务。",
				StartType: mgr.StartAutomatic, DelayedAutoStart: true, ServiceStartName: `NT AUTHORITY\LocalService`,
			}, "--system", "daemon")
			if e != nil {
				return errors.New("没能登记 Windows 服务：" + e.Error())
			}
			defer made.Close()
			s = made
			// Ended by anything but being stopped, it is started again.
			_ = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}, {Type: mgr.ServiceRestart, Delay: 15 * time.Second}, {Type: mgr.ServiceRestart, Delay: time.Minute}}, 86400)
			_ = s.SetRecoveryActionsOnNonCrashFailures(true)
		} else if c, e := s.Config(); e == nil && c.BinaryPathName != line {
			// The program moved. The service is pointed at where it is now.
			if e = halt(s); e != nil {
				return e
			}
			c.BinaryPathName = line
			if e = s.UpdateConfig(c); e != nil {
				return errors.New("没能更新 Windows 服务的登记：" + e.Error())
			}
		}
		if st, e := s.Query(); e == nil && st.State == svc.Running {
			return nil
		}
		if e := s.Start(); e != nil {
			return errors.New("没能启动 Windows 服务：" + e.Error())
		}
		return nil
	})
	if e != nil {
		return e
	}
	if !b.started() {
		return errors.New("后台服务启动后没有保持运行。请查看日志 " + LogPathFor(b.Dir))
	}
	return nil
}

// systemRemove stops the service and takes its registration away. Asked by
// the service itself there is nothing to do: it stops, and a service that
// stopped by itself is not started again.
func (b *Background) systemRemove(last bool) ([]string, error) {
	if last {
		return nil, nil
	}
	return nil, withService(func(_ *mgr.Mgr, s *mgr.Service) error {
		if s == nil {
			return nil
		}
		if e := halt(s); e != nil {
			return e
		}
		if e := s.Delete(); e != nil {
			return errors.New("没能移除 Windows 服务：" + e.Error())
		}
		return nil
	})
}

func (b *Background) systemRestart() error {
	return withService(func(_ *mgr.Mgr, s *mgr.Service) error {
		if s == nil {
			return errNoSystemService
		}
		if e := halt(s); e != nil {
			return e
		}
		if e := s.Start(); e != nil {
			return errors.New("没能重新启动 Windows 服务：" + e.Error())
		}
		return nil
	})
}

func (b *Background) systemLogs() string { return LogPathFor(b.Dir) }

// serviceRun is the service as the service manager sees it.
type serviceRun struct {
	run func(context.Context) error
	err error
}

func (h *serviceRun) Execute(_ []string, asked <-chan svc.ChangeRequest, state chan<- svc.Status) (bool, uint32) {
	state <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	state <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case h.err = <-done:
			state <- svc.Status{State: svc.StopPending}
			var told *exit.Said
			if h.err == nil || errors.As(h.err, &told) && told.Status == exit.Idle {
				// Nothing to run, or nothing more: stopped, and not started again.
				h.err = nil
				return false, 0
			}
			// A failure of its own, which the recovery settings answer by
			// starting it again.
			return true, 1
		case r := <-asked:
			switch r.Cmd {
			case svc.Interrogate:
				state <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				state <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				cancel()
				select {
				case e := <-done:
					_ = e // asked to stop: how it ended is no failure
				case <-time.After(18 * time.Second):
				}
				return false, 0
			}
		}
	}
}

// UnderManager runs the service the way this system's service manager wants
// it run: started by Windows as a service, it answers the service manager,
// and what it would print goes to its log file, since nothing reads the
// output of a service.
func UnderManager(ctx context.Context, run func(context.Context) error) error {
	if !asService() {
		return run(ctx)
	}
	if dir, e := StateDir(); e == nil {
		path := LogPathFor(dir)
		_ = os.MkdirAll(filepath.Dir(path), 0700)
		if f, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); e == nil {
			logs.SendTo(f)
			os.Stdout, os.Stderr = f, f
		}
	}
	h := &serviceRun{run: run}
	if e := svc.Run(winService, h); e != nil {
		return e
	}
	return h.err
}
