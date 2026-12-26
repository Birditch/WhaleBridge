package integration

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hub"
	"whalebridge/internal/tunnel"
)

// schemaUntraced is the layout as the hub created it before it kept traffic
// over time, facts, events and sign-ins, copied from that version and not to
// be changed. It has the same number as the one of today: what came since are
// tables beside these.
const schemaUntraced = `
CREATE TABLE wb_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE wb_users (id BIGINT PRIMARY KEY, login TEXT NOT NULL, name TEXT NOT NULL, avatar TEXT NOT NULL,
 created BIGINT NOT NULL, seen BIGINT NOT NULL, disabled BIGINT NOT NULL DEFAULT 0);
CREATE TABLE wb_sessions (hash TEXT PRIMARY KEY, uid BIGINT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL);
CREATE TABLE wb_keys (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL, scopes TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0, used_count BIGINT NOT NULL DEFAULT 0);
CREATE TABLE wb_devices (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, fingerprint TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL DEFAULT 0, platform TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '',
 UNIQUE (uid, name));
CREATE TABLE wb_services (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, device TEXT NOT NULL, name TEXT NOT NULL, proto TEXT NOT NULL,
 mode TEXT NOT NULL, paused BIGINT NOT NULL DEFAULT 0, link TEXT NOT NULL DEFAULT '', host TEXT NOT NULL DEFAULT '', allow TEXT NOT NULL DEFAULT '',
 created BIGINT NOT NULL, UNIQUE (device, name));
CREATE TABLE wb_totals (route TEXT PRIMARY KEY, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL);
CREATE TABLE wb_usage (uid BIGINT NOT NULL, period TEXT NOT NULL, bytes BIGINT NOT NULL, PRIMARY KEY (uid, period));
CREATE TABLE wb_audit (at BIGINT NOT NULL, uid BIGINT NOT NULL, action TEXT NOT NULL, subject TEXT NOT NULL, origin TEXT NOT NULL);
CREATE TABLE wb_accounts (uid BIGINT PRIMARY KEY, plan TEXT NOT NULL DEFAULT '', plan_until BIGINT NOT NULL DEFAULT 0,
 own TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '');
CREATE TABLE wb_packs (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, bytes BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, source TEXT NOT NULL DEFAULT '');
CREATE TABLE wb_orders (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, kind TEXT NOT NULL, product TEXT NOT NULL, title TEXT NOT NULL,
 months BIGINT NOT NULL, bytes BIGINT NOT NULL DEFAULT 0, days BIGINT NOT NULL DEFAULT 0, amount BIGINT NOT NULL, channel TEXT NOT NULL,
 status TEXT NOT NULL, trade TEXT NOT NULL DEFAULT '', created BIGINT NOT NULL, paid BIGINT NOT NULL DEFAULT 0);
CREATE INDEX wb_audit_at ON wb_audit (at);
CREATE INDEX wb_packs_uid ON wb_packs (uid);
CREATE INDEX wb_orders_uid ON wb_orders (uid, created);
CREATE INDEX wb_sessions_uid ON wb_sessions (uid);
CREATE INDEX wb_keys_uid ON wb_keys (uid);
CREATE INDEX wb_devices_uid ON wb_devices (uid);
CREATE INDEX wb_services_device ON wb_services (device);
`

// row is one row of a table by the names of its columns.
type row struct {
	names []string
	cells []any
}

func (d records) rows(table string) (out []row) {
	d.t.Helper()
	list, e := d.db.Query("SELECT * FROM " + table)
	must(d.t, e)
	defer list.Close()
	names, e := list.Columns()
	must(d.t, e)
	for list.Next() {
		cells, at := make([]any, len(names)), make([]any, len(names))
		for i := range cells {
			at[i] = &cells[i]
		}
		must(d.t, list.Scan(at...))
		for i, c := range cells {
			if b, ok := c.([]byte); ok {
				cells[i] = string(b)
			}
		}
		out = append(out, row{names, cells})
	}
	must(d.t, list.Err())
	return out
}

