//go:build !windows

package platform

import "os"

// RemoveProgram deletes the file of a program, which may be this very one.
func RemoveProgram(exe string) error { return os.Remove(exe) }

// leavePath has nothing to do here: what the install script wrote into the
// shell's files is taken out of them, see agent.Unprofile.
func leavePath(string) bool { return false }
