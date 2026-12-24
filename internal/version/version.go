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
var Current = "0.4.0"

// Revision names the source a release was built from. The build fills it in.
var Revision = ""

// Valid is the form of a released version: three numbers.
var Valid = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})\.(?:0|[1-9][0-9]{0,5})$`)

// Newer reports whether version a is later than b.
func Newer(a, b string) bool {
	if !Valid.MatchString(a) || !Valid.MatchString(b) {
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

// Banner is the line "version" prints. Scripts read the first two words.
func Banner() string {
	s := "WhaleBridge " + Current
	if Revision != "" {
		s += " (" + Revision + ")"
	}
	return s + " " + runtime.GOOS + " " + runtime.GOARCH + " " + runtime.Version()
}
