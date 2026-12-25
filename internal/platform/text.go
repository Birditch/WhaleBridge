package platform

import (
	"strings"
	"unicode"
)

// Plain makes text from the network safe to print: no control characters,
// and no more than a few lines' worth.
func Plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// Quoted wraps a path for a POSIX shell when it needs it.
func Quoted(s string) string {
	if !strings.ContainsAny(s, " \t'\"$`\\!*?&|;<>()[]{}~#") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
