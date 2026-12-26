package facts

import (
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"

	"whalebridge/internal/hubapi"
)

func probe() hubapi.Facts {
	f := common()
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		if f.Release = prettyName(head(path, 16<<10)); f.Release != "" {
			break
		}
	}
	if f.Zone == "" && os.Getenv("TZ") == "" {
		// Where /etc/localtime is a copy and not a link, Debian says it here.
		f.Zone = zoneName(strings.TrimSpace(head("/etc/timezone", 256)), true, "")
	}
	var s unix.Sysinfo_t
	if unix.Sysinfo(&s) == nil {
		f.MemoryGiB = gib(uint64(s.Totalram) * uint64(s.Unit)) //nolint:unconvert // narrower on 32 bits
	}
	f.Virtual = virtual(f.Kernel)
	return f
}

// head reads the beginning of a file, and nothing when there is none.
func head(path string, most int64) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	raw, _ := io.ReadAll(io.LimitReader(f, most)) // what could be read says as much as it says
	return string(raw)
}

// virtual says what kind of machine this is, the narrowest first: a container
// on a virtual machine is a container.
func virtual(kernel string) string {
	exists := func(path string) bool { _, e := os.Lstat(path); return e == nil }
	switch {
	// The marks Docker, Podman and systemd leave in what they run.
	case exists("/.dockerenv"), exists("/run/.containerenv"), exists("/run/systemd/container"),
		os.Getenv("container") != "", os.Getenv("KUBERNETES_SERVICE_HOST") != "":
		return "container"
	case strings.Contains(strings.ToLower(kernel), "microsoft"):
		return "wsl"
	}
	// The flags of the first processor say it where the processor is an x86;
	// elsewhere the names the machine was given do.
	for _, line := range strings.Split(head("/proc/cpuinfo", 8<<10), "\n") {
		if strings.HasPrefix(line, "flags") && strings.Contains(line+" ", " hypervisor ") {
			return "vm"
		}
	}
	if exists("/proc/device-tree/hypervisor") || emulated(head("/sys/class/dmi/id/sys_vendor", 256), head("/sys/class/dmi/id/product_name", 256)) {
		return "vm"
	}
	return "none"
}
