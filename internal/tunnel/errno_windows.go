//go:build windows

package tunnel

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// A socket here reports the numbers of Winsock. The names package syscall
// has from Unix stand for numbers of its own making on Windows, which no
// socket reports: they are listed for the errors that are made up elsewhere
// in this program.
var (
	errsReset   = []error{windows.WSAECONNRESET, windows.WSAECONNABORTED, syscall.ECONNRESET, syscall.EPIPE}
	errsNoRoute = []error{windows.WSAENETUNREACH, windows.WSAEHOSTUNREACH, windows.WSAENETDOWN, syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.ENETDOWN}
	errsGaveUp  = []error{windows.WSAETIMEDOUT, syscall.ETIMEDOUT}
)
