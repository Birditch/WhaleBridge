//go:build windows

package platform

import (
	"errors"
	"os"
	"syscall"
)

// sharingViolation is what Windows answers when a file is open elsewhere in a
// way that excludes this opener.
const sharingViolation = syscall.Errno(32)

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
// file.
func Take(path string) (release func(remove bool), ok bool, err error) {
	give, ok, e := Hold(path)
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
