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
	f, ok, e := locked(path)
	if !ok {
		return nil, false, e
	}
	return func() { unlock(f) }, true, nil
}

// Take is Hold for a lock whose file its holder may take away again. Here a
// file can be deleted while somebody has it open, and locking what is left
// of it keeps nobody out: so the lock only counts when the name still leads
// to the file that was locked. release gives the lock up, and with remove
// deletes the file first, while nobody else can have taken it.
func Take(path string) (release func(remove bool), ok bool, err error) {
	for {
		f, ok, e := locked(path)
		if !ok {
			return nil, false, e
		}
		mine, e := f.Stat()
		if e != nil {
			unlock(f)
			return nil, false, e
		}
		if named, e := os.Stat(path); e == nil && os.SameFile(mine, named) {
			return func(remove bool) {
				if named, e := os.Stat(path); remove && e == nil && os.SameFile(mine, named) {
					_ = os.Remove(path)
				}
				unlock(f)
			}, true, nil
		}
		// Whoever held it deleted it in between. The name is free, or a new
		// file is behind it: either way that is the one to ask for.
		unlock(f)
	}
}

// locked opens the lock file and locks it, or reports that another process
// has it locked.
func locked(path string) (f *os.File, ok bool, err error) {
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
	return f, true, nil
}

func unlock(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// ReadFile is os.ReadFile. Here a file can be replaced and deleted while
// somebody reads it, and whoever reads it has all of the old one or of the new.
func ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// Remove is os.Remove.
func Remove(path string) error { return os.Remove(path) }

func replace(from, to string) error { return os.Rename(from, to) }
