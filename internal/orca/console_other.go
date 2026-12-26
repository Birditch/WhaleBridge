//go:build !windows

package orca

import "os"

// inColour does nothing here: these terminals act on colour codes unasked.
func inColour(*os.File) (restore func()) { return func() {} }
