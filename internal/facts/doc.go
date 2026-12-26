// Package facts finds out the few things about this computer that help to
// trace a problem on it: the system and its version, the processor, the
// memory, the time zone, the language, and whether it is a real machine. What
// they are, and what is not among them, is written down once, in
// hubapi.Facts.
//
// It asks the system through its own calls and the files it documents. No
// program is run, nothing is measured, and what cannot be told, or not
// quickly, is left empty: nobody is kept from signing in by this.
//
//	facts.go          putting them together, and reading what the systems say
//	facts_unix.go     what macOS and Linux tell in the same way
//	facts_darwin.go   macOS: sysctl
//	facts_linux.go    Linux: uname, sysinfo, /etc/os-release, /proc and /sys
//	facts_windows.go  Windows: the version call, the registry
//	facts_other.go    everything else: nothing beyond what Go knows
package facts
