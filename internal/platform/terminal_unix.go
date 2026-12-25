//go:build unix

package platform

import (
	"os"

	"golang.org/x/sys/unix"
)

// Terminal reports whether somebody may be sitting at a file. Being a
// character device is not enough: /dev/null is one, and nobody answers there.
func Terminal(f *os.File) bool {
	_, e := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return e == nil
}
