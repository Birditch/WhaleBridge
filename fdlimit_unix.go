//go:build unix

package main

import "syscall"

// descriptors is how many files this process may have open, 0 when unknown.
// The Go runtime has already raised the soft limit as far as it may go.
func descriptors() uint64 {
	var lim syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim) != nil {
		return 0
	}
	return uint64(lim.Cur) //nolint:unconvert // the field is signed on some of the systems this file is built for
}
