package main

import (
	"errors"
	"time"
)

var errRetire = errors.New("idle burst slot retired")

// Keep the baseline available to every configured route. Extra connections
// may use at most half the remaining budget, leaving room for active sessions.
func (g *engine) extraSlots() int {
	return min(g.BurstPool, max(0, (g.Limit/len(g.routes)-g.Pool)/2))
}

// Device-side rolling demand hint. No payload, destination or peer address is
// retained. The relay retires excess workers exclusively while they are idle.
func (t *tunnel) claim(now time.Time, threshold int, hold time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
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
func (t *tunnel) expanded() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Now().Before(t.expandUntil)
}
func (t *tunnel) quiet(hold time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Since(t.lastClaim) >= hold
}
