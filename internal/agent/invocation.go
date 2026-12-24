package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"whalebridge/internal/platform"
)

// Invocation is how to call this program from the person's shell: by name
// when the shell finds it, by its path otherwise.
func Invocation() string {
	exe, _, e := platform.Program()
	if e != nil {
		return "whale"
	}
	if found, e := exec.LookPath("whale"); e == nil {
		if real, e := filepath.EvalSymlinks(found); e == nil {
			if mine, e := filepath.EvalSymlinks(exe); e == nil && real == mine {
				return "whale"
			}
		}
	}
	if home, e := os.UserHomeDir(); e == nil && strings.HasPrefix(exe, home+string(filepath.Separator)) {
		return "~" + platform.Quoted(strings.TrimPrefix(exe, home))
	}
	return platform.Quoted(exe)
}

// Interactive reports whether a question on the screen would reach anybody.
func Interactive() bool { return platform.Terminal(os.Stdin) }
