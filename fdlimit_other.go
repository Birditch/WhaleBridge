//go:build !unix

package main

// descriptors is how many files this process may have open, 0 when unknown.
func descriptors() uint64 { return 0 }
