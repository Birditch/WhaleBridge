package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/logs"
	"whalebridge/internal/tunnel"
)

// schema03 is the layout as the hub of 0.3 created it, copied from that
// version and not to be changed: databases like this are out there.
const schema03 = `
CREATE TABLE wb_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE wb_users (id BIGINT PRIMARY KEY, login TEXT NOT NULL, name TEXT NOT NULL, avatar TEXT NOT NULL,
 created BIGINT NOT NULL, seen BIGINT NOT NULL, disabled BIGINT NOT NULL DEFAULT 0);
CREATE TABLE wb_sessions (hash TEXT PRIMARY KEY, uid BIGINT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL);
CREATE TABLE wb_keys (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL, scopes TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0, used_count BIGINT NOT NULL DEFAULT 0);
CREATE TABLE wb_bridges (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, created BIGINT NOT NULL,
 paused BIGINT NOT NULL DEFAULT 0, link TEXT NOT NULL DEFAULT '', UNIQUE (uid, name));
CREATE TABLE wb_identities (id TEXT PRIMARY KEY, bridge TEXT NOT NULL, role TEXT NOT NULL, label TEXT NOT NULL,
 fingerprint TEXT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL);
CREATE TABLE wb_totals (route TEXT PRIMARY KEY, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL);
CREATE TABLE wb_audit (at BIGINT NOT NULL, uid BIGINT NOT NULL, action TEXT NOT NULL, subject TEXT NOT NULL, origin TEXT NOT NULL);
CREATE INDEX wb_audit_at ON wb_audit (at);
CREATE INDEX wb_sessions_uid ON wb_sessions (uid);
CREATE INDEX wb_keys_uid ON wb_keys (uid);
INSERT INTO wb_meta VALUES ('schema', '1'), ('born', '1750000000');
INSERT INTO wb_users VALUES (2001, 'alice', '', '', 1750000001, 1750000001, 0), (2002, 'bob', '', '', 1750000002, 1750000002, 0);
`

// records is the hub's database open beside the hub, which has to be stopped:
// its SQLite file, or the PostgreSQL database the tests were pointed at.
type records struct {
	t  *testing.T
	db *sql.DB
	pg bool
}

func (d records) exec(query string, args ...any) {
	d.t.Helper()
	if d.pg {
		// PostgreSQL wants its placeholders numbered.
		n := 0
		query = placeholder.ReplaceAllStringFunc(query, func(string) string { n++; return "$" + strconv.Itoa(n) })
	}
	_, e := d.db.Exec(query, args...)
	must(d.t, e)
}

var placeholder = regexp.MustCompile(`\?`)

// dump reads what a query yields as one string a row.
func (d records) dump(query string) (out []string) {
	d.t.Helper()
	rows, e := d.db.Query(query)
	must(d.t, e)
	defer rows.Close()
	names, e := rows.Columns()
	must(d.t, e)
	for rows.Next() {
		cells, at := make([]sql.NullString, len(names)), make([]any, len(names))
		for i := range cells {
			at[i] = &cells[i]
		}
		must(d.t, rows.Scan(at...))
		var line []string
		for _, c := range cells {
			line = append(line, c.String)
		}
		out = append(out, strings.Join(line, "|"))
	}
	must(d.t, rows.Err())
	return out
}

// bridge03 and identity03 write rows the way the hub of 0.3 did.
func (d records) bridge03(id string, uid int64, name string, created, paused int64, link string) {
	d.t.Helper()
	d.exec("INSERT INTO wb_bridges (id, uid, name, created, paused, link) VALUES (?, ?, ?, ?, ?, ?)", id, uid, name, created, paused, link)
}

func (d records) identity03(m *agent.Machine, bridge, role, label, fingerprint string, created int64) {
	d.t.Helper()
	d.exec("INSERT INTO wb_identities (id, bridge, role, label, fingerprint, created, expires) VALUES (?, ?, ?, ?, ?, ?, ?)",
		m.State.Device.ID, bridge, role, label, fingerprint, created, m.Leaf.NotAfter.Unix())
}

