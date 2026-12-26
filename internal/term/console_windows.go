//go:build windows

package term

import (
	"os"

	"golang.org/x/sys/windows"
)

// prepare has a console follow escape sequences. Consoles before Windows 10
// cannot, and refuse.
func prepare(f *os.File) bool {
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return false
	}
	const follow = windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	return mode&follow == follow || windows.SetConsoleMode(h, mode|follow) == nil
}
