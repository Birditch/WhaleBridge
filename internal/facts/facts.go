package facts

import (
	"regexp"
	"runtime"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
)

// Patience is how long the system is given to answer. All of it is read in a
// moment, unless a file system hangs.
const Patience = 2 * time.Second

// Of is what can be told of this computer itself. How whale is set up on it is
// for the caller to add.
func Of() hubapi.Facts { return within(Patience, probe) }

// within asks, and goes on without an answer when there is none in time.
func within(patience time.Duration, ask func() hubapi.Facts) hubapi.Facts {
	answer := make(chan hubapi.Facts, 1)
	go func() { answer <- ask() }()
	var f hubapi.Facts
	select {
	case f = <-answer:
	case <-time.After(patience):
	}
	if f.Arch == "" {
		f.Arch = runtime.GOARCH
	}
	f.System, f.CPUs = runtime.GOOS, runtime.NumCPU()
	return f
}

// gib rounds a number of bytes to whole GiB. A computer that has less than
// half of one still has some.
func gib(bytes uint64) int {
	if bytes == 0 {
		return 0
	}
	return int(min(max((bytes+1<<29)>>30, 1), 1<<30))
}

// goArch is what Go calls a processor that uname names its own way.
func goArch(machine string) string {
	switch machine {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	}
	return machine
}

// prettyName is the name of a Linux system for people, out of its os-release.
func prettyName(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

var validZone = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(?:/[A-Za-z0-9_+-]+){0,2}$`)

// zoneName is the name of a time zone, from the TZ variable where that is set
// and otherwise from where /etc/localtime leads. Only a name counts: TZ may
// also hold a path of the person's own, which is nobody's business.
func zoneName(tz string, set bool, link string) string {
	if set {
		tz = strings.TrimPrefix(tz, ":")
		if tz == "" {
			return "UTC"
		}
	} else if _, rest, ok := strings.Cut(link, "zoneinfo/"); ok {
		tz = strings.TrimPrefix(strings.TrimPrefix(rest, "posix/"), "right/")
	}
	return knownZone(tz)
}

// knownZone is the name itself when it is that of a time zone, and else "".
func knownZone(name string) string {
	if len(name) > 64 || !validZone.MatchString(name) {
		return ""
	}
	if _, e := time.LoadLocation(name); e != nil {
		return ""
	}
	return name
}

// offsetIn is how far a place is from UTC at a time: +08:00.
func offsetIn(place *time.Location, at time.Time) string { return at.In(place).Format("-07:00") }

var validLocale = regexp.MustCompile(`^[a-z]{2,3}(?:[_-][A-Za-z0-9]{2,8}){0,3}(?:\.[A-Za-z0-9-]{1,16})?(?:@[a-z]{1,16})?$`)

// localeOf is the language of a session, from the variables that say so, the
// strongest first. C and POSIX name none.
func localeOf(env func(string) string) string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := env(name); v != "" {
			if validLocale.MatchString(v) {
				return v
			}
			return ""
		}
	}
	return ""
}

// emulated reports whether what a computer says of its maker and model is what
// a virtual machine says. The words themselves go no further than this.
func emulated(words ...string) bool {
	all := strings.ToLower(strings.Join(words, "\n"))
	for _, mark := range []string{"qemu", "kvm", "vmware", "virtualbox", "innotek", "xen", "bochs", "parallels", "bhyve", "virtual machine",
		"amazon ec2", "google compute engine", "openstack", "alibaba cloud ecs", "tencent cloud", "digitalocean", "hetzner", "apple virtualization"} {
		if strings.Contains(all, mark) {
			return true
		}
	}
	return false
}
