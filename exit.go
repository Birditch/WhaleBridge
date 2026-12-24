package main

import (
	"errors"
	"fmt"
)

// How a command ends. The exit status says what kind of failure it was, so
// that a script need not read the words. Any part of the program may end a
// command in one of these ways, which is why they are kept apart from the
// commands themselves.

const (
	exitFailed    = 1 // the command could not do what it was asked
	exitUsage     = 2 // it was not asked properly
	exitSignedOut = 3 // this computer is not signed in
	exitDenied    = 4 // the hub would not let this computer do it
	exitOffline   = 5 // the hub or the relay could not be reached
	exitNotFound  = 6 // there is no such device or service
	exitConflict  = 7 // it collides with what is there, or a limit is reached
)

// exitIdle is what a service of the machine ends with when it has nothing to
// run because nobody signed in. Its service manager is told not to start it
// again for that, and starts it again for anything else.
const exitIdle = 78

// usageError is a command that was written wrongly.
type usageError struct{ text string }

func (e *usageError) Error() string { return e.text }

func misuse(format string, a ...any) error { return &usageError{fmt.Sprintf(format, a...)} }

// errSaid ends a command that has already told the person what went wrong.
var errSaid = errors.New("已经说明")

// said is an outcome the command has already put into words, with the exit
// status it should end with.
type said struct{ status int }

func (e *said) Error() string { return "已经说明" }

func errSaidAs(status int) error { return &said{status} }
