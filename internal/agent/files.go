package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/platform"
)

// stateFiles are the names this program writes into its state directory.
// Only these, and what it leaves beside them while writing, are ever deleted
// from it.
var stateFiles = []string{"whale.yaml", "state.lock", "bridge.yaml", "identity.key", "identity.crt", "ca.crt", "issuer.crt", "join.json", "update.json", "direct.json", "no-service", "daemon.lock", loginLock, updateLock}

// logFiles are the service's log and the cut-off end kept beside it.
var logFiles = []string{"whale.log", "whale.log.1"}

// own reports whether a name is one this program made: a file from the list,
// or the copy it writes beside one before putting it in place.
func own(name string, list []string) bool {
	for _, f := range list {
		if name == f || name == f+".new" || strings.HasPrefix(name, "."+f+".whale-") {
			return true
		}
	}
	return false
}

// clearDir deletes this program's files from one of its directories, and the
// directory itself once nothing is left in it but Finder's note about how to
// show it, unless it is to be kept. inner names subdirectories that are this
// program's as well. It reports whether anything went, and which names stayed
// because they are somebody else's: a directory given with WHALE_HOME may hold
// more than this program put there.
func clearDir(dir string, list []string, inner map[string][]string, keep bool) (gone bool, left []string) {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return false, nil
	}
	finder, held := false, atLogin.Load()
	for _, f := range entries {
		name := f.Name()
		path := filepath.Join(dir, name)
		switch {
		case held != nil && path == held.path:
			// The login at work in this very process keeps its lock. The
			// directory stays with it, and goes when that login comes to
			// nothing, if it was to go here.
			if !keep {
				held.emptied.Store(true)
			}
		case f.IsDir() && inner[name] != nil:
			g, l := clearDir(path, inner[name], nil, false)
			if gone = gone || g; len(l) > 0 || platform.Exists(path) {
				left = append(left, name)
			}
		case !f.IsDir() && name == ".DS_Store":
			finder = true
		case !f.IsDir() && own(name, list) && platform.Remove(path) == nil:
			gone = true
		default:
			left = append(left, name)
		}
	}
	if len(left) == 0 && !keep {
		if finder {
			_ = os.Remove(filepath.Join(dir, ".DS_Store"))
		}
		_ = os.Remove(dir)
	}
	return gone, left
}

// ClearState removes this program's files from the state directory, and the
// directory with them where nothing else is in it.
func ClearState(dir string) (gone bool, left []string) {
	return clearDir(dir, stateFiles, map[string][]string{"logs": logFiles}, false)
}

// vacate removes this program's files from the state directory and leaves the
// directory where it is, for an enrolment that is about to be written into
// it. It reports what is in the way of that.
func vacate(dir string) (left []string) {
	_, left = clearDir(dir, stateFiles, map[string][]string{"logs": logFiles}, true)
	return left
}

// roomFor reports what stands in the way of enrolling into dir: something in
// it that is not this program's, or a place that cannot be written to. It is
// asked before the hub is, so that nothing is registered there which cannot
// be kept here.
func roomFor(dir string) error {
	entries, e := os.ReadDir(dir)
	switch {
	case errors.Is(e, os.ErrNotExist):
	case e != nil:
		return fmt.Errorf("目录 %s 无法读取，请检查权限，或用 WHALE_HOME 指定别的目录", dir)
	}
	var foreign []string
	for _, f := range entries {
		name := f.Name()
		switch {
		case !f.IsDir() && (name == ".DS_Store" || own(name, stateFiles)):
		case f.IsDir() && name == "logs":
			inside, _ := os.ReadDir(filepath.Join(dir, name))
			for _, l := range inside {
				if l.IsDir() || l.Name() != ".DS_Store" && !own(l.Name(), logFiles) {
					foreign = append(foreign, name+"/"+l.Name())
				}
			}
		default:
			foreign = append(foreign, name)
		}
	}
	if len(foreign) > 0 {
		if len(foreign) > 3 {
			foreign = append(foreign[:3], "…")
		}
		return fmt.Errorf("目录 %s 里有不属于本程序的文件（%s），不会覆盖。请先移走，或用 WHALE_HOME 指定别的目录", dir, platform.Plain(strings.Join(foreign, "、")))
	}
	if platform.Exists(dir) {
		// The enrolment is written into the directory as it stands. What is
		// tried is what writing whale.yaml does, under a name of the same kind.
		probe, e := os.CreateTemp(dir, "."+StateName+".whale-*")
		if e != nil {
			return fmt.Errorf("目录 %s 不可写，登记无法保存。请检查权限，或用 WHALE_HOME 指定别的目录", dir)
		}
		_ = probe.Close()
		_ = os.Remove(probe.Name())
		return nil
	}
	parent := filepath.Dir(dir)
	if os.MkdirAll(parent, 0700) != nil {
		return fmt.Errorf("不能创建目录 %s，请检查权限，或用 WHALE_HOME 指定别的目录", parent)
	}
	probe, e := os.MkdirTemp(parent, ".whale-probe-*")
	if e != nil {
		return fmt.Errorf("目录 %s 不可写，登记无法保存。请检查权限，或用 WHALE_HOME 指定别的目录", parent)
	}
	_ = os.Remove(probe)
	return nil
}