// file is where the hub keeps its SQLite database.
func (r *hubRig) file() string { return filepath.Join(r.root, "kit", "relay", "data", "hub.db") }

func (r *hubRig) records() records {
	r.t.Helper()
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		db, e := sql.Open("postgres", hub.SettingsOf(loadTest(r.t, filepath.Join(r.root, "kit", "relay", "bridge.yaml"))).DSN)
		must(r.t, e)
		return records{r.t, db, true}
	}
	db, e := sql.Open("sqlite", r.file())
	must(r.t, e)
	db.SetMaxOpenConns(1)
	return records{r.t, db, false}
}

// from03 stops the hub, puts a database of 0.3 in the place of its own and
// starts it again on that. The authority that signed the machines stays.
func (r *hubRig) from03(fill func(records)) {
	r.t.Helper()
	r.restart(func(*tunnel.Config) { r.rewind(fill) })
}

// rewind is from03 for a hub that is stopped already.
func (r *hubRig) rewind(fill func(records)) {
	r.t.Helper()
	r.relaid(schema03, fill)
}

// relaid puts a database of the given layout in the place of the hub's own,
// which has to be stopped.
func (r *hubRig) relaid(schema string, fill func(records)) {
	r.t.Helper()
	for _, tail := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(r.file() + tail)
	}
	d := r.records()
	defer d.db.Close()
	// In PostgreSQL the database stays and its tables go.
	for _, table := range hubTables {
		if d.pg {
			d.exec("DROP TABLE IF EXISTS " + table)
		}
	}
	for _, stmt := range strings.Split(schema, ";\n") {
		if strings.TrimSpace(stmt) != "" {
			d.exec(stmt)
		}
	}
	fill(d)
}

// stage03 is the rig for a test that puts a database of 0.3 under the hub.
// Like every other it runs on SQLite, or on PostgreSQL when the tests were
// pointed at one: the layout of 0.3 was made by the same statements on both.
func stage03(t *testing.T, tune func(*hub.Config)) *hubRig {
	t.Helper()
	return hubStage(t, tune)
}

// enrolled03 is a machine as the hub of 0.3 enrolled it: a key of its own and
// a certificate with the identity "h-…" as its name.
func (r *hubRig) enrolled03(id string) *agent.Machine {
	r.t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	must(r.t, e)
	cert, _, _, e := r.hub.Certify(pub, id)
	must(r.t, e)
	block, _ := pem.Decode(cert)
	leaf, e := x509.ParseCertificate(block.Bytes)
	must(r.t, e)
	m := &agent.Machine{Dir: filepath.Join(r.root, "old-"+id), Key: key, Leaf: leaf, State: &agent.LocalState{Schema: agent.StateSchema, Hub: r.base, Relay: r.hub.Cfg.Load().Relay}}
	m.State.Device.ID = id
	m.Hub, e = agent.NewPortal(r.base)
	must(r.t, e)
	must(r.t, os.MkdirAll(m.Dir, 0700))
	for name, data := range map[string][]byte{"ca.crt": r.hub.Root, "issuer.crt": r.hub.Issuer, "identity.crt": cert} {
		must(r.t, os.WriteFile(filepath.Join(m.Dir, name), data, 0600))
	}
	return m
}

// serve03 keeps a machine connected the way whale 0.3 did: one engine on the
// route of its bridge, and none on a route of its own.
func (r *hubRig) serve03(m *agent.Machine, bridge, target string) *tunnel.Engine {
	r.t.Helper()
	secure, e := m.Secure()
	must(r.t, e)
	cfg, e := m.SettingsFor(secure, "device", tunnel.Route{Name: bridge, Target: target}, 4)
	must(r.t, e)
	g := tunnel.NewEngine(cfg)
	g.Log = logs.NewJournal()
	g.Start()
	r.t.Cleanup(func() { g.Stop(false) })
	return g
}

