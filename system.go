package main

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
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

// exitIdle is what a service of the machine ends with when it has nothing to
// run because nobody signed in. Its service manager is told not to start it
// again for that, and starts it again for anything else.
const exitIdle = 78

// scopeAsked is what --system or --user said, "system" or "user".
var scopeAsked string

// systemScope reports whether this run is about the machine's service.
func systemScope() bool {
	switch cmp.Or(scopeAsked, os.Getenv("WHALE_SCOPE")) {
	case "system":
		return true
	case "user":
		return false
	}
	return machineWide()
}

// takeScope reads --system and --user off the front of a command line.
func takeScope(args []string) []string {
	for len(args) > 0 && (args[0] == "--system" || args[0] == "--user") {
		scopeAsked, args = strings.TrimPrefix(args[0], "--"), args[1:]
	}
	return args
}

// enterScope settles, before a command touches anything, whose service it is
// about and whether whoever runs it may. For the machine's service it also
// gives up what rights the command does not need, see stepDown.
func enterScope(daemon bool) error {
	if v := os.Getenv("WHALE_SCOPE"); scopeAsked == "" && v != "" && v != "system" && v != "user" {
		return misuse("环境变量 WHALE_SCOPE 请填 system 或 user")
	}
	if !systemScope() {
		return nil
	}
	return enterSystem(daemon)
}

var packagerWord = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)

// packagerOf names the package manager that installed the program, from the
// one word its package left for that: beside the library files on Linux,
// beside the program on Windows. A program that has one is replaced by its
// package manager and never by itself.
func packagerOf(exe string) string {
	place := filepath.Join(filepath.Dir(filepath.Dir(exe)), "lib", "whalebridge", "managed")
	if runtime.GOOS == "windows" {
		place = filepath.Join(filepath.Dir(exe), "managed")
	}
	raw, e := os.ReadFile(place) //nolint:gosec // G304: a fixed name beside the running program
	if e != nil || len(raw) > 64 {
		return ""
	}
	if word := strings.TrimSpace(string(raw)); packagerWord.MatchString(word) {
		return word
	}
	return ""
}

// packaging is the package manager that owns the running program, "" when it
// was put where it is by hand or by the install script.
func packaging() string {
	exe, e := executable()
	if e != nil {
		return ""
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	if _, _, cellar := brewCut(exe, "/Cellar/"); cellar {
		return "homebrew"
	}
	return packagerOf(exe)
}

// upgradeWith says how a program that a package manager owns is brought up to
// date.
func upgradeWith(packager string) string {
	switch packager {
	case "homebrew":
		return "这份程序由 Homebrew 管理，更新请用：brew upgrade whalebridge"
	case "deb":
		return "这份程序由 deb 包安装，更新请用系统的包管理器：sudo apt-get update && sudo apt-get install --only-upgrade whalebridge（没有添加软件源的话，安装新版的 .deb 包）"
	case "rpm":
		return "这份程序由 rpm 包安装，更新请用系统的包管理器：sudo dnf upgrade whalebridge（没有添加软件源的话，安装新版的 .rpm 包）"
	case "msi":
		return "这份程序由 MSI 安装包安装，更新请安装新版的安装包"
	}
	return "这份程序由包管理器（" + packager + "）管理，更新请用它来做"
}

// removeWith says how the program file itself goes, where a package manager
// put it.
func removeWith(packager string) string {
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

var errNoSystemService = errors.New("这台机器上没有系统级的后台服务")

// deniedError is a command that whoever ran it is not allowed to run.
type deniedError struct{ text string }

func (e *deniedError) Error() string { return e.text }
