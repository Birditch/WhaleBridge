package facts

import (
	"golang.org/x/sys/unix"

	"whalebridge/internal/hubapi"
)

func probe() hubapi.Facts {
	f := common()
	if v, e := unix.Sysctl("kern.osproductversion"); e == nil {
		f.Release = "macOS " + v
	}
	if n, e := unix.SysctlUint64("hw.memsize"); e == nil {
		f.MemoryGiB = gib(n)
	}
	// A program built for Intel that runs translated is told that the
	// processor is one.
	if n, e := unix.SysctlUint32("hw.optional.arm64"); e == nil && n == 1 {
		f.Arch = "arm64"
	}
	f.Virtual = "none"
	if n, e := unix.SysctlUint32("kern.hv_vmm_present"); e == nil && n == 1 {
		f.Virtual = "vm"
	}
	return f
}