const (
	linkA = "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	linkB = "bbbbbbbbbbbbbbbbbbbbbbbbbb"
	linkC = "cccccccccccccccccccccccccc"
	linkD = "dddddddddddddddddddddddddd"
)

// Numbers are read as text: the two halves of a union have to agree on the
// type of every column in PostgreSQL, which SQLite does not ask.
const newLayout = "SELECT 'd', id, CAST(uid AS TEXT), name, fingerprint, CAST(created AS TEXT), CAST(expires AS TEXT), '', '', '', '', '' FROM wb_devices UNION ALL " +
	"SELECT 's', id, CAST(uid AS TEXT), name, device, proto, mode, CAST(paused AS TEXT), link, host, allow, CAST(created AS TEXT) FROM wb_services ORDER BY 1, 2"

const oldLayout = "SELECT 'b', id, CAST(uid AS TEXT), name, CAST(created AS TEXT), CAST(paused AS TEXT), link FROM wb_bridges UNION ALL " +
	"SELECT 'i', id, bridge, role, label, fingerprint, CAST(created AS TEXT) || '/' || CAST(expires AS TEXT) FROM wb_identities ORDER BY 1, 2"

// TestMigrationKeepsMachinesConnected: a hub of 0.3 with machines in use is
// started as 0.4. The machines notice nothing: same names in their
// certificates, same routes, same addresses, same lists of who gets in.
func TestMigrationKeepsMachinesConnected(t *testing.T) {
	r := stage03(t, nil)
	target := newWebTarget(t)
	desk, laptop, pinned := r.enrolled03("h-desk"), r.enrolled03("h-laptop"), r.enrolled03("h-pinned")
	resting, theirs, stray := r.enrolled03("h-resting"), r.enrolled03("h-theirs"), r.enrolled03("h-stray")
	secret := "wbk_oldkey00_" + strings.Repeat("k", 43)
	var before []string
	r.from03(func(d records) {
		d.exec("INSERT INTO wb_keys VALUES ('oldkey00', 2001, '旧密钥', ?, 'enroll,read', 1750000003, 0, 0, 7)", hub.Digest(secret))
		d.bridge03("b-desk", 2001, "书房", 1750000010, 0, linkA)
		d.identity03(desk, "b-desk", "device", "书房", tunnel.KeyPin(desk.Leaf), 1750000011)
		d.identity03(laptop, "b-desk", "access", "笔记本", tunnel.KeyPin(laptop.Leaf), 1750000012)
		// Before keys were pinned an identity was one certificate.
		d.identity03(pinned, "b-desk", "access", "旧平板", tunnel.Pin(pinned.Leaf), 1750000013)
		d.bridge03("b-resting", 2001, "停着的", 1750000020, 1, linkB)
		d.identity03(resting, "b-resting", "device", "停着的", tunnel.KeyPin(resting.Leaf), 1750000021)
		d.bridge03("b-empty", 2001, "空位", 1750000030, 0, linkC)
		d.bridge03("b-theirs", 2002, "书房", 1750000040, 0, linkD) // the same name, in another account
		d.identity03(theirs, "b-theirs", "device", "书房", tunnel.KeyPin(theirs.Leaf), 1750000041)
		d.identity03(stray, "b-gone", "device", "没有主的", tunnel.KeyPin(stray.Leaf), 1750000050) // its bridge is no more
		d.exec("INSERT INTO wb_totals VALUES ('b-desk', 1000, 2000, 3), ('', 50, 60, 7)")
		d.exec("INSERT INTO wb_audit VALUES (1, 2001, 'bridge.create', 'b-desk', '127.0.0.1')")
		before = d.dump(oldLayout)
	})

	alice, bob := browser(), browser()
	r.signIn(alice, 2001, "alice", "")
	r.signIn(bob, 2002, "bob", "")
	list := r.devicesOf(alice)
	if again := r.devicesOf(secret); asText(again) != asText(list) {
		t.Fatalf("旧的 API 密钥应当照常可用：%s", asText(again))
	}
	byID := map[string]ownedDevice{}
	for _, d := range list {
		byID[d.ID] = d
	}
	vacant := ""
	for id, d := range byID {
		if d.Name == "空位" {
			vacant = id
		}
	}
	for id, name := range map[string]string{"h-desk": "书房", "h-laptop": "笔记本", "h-pinned": "旧平板", "h-resting": "停着的", vacant: "空位"} {
		if d, ok := byID[id]; !ok || d.Name != name || d.Vacant != (name == "空位") {
			t.Fatalf("%s 应当成为设备“%s”：%+v", id, name, d)
		}
	}
	if len(list) != 5 {
		t.Fatalf("alice 应当有 5 台设备：%s", asText(list))
	}
	for _, c := range []struct {
		who                     any
		id, device, link        string
		paused                  bool
		allow                   []string
		up, down, streams, made int64
	}{
		{alice, "b-desk", "h-desk", linkA, false, []string{"h-laptop", "h-pinned"}, 1000, 2000, 3, 1750000010},
		// Nobody was enrolled to reach these privately, and nobody is let in:
		// the list names the device itself and no other.
		{alice, "b-resting", "h-resting", linkB, true, []string{"h-resting"}, 0, 0, 0, 1750000020},
		{alice, "b-empty", vacant, linkC, false, []string{vacant}, 0, 0, 0, 1750000030},
		{bob, "b-theirs", "h-theirs", linkD, false, []string{"h-theirs"}, 0, 0, 0, 1750000040},
	} {
		s, code := r.serviceOf(c.who, c.id)
		if code != 200 || s.Name != "orca" || s.Proto != "ws" || s.Mode != "link" || s.Device.ID != c.device || s.Paused != c.paused || !strings.HasSuffix(s.Address, "/t/"+c.link) ||
			!slices.Equal(s.Allow, c.allow) || s.Traffic.Up != c.up || s.Traffic.Down != c.down || s.Traffic.Streams != c.streams {
			t.Fatalf("%s 迁移后不对：%d %+v", c.id, code, s)
		}
		if r.hub.Services[c.id].Created.Unix() != c.made {
			t.Fatalf("%s 的创建时间没有保留", c.id)
		}
	}
	if got := r.hub.Summarize(r.hub.Cfg.Load()); got.Bytes != 3110 || got.Streams != 10 || got.Services != 4 || got.Devices != 6 {
		t.Fatalf("全站累计没有保留：%+v", got)
	}
	if r.hub.Born.Unix() != 1750000000 {
		t.Fatalf("门户的建立时间变了：%v", r.hub.Born)
	}

	// The computer comes back on its old route with its old certificate, and
	// the address people hold leads to it.
	r.serve03(desk, "b-desk", target.l.Addr().String())
	address := "ws://" + strings.TrimPrefix(r.base, "http://") + "/t/" + linkA
	eventually(t, func() bool { s, _ := r.serviceOf(alice, "b-desk"); return s.State == "ready" })
	c, br, status := r.open(address, "")
	if status != "HTTP/1.1 101 Switching Protocols" {
		t.Fatalf("旧地址的握手应答不对：%q", status)
	}
	expectEcho(t, c, br, "", "early")
	if d, _ := r.deviceOf(alice, "h-desk"); !d.Online {
		t.Fatalf("只在自己那条线路上的 0.3 电脑也应当显示在线：%+v", d)
	}
	// So does whoever reached it privately; nobody else does.
	for _, m := range []*agent.Machine{laptop, pinned} {
		cfg, e := cli.AccessTo(m, "b-desk", "")
		must(t, e)
		if _, e = cli.ProbeRoute(context.Background(), cfg); e != nil {
			t.Fatalf("原来的接入端 %s 应当仍能访问：%v", m.State.Device.ID, e)
		}
	}
	for _, m := range []*agent.Machine{resting, theirs, stray} {
		cfg, e := cli.AccessTo(m, "b-desk", "")
		must(t, e)
		if _, e = cli.ProbeRoute(context.Background(), cfg); e == nil {
			t.Fatalf("%s 原来进不来，现在也不应进得来", m.State.Device.ID)
		}
	}
	if r.admitted(stray, "b-gone", true) || r.admitted(laptop, "b-desk", true) {
		t.Fatal("没有主的登记和接入端都不应能提供服务")
	}
	if code := r.status("/t/" + linkB); code != 403 {
		t.Fatalf("迁移前暂停的地址应为 403，得到 %d", code)
	}
	if code := r.status("/t/" + linkC); code != 503 {
		t.Fatalf("没有电脑的地址应为 503，得到 %d", code)
	}
	c.Close()

	// Started again, it is not done again: what was changed since is kept, and
	// the old tables are as they were.
	if code := r.do(alice, "PATCH", "/api/v1/devices/h-desk", map[string]any{"name": "改过的"}, nil); code != 200 {
		t.Fatalf("改名返回 %d", code)
	}
	if code := r.do(alice, "PATCH", "/api/v1/services/b-resting", map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复返回 %d", code)
	}
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+vacant, nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	var first []string
	r.restart(func(*tunnel.Config) {
		d := r.records()
		defer d.db.Close()
		first = d.dump(newLayout)
		if v := d.dump("SELECT v FROM wb_meta WHERE k = 'schema'"); !slices.Equal(v, []string{"2"}) {
			t.Fatalf("迁移后的格式版本不对：%v", v)
		}
	})
	r.relay.Close()
	d := r.records()
	if second := d.dump(newLayout); !slices.Equal(first, second) {
		t.Fatalf("再次启动改动了记录：\n%v\n%v", first, second)
	}
	if after := d.dump(oldLayout); !slices.Equal(before, after) {
		t.Fatalf("旧表应当原样留着：\n%v\n%v", before, after)
	}
	d.db.Close()
	r.relay = launch(t, filepath.Join(r.root, "kit", "relay", "bridge.yaml"))
	r.hub = hub.Of(r.relay)
	if got, _ := r.deviceOf(alice, "h-desk"); got.Name != "改过的" {
		t.Fatalf("再次启动后改过的名字丢了：%+v", got)
	}
	if code := r.status("/t/" + linkC); code != 404 {
		t.Fatalf("迁移后删掉的服务不应在再次启动时回来，得到 %d", code)
	}
}

