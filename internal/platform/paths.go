package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// StateDir is where this computer keeps what it was enrolled with. It is
// apart from the directories of hand-made configurations, so removing it
// never touches those.
func StateDir() (string, error) {
	// Never trust WHALE_HOME when running elevated as root in system scope so
	// sudo -E cannot redirect privileged chown/chmod/rmdir to an arbitrary path.
	if SystemScope() && os.Geteuid() == 0 && !testing.Testing() {
		if d := SystemHome(); d != "" {
			return d, nil
		}
	}
	if d := os.Getenv("WHALE_HOME"); d != "" {
		return filepath.Abs(d)
	}
	if SystemScope() {
		if d := SystemHome(); d != "" {
			return d, nil
		}
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", errors.New("找不到用户主目录")
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "WhaleBridge"), nil
	case "windows":
		if d := os.Getenv("LocalAppData"); d != "" {
			return filepath.Join(d, "WhaleBridge"), nil
		}
		return filepath.Join(home, "AppData", "Local", "WhaleBridge"), nil
	}
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "whalebridge"), nil
	}
	return filepath.Join(home, ".local", "share", "whalebridge"), nil
}

// LogPathFor is the file the service of the computer enrolled in dir writes
// to. On Linux the journal keeps the log, and this is only the place a
// foreground run would use. It depends on nothing but the directory: the
// command that installs the service and the service itself agree on it,
// whatever their environments are.
func LogPathFor(dir string) string {
	if runtime.GOOS == "darwin" {
		if home, e := os.UserHomeDir(); e == nil && dir == filepath.Join(home, "Library", "Application Support", "WhaleBridge") {
			return filepath.Join(home, "Library", "Logs", "WhaleBridge", "whale.log")
		}
	}
	return filepath.Join(dir, "logs", "whale.log")
}

func LogPath() string {
	dir, _ := StateDir()
	return LogPathFor(dir)
}

func Exists(path string) bool {
	_, e := os.Lstat(path)
	return e == nil
}
