package hub

import (
	"database/sql"
	"net/http"
	"strings"
	"time"
	"unicode"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
)

// What is kept of how a person signs in on the web: the first time and the
// latest, from where and with which browser, and how many times; and three
// things GitHub says of the account to everybody. It answers "was that you"
// and "who is this", and is for the person themselves and for whoever runs
// the hub.

// entrance is one sign-in.
type entrance struct {
	sighting
	agent string // the browser, as it calls itself
}

type signins struct {
	first, latest entrance
	count         int64
}

// githubFacts is what GitHub's answer about the account holds beyond the name
// and the picture. It is as of the latest sign-in: an address the person has
// stopped showing there is gone here with the next one.
type githubFacts struct {
	joined      int64 // when the account was made there, in Unix seconds, 0 when it did not say
	email, page string
}

const agentLength = 200

// agentOf is the browser of a request, cut short and without what cannot be
// shown or written down.
func agentOf(r *http.Request) string {
	s := strings.Map(func(c rune) rune {
		if c == unicode.ReplacementChar || !unicode.IsPrint(c) {
			return -1
		}
		return c
	}, r.UserAgent())
	if long := []rune(s); len(long) > agentLength {
		s = string(long[:agentLength])
	}
	return strings.TrimSpace(s)
}

// githubFactsOf takes what GitHub said, as far as it is what it should be.
func githubFactsOf(created, email, page string) (g githubFacts) {
	if t, e := time.Parse(time.RFC3339, created); e == nil && t.Unix() > 0 {
		g.joined = t.Unix()
	}
	if s, ok := hubapi.CleanName(email, 254); ok && strings.Contains(s, "@") && !strings.ContainsAny(s, " <>\"") {
		g.email = s
	}
	if s, ok := hubapi.CleanName(page, 200); ok && strings.HasPrefix(s, "https://github.com/") {
		g.page = s
	}
	return g
}

// next is the sign-ins with one more. The first one stays.
func (s signins) next(in entrance) signins {
	if s.count == 0 {
		s.first = in
	}
	return signins{s.first, in, s.count + 1}
}

const keepSignins = `INSERT INTO wb_signins (uid, first_at, first_from, first_agent, latest_at, latest_from, latest_agent, count, joined, email, page)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT (uid) DO UPDATE SET latest_at = excluded.latest_at, latest_from = excluded.latest_from, latest_agent = excluded.latest_agent,
 count = excluded.count, joined = excluded.joined, email = excluded.email, page = excluded.page`

func (s signins) values(uid int64, g githubFacts) []any {
	return []any{uid, s.first.at, s.first.from, s.first.agent, s.latest.at, s.latest.from, s.latest.agent, s.count, g.joined, g.email, g.page}
}

func (h *Hub) restoreSignins() error {
	return h.Store.rows(func(r *sql.Rows) error {
		var uid int64
		var s signins
		var g githubFacts
		if e := r.Scan(&uid, &s.first.at, &s.first.from, &s.first.agent, &s.latest.at, &s.latest.from, &s.latest.agent, &s.count, &g.joined, &g.email, &g.page); e != nil {
			return e
		}
		if u := h.Users[uid]; u != nil {
			u.signins, u.github = s, g
		}
		return nil
	}, "SELECT uid, first_at, first_from, first_agent, latest_at, latest_from, latest_agent, count, joined, email, page FROM wb_signins")
}

// origins adds to what is shown of an account how it signed in and what
// GitHub says of it: null while it has not signed in since this is kept.
func (u *hubUser) origins(v map[string]any) map[string]any {
	v["signins"], v["github"] = nil, nil
	if u.signins.count == 0 {
		return v
	}
	view := func(in entrance) map[string]any {
		return map[string]any{"at": tunnel.Stamp(time.Unix(in.at, 0)), "origin": in.from, "agent": in.agent}
	}
	v["signins"] = map[string]any{"first": view(u.signins.first), "latest": view(u.signins.latest), "count": u.signins.count}
	facts := map[string]any{"created": nil, "email": nil, "profile": nil}
	if u.github.joined != 0 {
		facts["created"] = tunnel.Stamp(time.Unix(u.github.joined, 0))
	}
	if u.github.email != "" {
		facts["email"] = u.github.email
	}
	if u.github.page != "" {
		facts["profile"] = u.github.page
	}
	v["github"] = facts
	return v
}
