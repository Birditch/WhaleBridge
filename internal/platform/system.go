package platform

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"whalebridge/internal/exit"
)

// A background service belongs either to the person who signed in or to the
// machine.
//
//	user    a LaunchAgent on macOS, a systemd user unit on Linux. Nothing
//	        about it needs administrator rights, and its state is in the
//	        person's own directories. This is what a desktop gets.
//	system  a systemd unit a package installed on Linux, a service on
//	        Windows. It starts with the machine, whoever is logged in, runs
//	        as an account without privileges and keeps its state in one place
//	        for the machine. Managing it takes administrator rights.
//
// Which one a command means is said with --system or --user in front of the
// command, or with WHALE_SCOPE. Left unsaid, it is the machine's where an
// administrator runs the command on a machine that has that service, and the
// person's everywhere else.

// ScopeAsked is what --system or --user said, "system" or "user". Where
// neither was said, EnterScope writes down what it settled on.
var ScopeAsked string

// SystemScope reports whether this run is about the machine's service.
func SystemScope() bool {
	switch cmp.Or(ScopeAsked, os.Getenv("WHALE_SCOPE")) {
	case "system":
		return true
	case "user":
		return false
	}
	return machineWide()
}

// TakeScope reads --system and --user off the front of a command line.
func TakeScope(args []string) []string {
	for len(args) > 0 && (args[0] == "--system" || args[0] == "--user") {
		ScopeAsked, args = strings.TrimPrefix(args[0], "--"), args[1:]
	}
	return args
}

// EnterScope settles, before a command touches anything, whose service it is
// about and whether whoever runs it may. For the machine's service it also
// gives up what rights the command does not need, see stepDown.
func EnterScope(daemon bool) error {
	if v := os.Getenv("WHALE_SCOPE"); ScopeAsked == "" && v != "" && v != "system" && v != "user" {
		return exit.Misuse("环境变量 WHALE_SCOPE 请填 system 或 user")
	}
	// Settled here, once. Left unsaid it is read from the rights the command
	// came with, and for the machine's service those are given up in a moment:
	// asked again after that, the answer would be the other one, and a command
	// that had acted as the service's account would go on to look for the
	// service of the person it no longer is.
	if !SystemScope() {
		ScopeAsked = "user"
		return nil
	}
	ScopeAsked = "system"
	return enterSystem(daemon)
}

// LeaveScope ends what EnterScope began, once the command is done. A state
// directory that was made for the command and has nothing in it goes again: a
// command that did not sign the machine in leaves no trace of having asked.
func LeaveScope() {
	if fresh != "" {
		_ = os.Remove(fresh) // removes a directory only when it is empty
		fresh = ""
	}
}

// fresh is the state directory EnterScope had to make for this command.
var fresh string

// MakeStateDir makes the state directory where there is none, for its owner
// alone, and says whether it did. Every place that may have to make it goes
// through here: that of the machine's service on Windows is protected by an
// access list of its own, and one made without it would let everybody on the
// machine read the keys that go into it.
func MakeStateDir(dir string) (made bool, err error) {
	if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return false, err
	}
	switch err = mkState(dir); {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrExist):
		return false, nil
	}
	return false, err
}

// MachineNote is for somebody whose command is about their own service, on a
// machine that has a service of its own as well. Without administrator rights
// a command means the person's, and whoever leaves out the sudo a hint was
// written for would otherwise be led to sign in a second time, as themselves.
// It is "" where there is nothing of the kind to say.
func MachineNote() string {
	if SystemScope() || !machineService() {
		return ""
	}
	return "这台机器上有系统级的鲸桥服务，它由管理员管理：要查看或操作它，请" + asAdministrator
}

// Administrator is how a whale command for the machine's service is written
// down for somebody to run: with sudo in front where that is how administrator
// rights are had, as it is where they come with the terminal.
func Administrator(command string) string {
	if SystemScope() {
		return sudoPrefix + command
	}
	return command
}

var packagerWord = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)

