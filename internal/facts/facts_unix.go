//go:build darwin || linux

package facts

import (
	"os"

	"golang.org/x/sys/unix"

	"whalebridge/internal/hubapi"
)

// common is what macOS and Linux tell in the same way.
func common() (f hubapi.Facts) {
	var u unix.Utsname
	if unix.Uname(&u) == nil {
		f.Kernel, f.Arch = unix.ByteSliceToString(u.Release[:]), goArch(unix.ByteSliceToString(u.Machine[:]))
	}
	tz, set := os.LookupEnv("TZ")
	link, e := os.Readlink("/etc/localtime")
	if f.Zone = zoneName(tz, set, link); f.Zone == "" && !set && os.IsNotExist(e) {
		f.Zone = "UTC" // what a system that names no zone is on
	}
	f.Locale = localeOf(os.Getenv)
	return f
}
