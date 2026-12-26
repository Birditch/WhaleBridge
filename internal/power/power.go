// Package power decides what this program asks of the system's power
// management, and when it lets go of it.
//
// A computer that serves something is worth more awake, and the program may
// ask the system to keep it so. One thing comes before that: a laptop on its
// battery with its lid closed is in a bag, or about to be, and has to be free
// to sleep whatever is connected to it. Running there heats it and empties
// it, and can damage it. So nothing is held in that state, and nothing is
// held on a battery that is nearly empty either.
package power

import "time"

// State is how a computer stands with its mains power and its lid, as far as
// the system says.
type State struct {
	Known   bool // the system answered
	Battery bool // it runs on its battery
	Shut    bool // its lid is closed
	Low     bool // its battery is below LowBattery percent
}

// LowBattery is the charge, in percent, below which a computer on battery is
// left to sleep as it would without this program.
const LowBattery = 20

// The two things that can be asked of macOS, by the name its caffeinate
// tool gives them.
const (
	// Mains keeps the computer from sleeping while it is on mains power. The
	// system itself does not honour it on battery.
	Mains = "-s"
	// Idle keeps the computer from falling asleep for want of activity. The
	// system still sleeps when the lid is closed; it also stays in a
	// maintenance wake for as long as this is held, which is why it must
	// not be held once the lid is closed on battery.
	Idle = "-i"
)

// Hold asks the system for one of the two, and Now asks how the computer is
// powered. Tests replace them.
var (
	Hold = hold
	Now  = now
)

// How often the power source and the lid are looked at. A computer that was
// asleep wakes up with the next look long due: what it wakes up to is looked
// at before anything is held again.
const (
	lookEvery   = 30 * time.Second
	lookHolding = 10 * time.Second // while the computer is held awake on battery
)

// Vigil holds what the program has asked of the system. The zero value holds
// nothing; On names what is held on mains power.
type Vigil struct {
	On string // Mains for a computer that serves in the background, Idle for one that is run by hand

	state        State
	mains, awake func()
	last, next   time.Time
}

// Keep is called every few seconds. allow is whether the owner lets the
// computer sleep; busy is whether somebody is connected to it now, and idle
// whether nobody has been for a while. It returns a line for the log when
// the battery or the lid changed what is held.
func (v *Vigil) Keep(at time.Time, allow, busy, idle bool) (note string) {
	if allow {
		v.Rest()
		return ""
	}
	// A clock that was set back does not put the next look off.
	if v.next.IsZero() || !at.Before(v.next) || at.Before(v.last) {
		v.state = Now()
		v.next = at.Add(lookEvery)
	}
	v.last = at
	s, was := v.state, v.awake != nil || v.mains != nil
	// On mains power: what On names. Where the system does not say how the
	// computer is powered, only what the system itself confines to mains power.
	if s.Known && !s.Battery || !s.Known && v.On == Mains {
		if v.mains == nil {
			if release, ok := Hold(v.On); ok {
				v.mains = release
			}
		}
	} else {
		drop(&v.mains)
	}
	// On battery: only for somebody who is connected, and only with the lid
	// open and the battery not nearly empty.
	may := s.Known && s.Battery && !s.Shut && !s.Low
	switch {
	case !may || idle:
		drop(&v.awake)
	case busy && v.awake == nil:
		if release, ok := Hold(Idle); ok {
			v.awake = release
		}
	}
	if v.awake != nil {
		v.next = minTime(v.next, at.Add(lookHolding))
	}
	if was && v.awake == nil && v.mains == nil && s.Known && s.Battery {
		switch {
		case s.Shut:
			return "用电池并且合上了盖子：不再让这台电脑保持唤醒，它可以照常睡眠"
		case s.Low:
			return "电池电量不足：不再让这台电脑保持唤醒，它可以照常睡眠"
		}
	}
	return ""
}

// Rest lets go of everything that is held.
func (v *Vigil) Rest() {
	drop(&v.mains)
	drop(&v.awake)
	v.next = time.Time{}
}

// Holding reports what is held now: for mains power, and for somebody who
// is connected while the computer is on battery.
func (v *Vigil) Holding() (mains, awake bool) { return v.mains != nil, v.awake != nil }

func drop(held *func()) {
	if *held != nil {
		(*held)()
		*held = nil
	}
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
