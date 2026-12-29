package agent

import (
	"context"
	"math/rand/v2"
	"time"

	"whalebridge/internal/tunnel"
)

// The address of the relay is the hub's to say. This computer keeps what it
// was told, so that it can connect without asking first, and what it keeps
// may be out of date: the operator has given the relay another name, and the
// one written down here leads nowhere any more. Nothing on the way says so.
// The old name may not resolve, or may resolve all the same, behind a proxy
// that makes up an address for every name, and lead to something that never
// completes a handshake. So whoever cannot get through to the relay asks the
// hub where it is, soon, instead of trying the old address for good.

// Handed takes up the relay the hub has just named, when it is not the one
// this computer has: from here on the machine uses it, and it is written down
// for everybody else, the service among them, which goes there within a few
// seconds. It reports whether the relay is another one. An error says that it
// could not be written down; the machine at hand uses it all the same.
func (m *Machine) Handed(v *StatusSeen) (moved bool, err error) {
	if v == nil || !tunnel.Addr(v.Relay, false) || v.Relay == m.State.Relay {
		return false, nil
	}
	was := m.State
	s := *was
	s.Relay = v.Relay
	m.State = &s
	return true, Amend(m.Dir, func(s *LocalState) (bool, error) {
		// The answer is about the enrolment that asked, not about one that has
		// taken its place in the meantime.
		if s.Device.ID != was.Device.ID || s.Hub != was.Hub || s.Relay == v.Relay {
			return false, nil
		}
		s.Relay = v.Relay
		return true, nil
	})
}

// Elsewhere returns this computer as it is at the relay the hub names now,
// or nil when that is the relay it has, or when the hub cannot be asked.
// Nothing is written down: it is for commands that only look.
func (m *Machine) Elsewhere(ctx context.Context) *Machine {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	v, e := m.Status(ctx)
	if e != nil || !tunnel.Addr(v.Relay, false) || v.Relay == m.State.Relay {
		return nil
	}
	there, s := *m, *m.State
	s.Relay = v.Relay
	there.State = &s
	return &there
}

// patience is how long the relay may be out of reach before the hub is asked
// about it. A relay that was only started again has everybody back within
// seconds, and nobody needs to ask. The rest is chance, so that a relay that
// stays away does not have every computer at the hub in the same second.
func patience() time.Duration { return TroubleWait + rand.N(TroubleWait) }

// askAgain is how long until the next question while the relay stays out of
// reach: a minute at first, when the operator may be in the middle of moving
// it, and then less often.
func askAgain(away time.Duration) time.Duration {
	if away < AskEvery {
		return HaltedEvery
	}
	return AskEvery
}

// Astray waits for as long as a command that is connected to the relay has no
// need to go anywhere else. It returns true once the relay cannot be reached,
// reached says so, and the hub names another one, which this machine then
// has; and false when ctx ends.
func (m *Machine) Astray(ctx context.Context, reached func() bool) bool {
	tick := time.NewTicker(min(time.Second, TroubleWait/4))
	defer tick.Stop()
	var since, next time.Time
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
		now := time.Now()
		switch {
		case reached():
			since = time.Time{}
			continue
		case since.IsZero():
			since, next = now, now.Add(patience())
		}
		if now.Before(next) {
			continue
		}
		next = now.Add(askAgain(now.Sub(since)))
		if v, e := m.Status(ctx); e == nil {
			if moved, _ := m.Handed(v); moved {
				return true
			}
		}
	}
}
