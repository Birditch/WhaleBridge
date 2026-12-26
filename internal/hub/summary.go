package hub

import (
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// hubBrief is the site-wide summary anyone may see: sums only, nothing that
// belongs to one account, device or service.
type hubBrief struct {
	at       time.Time
	Version  string `json:"version"`
	Since    any    `json:"since"`
	Signup   string `json:"signup"`
	Login    bool   `json:"login"` // sign-in is set up
	Signed   bool   `json:"signedIn"`
	Devices  int    `json:"devices"`
	Online   int    `json:"devicesOnline"`
	Services int    `json:"services"`
	Ready    int    `json:"servicesReady"`
	Active   int    `json:"streamsActive"`
	Streams  int64  `json:"streamsTotal"`
	Bytes    int64  `json:"bytesTotal"`
	Region   any    `json:"region"`
	Repo     string `json:"repo"`
	Web      bool   `json:"web"` // web services can be given an address of their own here
}

func (h *Hub) Summarize(cfg *hubSettings) *hubBrief {
	if b := h.Brief.Load(); b != nil && time.Since(b.at) < 2*time.Second {
		return b
	}
	b := &hubBrief{at: time.Now(), Version: version.Current, Since: tunnel.Stamp(h.Born), Signup: "open", Login: cfg.Secret != "", Repo: cfg.Repo, Web: cfg.Tunnel.Domain != ""}
	if len(cfg.Allow) > 0 {
		b.Signup = "invite"
	}
	if cfg.Region != "" {
		b.Region = cfg.Region
	}
	g := h.svc.Engine()
	h.Mu.RLock()
	list := make([]deviceCopy, 0, len(h.Devices))
	for _, d := range h.Devices {
		list = append(list, h.copyDevice(g, d))
	}
	total := hubCount{}
	for _, c := range h.totals {
		total = total.plus(c)
	}
	if g != nil {
		for _, t := range g.Tunnels() {
			now, mark := counters(t), h.marks[t]
			total = total.plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
		}
	}
	h.Mu.RUnlock()
	b.Streams, b.Bytes = total.streams, total.up+total.down
	for i := range list {
		d := &list[i]
		online := d.tunnel != nil && d.tunnel.Snapshot().Online
		b.Devices++
		for j := range d.services {
			s := &d.services[j]
			st := tunnel.Status{Target: "未知"}
			if s.tunnel != nil {
				st = s.tunnel.Snapshot()
			}
			b.Services++
			b.Active += st.Active
			online = online || st.Online
			if serviceState(s, &st) == "ready" {
				b.Ready++
			}
		}
		if online {
			b.Online++
		}
	}
	// Routes written into the relay's own configuration count as well: each is
	// one device offering one service.
	if g != nil {
		for _, r := range g.Routes {
			st := g.ByRoute[r.Name].Snapshot()
			b.Devices++
			b.Services++
			b.Active += st.Active
			if st.Online {
				b.Online++
			}
			if st.Ready {
				b.Ready++
			}
		}
	}
	h.Brief.Store(b)
	return b
}

// publicBrief is what unauthenticated visitors need for the landing page:
// sign-in capabilities only, with zero operational telemetry, device counts,
// traffic totals, uptime, region, or version disclosure.
type publicBrief struct {
	Signup string `json:"signup"`
	Login  bool   `json:"login"`
	Signed bool   `json:"signedIn"`
	Repo   string `json:"repo"`
	Web    bool   `json:"web"`
}

func (c *hubCall) summary() {
	signup := "open"
	if len(c.cfg.Allow) > 0 {
		signup = "invite"
	}
	c.json(200, publicBrief{
		Signup: signup,
		Login:  c.cfg.Secret != "",
		Signed: c.user != nil,
		Repo:   c.cfg.Repo,
		Web:    c.cfg.Tunnel.Domain != "",
	})
}
