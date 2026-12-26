package hubapi

import "regexp"

// StatusReport is what the service of a device tells the hub of itself while
// it asks how it stands. All of it may be left out: a command that only asks
// says nothing, and so does a device from before there was anything to say. A
// hub from before then does not look at it.
type StatusReport struct {
	Facts  *Facts        `json:"facts,omitempty"` // when they are not what the hub last said it has
	Direct *DirectReport `json:"direct,omitempty"`
}

// DirectReport is what the services of a device moved on direct connections,
// which no relay sees. It is counted from the start of the process that
// reports it, never from the last report: a report that is lost, or answered
// and not heard, is made up for by the next. Boot tells one process from the
// next, whose count begins again at nothing.
type DirectReport struct {
	Boot     string        `json:"boot"`
	Services []DirectBytes `json:"services"`
}

// DirectBytes is one service in such a report: up is towards the service, as
// in every other count.
type DirectBytes struct {
	ID   string `json:"id"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

// ValidBoot is the form of what tells one process from the next.
var ValidBoot = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// DirectMost is how many services one report may name.
const DirectMost = 500