// TestSaysWhatTheUpgradeWaitsFor: a backup that is reading the audit records
// keeps the one column from being added to them. Whoever starts the hub is
// told so, and it starts once the backup is done.
func TestSaysWhatTheUpgradeWaitsFor(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") == "" {
		t.Skip("要一台 PostgreSQL：SQLite 的备份挡不住加列")
	}
	r := hubStage(t, nil)
	r.relay.Close()
	r.relay = nil
	r.relaid(schemaUntraced, func(records) {})
	d := r.records()
	defer d.db.Close()
	backup, e := d.db.Begin()
	must(t, e)
	_, e = backup.Exec("LOCK TABLE wb_audit IN ACCESS SHARE MODE") // as pg_dump does
	must(t, e)
	path := filepath.Join(r.root, "kit", "relay", "bridge.yaml")
	if s, e := tunnel.Serve(loadTest(t, path), false); e == nil || !strings.Contains(e.Error(), "wb_audit") || !strings.Contains(e.Error(), "备份") {
		if e == nil {
			s.Close()
		}
		t.Fatalf("应当说明在等备份：%v", e)
	}
	must(t, backup.Rollback())
	r.relay = launch(t, path)
	r.hub = hub.Of(r.relay)
	r.hub.Audit(2001, "test", "", "名字", "")
	if list := d.rows("wb_audit"); len(list) != 1 || list[0].cells[len(list[0].cells)-1] != "名字" {
		t.Fatalf("加上之后应当照常记录：%v", list)
	}
}

