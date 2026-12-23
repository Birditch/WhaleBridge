package main

import (
	"os"
	"os/exec"
	"strconv"
)

// keepAwake asks macOS not to idle-sleep while this process runs. It uses the
// system's own caffeinate, bound to this process ID, so the assertion ends
// with the process however it exits. Closing the lid and an explicit Sleep
// still put the machine to sleep.
func keepAwake() (release func(), ok bool) {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}, false
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	return func() { cmd.Process.Kill(); <-done }, true
}
