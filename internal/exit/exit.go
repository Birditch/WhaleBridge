// Package exit is how a command ends. The exit status says what kind of
// failure it was, so that a script need not read the words. Any part of the
// program may end a command in one of these ways, which is why they are kept
// apart from the commands themselves.
package exit

import (
	"errors"
	"fmt"
)

// The exit statuses of the command line.
const (
	Failed    = 1 // the command could not do what it was asked
	Usage     = 2 // it was not asked properly
	SignedOut = 3 // this computer is not signed in
	Denied    = 4 // the hub would not let this computer do it
	Offline   = 5 // the hub or the relay could not be reached
	NotFound  = 6 // there is no such device or service
	Conflict  = 7 // it collides with what is there, or a limit is reached
)

// Idle is what a service of the machine ends with when it has nothing to
// run because nobody signed in. Its service manager is told not to start it
// again for that, and starts it again for anything else.
const Idle = 78

// UsageError is a command that was written wrongly.
type UsageError struct{ text string }

func (e *UsageError) Error() string { return e.text }

// Misuse is the error of a command that was written wrongly, with what to
// write instead.
func Misuse(format string, a ...any) error { return &UsageError{fmt.Sprintf(format, a...)} }

// StatusError is a failure that has an exit status of its own, with the
// words for it.
type StatusError struct {
	Status int
	text   string
}

func (e *StatusError) Error() string { return e.text }

// Clash is the error of a command that would collide with what is there, and
// has left that as it was.
func Clash(format string, a ...any) error {
	return &StatusError{Conflict, fmt.Sprintf(format, a...)}
}

// ErrSaid ends a command that has already told the person what went wrong.
var ErrSaid = errors.New("已经说明")

// Said is an outcome the command has already put into words, with the exit
// status it should end with.
type Said struct{ Status int }

func (e *Said) Error() string { return "已经说明" }

// SaidAs ends a command that has said what happened, with that status.
func SaidAs(status int) error { return &Said{status} }
