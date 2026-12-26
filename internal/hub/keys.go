package hub

import (
	"crypto/subtle"
	"database/sql"

	"errors"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
)

// keyScopes are what an API key can be allowed to do. enroll makes the machine
// that holds the key a device of the account. read looks. manage does what
// the console does to devices and services: rename, pause, remove, take a key
// away. None of them opens a service further than its device offered it, and
// none of them touches keys or accounts.
var keyScopes = []string{"enroll", "manage", "read"}

type hubKey struct {
	ID, Name               string
	User                   int64
	Scopes                 []string
	Created, Expires, Used time.Time
	UsedCount              int64
}

func scanKey(scan func(...any) error) (*hubKey, string, error) {
	k := &hubKey{}
	var hash, scopes string
	var created, expires, used int64
	if e := scan(&k.ID, &k.User, &k.Name, &hash, &scopes, &created, &expires, &used, &k.UsedCount); e != nil {
		return nil, "", e
	}
	k.Scopes, k.Created = strings.Split(scopes, ","), time.Unix(created, 0).UTC()
	if expires > 0 {
		k.Expires = time.Unix(expires, 0).UTC()
	}
	if used > 0 {
		k.Used = time.Unix(used, 0).UTC()
	}
	return k, hash, nil
}

const keyColumns = "id, uid, name, hash, scopes, created, expires, used, used_count"

type keyHit struct {
	used  int64
	count int64
}

func (h *Hub) noteKeyUse(id string, at int64) {
	h.keyMu.Lock()
	if h.keyHits == nil {
		h.keyHits = map[string]keyHit{}
	}
	v := h.keyHits[id]
	if at > v.used {
		v.used = at
	}
	v.count++
	h.keyHits[id] = v
	h.keyMu.Unlock()
}

func (h *Hub) flushKeys(r *round) {
	h.keyMu.Lock()
	if len(h.keyHits) == 0 {
		h.keyMu.Unlock()
		return
	}
	pending := h.keyHits
	h.keyHits = map[string]keyHit{}
	h.keyMu.Unlock()
	for id, v := range pending {
		if r.Exec("UPDATE wb_keys SET used = CASE WHEN used < ? THEN ? ELSE used END, used_count = used_count + ? WHERE id = ?", v.used, v.used, v.count, id) != nil {
			h.keyMu.Lock()
			cur := h.keyHits[id]
			if v.used > cur.used {
				cur.used = v.used
			}
			cur.count += v.count
			h.keyHits[id] = cur
			h.keyMu.Unlock()
		}
	}
}

func (h *Hub) keyOwner(secret string) (*hubUser, *hubKey, *hubError) {
	bad := refusal(401, "unauthenticated", "API 密钥无效、已过期或已被吊销。")
	m := hubapi.ValidKey.FindStringSubmatch(secret)
	if m == nil {
		return nil, nil, bad
	}
	var k *hubKey
	var hash string
	ctx, cancel := hubDeadline()
	defer cancel()
	row := h.Store.DB.QueryRowContext(ctx, h.Store.q("SELECT "+keyColumns+" FROM wb_keys WHERE id = ?"), m[1])
	k, hash, e := scanKey(row.Scan)
	switch {
	case errors.Is(e, sql.ErrNoRows):
		return nil, nil, bad
	case e != nil:
		return nil, nil, errUnavailable
	case subtle.ConstantTimeCompare([]byte(hash), []byte(Digest(secret))) != 1:
		return nil, nil, bad
	case !k.Expires.IsZero() && time.Now().After(k.Expires):
		return nil, nil, bad
	}
	cfg := h.Cfg.Load()
	h.Mu.RLock()
	orig := h.Users[k.User]
	var snap hubUser
	allowed := false
	if orig != nil && !orig.Disabled && cfg.Welcome(orig.Login, orig.ID) {
		snap, allowed = *orig, true
	}
	h.Mu.RUnlock()
	if !allowed {
		return nil, nil, bad
	}
	h.noteKeyUse(k.ID, time.Now().Unix())
	return &snap, k, nil
}