// TestMigrationIsOneChange: an upgrade that fails halfway leaves the database
// as 0.3 had it, says so, and goes through once what stood in the way is gone.
func TestMigrationIsOneChange(t *testing.T) {
	r := stage03(t, nil)
	one, two := r.enrolled03("h-one"), r.enrolled03("h-two")
	r.relay.Close()
	var before []string
	r.rewind(func(d records) {
		d.bridge03("b-one", 2001, "一", 1750000010, 0, linkA)
		d.identity03(one, "b-one", "device", "一", tunnel.KeyPin(one.Leaf), 1750000011)
		d.bridge03("b-two", 2001, "二", 1750000020, 0, linkB)
		d.identity03(two, "b-two", "device", "二", tunnel.KeyPin(two.Leaf), 1750000021)
		before = d.dump(oldLayout)
		// The first bridge goes through and the second does not.
		for _, stmt := range strings.Split(hub.Schema, ";\n") {
			if strings.Contains(stmt, "EXISTS wb_services (") {
				d.exec(stmt)
			}
		}
		// Both become services of one protocol, and here no two may be.
		d.exec("CREATE UNIQUE INDEX halfway ON wb_services (proto)")
	})
	path := filepath.Join(r.root, "kit", "relay", "bridge.yaml")
	for range 2 {
		s, e := tunnel.Serve(loadTest(t, path), false)
		if e == nil {
			s.Close()
			t.Fatal("没有迁移成的库不应启动")
		}
		if !strings.Contains(e.Error(), "原来的数据没有改动") {
			t.Fatalf("应当说明原来的数据没有改动：%v", e)
		}
		d := r.records()
		if v := d.dump("SELECT v FROM wb_meta WHERE k = 'schema'"); !slices.Equal(v, []string{"1"}) {
			t.Fatalf("失败之后仍应是旧格式：%v", v)
		}
		if half := d.dump(newLayout); len(half) != 0 {
			t.Fatalf("失败之后不应留下一半：%v", half)
		}
		if after := d.dump(oldLayout); !slices.Equal(before, after) {
			t.Fatalf("失败之后旧表变了：%v", after)
		}
		d.db.Close()
	}
	d := r.records()
	d.exec("DROP INDEX halfway")
	d.db.Close()
	r.relay = launch(t, path)
	r.hub = hub.Of(r.relay)
	if len(r.hub.Devices) != 2 || len(r.hub.Services) != 2 || !r.admitted(one, "b-one", true) || !r.admitted(two, "b-two", true) {
		t.Fatalf("障碍排除后应当完整迁移：%d 台设备，%d 个服务", len(r.hub.Devices), len(r.hub.Services))
	}
}

