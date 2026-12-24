package tunnel

import (
	"sync"
	"time"
)

// Event is one sanitised operational fact. Events carry route and identity IDs
// only: never an address, fingerprint, credential or payload.
type Event struct {
	At    time.Time `json:"at"`
	Level string    `json:"level"` // info, warn, error
	Route string    `json:"route"`
	Peer  string    `json:"peer"`
	Code  string    `json:"code"`
	Text  string    `json:"text"`
}

const JournalSize = 256

// Journal keeps the most recent events in memory and mirrors them to the
// process log. Repeats of one code on one route are throttled in the log so a
// flapping link cannot flood it. The ring itself always records.
type Journal struct {
	mu      sync.Mutex
	ring    [JournalSize]Event
	next, n int
	logged  map[string]time.Time
	skipped map[string]int
	counts  map[string]int64
}

func NewJournal() *Journal {
	return &Journal{logged: map[string]time.Time{}, skipped: map[string]int{}, counts: map[string]int64{}}
}

func (j *Journal) Add(level, route, peer, code, text string) {
	if j == nil {
		return
	}
	now := time.Now()
	key := route + "\x00" + code
	j.mu.Lock()
	j.ring[j.next] = Event{At: now.UTC(), Level: level, Route: route, Peer: peer, Code: code, Text: text}
	j.next = (j.next + 1) % JournalSize
	j.n = min(j.n+1, JournalSize)
	j.counts[code]++
	skipped, quiet := 0, now.Sub(j.logged[key]) < 5*time.Second
	if quiet {
		j.skipped[key]++
	} else {
		skipped = j.skipped[key]
		delete(j.skipped, key)
		j.logged[key] = now
		if len(j.logged) > 4096 {
			clear(j.logged)
		}
	}
	j.mu.Unlock()
	if quiet {
		return
	}
	logs.event(Event{At: now, Level: level, Route: route, Peer: peer, Code: code, Text: text}, skipped)
}

// Recent returns up to limit events, newest first.
func (j *Journal) Recent(limit int) []Event {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Event, 0, min(limit, j.n))
	for i := 1; i <= j.n && len(out) < limit; i++ {
		out = append(out, j.ring[(j.next-i+JournalSize)%JournalSize])
	}
	return out
}

func (j *Journal) Count(code string) int64 {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.counts[code]
}

// Stamp renders a time for the API: RFC 3339 in UTC, or null when unset.
func Stamp(t time.Time) any {
	if t.IsZero() || t.Unix() <= 0 {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}
