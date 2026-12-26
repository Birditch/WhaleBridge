//go:build darwin || linux

package facts

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	f.Zone, f.Offset = whereabouts("/etc", tz, set, time.Now())
	f.Locale = localeOf(os.Getenv)
	return f
}

// whereabouts is the time zone by name, and how far it is from UTC. Go looks
// once for the zone, when the program starts, and a laptop travels: so both
// are read anew, from the same place, and what cannot be told is left empty.
func whereabouts(etc, tz string, set bool, now time.Time) (name, offset string) {
	link, e := os.Readlink(filepath.Join(etc, "localtime"))
	name = zoneName(tz, set, link)
	switch {
	case name != "":
		place, _ := time.LoadLocation(name) // zoneName has done it before
		return name, offsetIn(place, now)
	case set:
		return "", "" // a rule or a file of the person's own, which Go does not follow
	case os.IsNotExist(e):
		return "UTC", offsetIn(time.UTC, now) // what a system that names no zone is on
	}
	// A copy of a zone and not a link to it: that has no name in it.
	place, e := time.LoadLocationFromTZData("", []byte(head(filepath.Join(etc, "localtime"), 64<<10)))
	if e != nil {
		return "", ""
	}
	offset = offsetIn(place, now)
	// Debian writes the name down beside it. Where the two do not agree, the
	// copy is what the clock goes by.
	if name = knownZone(strings.TrimSpace(head(filepath.Join(etc, "timezone"), 256))); name != "" {
		if place, _ = time.LoadLocation(name); offsetIn(place, now) != offset {
			name = ""
		}
	}
	return name, offset
}

// head reads the beginning of a file, and nothing when there is none.
func head(path string, most int64) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	raw, _ := io.ReadAll(io.LimitReader(f, most)) // what could be read says as much as it says
	return string(raw)
}
