package integration

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
)

// slowWire is a network between the hub and PostgreSQL that can fall silent, or
// be slow. The connections through it stay open either way.
type slowWire struct {
	mute atomic.Bool
	lag  atomic.Int64 // a time.Duration, each way
}

// between puts such a network in front of the database of a dsn, and returns
// the dsn that leads through it.
func (w *slowWire) between(t *testing.T, dsn string) string {
	t.Helper()
	u, e := url.Parse(dsn)
	must(t, e)
	far, l := u.Host, listener(t)
	t.Cleanup(func() { w.mute.Store(false); l.Close() })
	pass := func(to, from net.Conn) {
		defer to.Close()
		buf := make([]byte, 64<<10)
		for {
			n, e := from.Read(buf)
			if e != nil {
				return
			}
			for w.mute.Load() {
				time.Sleep(20 * time.Millisecond)
			}
			time.Sleep(time.Duration(w.lag.Load()))
			if _, e = to.Write(buf[:n]); e != nil {
				return
			}
		}
	}
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			b, e := net.Dial("tcp", far)
			if e != nil {
				c.Close()
				continue
			}
			go pass(b, c)
			go pass(c, b)
		}
	}()
	u.Host = l.Addr().String()
	return u.String()
}

// locked holds a lock on the database that nobody else can write past, from a
// connection of its own, until what it returns is called.
func (r *hubRig) locked() func() {
	r.t.Helper()
	driver, dsn, begin := "sqlite", r.file(), "PRAGMA busy_timeout=3000; BEGIN IMMEDIATE"
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		driver, dsn = "postgres", hub.SettingsOf(r.relay.Engine().Settings).DSN
		begin = "BEGIN; LOCK TABLE wb_totals, wb_usage, wb_devices, wb_facts, wb_events, wb_traffic_hours, wb_traffic_days IN SHARE MODE"
	}
	db, e := sql.Open(driver, dsn)
	must(r.t, e)
	c, e := db.Conn(context.Background())
	must(r.t, e)
	_, e = c.ExecContext(context.Background(), begin)
	must(r.t, e)
	return func() {
		_, e := c.ExecContext(context.Background(), "ROLLBACK")
		must(r.t, e)
		c.Close()
		db.Close()
	}
}

// crowded is where the computers of a crowd come from.
const crowded = "198.51.100.7"

// crowd signs some computers in, and has each say something new of itself, so
// that there is a row to write down for every one of them.
func (r *hubRig) crowd(key string, n int) (ids []string) {
	r.t.Helper()
	for i := range n {
		m, e := r.device(key, fmt.Sprintf("crowd-%d", i), false)
		must(r.t, e)
		ids = append(ids, m.State.Device.ID)
		r.hub.Came(m.State.Device.ID, crowded+":4000", false)
	}
	return ids
}

// linkedRows is how many of them the database knows to have come to the relay.
func (r *hubRig) linkedRows() (n int) {
	r.t.Helper()
	must(r.t, r.hub.Store.Row([]any{&n}, "SELECT COUNT(*) FROM wb_facts WHERE linked_from = ?", crowded))
	return n
}

