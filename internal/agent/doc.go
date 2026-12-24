// Package agent is the device side: what a computer that signed in to a hub
// keeps and does. Its enrolment and state on disk, signing in and out, the
// background process that holds its connections to the relay and follows
// what the hub says about its services, and keeping the program up to date.
//
// It reaches the hub over HTTP, in the forms that hubapi describes, and
// carries traffic with the engine in tunnel. It does not know the hub's code,
// and it knows no particular program that is offered through it.
package agent