// PackagerOf names the package manager that installed the program, from the
// one word its package left for that: beside the library files on Linux,
// beside the program on Windows. A program that has one is replaced by its
// package manager and never by itself.
func PackagerOf(exe string) string {
	place := filepath.Join(filepath.Dir(filepath.Dir(exe)), "lib", "whalebridge", "managed")
	if runtime.GOOS == "windows" {
		place = filepath.Join(filepath.Dir(exe), "managed")
	}
	raw, e := os.ReadFile(place)
	if e != nil || len(raw) > 64 {
		return ""
	}
	if word := strings.TrimSpace(string(raw)); packagerWord.MatchString(word) {
		return word
	}
	return ""
}

// Packaging is the package manager that owns the running program, "" when it
// was put where it is by hand or by the install script.
func Packaging() string {
	exe, e := Executable()
	if e != nil {
		return ""
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	if _, _, cellar := brewCut(exe, "/Cellar/"); cellar {
		return "homebrew"
	}
	return PackagerOf(exe)
}

// InstalledBy is how the running program got where it is: by the package
// manager that owns it, by the install script, whose own directory it is in,
// or as a file somebody put there.
func InstalledBy() string {
	if by := Packaging(); by != "" {
		return by
	}
	exe, e := Executable()
	if e != nil {
		return "file"
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	home, _ := os.UserHomeDir()
	if ours := installDirs(home)[0]; home != "" && filepath.Dir(exe) == ours {
		return "script"
	}
	return "file"
}

// KeptBy names what starts the background service again when it ends, "none"
// where nothing does.
func KeptBy() string {
	switch {
	case Manager == "darwin":
		return "launchd"
	case Manager == "linux" && Exists("/run/systemd/system"): // where systemd says it is what runs the system
		return "systemd"
	case Manager == "windows" && SystemScope():
		return "windows"
	}
	return "none"
}

// UpgradeWith says how a program that a package manager owns is brought up to
// date.
func UpgradeWith(packager string) string {
	switch packager {
	case "homebrew":
		return "这份程序是 Homebrew 装的，运行 whale update 就会让 Homebrew 来更新"
	case "deb":
		return "这份程序由 deb 包安装，更新请用系统的包管理器：sudo apt-get update && sudo apt-get install --only-upgrade whalebridge（没有添加软件源的话，安装新版的 .deb 包）"
	case "rpm":
		return "这份程序由 rpm 包安装，更新请用系统的包管理器：sudo dnf upgrade whalebridge（没有添加软件源的话，安装新版的 .rpm 包）"
	case "msi":
		return "这份程序由 MSI 安装包安装，更新请安装新版的安装包"
	}
	return "这份程序由包管理器（" + packager + "）管理，更新请用它来做"
}

// Root reports whether this command has the rights of the administrator of a
// Unix system. Tests replace it.
var Root = func() bool { return os.Geteuid() == 0 }

// Brew is the Homebrew that installed the program at exe: its own command,
// what it calls the formula, and the path at which it keeps whichever version
// of the program is installed. The command is the one in the prefix the
// program is in and never another Homebrew that happens to be on the PATH,
// which would know nothing of this formula. ok is false for a program
// Homebrew did not install, and where that command is not there to be run;
// the formula is named whenever the path has one.
func Brew(exe string) (command, formula, link string, ok bool) {
	prefix, formula, placed := BrewPlace(exe)
	if !placed {
		return "", "", "", false
	}
	command = filepath.Join(prefix, "bin", "brew")
	if st, e := os.Stat(command); e != nil || st.IsDir() {
		return "", formula, "", false
	}
	return command, formula, filepath.Join(prefix, "opt", formula, "bin", filepath.Base(exe)), true
}

// RemoveWith says how the program file itself goes, where a package manager
// put it.
func RemoveWith(packager string) string {
	switch packager {
	case "homebrew":
		return "brew uninstall whalebridge"
	case "deb":
		return "sudo apt-get remove whalebridge"
	case "rpm":
		return "sudo dnf remove whalebridge"
	case "msi":
		return "在“设置 → 应用”里卸载 WhaleBridge"
	}
	return ""
}

// DeniedError is a command that whoever ran it is not allowed to run.
type DeniedError struct{ Text string }

func (e *DeniedError) Error() string { return e.Text }