// TestNoLimitWaitsForTheDatabase: while the database lets everybody wait, an
// account that has used up its month is cut off all the same, a round of
// accounting ends after one statement and not after one for every device, and
// what it could not write is written later.
func TestNoLimitWaitsForTheDatabase(t *testing.T) {
	const quota, devices = 1 << 20, 6
	r := hubStage(t, func(c *hub.Config) { c.Limits.Quota, c.Limits.Devices = quota, devices+2 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	laptop, e := r.device(key, "laptop", false)
	must(t, e)
	r.run(home)
	id := r.ready(home, "echo").ID
	local, e := r.reach(laptop, "home/echo")
	must(t, e)
	c, br := held(t, local)
	r.used(2001, quota-10)
	r.crowd(key, devices)
	release := r.locked()
	g := r.relay.Engine()
	g.Adopt(id, false).Up.Add(10)
	from, ended := time.Now(), make(chan time.Duration, 1)
	go func() { r.hub.Settle(g, false); ended <- time.Since(from) }()
	expectClosed(t, c, br)
	if took := time.Since(from); took > 1500*time.Millisecond {
		t.Errorf("额度用完之后应当立刻断开，不等数据库：等了 %v", took)
	}
	if took := <-ended; took > 7*time.Second {
		t.Errorf("数据库不让写的时候，一轮统计只该等一次：用了 %v", took)
	}
	release()
	if n := r.linkedRows(); n > 0 {
		t.Fatalf("锁着的数据库里不应写进东西：%d 行", n)
	}
	r.hub.Settle(g, false)
	if sum, used := r.written("wb_traffic_hours", 2001); used < quota || sum == 0 {
		t.Fatalf("数据库恢复之后应当补上用量和流量：%d、%d", used, sum)
	}
	if n := r.linkedRows(); n < devices {
		t.Fatalf("数据库恢复之后应当补上每台设备的情况：只有 %d 行", n)
	}
}

// TestLocksAreStillWaitedFor: a statement that ran out of time takes its
// connection to the SQLite file with it. The next one waits for a short lock
// like the first did.
func TestLocksAreStillWaitedFor(t *testing.T) {
	if os.Getenv("WHALEBRIDGE_TEST_POSTGRES") != "" {
		t.Skip("PostgreSQL 自己排队，不靠连接上的设置")
	}
	r := hubStage(t, nil)
	release := r.locked()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, e := r.hub.Store.DB.ExecContext(ctx, "UPDATE wb_meta SET v = v"); e == nil {
		t.Fatal("锁着的时候不应写得进去")
	}
	written := make(chan error, 1)
	go func() { written <- r.hub.Store.Exec("UPDATE wb_meta SET v = v") }()
	time.Sleep(300 * time.Millisecond)
	release()
	if e := <-written; e != nil {
		t.Fatalf("锁很快就放开了，应当等得到：%v", e)
	}
}

// TestSilentDatabaseIsGivenUp: a PostgreSQL behind a network that swallows
// everything costs a statement its time and no more. The driver by itself
// would wait for an answer for ever, and with it the round, a reload, and
// the end of the program.
func TestSilentDatabaseIsGivenUp(t *testing.T) {
	dsn := os.Getenv("WHALEBRIDGE_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("要一台 PostgreSQL：SQLite 是本机的文件，没有网络")
	}
	const devices = 6
	var w slowWire
	r := hubStage(t, func(c *hub.Config) { c.Database, c.Limits.Devices = w.between(t, dsn), devices })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	ids := r.crowd(r.newKey(alice, "enroll"), devices)
	within := func(what string, limit time.Duration, f func()) {
		t.Helper()
		from, ended := time.Now(), make(chan struct{})
		go func() { f(); close(ended) }()
		select {
		case <-ended:
			t.Logf("%s 用了 %v", what, time.Since(from))
		case <-time.After(limit):
			w.mute.Store(false)
			t.Fatalf("数据库没有回音的时候，%s 应当在 %v 之内结束", what, limit)
		}
	}
	w.mute.Store(true)
	within("一轮统计", 10*time.Second, func() { r.hub.Settle(r.relay.Engine(), false) })
	w.mute.Store(false)
	eventually(t, func() bool { r.hub.Settle(r.relay.Engine(), false); return r.linkedRows() == devices })
	w.mute.Store(true)
	r.hub.Came(ids[0], "198.51.100.8:4000", false) // something to write down on the way out
	within("停止", 30*time.Second, r.relay.Close)
	r.relay = nil
}

// TestManyServicesAreWrittenDown: with more services than go into one change,
// each hour, each day and how far each report was counted is written down
// once; also over a network that takes its time for every statement, where a
// change of too many statements would never be finished.
func TestManyServicesAreWrittenDown(t *testing.T) {
	const services = 160
	var w slowWire
	r := hubStage(t, func(c *hub.Config) {
		if c.Database != "" {
			c.Database = w.between(t, c.Database)
		}
	})
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := func(i int) string { return fmt.Sprintf("s-many%08d", i) }
	for i := range services {
		must(t, r.hub.Store.Exec("INSERT INTO wb_services (id, uid, device, name, proto, mode, created) VALUES (?, 2001, ?, ?, 'tcp', 'private', 1)", id(i), home.State.Device.ID, fmt.Sprintf("many-%d", i)))
	}
	r.restart(nil)
	g := r.relay.Engine()
	carry := func(n int64) {
		report := &hubapi.DirectReport{Boot: "boot-0123456789ab"}
		for i := range services {
			g.Adopt(id(i), false).Up.Add(100)
			report.Services = append(report.Services, hubapi.DirectBytes{ID: id(i), Up: n, Down: 1})
		}
		_, e := home.Report(context.Background(), hubapi.StatusReport{Direct: report})
		must(t, e)
	}
	expect := func(when string, relayed, direct int64) {
		t.Helper()
		for _, table := range []string{"wb_traffic_hours", "wb_traffic_days"} {
			var rows, up, least int64
			must(t, r.hub.Store.Row([]any{&rows, &up, &least}, "SELECT COUNT(*), CAST(SUM(up) AS BIGINT), MIN(direct_up) FROM "+table+" WHERE uid = 2001"))
			if rows != services || up != relayed*services || least != direct {
				t.Fatalf("%s：%s 应当有 %d 行，每行 %d 和直连 %d，得到 %d 行、一共 %d、直连最少 %d", when, table, services, relayed, direct, rows, up, least)
			}
		}
		var marks, least int64
		must(t, r.hub.Store.Row([]any{&marks, &least}, "SELECT COUNT(*), MIN(up) FROM wb_direct"))
		if marks != services || least != direct {
			t.Fatalf("%s：应当记下 %d 个服务数到了 %d，得到 %d 个、最少 %d", when, services, direct, marks, least)
		}
	}
	carry(7)
	w.lag.Store(int64(10 * time.Millisecond))
	r.hub.Settle(g, false)
	w.lag.Store(0)
	expect("第一轮", 100, 7)
	carry(9)
	r.hub.Settle(g, false)
	expect("第二轮", 200, 9)
}

// TestStoppingWritesDownWhatCameLast: the relay counts for the last time
// before the web server has finished. What a request brings until then is
// written down as well.
func TestStoppingWritesDownWhatCameLast(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	// A request that has only begun keeps the web server from closing.
	c, e := net.Dial("tcp", r.base[len("http://"):])
	must(t, e)
	defer c.Close()
	_, e = c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n"))
	must(t, e)
	time.Sleep(100 * time.Millisecond)
	ended := make(chan struct{})
	go func() { r.relay.Close(); close(ended) }()
	eventually(t, func() bool { return r.relay.Engine() == nil })
	time.Sleep(500 * time.Millisecond)
	select {
	case <-ended:
		t.Fatal("网页服务应当还在等那个没发完的请求")
	default:
	}
	r.hub.Came(home.State.Device.ID, crowded+":4000", false)
	<-ended
	r.relay = launch(t, filepath.Join(r.root, "kit", "relay", "bridge.yaml"))
	r.hub = hub.Of(r.relay)
	if n := r.linkedRows(); n != 1 {
		t.Fatalf("停止时最后来的情况没有写下：%d 行", n)
	}
}
