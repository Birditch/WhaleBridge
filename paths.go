package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// stateDir is where this computer keeps what it was enrolled with. It is
// apart from the directories of hand-made configurations, so removing it
// never touches those.
func stateDir() (string, error) {
	if d := os.Getenv("WHALE_HOME"); d != "" {
		return filepath.Abs(d)
	}
	if systemScope() {
		if d := systemHome(); d != "" {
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

// logPathFor is the file the service of the computer enrolled in dir writes
// to. On Linux the journal keeps the log, and this is only the place a
// foreground run would use. It depends on nothing but the directory: the
// command that installs the service and the service itself agree on it,
// whatever their environments are.
func logPathFor(dir string) string {
	if runtime.GOOS == "darwin" {
		if home, e := os.UserHomeDir(); e == nil && dir == filepath.Join(home, "Library", "Application Support", "WhaleBridge") {
			return filepath.Join(home, "Library", "Logs", "WhaleBridge", "whale.log")
		}
	}
	return filepath.Join(dir, "logs", "whale.log")
}

func logPath() string {
	dir, _ := stateDir()
	return logPathFor(dir)
}

func exists(path string) bool {
	_, e := os.Lstat(path)
	return e == nil
}
