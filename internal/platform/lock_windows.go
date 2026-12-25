//go:build windows

package platform

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// sharingViolation is what Windows answers when a file is open elsewhere in a
// way that excludes this opener.
const sharingViolation = syscall.Errno(32)

// accessDenied is what Windows answers for a file there is no right to open,
// and also for one that is on its way out: deleted, with a handle on it still
// open somewhere. The name is of no use until that handle is closed.
const accessDenied = syscall.Errno(5)

// leaving is the longest pause while a lock file is on its way out. The
// pauses double from a millisecond up to this, half a second in all: a file
// being deleted is gone long before, and a directory that refuses for good is
// then reported as that.
const leaving = 256 * time.Millisecond

// Hold opens the lock file without sharing it: a second opener is refused
// for as long as this handle lives, and the system closes it with the
// process, however that ends.
func Hold(path string) (release func(), ok bool, err error) {
	name, e := syscall.UTF16PtrFromString(path)
	if e != nil {
		return nil, false, e
	}
	h, e := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		if errors.Is(e, sharingViolation) {
			return nil, false, nil
		}
		return nil, false, e
	}
	return func() { _ = syscall.CloseHandle(h) }, true, nil
}

// Take is Hold for a lock whose file its holder may take away again. A file
// that is open cannot be deleted here, so with remove the lock is given up
// first: whoever opens the file in that instant has the lock, and keeps the
// file. Whoever asks while the file is being deleted is refused by the system
// as if it had no right to it, and asks again.
func Take(path string) (release func(remove bool), ok bool, err error) {
	give, ok, e := Hold(path)
	for wait := time.Millisecond; errors.Is(e, accessDenied) && wait <= leaving; wait *= 2 {
		time.Sleep(wait)
		give, ok, e = Hold(path)
	}
	if !ok {
		return nil, false, e
	}
	return func(remove bool) {
		give()
		if remove {
			_ = os.Remove(path)
		}
	}, true, nil
}
