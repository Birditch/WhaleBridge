// Package version is the version of this program, and how two versions
// compare. Everything that speaks of versions, on either side of a
// connection, reads them here.
package version

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Current is the version this source is. A release build may write another
// over it.
var Current = "0.6.0"

// Revision names the source a release was built from. The build fills it in.
var Revision = ""

// Valid is the form of a released version: three numbers.
var Valid = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})$`)

// candidate is the form of a version built from a tag vX.Y.Z-rc.N: a program
// handed out for trying before X.Y.Z is released.
var candidate = regexp.MustCompile(`^((?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5}))-rc\.[1-9][0-9]{0,5}$`)

// Base returns the release a version belongs to: itself, or for a candidate
// the release it is a candidate for. It is empty for anything else.
func Base(v string) string {
	if Valid.MatchString(v) {
		return v
	}
	if m := candidate.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return ""
}

// Newer reports whether the release a is later than b. What is offered to a
// computer is always a release. What runs there may be a candidate, and then
// the release it was a candidate for is later too: a program that was
// installed for trying moves on to the real thing.
func Newer(a, b string) bool {
	base := Base(b)
	if !Valid.MatchString(a) || base == "" {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(base, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return base != b
}

// Banner is the line "version" prints. Scripts read the first two words.
func Banner() string {
	s := "WhaleBridge " + Current
	if Revision != "" {
		s += " (" + Revision + ")"
	}
	return s + " " + runtime.GOOS + " " + runtime.GOARCH + " " + runtime.Version()
}
