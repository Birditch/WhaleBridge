//go:build windows

package orca

import (
	"os"

	"golang.org/x/sys/windows"
)

// inColour has the console act on colour codes until restore is called. On
// Windows a program has to ask for that, or the codes are printed as they
// are. Anything but a console is left alone.
func inColour(f *os.File) (restore func()) {
	console, before := windows.Handle(f.Fd()), uint32(0)
	if windows.GetConsoleMode(console, &before) != nil ||
		windows.SetConsoleMode(console, before|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return func() {}
	}
	return func() { _ = windows.SetConsoleMode(console, before) }
}
