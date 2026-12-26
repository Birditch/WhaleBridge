// Package hub is the control plane: accounts, the devices and services that
// belong to them, API keys, signing in, the pages and the API that people and
// devices use, and the answers a relay needs about who may do what.
//
// People sign in with GitHub, enrol their devices, and each device registers
// the services it offers. The hub decides who may reach what, and nothing
// else. It never learns a private key or a destination: a device sends a
// signing request for a key it generated itself, and where a service leads
// stays in the device's own file. It cannot widen what a device offers
// either: only a request the device signs can open a service further than it
// was.
//
// A hub runs in the process of a relay and makes itself known to it through
// tunnel.Controls; the relay knows it only as a tunnel.Control. Devices know
// it only over HTTP, in the forms that hubapi describes.
//
//	config.go      hub.yaml and what is derived from it
//	initialize.go  whale hub init: the files a relay with a hub starts from
//	store.go       the database, PostgreSQL or SQLite
//	migrate.go     bringing the records of 0.3 up to date
//	hub.go         the hub while it runs: its records in memory, starting, sweeping, closing
//	control.go     what the relay asks: who may connect, limits, traffic totals
//	traffic.go     traffic over time: what every service moved, by the hour and by the day
//	direct.go      what devices report of direct connections, turned into what is new of it
//	authority.go   the authority that signs the certificates of enrolled devices
//	devices.go     enrolling, renaming, revoking and removing devices
//	facts.go       what is known of the computer behind a device
//	events.go      what happened to a device, kept for ninety days
//	eventwords.go  what those events say, in words and in codes
//	services.go    services: registering, changing, addresses, what the API shows of them
//	errors.go      a refusal, as the API reports it
//
//	routes.go      every address the hub answers at
//	http.go        one request: who is asking, what they may do, the headers of every answer
//	meter.go       counting requests per origin
//	oauth.go       signing in with GitHub, sessions
//	logins.go      what is kept of how a person signs in
//	keys.go        API keys
//	signin.go      a device signing in through somebody's browser
//	deviceapi.go   the API a device uses with its own key
//	account.go     the API of a session or an API key: devices and services
//	trafficapi.go  what that API shows of the traffic over time
//	admin.go       the API of an administrator
//	trace.go       one account and what happened around it, for tracing a problem
//	export.go      all there is about one account, in one file
//	lookup.go      whose an address, a number or a name is
//	summary.go     the figures anyone may see
//	pages.go       the pages and the guide for assistants
//	downloads.go   the program and the install script, handed out by the hub
//	hosts.go       services that speak HTTP, each at a host name of its own
//	links.go       WebSocket services reached by an address that carries its secret
package hub
