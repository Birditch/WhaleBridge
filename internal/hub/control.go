package hub

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// Apply takes over a changed hub.yaml. Policy takes effect at once; what the
// process is bound to needs a restart.
func (h *Hub) Apply(read any) error {
	next, ok := read.(*hubSettings)
	if !ok {
		return errors.New("hub.yaml 没有读出来，请重新启动")
	}
	old := h.Cfg.Load()
	if old.digest == next.digest {
		return nil
	}
	if old.Listen != next.Listen || old.DSN != next.DSN || old.Origin != next.Origin {
		return errors.New("hub.yaml 的 url、listen 或 database 变化，请重新启动")
	}
	h.Cfg.Store(next)
	h.caution(next)
	h.Brief.Store(nil)
	// An account the new lists shut out loses what it has connected, as one
	// an administrator switches off does. Its devices stay enrolled, and come
	// back by themselves once the lists let the account in again.
	h.Mu.RLock()
	routes := map[string]bool{}
	for _, d := range h.Devices {
		if u := h.Users[d.User]; u != nil && !u.Disabled && old.Welcome(u.Login, u.ID) && !next.Welcome(u.Login, u.ID) {
			routes[d.ID] = true
			for _, s := range d.services {
				routes[s.ID] = true
			}
		}
	}
	h.Mu.RUnlock()
	// A quota that was changed, in the limits or in a plan, is applied anew
	// by the next round of settle: accounts it no longer holds back are let
	// in at once, see over.
	h.Mu.Lock()
	h.capped = map[int64]bool{}
	h.Mu.Unlock()
	if len(routes) > 0 && h.svc != nil {
		h.cut(func(route, _ string) bool { return routes[route] })
		h.svc.Journal.Add("warn", "", "", "accounts_barred", fmt.Sprintf("hub.yaml 的名单变化后，有账号不再被允许使用：已断开它们的 %d 条线路，登记保留", len(routes)))
	}
	if old.Tunnel.Domain != next.Tunnel.Domain && h.svc != nil {
		h.Mu.RLock()
		webRoutes := map[string]bool{}
		for _, s := range h.Services {
			if s.Proto == "http" && (s.Mode == "login" || s.Mode == "public") {
				webRoutes[s.ID] = true
			}
		}
		h.Mu.RUnlock()
		if len(webRoutes) > 0 {
			h.cut(func(route, identity string) bool { return webRoutes[route] && identity == tunnel.LinkPeer })
		}
	}
	return nil
}

// barred reports whether an account may not use the hub right now: switched
// off by an administrator, or shut out by the lists in hub.yaml. What it has
// enrolled stays, and nothing of it is carried.
func (h *Hub) barred(u *hubUser) bool {
	return u == nil || u.Disabled || !h.Cfg.Load().Welcome(u.Login, u.ID)
}

// over reports whether an account has used up what it may move this month,
// and holds no pack of traffic to go on with. The caller holds mu.
func (h *Hub) over(uid int64) bool {
	u := h.Users[uid]
	if u == nil {
		return false
	}
	now := time.Now()
	q := h.Cfg.Load().allowance(u, now).Quota
	return q > 0 && h.Usage[uid] >= q && h.spare(uid, now) == 0
}

// Admits answers the relay, which has checked the certificate itself: issued
// by this hub and not expired. A device is let in on the route that carries
// its own name, to say that it is there, and as the device side of the
// services it offers. On the other side of a service it is let in when it
// belongs to the same account and the service's list has it.
func (h *Hub) Admits(route, identity, fingerprint, key string, device bool) bool {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	d := h.Devices[identity]
	if d == nil || !d.Holds(fingerprint, key) || h.barred(h.Users[d.User]) {
		return false
	}
	if route == identity {
		return device
	}
	s := h.Services[route]
	if s == nil {
		return false
	}
	if device {
		return s.Device == identity
	}
	return s.User == d.User && s.allows(identity)
}

// Presence reports whether a route is the one a device says it is there on.
// Such a route carries no streams.
func (h *Hub) Presence(route string) bool {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	return h.Devices[route] != nil
}

// Refusal says why a route carries nothing for the time being, 0 when it does.
func (h *Hub) Refusal(route string) byte {
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	if d := h.Devices[route]; d != nil {
		if h.barred(h.Users[d.User]) {
			return wire.WhyPaused
		}
		return 0
	}
	s := h.Services[route]
	switch {
	case s == nil || s.Paused:
		return wire.WhyPaused
	// An account that is switched off or shut out has all its services switched
	// off. The relay asks this again after registering a stream, which is what
	// stops one that came in while the account was being closed.
	case h.barred(h.Users[s.User]):
		return wire.WhyPaused
	case h.over(s.User):
		return wire.WhyQuota
	}
	return 0
}