func keyView(k *hubKey) map[string]any {
	return map[string]any{"id": k.ID, "name": k.Name, "prefix": "wbk_" + k.ID, "scopes": k.Scopes,
		"created": tunnel.Stamp(k.Created), "expires": tunnel.Stamp(k.Expires), "used": tunnel.Stamp(k.Used), "usedCount": k.UsedCount}
}

func (h *Hub) keysOf(uid int64) ([]*hubKey, error) {
	var out []*hubKey
	e := h.Store.rows(func(r *sql.Rows) error {
		k, _, e := scanKey(r.Scan)
		if e == nil {
			out = append(out, k)
		}
		return e
	}, "SELECT "+keyColumns+" FROM wb_keys WHERE uid = ? ORDER BY created DESC, id", uid)
	return out, e
}

func (c *hubCall) listKeys() {
	c.h.flushKeys(c.h.Store.round())
	keys, e := c.h.keysOf(c.user.ID)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	views := []any{}
	for _, k := range keys {
		views = append(views, keyView(k))
	}
	c.json(200, map[string]any{"keys": views})
}

func (c *hubCall) createKey() {
	var in struct {
		Name   string   `json:"name"`
		TTL    int64    `json:"ttl"`
		Scopes []string `json:"scopes"`
	}
	if !c.body(&in) {
		return
	}
	name, ok := hubapi.CleanName(in.Name, 48)
	if !ok {
		c.fail(refusal(422, "invalid", "密钥名称需要 1–48 个字符。"))
		return
	}
	if !slices.Contains([]int64{0, 3600, 86400, 604800, 2592000}, in.TTL) {
		c.fail(refusal(422, "invalid", "有效期请选择 1 小时、1 天、7 天、30 天或不过期。"))
		return
	}
	if len(in.Scopes) == 0 {
		in.Scopes = []string{"enroll", "read"}
	}
	slices.Sort(in.Scopes)
	in.Scopes = slices.Compact(in.Scopes)
	for _, s := range in.Scopes {
		if !slices.Contains(keyScopes, s) {
			c.fail(refusal(422, "invalid", "权限范围只有 enroll、read 和 manage。"))
			return
		}
	}
	h := c.h
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	var n int
	if h.Store.Row([]any{&n}, "SELECT COUNT(*) FROM wb_keys WHERE uid = ?", c.user.ID) != nil {
		c.fail(errUnavailable)
		return
	}
	if n >= c.cfg.allowance(c.user, time.Now()).Keys {
		c.fail(refusal(409, "quota", "API 密钥数量已到上限，请先吊销不用的。"))
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	k := &hubKey{ID: randomID("", 8), Name: name, User: c.user.ID, Scopes: in.Scopes, Created: now}
	var expires int64
	if in.TTL > 0 {
		k.Expires = now.Add(time.Duration(in.TTL) * time.Second)
		expires = k.Expires.Unix()
	}
	secret := "wbk_" + k.ID + "_" + hubapi.Token(32)
	if h.Store.Exec("INSERT INTO wb_keys ("+keyColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0)", k.ID, k.User, k.Name, Digest(secret), strings.Join(k.Scopes, ","), now.Unix(), expires) != nil {
		c.fail(errUnavailable)
		return
	}
	h.Audit(c.user.ID, "key.create", k.ID, k.Name, c.from)
	c.json(201, map[string]any{"key": keyView(k), "secret": secret})
}

func (c *hubCall) deleteKey() {
	var name string
	switch e := c.h.Store.Row([]any{&name}, "DELETE FROM wb_keys WHERE id = ? AND uid = ? RETURNING name", c.r.PathValue("id"), c.user.ID); {
	case errors.Is(e, sql.ErrNoRows):
		c.fail(refusal(404, "not_found", "找不到这把密钥。"))
		return
	case e != nil:
		c.fail(errUnavailable)
		return
	}
	c.h.Audit(c.user.ID, "key.delete", c.r.PathValue("id"), name, c.from)
	c.w.WriteHeader(204)
}
