package tunnel

import (
	"syscall"
	"time"
)

// TCP_RXT_CONNDROPTIME, in seconds: give up after this long of unanswered
// retransmission. Zero-window probing runs on the persist timer and is not
// affected, so a consumer that pauses reading does not lose its stream.
func unackedLimit(fd uintptr, d time.Duration) {
	// A system that will not take the option keeps its own, longer limit.
	_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, 0x80, max(1, int(d.Seconds())))
}
