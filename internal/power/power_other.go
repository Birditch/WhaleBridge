//go:build !darwin

package power

// Elsewhere nothing is asked of the system at all: whether a computer sleeps,
// with its lid open or closed, on mains power or on battery, is left to the
// system's own settings.
func hold(string) (release func(), ok bool) { return func() {}, false }

func now() State { return State{} }
