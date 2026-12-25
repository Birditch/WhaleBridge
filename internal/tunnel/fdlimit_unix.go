//go:build unix

package tunnel

import (
	"os"
	"syscall"
	"time"
)

// descriptors is how many files this process may have open, 0 when unknown.
// The Go runtime has already raised the soft limit as far as it may go.
func descriptors() uint64 {
	var lim syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim) != nil {
		return 0
	}
	return uint64(lim.Cur) //nolint:unconvert // the field is signed on some of the systems this file is built for
}

// consumption is the processor time this process has used, in seconds, and
// how many files it has open. Either is 0 when it cannot be read.
func consumption() (cpu float64, files int) {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		cpu = (time.Duration(u.Utime.Nano()) + time.Duration(u.Stime.Nano())).Seconds()
	}
	if d, e := os.Open("/dev/fd"); e == nil {
		names, _ := d.Readdirnames(-1)
		_ = d.Close()                // only read from
		files = max(len(names)-1, 0) // less the one that listed them
	}
	return cpu, files
}
