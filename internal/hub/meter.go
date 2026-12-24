package hub

import (
	"sync"
	"time"
)

// meter counts events per key in fixed windows.
type meter struct {
	Mu   sync.Mutex
	Hits map[string]*meterWindow
}

type meterWindow struct {
	from time.Time
	per  time.Duration
	n    int
}

// meterKeys is how many keys are counted at once. Past it a key that is not
// being counted yet is refused: what cannot be counted is not let through.
const meterKeys = 100000

func (m *meter) Allow(key string, limit int, per time.Duration) bool {
	now := time.Now()
	m.Mu.Lock()
	defer m.Mu.Unlock()
	if m.Hits == nil {
		m.Hits = map[string]*meterWindow{}
	}
	w := m.Hits[key]
	switch {
	case w == nil && len(m.Hits) >= meterKeys:
		return false
	case w == nil:
		w = &meterWindow{from: now, per: per}
		m.Hits[key] = w
	case now.Sub(w.from) >= per:
		*w = meterWindow{from: now, per: per}
	}
	w.n++
	return w.n <= limit
}

// Sweep drops the windows that are over, so that the room they took goes to
// whoever comes next.
func (m *meter) Sweep(now time.Time) {
	m.Mu.Lock()
	defer m.Mu.Unlock()
	for k, w := range m.Hits {
		if now.Sub(w.from) >= w.per {
			delete(m.Hits, k)
		}
	}
}
