package power

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// hold has the system's own caffeinate hold one of its power assertions,
// bound to this process ID, so that it ends with the process however it exits.
func hold(kind string) (release func(), ok bool) {
	cmd := exec.Command("/usr/bin/caffeinate", kind, "-w", strconv.Itoa(os.Getpid())) //nolint:gosec // G204: the system's own caffeinate, with one of the two kinds this package names and its own process ID
	if cmd.Start() != nil {
		return func() {}, false
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return func() { _ = cmd.Process.Kill(); <-done }, true
}

// now asks the system's own tools: pmset for what the computer draws from and
// how full the battery is, ioreg for the lid.
func now() State {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, e := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	if e != nil {
		return State{}
	}
	s := read(string(out))
	if !s.Known || !s.Battery {
		return s
	}
	// The lid matters on battery only. When it cannot be read there, it is
	// taken to be closed: nothing is held that the computer may not afford.
	lid, e := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-k", "AppleClamshellState", "-d", "1").Output()
	s.Shut = e != nil || shut(string(lid))
	return s
}

var charge = regexp.MustCompile(`\b([0-9]{1,3})%`)

// read takes what "pmset -g batt" prints:
//
//	Now drawing from 'Battery Power'
//	 -InternalBattery-0 (id=1234567)	77%; discharging; 5:23 remaining present: true
func read(batt string) State {
	first, rest, _ := strings.Cut(batt, "\n")
	if !strings.Contains(first, "Now drawing from") {
		return State{}
	}
	s := State{Known: true, Battery: strings.Contains(first, "'Battery Power'")}
	if m := charge.FindStringSubmatch(rest); m != nil {
		n, _ := strconv.Atoi(m[1])
		s.Low = s.Battery && n < LowBattery
	}
	return s
}

// shut reads the lid out of what ioreg prints of the power management root.
// A computer without a lid has no such line.
func shut(root string) bool {
	for _, line := range strings.Split(root, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok && strings.Contains(name, `"AppleClamshellState"`) {
			return strings.TrimSpace(value) == "Yes"
		}
	}
	return false
}