// What the person last decided about the background service, where it is
// not this program's to keep running. It is kept in a file of its own beside
// the enrolment, so that a command which only wants the computer's address
// does not start a service somebody has stopped.
const (
	ParkedManual  = "manual"  // enrolled with --no-service: the person runs the daemon
	ParkedStopped = "stopped" // stopped with down
)

// Parked reads that decision: empty when the service is to be kept running.
func Parked(dir string) string {
	raw, e := platform.ReadFile(filepath.Join(dir, "no-service"))
	switch {
	case e != nil:
		return ""
	case strings.TrimSpace(string(raw)) == ParkedStopped:
		return ParkedStopped
	}
	return ParkedManual
}

// Park records the decision, or with an empty one takes it back.
func Park(dir, how string) {
	path := filepath.Join(dir, "no-service")
	if how == "" {
		_ = os.Remove(path)
		return
	}
	if Parked(dir) != how {
		_ = platform.WriteFile(path, []byte(how+"\n"), 0600)
	}
}

// StaleAfter is how old something an interrupted run left behind has to be
// before the service tidies it away. Younger, it may be a command at work.
const StaleAfter = 10 * time.Minute

// Sweep removes what an interrupted run of this program left behind: the
// copies it writes beside a file before putting it in place, half an
// enrolment with a private key in it, half an update, the working directory
// of the install script. Only names this program makes up are matched, and
// only what is at least age old. It reports what it removed.
func Sweep(dir, exe string, brewed bool, age time.Duration) (gone []string) {
	old := func(path string) bool {
		st, e := os.Lstat(path)
		return e == nil && time.Since(st.ModTime()) >= age
	}
	beside := func(place string, list []string) {
		entries, _ := os.ReadDir(place)
		for _, f := range entries {
			name := f.Name()
			if f.IsDir() || slices.Contains(list, name) || !own(name, list) {
				continue
			}
			if path := filepath.Join(place, name); old(path) && os.Remove(path) == nil {
				gone = append(gone, path)
			}
		}
	}
	beside(dir, stateFiles)
	beside(filepath.Join(dir, "logs"), logFiles)
	beside(filepath.Dir(platform.LogPathFor(dir)), logFiles)
	if b, e := platform.NewBackground(); e == nil {
		beside(filepath.Dir(b.Plist()), []string{platform.ServiceLabel + ".plist"})
		beside(filepath.Dir(b.Unit()), []string{platform.ServiceUnit})
	}
	// Half an enrolment is a directory beside the state directory.
	parent, base := filepath.Dir(dir), filepath.Base(dir)
	entries, _ := os.ReadDir(parent)
	for _, f := range entries {
		tail, found := strings.CutPrefix(f.Name(), base+".tmp-")
		if !found || !f.IsDir() || len(tail) != 8 || strings.Trim(tail, "0123456789abcdef") != "" {
			continue
		}
		path := filepath.Join(parent, f.Name())
		inside, e := os.ReadDir(path)
		mine := e == nil && old(path)
		for _, i := range inside {
			mine = mine && !i.IsDir() && own(i.Name(), stateFiles)
		}
		if mine && os.RemoveAll(path) == nil {
			gone = append(gone, path)
		}
	}
	// Half an update or half an installation lies beside the program.
	if brewed || exe == "" {
		return gone
	}
	place := filepath.Dir(exe)
	entries, _ = os.ReadDir(place)
	for _, f := range entries {
		name, path := f.Name(), filepath.Join(place, f.Name())
		switch {
		case !f.IsDir() && strings.HasPrefix(name, ".whale-update-") && old(path) && os.Remove(path) == nil:
			gone = append(gone, path)
		case f.IsDir() && strings.HasPrefix(name, ".whale-install.") && old(path) && os.RemoveAll(path) == nil:
			gone = append(gone, path)
		}
	}
	return gone
}
