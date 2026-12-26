package hub

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Finding whose something is, for whoever runs the hub. A complaint names an
// address, and the views of an administrator show none on purpose: a link
// address lets in whoever has it. Somebody who already holds one may ask
// whose it is. The answer names the owner and never repeats the address, and
// the records say who was found and not what was asked.

const (
	lookupLongest = 300 // characters of a query
	lookupMost    = 20  // matches in an answer
)

// pasted reads an address of a service out of what somebody was sent: the
// label of a name under the tunnel domain, or the secret of a link address.
// Either may also stand by itself. Which host a link address names is not
// looked at: the secret says it all, and the hub may have had that name once.
func (s *hubSettings) pasted(q string) (label, link string) {
	scheme, rest, whole := strings.Cut(q, "://")
	if !whole {
		rest = q
	} else if !slices.Contains([]string{"https", "http", "wss", "ws"}, strings.ToLower(scheme)) {
		return "", ""
	}
	host, path := rest, ""
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	// What stands before an @ is there to look like the host, and is not it.
	host = host[strings.LastIndexByte(host, '@')+1:]
	if label, ok := s.hosted(host); ok {
		return label, ""
	}
	if after, ok := strings.CutPrefix(path, "/t/"); ok {
		if i := strings.IndexAny(after, "/?#"); i >= 0 {
			after = after[:i]
		}
		return "", after
	}
	if !whole && path == "" {
		return strings.ToLower(q), q
	}
	return "", ""
}

// whose finds what a query may mean, all of it: a word can be the name of an
// account and the label of a service. It returns the matches and the accounts
// they belong to.
func (h *Hub) whose(cfg *hubSettings, q string) (matches []any, owners []int64) {
	label, link := cfg.pasted(q)
	number, e := strconv.ParseInt(q, 10, 64)
	numeric := e == nil
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	matches = []any{}
	add := func(what string, uid int64, device, service any) {
		if len(matches) == lookupMost {
			return
		}
		owner := hubUser{ID: uid}
		if u := h.Users[uid]; u != nil {
			owner = *u
		}
		matches = append(matches, map[string]any{"what": what, "account": map[string]any{"id": owner.ID, "login": owner.Login, "name": owner.Name}, "device": device, "service": service})
		if !slices.Contains(owners, uid) {
			owners = append(owners, uid)
		}
	}
	short := func(d *Device) any {
		if d == nil {
			return nil
		}
		return map[string]any{"id": d.ID, "name": d.Name}
	}
	// The secret of a link is looked up the way it is when somebody dials it.
	for _, id := range []string{q, h.hosts[label], h.links[link]} {
		if s := h.Services[id]; s != nil {
			add("service", s.User, short(h.Devices[s.Device]), map[string]any{"id": s.ID, "name": s.Name, "proto": s.Proto, "mode": s.Mode})
		}
	}
	if d := h.Devices[q]; d != nil {
		add("device", d.User, short(d), nil)
	}
	// A login that was given up on GitHub may have been taken by another
	// account since: both are found.
	var accounts []int64
	for id, u := range h.Users {
		if numeric && id == number || strings.EqualFold(u.Login, q) {
			accounts = append(accounts, id)
		}
	}
	slices.SortFunc(accounts, cmp.Compare[int64])
	for _, id := range accounts {
		add("account", id, nil, nil)
	}
	return matches, owners
}

// lookup tells an administrator whose an address, a number or a name is. What
// is asked about stands in the body and never in the address of the request,
// which every server on the way writes down.
func (c *hubCall) lookup() {
	if !c.admin() {
		return
	}
	if !c.h.Meter.Allow("lookup/"+strconv.FormatInt(c.user.ID, 10), 60, time.Minute) {
		c.fail(refusal(429, "rate_limited", "查找过于频繁，请稍后再试。"))
		return
	}
	var in struct {
		Q string `json:"q"`
	}
	if !c.body(&in) {
		return
	}
	q := strings.TrimSpace(in.Q)
	if n := utf8.RuneCountInString(q); n < 1 || n > lookupLongest {
		c.fail(refusal(422, "invalid", "请给出要查的内容，1–300 个字符：服务的地址或域名、服务或设备的 ID、账号的数字 ID 或 GitHub 用户名。"))
		return
	}
	matches, owners := c.h.whose(c.cfg, q)
	for _, uid := range owners {
		c.h.Audit(c.user.ID, "admin.lookup", strconv.FormatInt(uid, 10), c.h.loginOf(uid), c.from)
	}
	c.json(200, map[string]any{"matches": matches})
}
