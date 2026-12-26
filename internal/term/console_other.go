//go:build !windows

package term

import "os"

// prepare has nothing to do here: a terminal follows escape sequences, and
// one that does not says so with TERM=dumb.
func prepare(*os.File) bool { return true }