// TestStartsOnADatabaseOfBefore: a hub that is replaced by this one keeps
// all it had. What is new begins empty, and is shown as not known rather than
// as nothing. The rows go through tables of the old layout, column by column:
// were one renamed or dropped, or added without a word here, a program from
// before could not go back to this database, and they would not fit.
func TestStartsOnADatabaseOfBefore(t *testing.T) {
	r := hubStage(t, nil)
	alice, captain := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(captain, 1001, "captain", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	a, e := r.offer(home, "tcp", "echo", "")
	must(t, e)
	move := func(n int64) {
		g := r.relay.Engine()
		g.Adopt(a.Seen.ID, false).Up.Add(n)
		r.hub.Settle(g, false)
	}
	move(300)
	if code := r.do(alice, "GET", "/api/v1/me", nil, nil); code != 200 {
		t.Fatalf("/me 返回 %d", code)
	}

	var old []string
	for _, stmt := range strings.Split(schemaUntraced, ";\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(stmt), "CREATE TABLE "); ok {
			name, _, _ = strings.Cut(name, " ")
			old = append(old, name)
		}
	}
	if len(old) != 12 {
		t.Fatalf("原来的布局是 12 张表，得到 %d", len(old))
	}
	replaced := time.Now().Truncate(time.Second)
	r.restart(func(*tunnel.Config) {
		held := map[string][]row{}
		d := r.records()
		for _, table := range old {
			held[table] = d.rows(table)
		}
		must(t, d.db.Close())
		// A program from before did not say since when it keeps such records.
		held["wb_meta"] = slices.DeleteFunc(held["wb_meta"], func(l row) bool { return l.cells[0] == "recording" })
		// Nor did it keep the names of what its records are about. That is the
		// one column added to a table it knows; the last of it, as the rows go
		// back column by column.
		for i, l := range held["wb_audit"] {
			last := len(l.names) - 1
			if l.names[last] != "name" {
				t.Fatalf("操作记录的列不对：%q", l.names)
			}
			held["wb_audit"][i] = row{l.names[:last], l.cells[:last]}
		}
		if len(held["wb_devices"]) != 1 || len(held["wb_services"]) != 1 || len(held["wb_usage"]) != 1 || len(held["wb_sessions"]) != 2 {
			t.Fatalf("停下之前应当都已经写下：%v", held)
		}
		r.relaid(schemaUntraced, func(d records) {
			for _, table := range old {
				for _, line := range held[table] {
					d.exec("INSERT INTO "+table+" ("+strings.Join(line.names, ", ")+") VALUES (?"+strings.Repeat(", ?", len(line.names)-1)+")", line.cells...)
				}
			}
		})
	})

	// A program from before turns away a database with a number it does not
	// know.
	var number string
	must(t, r.hub.Store.Row([]any{&number}, "SELECT v FROM wb_meta WHERE k = 'schema'"))
	if number != "2" {
		t.Fatalf("布局的编号应当还是 2，得到 %s：以前的程序会拒绝这个数据库", number)
	}

	// The person is still signed in, the computer is still let in, and what
	// they had is there.
	var me personSeen
	if code := r.do(alice, "GET", "/api/v1/me", nil, &me); code != 200 || me.Login != "alice" || me.Logins != nil || me.Github != nil {
		t.Fatalf("账号应当还在，登录情况还不知道：%d %+v", code, me)
	}
	var list struct {
		Devices []struct {
			profileSeen
			Services []struct {
				Name    string
				Traffic struct{ Up int64 }
			}
		}
	}
	if code := r.do(alice, "GET", "/api/v1/devices", nil, &list); code != 200 || len(list.Devices) != 1 {
		t.Fatalf("设备应当还在：%d %+v", code, list)
	}
	if d := list.Devices[0]; d.Facts != nil || d.First != nil || d.Enrolled != nil || d.Called != nil || d.Linked != nil || len(d.Services) != 1 || d.Services[0].Traffic.Up != 300 {
		t.Fatalf("服务和它的流量应当还在，电脑的情况还不知道：%+v", d)
	}
	if n := r.usage(2001); n != 300 {
		t.Fatalf("本月用量应当还是 300，得到 %d", n)
	}
	if v := r.trafficOf(alice, "/api/v1/traffic"); v.Totals.Up != 0 || v.Since.Before(replaced) {
		t.Fatalf("以前每小时有多少流量无从知道，回答应当说明从换了程序起才有记录：%+v，从 %v 起", v.Totals, v.Since)
	}
	events := "/api/v1/devices/" + home.State.Device.ID + "/events"
	if got := r.happened(alice, events); len(got) != 0 {
		t.Fatalf("以前发生的事无从知道：%+v", got)
	}

	records := func() []string {
		t.Helper()
		var v struct{ Audit []recordSeen }
		if code := r.do(captain, "GET", "/api/v1/admin/users/2001/export", nil, &v); code != 200 {
			t.Fatalf("导出返回 %d", code)
		}
		return entitled(slices.DeleteFunc(v.Audit, func(a recordSeen) bool { return a.Action == "user.export" }))
	}
	before := []string{"device.enrol=", "key.create=", "login=", "service.add="}
	if got := records(); !slices.Equal(got, before) {
		t.Fatalf("以前的操作记录应当都在，没有名字：%q", got)
	}
	// Going back is writing to the wider table without knowing of it, the way
	// the program from before does.
	r.restart(func(*tunnel.Config) {
		d := r.records()
		defer d.db.Close()
		d.exec("INSERT INTO wb_audit (at, uid, action, subject, origin) VALUES (?, 2001, 'device.rename', ?, '127.0.0.1')", time.Now().UnixMilli(), home.State.Device.ID)
	})
	if got := records(); !slices.Equal(got, []string{"device.enrol=", "device.rename=", "key.create=", "login=", "service.add="}) {
		t.Fatalf("以前的程序应当能接着往里写：%q", got)
	}

	// And from here on it is kept.
	_, e = home.Status(context.Background())
	must(t, e)
	move(50)
	if v := r.trafficOf(alice, "/api/v1/traffic"); v.Totals.Up != 50 || r.usage(2001) != 350 {
		t.Fatalf("从现在起应当开始记：%+v，本月 %d", v.Totals, r.usage(2001))
	}
	time.Sleep(1100 * time.Millisecond) // certificates carry whole seconds
	must(t, home.Renew(context.Background()))
	if got := records(); !slices.Contains(got, "device.renew=home") {
		t.Fatalf("从现在起的操作记录应当有名字：%q", got)
	}
	if got := kinds(r.happened(alice, events)); got != "renewed" {
		t.Fatalf("从现在起的事应当记下：%s", got)
	}
}
