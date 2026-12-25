//go:build !windows

package platform

import (
	"errors"
	"os"
	"syscall"
)

// Hold takes the lock file for this process alone and reports ok false when
// another process has it. The lock goes with the process, however it ends.
func Hold(path string) (release func(), ok bool, err error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, false, e
	}
	for {
		e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(e, syscall.EINTR) {
			break
		}
	}
	if e != nil {
		_ = f.Close()
		if errors.Is(e, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, e
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true, nil
}
