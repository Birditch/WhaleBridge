package facts

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"whalebridge/internal/hubapi"
)

var memoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// memoryStatusEx is MEMORYSTATUSEX of the Windows headers.
type memoryStatusEx struct {
	length, load                                             uint32
	total, free, totalPage, freePage, totalVirt, freeVirt, _ uint64
}

func probe() hubapi.Facts {
	f := hubapi.Facts{Virtual: "none", Locale: localeOf(os.Getenv)}
	v := windows.RtlGetVersion()
	f.Kernel = fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	const current = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	if v.ProductType == 1 { // VER_NT_WORKSTATION
		// The registry still calls Windows 11 by the name of 10.
		f.Release = "Windows 10"
		if v.BuildNumber >= 22000 {
			f.Release = "Windows 11"
		}
	} else if f.Release = text(current, "ProductName"); f.Release == "" {
		f.Release = "Windows Server"
	}
	if name := text(current, "DisplayVersion"); name != "" {
		f.Release += " " + name
	}
	var process, native uint16
	if windows.IsWow64Process2(windows.CurrentProcess(), &process, &native) == nil {
		// IMAGE_FILE_MACHINE_AMD64 and _ARM64
		f.Arch = map[uint16]string{0x8664: "amd64", 0xaa64: "arm64"}[native]
	}
	m := memoryStatusEx{}
	m.length = uint32(unsafe.Sizeof(m))
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m))); ok != 0 { //nolint:gosec // G103: how a structure is handed to Windows
		f.MemoryGiB = gib(m.total)
	}
	// The name of the zone that is the same in every language.
	f.Zone = text(`SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, "TimeZoneKeyName")
	if f.Locale == "" {
		if list, e := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); e == nil && len(list) > 0 {
			f.Locale = list[0]
		}
	}
	const bios = `HARDWARE\DESCRIPTION\System\BIOS`
	if emulated(text(bios, "SystemManufacturer"), text(bios, "SystemProductName")) {
		f.Virtual = "vm"
	}
	return f
}

// text reads one value of the machine's registry, "" when it is not there.
func text(path, name string) string {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	v, _, e := k.GetStringValue(name)
	if e != nil {
		return ""
	}
	return v
}
