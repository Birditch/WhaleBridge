package tunnel

import (
	"os"
	"os/exec"
	"strconv"
)

// keepAwake asks macOS not to idle-sleep while this process runs. Closing the
// lid and an explicit Sleep still put the machine to sleep.
func keepAwake() (release func(), ok bool) { return Caffeinate("-i") }

// Caffeinate holds one of the system's power assertions: "-i" against idle
// sleep, "-s" against sleep while on mains power only. It uses the system's
// own caffeinate, bound to this process ID, so the assertion ends with the
// process however it exits.
func Caffeinate(kind string) (release func(), ok bool) {
	cmd := exec.Command("/usr/bin/caffeinate", kind, "-w", strconv.Itoa(os.Getpid())) //nolint:gosec // G204: the system's own caffeinate, with one of the two kinds this program names and its own process ID
	if cmd.Start() != nil {
		return func() {}, false
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return func() { _ = cmd.Process.Kill(); <-done }, true
}
