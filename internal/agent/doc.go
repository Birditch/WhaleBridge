// Package agent is the device side: what a computer that signed in to a hub
// keeps and does. Its enrolment and state on disk, signing in and out, the
// background process that holds its connections to the relay and follows
// what the hub says about its services, and keeping the program up to date.
//
// What a person types on a computer that offers something:
//
//	whale login               sign this computer in to a hub, once
//	whale service add ssh     offer what listens on its port 22
//	whale status              see what it offers and how that is doing
//
// and on a computer that wants to reach it:
//
//	whale connect ssh         a local port that leads there
//
// A service that speaks HTTP or WebSocket can be given an address that needs
// no program on the other side at all.
//
// The package reaches the hub over HTTP, in the forms that hubapi describes,
// and carries traffic with the engine in tunnel. It does not know the hub's
// code, and it knows no particular program that is offered through it.
//
//	portal.go      talking to a hub over HTTP
//	facts.go       what this computer tells the hub about itself
//	login.go       signing in and out
//	enrol.go       what an enrolment leaves on disk
//	state.go       whale.yaml: who this computer is and where its services lead
//	machine.go     a signed-in computer: its key, its certificate, its requests to the hub
//	files.go       the files this program owns, and clearing them away
//	fleet.go       the connections to the relay, one engine for each service
//	carried.go     what went over direct connections, counted for the hub
//	daemon.go      the background process
//	status.go      what this computer is doing, as whale status shows it
//	update.go      taking a new version, and going back when it does not work
//	uninstall.go   taking the program out of the system
//	invocation.go  how this program is called from a shell
package agent