// TestMigrationNames: a device's name is unique in its account, short and
// free of slashes, none of which 0.3 asked of every name. A computer keeps
// its own; what gives way is the label of a machine that only connected.
func TestMigrationNames(t *testing.T) {
	r := stage03(t, nil)
	long := strings.Repeat("长", 48)
	a, b, c, d1, e1 := r.enrolled03("h-a"), r.enrolled03("h-b"), r.enrolled03("h-c"), r.enrolled03("h-d"), r.enrolled03("h-e")
	r.from03(func(d records) {
		d.bridge03("b-one", 2001, "mini", 1750000010, 0, linkA)
		d.identity03(a, "b-one", "device", "mini", tunnel.KeyPin(a.Leaf), 1750000010)
		d.identity03(b, "b-one", "access", "laptop", tunnel.KeyPin(b.Leaf), 1750000011)
		d.identity03(c, "b-one", "access", long, tunnel.KeyPin(c.Leaf), 1750000012)
		// Made later, and called what somebody labelled a visitor before.
		d.bridge03("b-two", 2001, "laptop", 1750000020, 0, linkB)
		d.identity03(d1, "b-two", "device", "laptop", tunnel.KeyPin(d1.Leaf), 1750000020)
		d.bridge03("b-three", 2001, long, 1750000030, 0, linkC)
		d.bridge03("b-four", 2001, "work/mac", 1750000040, 0, linkD)
		d.identity03(e1, "b-four", "device", "work/mac", tunnel.KeyPin(e1.Leaf), 1750000040)
	})
	names := map[string]bool{}
	for _, d := range r.hub.Devices {
		if clean, ok := hub.DeviceName(d.Name); !ok || clean != d.Name {
			t.Errorf("迁移得出的名字 %q 不是设备能用的名字", d.Name)
		}
		if names[d.Name] {
			t.Errorf("名字 %q 重复", d.Name)
		}
		names[d.Name] = true
	}
	for route, want := range map[string]string{"b-one": "mini", "b-two": "laptop", "b-three": long, "b-four": "work-mac"} {
		if got := r.hub.Devices[r.hub.Services[route].Device].Name; got != want {
			t.Errorf("%s 的电脑应当叫 %q，得到 %q", route, want, got)
		}
	}
	if got := r.hub.Devices["h-b"].Name; got != "laptop-2" {
		t.Errorf("让出名字的应当是接入端：%q", got)
	}
}

