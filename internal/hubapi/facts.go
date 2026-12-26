package hubapi

import "strings"

// Facts is what a computer tells the hub about itself so that a problem on it
// can be traced: what system it runs, how whale was put there and what keeps
// it going. This is all of it. "whale facts" prints this very struct, so what
// a person is shown is what is sent.
//
// What is left out is left out on purpose: serial numbers and other marks of
// the hardware, network addresses of the cards, the names of accounts and of
// the computer itself (a device is called what its owner calls it), paths,
// what else is installed or running, and where services lead.
//
// An empty text or a zero says that the computer could not tell. Every field
// is a plain value, so that two of these can be compared.
type Facts struct {
	System    string `json:"system"`    // darwin, linux or windows
	Release   string `json:"release"`   // the system as a person knows it: macOS 26.1, Debian GNU/Linux 13 (trixie)
	Kernel    string `json:"kernel"`    // the version of its kernel
	Arch      string `json:"arch"`      // of the processor, which may not be what the program was built for
	CPUs      int    `json:"cpus"`      // how many processors the program may use
	MemoryGiB int    `json:"memoryGiB"` // rounded to whole ones
	Version   string `json:"version"`   // of whale
	Package   string `json:"package"`   // homebrew, scoop, deb, rpm, msi, script, or file: put there some other way
	Scope     string `json:"scope"`     // user: the service of whoever signed in; system: the machine's
	Manager   string `json:"manager"`   // what keeps the service going: launchd, systemd, windows, or none
	Virtual   string `json:"virtual"`   // container, wsl, vm, or none that can be seen
	Zone      string `json:"zone"`      // the time zone, by name: Asia/Shanghai, or China Standard Time on Windows
	Offset    string `json:"offset"`    // and how far it is from UTC now: +08:00
	Locale    string `json:"locale"`    // the language of the person's session
	Direct    string `json:"direct"`    // on, or off: whale.yaml keeps this computer to the relay
	Update    string `json:"update"`    // on, or off: whale does not update itself here
}

// Bounds of what is taken from a computer, which can say what it likes.
const (
	factLength = 100
	mostCPUs   = 1 << 16
	mostMemory = 1 << 20
)

func (f *Facts) texts() []*string {
	return []*string{&f.System, &f.Release, &f.Kernel, &f.Arch, &f.Version, &f.Package, &f.Scope, &f.Manager, &f.Virtual, &f.Zone, &f.Offset, &f.Locale, &f.Direct, &f.Update}
}

func (f *Facts) numbers() []*int { return []*int{&f.CPUs, &f.MemoryGiB} }

// Clean is the facts with everything left out that is too long or could not
// be shown to a person as it is. Both ends do this: the computer before it
// sends them, so that what it hears back compares with what it said, and the
// hub because it does not have to believe that.
func (f Facts) Clean() Facts {
	for _, p := range f.texts() {
		if r := []rune(strings.TrimSpace(*p)); len(r) > factLength {
			*p = string(r[:factLength])
		}
		*p, _ = CleanName(*p, factLength)
	}
	for i, p := range f.numbers() {
		if *p < 0 || *p > []int{mostCPUs, mostMemory}[i] {
			*p = 0
		}
	}
	return f
}

// Over is the facts laid over older ones. What could not be told this time
// is no news: a service started with the computer does not know the language
// a person had in their terminal when they signed in. The zone and its offset
// are told together: that of one place never stands beside that of another.
func (f Facts) Over(old Facts) Facts {
	if f.Zone != "" || f.Offset != "" {
		old.Zone, old.Offset = f.Zone, f.Offset
	}
	was := old.texts()
	for i, p := range f.texts() {
		if *p == "" {
			*p = *was[i]
		}
	}
	count := old.numbers()
	for i, p := range f.numbers() {
		if *p == 0 {
			*p = *count[i]
		}
	}
	return f
}
