//go:build !linux

package tunnel

import "net"

// seesStranded says that this system does not tell from outside how the peer
// of a connection is doing. macOS ends a connection whose data stays
// unanswered by itself, see unackedLimit. Tests replace feel.
const seesStranded = false

var feel = func(net.Conn) (p pulse, known bool) { return p, false }
