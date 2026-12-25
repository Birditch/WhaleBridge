package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// installDirs are the directories the install script makes for the program,
// the innermost first, on the computer of whoever has the given home.
func installDirs(home string) []string {
	if runtime.GOOS == "windows" {
		base := os.Getenv("LocalAppData")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return []string{filepath.Join(base, "Programs", "WhaleBridge")}
	}
	return []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, ".local")}
}

// LeaveInstallDir ends what the install script began in the directory a
// program was just removed from: an empty directory goes, with the empty one
// it is in, and on Windows so does its place on the person's PATH. A
// directory with anything left in it stays, and so does every other one: who
// made those is not known here. It returns what went.
func LeaveInstallDir(home, dir string) (gone []string, offPath bool) {
	ours := installDirs(home)
	if home == "" || filepath.Clean(dir) != ours[0] {
		return nil, false
	}
	for _, d := range ours {
		if os.Remove(d) != nil { // removes a directory only when it is empty
			break
		}
		gone = append(gone, d)
	}
	if len(gone) > 0 {
		offPath = leavePath(dir)
	}
	return gone, offPath
}

// without takes a directory out of a PATH as Windows keeps it. Every other
// entry stays the way it is written, variables unexpanded.
func without(list, dir string, expand func(string) string) (rest string, found bool) {
	var kept []string
	for _, entry := range strings.Split(list, ";") {
		if entry != "" && strings.EqualFold(strings.TrimRight(expand(entry), `\`), strings.TrimRight(dir, `\`)) {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	return strings.Join(kept, ";"), found
}
