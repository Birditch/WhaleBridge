//go:build !darwin

package tunnel

// keepAwake has an effect on macOS only. Elsewhere a device is expected to be
// an always-on host, and power policy belongs to its service manager.
func keepAwake() (release func(), ok bool) { return func() {}, false }

func Caffeinate(string) (release func(), ok bool) { return func() {}, false }
