package main

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// The version of this program, and how two versions compare. Everything
// that speaks of versions, on either side of a connection, reads them here.

// version is the version this source is. A release build may write another
// over it.
var version = "0.4.0"

// revision names the source a release was built from. The build fills it in.
var revision = ""

// validVersion is the form of a released version: three numbers.
var validVersion = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})$`)

// newer reports whether version a is later than b.
func newer(a, b string) bool {
	if !validVersion.MatchString(a) || !validVersion.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// banner is the line "version" prints. Scripts read the first two words.
func banner() string {
	s := "WhaleBridge " + version
	if revision != "" {
		s += " (" + revision + ")"
	}
	return s + " " + runtime.GOOS + " " + runtime.GOARCH + " " + runtime.Version()
}
