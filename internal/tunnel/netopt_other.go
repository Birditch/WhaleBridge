//go:build !darwin

package tunnel

import "time"

// Linux offers TCP_USER_TIMEOUT, but it also counts the time a healthy peer
// advertises a zero window, so it would cut a stream whose consumer has merely
// paused reading. Windows' TCP_MAXRT could not be verified here. Both keep the
// kernel's retransmission limit; idle connections are still bounded by
// keep-alive and control connections by the heartbeat. On Linux a stream
// whose data goes unanswered is found by asking the kernel, see strand.go.
func unackedLimit(uintptr, time.Duration) {}
