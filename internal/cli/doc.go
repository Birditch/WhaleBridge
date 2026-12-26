// Package cli is the command line: what whale does with the words it is
// started with. Every command here does what its name says against the hub,
// the relay or this computer; none is a stub.
//
// What a command prints goes to standard output, what went wrong to standard
// error. With --json the output is one JSON document. The exit status says
// what kind of failure it was, so that a script need not read the words; the
// statuses are in package exit.
//
// The commands are thin. Signing in, the background process and updates are
// in agent, the background service of each system in platform, the hub and
// the relay in hub and tunnel. This package parses, asks them, and prints.
// It is also the one place that knows the Orca adapter: whale pair, in
// pair.go, and nothing else here names it.
//
//	main.go        the entry, the commands of a relay and of a hand-made configuration
//	commands.go    the table of commands, their options and their answers
//	help.go        what each command says about itself
//	login.go       login, up, logout, status
//	facts.go       facts
//	service.go     service add, list, info, update, pause, resume, remove, address, templates
//	device.go      device list, info, rename, revoke
//	relay.go       relay list, status
//	ping.go        ping, and reaching a service from here
//	connect.go     connect
//	netcheck.go    netcheck
//	doctor.go      doctor
//	background.go  setup, start, stop, restart, logs
//	update.go      update, version
//	uninstall.go   uninstall
//	pair.go        pair
package cli