// Streams and Rate answer the relay for the account a route belongs to.
func (h *Hub) Streams(route string) int { return h.allowed(route).Streams }

func (h *Hub) Rate(route string) int64 { return h.allowed(route).Rate }

// cut closes the relay connections of the selected routes or identities.
// Uses svc.Kick directly without acquiring svc.mu so it cannot deadlock when
// invoked from Hub.Apply during Service.Reload.
func (h *Hub) cut(match func(route, identity string) bool) {
	if h.svc != nil {
		h.svc.Kick(match)
	}
}

// Settle adds what the live counters gained since the last call to the totals
// and to what each account has used this month, and writes both down. With
// final set the engine is gone for good.
func (h *Hub) Settle(g *tunnel.Engine, final bool) {
	if g == nil {
		return
	}
	var closing []int64 // accounts that have just used up their month
	type glimpse struct {
		id, platform, version string
	}
	var online []glimpse
	h.Mu.Lock()
	// Read with the lock held, as everybody who counts does: a clock read
	// before waiting for it could be of the month before.
	now, cfg := time.Now().UTC(), h.Cfg.Load()
	at := now
	h.turn(now)
	for _, t := range g.Tunnels() {
		now, mark := counters(t), h.marks[t]
		if now != mark {
			gain := hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams}
			h.totals[t.Name] = h.totals[t.Name].plus(gain)
			h.dirty[t.Name] = true
			if who, ok := h.booked(g, t.Name); ok {
				h.book(t.Name, who, moved{hubCount: gain}, at)
			}
			if s := h.Services[t.Name]; s != nil && gain.up+gain.down > 0 {
				before := h.Usage[s.User]
				h.Usage[s.User] = before + gain.up + gain.down
				h.Owed[s.User] = true
				quota := int64(0)
				if u := h.Users[s.User]; u != nil {
					quota = cfg.allowance(u, at).Quota
				}
				if quota > 0 {
					// What went beyond the month's allowance in this round
					// comes out of the account's packs.
					if beyond := max(0, h.Usage[s.User]-quota) - max(0, before-quota); beyond > 0 {
						for _, p := range h.draw(s.User, beyond, at) {
							h.spent[p.ID] = true
						}
					}
					if h.Usage[s.User] >= quota && h.spare(s.User, at) == 0 && !h.capped[s.User] {
						h.capped[s.User] = true
						closing = append(closing, s.User)
					}
				}
			}
		}
		if final {
			delete(h.marks, t)
		} else {
			h.marks[t] = now
		}
		if d := h.Devices[t.Name]; d != nil && !final {
			if st := t.Snapshot(); st.Online && (time.Since(d.Seen) > 10*time.Minute || st.Version != "" && (st.Version != d.Version || st.Platform != d.Platform)) {
				d.Seen = time.Now().UTC().Truncate(time.Second)
				if st.Version != "" {
					if d.Version != "" && d.Version != st.Version {
						h.happened(d, saidVersion(d.Version, st.Version), "")
					}
					d.Version, d.Platform = st.Version, st.Platform
				}
				online = append(online, glimpse{d.ID, d.Platform, d.Version})
			}
		}
	}
	h.noteQuotas()
	shut := map[string]bool{}
	for _, uid := range closing {
		for _, s := range h.Services {
			if s.User == uid {
				shut[s.ID] = true
			}
		}
	}
	h.Mu.Unlock()
	// Before anything is written down: no limit waits for the database. Also
	// after a reload, when the engine that is gone was the one to reach it:
	// the one in its place already has streams.
	if len(shut) > 0 {
		h.cut(func(route, _ string) bool { return shut[route] })
		if h.svc != nil {
			h.svc.Journal.Add("warn", "", "", "quota_reached", fmt.Sprintf("有 %d 个账号用完了本月的流量额度：它们的服务到下个月之前不再转发，设备的登记保留", len(closing)))
		}
	}
	r := h.writeDown(now)
	for _, d := range online {
		// When a device was last seen is for display. A round that misses it
		// is made up for by the next.
		_ = r.Exec("UPDATE wb_devices SET seen = ?, platform = ?, version = ? WHERE id = ?", now.Unix(), d.platform, d.version, d.id)
	}
}

