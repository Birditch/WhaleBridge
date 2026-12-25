//go:build !linux && !windows

package platform

import (
	"context"
	"errors"
	"os"

	"whalebridge/internal/exit"
)

// Elsewhere a service belongs to the person who signed in.

var errNoSystemService = errors.New("这个系统上没有系统级的后台服务")

func machineWide() bool { return false }

func machineService() bool { return false }

// DropState has nothing to do where a command keeps the rights it came with.
func DropState() {}

const asAdministrator, sudoPrefix = "", ""

// mkState makes the state directory itself, its parent being there.
func mkState(dir string) error { return os.Mkdir(dir, 0700) }

func SystemHome() string { return "" }

func enterSystem(bool) error {
	return exit.Misuse("这个系统上的后台服务属于登录的用户，没有系统级的：请去掉 --system（或 WHALE_SCOPE=system）")
}

func (b *Background) systemState() (installed, running bool, pid int) { return false, false, 0 }
func (b *Background) systemEnsure() error                             { return errNoSystemService }
func (b *Background) systemRemove(bool) ([]string, error)             { return nil, nil }
func (b *Background) systemRestart() error                            { return errNoSystemService }
func (b *Background) systemLogs() string                              { return "" }

// UnderManager runs the service the way this system's service manager wants
// it run. Here that is the plain way.
func UnderManager(ctx context.Context, run func(context.Context) error) error { return run(ctx) }
