package agent

import (
	"whalebridge/internal/facts"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// Facts is what this computer tells the hub about itself, all of it: when it
// signs in, and from the background service once something has changed. "whale
// facts" shows the outcome of this very function. s is what is on disk, nil
// for a computer that has not signed in; manual says that no service manager
// keeps the service going, because the person runs it themselves.
func Facts(s *LocalState, manual bool) hubapi.Facts {
	f := facts.Of()
	f.Version, f.Package, f.Manager, f.Scope = version.Current, platform.InstalledBy(), platform.KeptBy(), "user"
	if platform.SystemScope() {
		f.Scope = "system"
	}
	if manual {
		f.Manager = "none"
	}
	onOff := func(on bool) string {
		if on {
			return "on"
		}
		return "off"
	}
	if s == nil {
		s = &LocalState{}
	}
	f.Direct = onOff(s.Direct != "off")
	f.Update = onOff(s.Update != "off" && platform.Packaging() == "" && platform.Supervised())
	return f.Clean()
}

// news is the facts when they say something the hub does not have, nil
// otherwise. known is what it last said it has: nil when it has nothing yet,
// and from a hub that does not keep them, which leaves them unread.
func news(f hubapi.Facts, known *hubapi.Facts) *hubapi.Facts {
	if known != nil && f.Over(*known) == *known {
		return nil
	}
	return &f
}
