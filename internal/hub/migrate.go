package hub

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"
)

// Before 0.4 an account held bridges: one computer, one service, one address.
// A bridge had the identity of its computer, and identities of the machines
// allowed to reach it privately. From 0.4 on an account holds devices, and a
// device offers any number of services.
//
// migrate1 turns every bridge into a device with one service. The ids that
// are in use on enrolled machines stay what they were: the device takes the
// id of the bridge's computer, which is the name in its certificate, and the
// service takes the id of the bridge, which is its route. Its address is the
// same as before. A machine enrolled with an older program therefore stays
// connected across the upgrade.
//
// Who may reach a service privately stays who could: the machines that were
// enrolled to reach that bridge, and where there were none, nobody. A list
// left empty would mean every device of the account, and the upgrade is not
// the one to open that.
//
// The old tables are read and left as they are. Going back to the program
// that wrote them means setting the schema entry of wb_meta back to 1; what
// was changed in between is then missing from them. Upgrading once more
// starts from the old tables again, which were the ones in use meanwhile:
// what 0.4 had added before, devices that signed in with it and services
// beyond the first, is dropped, and those devices sign in again.
func (s *hubStore) migrate1() error {
	type bridge struct {
		id, name, link  string
		uid             int64
		created, paused int64
	}
	type identity struct {
		id, bridge, role, label, fingerprint string
		created, expires                     int64
	}
	var bridges []bridge
	var identities []identity
	// A database that names itself the old layout has the old tables. Should
	// they be missing all the same there is nothing to carry over.
	if e := s.rows(func(r *sql.Rows) error {
		var b bridge
		e := r.Scan(&b.id, &b.uid, &b.name, &b.created, &b.paused, &b.link)
		bridges = append(bridges, b)
		return e
	}, "SELECT id, uid, name, created, paused, link FROM wb_bridges ORDER BY created, id"); e != nil {
		if !s.missing("wb_bridges") {
			return e
		}
		bridges = nil
	}
	if e := s.rows(func(r *sql.Rows) error {
		var i identity
		e := r.Scan(&i.id, &i.bridge, &i.role, &i.label, &i.fingerprint, &i.created, &i.expires)
		identities = append(identities, i)
		return e
	}, "SELECT id, bridge, role, label, fingerprint, created, expires FROM wb_identities ORDER BY created, id"); e != nil {
		if !s.missing("wb_identities") {
			return e
		}
		identities = nil
	}
	computer := map[string]identity{}
	access := map[string][]identity{}
	for _, i := range identities {
		if i.role == "device" {
			computer[i.bridge] = i
		} else {
			access[i.bridge] = append(access[i.bridge], i)
		}
	}
	// Device names are unique within an account. A machine that reached a
	// bridge privately was called by a label, which may be anything. It is the
	// one to give way: computers are named first and keep what they are called.
	taken := map[int64]map[string]bool{}
	name := func(uid int64, want string) string {
		if taken[uid] == nil {
			taken[uid] = map[string]bool{}
		}
		// 0.3 took a slash in a name.
		if clean, ok := DeviceName(strings.ReplaceAll(want, "/", "-")); ok {
			want = clean
		} else {
			want = "设备"
		}
		got, base := want, []rune(want)
		for n := 2; taken[uid][got]; n++ {
			tail := "-" + strconv.Itoa(n)
			got = strings.TrimSpace(string(base[:min(len(base), 48-len(tail))])) + tail
		}
		taken[uid][got] = true
		return got
	}
	called := map[string]string{}
	for _, b := range bridges {
		called[b.id] = name(b.uid, b.name)
	}
	const limit = 2 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	s.patience.Store(int64(limit))
	defer s.patience.Store(int64(answerTime))
	return s.txWithin(ctx, func(run func(string, ...any) error) error {
		// A run that was cut off left nothing: all of it is one change. What
		// an upgrade before a return to 0.3 wrote makes way.
		for _, table := range []string{"wb_services", "wb_devices"} {
			if e := run("DELETE FROM " + table + " WHERE 1 = 1"); e != nil {
				return e
			}
		}
		const device = "INSERT INTO wb_devices (id, uid, name, fingerprint, created, expires, seen, platform, version) VALUES (?, ?, ?, ?, ?, ?, 0, '', '')"
		for _, b := range bridges {
			// A bridge whose computer was taken off it waits for the next one.
			id, fingerprint, expires := randomID("d-", 12), "", int64(0)
			if c, ok := computer[b.id]; ok {
				id, fingerprint, expires = c.id, c.fingerprint, c.expires
			}
			if e := run(device, id, b.uid, called[b.id], fingerprint, b.created, expires); e != nil {
				return e
			}
			var allow []string
			for _, a := range access[b.id] {
				if e := run(device, a.id, b.uid, name(b.uid, a.label), a.fingerprint, a.created, a.expires); e != nil {
					return e
				}
				allow = append(allow, a.id)
			}
			if len(allow) == 0 {
				allow = []string{id}
			}
			// What a bridge carried before 0.4 was Orca, reached through its
			// address. That is what the service says now.
			if e := run("INSERT INTO wb_services (id, uid, device, name, proto, mode, paused, link, host, allow, created) VALUES (?, ?, ?, 'orca', 'ws', 'link', ?, ?, '', ?, ?)",
				b.id, b.uid, id, b.paused, b.link, strings.Join(allow, ","), b.created); e != nil {
				return e
			}
		}
		return run("UPDATE wb_meta SET v = ? WHERE k = 'schema'", hubSchemaVersion)
	})
}

// missing reports whether a table is not there.
func (s *hubStore) missing(table string) bool {
	var n int
	return s.Row([]any{&n}, "SELECT COUNT(*) FROM "+table+" WHERE 1 = 0") != nil
}
