//go:build windows

package platform

import (
	"errors"
	"os"
	"slices"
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

// leaving is the longest pause while a file is in somebody's way. The pauses
// double from a millisecond up to this, half a second in all: a file being
// deleted or replaced is through long before, and a directory that refuses
// for good is then reported as that.
const leaving = 256 * time.Millisecond

// patiently does what another process, or another part of this one, may be in
// the way of for an instant, again until it works or half a second is over.
// A file somebody has open cannot be replaced or deleted here, and one that is
// just being replaced cannot be opened. Which of the two answers Windows gives
// for that depends on who came first.
func patiently(do func() error, passing ...syscall.Errno) error {
	e := do()
	for wait := time.Millisecond; e != nil && wait <= leaving; wait *= 2 {
		if !slices.ContainsFunc(passing, func(no syscall.Errno) bool { return errors.Is(e, no) }) {
			break
		}
		time.Sleep(wait)
		e = do()
	}
	return e
}

// ReadFile is os.ReadFile for a file that is replaced while it is in use. Only
// the answer for a file in use is waited out: a file there is no right to read
// is reported at once.
func ReadFile(path string) (data []byte, err error) {
	err = patiently(func() (e error) {
		data, e = os.ReadFile(path)
		return e
	}, sharingViolation)
	return data, err
}

// Remove is os.Remove for a file somebody may be reading.
func Remove(path string) error {
	return patiently(func() error { return os.Remove(path) }, sharingViolation, accessDenied)
}

// replace puts the file from in the place of to, which somebody may be
// reading.
func replace(from, to string) error {
	return patiently(func() error { return os.Rename(from, to) }, sharingViolation, accessDenied)
}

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
	var give func()
	e := patiently(func() (e error) {
		give, ok, e = Hold(path)
		return e
	}, accessDenied)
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
