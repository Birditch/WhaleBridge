package tunnel

import "time"

// Keep the baseline available to every configured route. Extra connections
// may use at most half the remaining budget, leaving room for active sessions.
func (g *Engine) extraSlots() int {
	g.rmu.RLock()
	n := len(g.ByRoute) + len(g.extra)
	g.rmu.RUnlock()
	return min(g.BurstPool, max(0, (g.Limit/max(n, 1)-g.Pool)/2))
}

// Device-side rolling demand hint. No payload, destination or peer address is
// retained. The relay retires excess workers exclusively while they are idle.
func (t *Tunnel) claim(now time.Time, threshold int, hold time.Duration) {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	t.lastClaim = now
	if now.Sub(t.window) >= time.Second {
		t.window = now
		t.claims = 0
	}
	t.claims++
	if t.claims >= threshold || now.Before(t.expandUntil) {
		t.expandUntil = now.Add(hold)
		select {
		case t.grow <- struct{}{}:
		default:
		}
	}
}
func (t *Tunnel) expanded() bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	return time.Now().Before(t.expandUntil)
}
func (t *Tunnel) quiet(hold time.Duration) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	return time.Since(t.lastClaim) >= hold
}