// writeDown writes down all that is owed to the database: totals, use, packs,
// traffic over time, facts and events. What cannot be written stays owed. It
// returns the round this was, for what else belongs to it.
func (h *Hub) writeDown(now time.Time) *round {
	// One at a time: an older value must not overwrite a newer one.
	h.booking.Lock()
	defer h.booking.Unlock()
	r := h.Store.round()
	h.Mu.RLock()
	period := h.Period
	pending, used, drawn := map[string]hubCount{}, map[int64]int64{}, map[*trafficPack]int64{}
	for route := range h.dirty {
		pending[route] = h.totals[route]
	}
	for uid := range h.Owed {
		used[uid] = h.Usage[uid]
	}
	for _, list := range h.packs {
		for _, p := range list {
			if h.spent[p.ID] {
				drawn[p] = p.Used
			}
		}
	}
	h.Mu.RUnlock()
	keepRows(h, r, "wb_totals (route, up, down, streams)", "ON CONFLICT (route) DO UPDATE SET up = excluded.up, down = excluded.down, streams = excluded.streams",
		pending, func(route string, c hubCount) []any { return []any{route, c.up, c.down, c.streams} },
		func(route string, c hubCount) {
			if h.totals[route] == c {
				delete(h.dirty, route)
			}
		})
	keepRows(h, r, "wb_usage (uid, period, bytes)", "ON CONFLICT (uid, period) DO UPDATE SET bytes = excluded.bytes",
		used, func(uid, n int64) []any { return []any{uid, period, n} },
		func(uid, n int64) {
			if h.Period == period && h.Usage[uid] == n {
				delete(h.Owed, uid)
			}
		})
	for p, n := range drawn {
		if r.Exec("UPDATE wb_packs SET used = ? WHERE id = ?", n, p.ID) != nil {
			continue // stays marked and is written with the next round
		}
		h.Mu.Lock()
		if p.Used == n {
			delete(h.spent, p.ID)
		}
		h.Mu.Unlock()
	}
	h.keepTraffic(r, now)
	h.keepFacts(r)
	h.keepEvents(r)
	return r
}

// keepRows writes down one row for each thing that is due, see put, and calls
// kept, with mu held, for those that are written. The others stay owed.
func keepRows[K comparable, V any](h *Hub, r *round, into, then string, due map[K]V, row func(K, V) []any, kept func(K, V)) {
	for keys := range slices.Chunk(slices.Collect(maps.Keys(due)), rowsAtOnce) {
		rows := make([][]any, len(keys))
		for i, k := range keys {
			rows[i] = row(k, due[k])
		}
		if put(r.Exec, into, then, rows) != nil {
			continue
		}
		h.Mu.Lock()
		for _, k := range keys {
			kept(k, due[k])
		}
		h.Mu.Unlock()
	}
}

// turn begins a new month's count when one has begun. It never goes back to a
// month that is over, whatever the clock says: what that month had counted is
// no longer in memory, and the next few bytes would be written down as all of
// it. The caller holds mu.
func (h *Hub) turn(now time.Time) {
	if period := now.UTC().Format("2006-01"); period > h.Period {
		h.Period, h.Usage, h.Owed, h.capped = period, map[int64]int64{}, map[int64]bool{}, map[int64]bool{}
	}
}

// traffic is a route's total including what its live tunnel has not yet had
// written down. The caller holds mu.
func (h *Hub) traffic(route string, t *tunnel.Tunnel) hubCount {
	c := h.totals[route]
	if t != nil {
		now, mark := counters(t), h.marks[t]
		c = c.plus(hubCount{now.up - mark.up, now.down - mark.down, now.streams - mark.streams})
	}
	return c
}

// retire folds the totals of a removed route into the site-wide remainder, so
// the public sums never go down. What it moved since the last round of settle
// is still its account's: removing a service is no way around the quota.
func (h *Hub) retire(who holder, route string, t *tunnel.Tunnel) {
	h.Mu.Lock()
	now := time.Now().UTC()
	h.turn(now)
	c, counted := h.traffic(route, t), h.totals[route]
	gain := hubCount{c.up - counted.up, c.down - counted.down, c.streams - counted.streams}
	h.book(route, who, moved{hubCount: gain}, now)
	h.renamed(route, who)
	if n := gain.up + gain.down; n > 0 {
		h.Usage[who.uid] += n
		h.Owed[who.uid] = true
	}
	delete(h.totals, route)
	delete(h.dirty, route)
	delete(h.reports, route)
	if t != nil {
		delete(h.marks, t)
	}
	h.totals[""] = h.totals[""].plus(c)
	h.dirty[""] = true
	h.Mu.Unlock()
	// A row that stays behind belongs to no service and is counted nowhere.
	_ = h.Store.Exec("DELETE FROM wb_totals WHERE route = ?", route)
}
