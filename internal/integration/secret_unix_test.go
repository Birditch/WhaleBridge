//go:build !windows

package integration

import (
	"os"
	"testing"
)

// secret reports whether nobody but its owner can open a file, and what the
// system says about that.
func secret(t *testing.T, path string) (ok bool, how string) {
	t.Helper()
	st, e := os.Stat(path)
	if e != nil {
		return false, e.Error()
	}
	return st.Mode().Perm() == 0600, st.Mode().String()
}
