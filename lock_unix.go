//go:build !windows

package main

import (
	"os"
	"syscall"
)

// hold takes the lock file for this process alone and reports ok false when
// another process has it. The lock goes with the process, however it ends.
func hold(path string) (release func(), ok bool, err error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, false, e
	}
	for {
		e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if e != syscall.EINTR {
			break
		}
	}
	if e != nil {
		f.Close()
		if e == syscall.EWOULDBLOCK {
			return nil, false, nil
		}
		return nil, false, e
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, true, nil
}