// A database of a layout this program does not know is left alone.
func TestMigrationLeavesLaterLayouts(t *testing.T) {
	r := stage03(t, nil)
	r.relay.Close()
	d := r.records()
	d.exec("UPDATE wb_meta SET v = '3' WHERE k = 'schema'")
	d.db.Close()
	s, e := tunnel.Serve(loadTest(t, filepath.Join(r.root, "kit", "relay", "bridge.yaml")), false)
	if e == nil {
		s.Close()
	}
	if e == nil || !strings.Contains(e.Error(), "更新的版本") {
		t.Fatalf("更新的格式应当拒绝启动并说明：%v", e)
	}
	d = r.records()
	defer d.db.Close()
	if v := d.dump("SELECT v FROM wb_meta WHERE k = 'schema'"); !slices.Equal(v, []string{"3"}) {
		t.Fatalf("不认识的格式不应被改动：%v", v)
	}
	r.relay = nil
}

// TestMigrationLetsNobodyElseIn: in 0.3 a machine enrolled to reach one
// bridge reached that one, and a bridge with no such machine was reached by
// none. An empty list would mean every device of the account, those former
// visitors included, so the migration does not write one.
func TestMigrationLetsNobodyElseIn(t *testing.T) {
	r := stage03(t, nil)
	one, two, visitor := r.enrolled03("h-one"), r.enrolled03("h-two"), r.enrolled03("h-visitor")
	r.from03(func(d records) {
		d.bridge03("b-one", 2001, "一", 1750000010, 0, linkA)
		d.identity03(one, "b-one", "device", "一", tunnel.KeyPin(one.Leaf), 1750000011)
		d.identity03(visitor, "b-one", "access", "访客", tunnel.KeyPin(visitor.Leaf), 1750000012)
		d.bridge03("b-two", 2001, "二", 1750000020, 0, linkB)
		d.identity03(two, "b-two", "device", "二", tunnel.KeyPin(two.Leaf), 1750000021)
	})
	if !r.admitted(visitor, "b-one", false) || r.admitted(two, "b-one", false) {
		t.Fatal("有名单的那一个应当照旧")
	}
	for _, m := range []*agent.Machine{visitor, one} {
		if r.admitted(m, "b-two", false) {
			t.Errorf("%s 在 0.3 里到不了 b-two，迁移之后可以了", m.State.Device.ID)
		}
	}
}

