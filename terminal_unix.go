//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminal reports whether somebody may be sitting at a file. Being a
// character device is not enough: /dev/null is one, and nobody answers there.
func terminal(f *os.File) bool {
	_, e := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ) //nolint:gosec // G115: a file descriptor fits an int
	return e == nil
}
