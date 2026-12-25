//go:build !windows

package tunnel

import "syscall"

var (
	errsReset   = []error{syscall.ECONNRESET, syscall.EPIPE}
	errsNoRoute = []error{syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN}
	errsGaveUp  = []error{syscall.ETIMEDOUT}
)
