//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// terminal reports whether somebody may be sitting at a file: a console, and
// not NUL or a pipe.
func terminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}
