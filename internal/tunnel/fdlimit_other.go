//go:build !unix

package tunnel

// descriptors is how many files this process may have open, 0 when unknown.
func descriptors() uint64 { return 0 }

// consumption is the processor time this process has used and how many
// files it has open. Neither is read on this system.
func consumption() (cpu float64, files int) { return 0, 0 }
