//go:build windows

package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

// Terminal reports whether somebody may be sitting at a file: a console, and
// not NUL or a pipe.
func Terminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}
