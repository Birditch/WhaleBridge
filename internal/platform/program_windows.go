//go:build windows

package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// RemoveProgram deletes the file of a program, which may be this very one. A
// program that is running can be moved here and not deleted. It is moved out
// of its directory, to where temporary files go, and deleted there by a
// PowerShell that waits for this process to end. Should that not come about,
// one file is left in a place the system tidies.
func RemoveProgram(exe string) error {
	e := Remove(exe)
	if e == nil || !errors.Is(e, accessDenied) {
		return e
	}
	pid := strconv.Itoa(os.Getpid())
	aside := filepath.Join(os.TempDir(), "whale-removed-"+pid+".exe")
	_ = os.Remove(aside)
	if os.Rename(exe, aside) != nil {
		return e
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	// What is deleted is named in the environment, where no character of it
	// means anything to a shell.
	cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", //nolint:gosec // G204: the system's own PowerShell by its fixed place, with a command that is all written here
		"Wait-Process -Id $env:WHALE_GONE_PID -ErrorAction SilentlyContinue; Remove-Item -LiteralPath $env:WHALE_GONE -Force")
	cmd.Env = append(os.Environ(), "WHALE_GONE="+aside, "WHALE_GONE_PID="+pid)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	_ = cmd.Start()
	return nil
}

// userEnvironment is where Windows keeps the environment of the person who is
// signed in. Tests replace it.
var userEnvironment = "Environment"

// leavePath takes a directory off the PATH of the person, where the install
// script put it, and reports whether it was there.
func leavePath(dir string) bool {
	key, e := registry.OpenKey(registry.CURRENT_USER, userEnvironment, registry.QUERY_VALUE|registry.SET_VALUE)
	if e != nil {
		return false
	}
	defer key.Close()
	list, kind, e := key.GetStringValue("Path")
	if e != nil {
		return false
	}
	rest, found := without(list, dir, func(s string) string {
		if long, e := registry.ExpandString(s); e == nil {
			return long
		}
		return s
	})
	if !found {
		return false
	}
	set := key.SetExpandStringValue
	if kind == registry.SZ {
		set = key.SetStringValue
	}
	if set("Path", rest) != nil {
		return false
	}
	// Programs that are running are told that the environment has changed.
	if name, e := windows.UTF16PtrFromString("Environment"); e == nil {
		const everybody, settingChange, abortIfHung = 0xffff, 0x001a, 0x0002
		_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
			everybody, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 1000, 0) //nolint:gosec // G103: the call takes the address of a string, which name keeps alive
	}
	return true
}
