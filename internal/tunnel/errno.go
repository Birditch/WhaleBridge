package tunnel

import "errors"

// The system reports how a connection ended as a number, and Windows has
// numbers of its own for it: the lists are in errno_unix.go and
// errno_windows.go.

// reset reports whether e says that the peer, or something on the path,
// ended the connection abruptly.
func reset(e error) bool { return among(e, errsReset) }

// noRoute reports whether e says that the network is down, or has no way to
// the address.
func noRoute(e error) bool { return among(e, errsNoRoute) }

// gaveUp reports whether e says that the system stopped waiting for the peer
// to answer.
func gaveUp(e error) bool { return among(e, errsGaveUp) }

func among(e error, list []error) bool {
	for _, one := range list {
		if errors.Is(e, one) {
			return true
		}
	}
	return false
}
