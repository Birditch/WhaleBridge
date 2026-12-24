//go:build !linux && !windows

package cli

import (
	"context"
	"errors"

	"whalebridge/internal/exit"
)

// Elsewhere a service belongs to the person who signed in.

var errNoSystemService = errors.New("这个系统上没有系统级的后台服务")

func machineWide() bool { return false }

func systemHome() string { return "" }

func enterSystem(bool) error {
	return exit.Misuse("这个系统上的后台服务属于登录的用户，没有系统级的：请去掉 --system（或 WHALE_SCOPE=system）")
}

func (b *background) systemState() (installed, running bool, pid int) { return false, false, 0 }
func (b *background) systemEnsure() error                             { return errNoSystemService }
func (b *background) systemRemove(bool) ([]string, error)             { return nil, nil }
func (b *background) systemRestart() error                            { return errNoSystemService }
func (b *background) systemLogs() string                              { return "" }

// underManager runs the service the way this system's service manager wants
// it run. Here that is the plain way.
func underManager(ctx context.Context, run func(context.Context) error) error { return run(ctx) }