// TestUpgradeAfterGoingBack: migrate.go of the hub says how to go back to 0.3, by
// setting the schema entry to 1. The next upgrade starts from the old tables
// again and is not stopped by what the first one wrote.
func TestUpgradeAfterGoingBack(t *testing.T) {
	r := stage03(t, nil)
	desk := r.enrolled03("h-desk")
	r.from03(func(d records) {
		d.bridge03("b-desk", 2001, "书房", 1750000010, 0, linkA)
		d.identity03(desk, "b-desk", "device", "书房", tunnel.KeyPin(desk.Leaf), 1750000011)
	})
	r.relay.Close()
	r.relay = nil
	d := r.records()
	d.exec("UPDATE wb_meta SET v = '1' WHERE k = 'schema'")
	d.exec("UPDATE wb_bridges SET name = '回退期间改的名字'")
	d.db.Close()
	s, e := tunnel.Serve(loadTest(t, filepath.Join(r.root, "kit", "relay", "bridge.yaml")), false)
	if e != nil {
		t.Fatalf("退回 0.3 之后再升级，门户起不来：%v", e)
	}
	r.relay, r.hub = s, hub.Of(s)
	if s := r.hub.Services["b-desk"]; s == nil || !strings.HasPrefix(r.hub.Devices[s.Device].Name, "回退期间") {
		t.Fatalf("再次升级应当以 0.3 期间的记录为准：%+v", s)
	}
}
