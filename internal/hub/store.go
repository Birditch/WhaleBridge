package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// hubStore keeps the hub's records in PostgreSQL or in a SQLite file. Every
// statement is written once, in the subset both understand.
type hubStore struct {
	DB       *sql.DB
	pg       bool
	patience atomic.Int64 // how long an answer of PostgreSQL is waited for
}

// hubSchemaVersion is the layout of the tables below. A database of an older
// layout is brought up to it when the hub starts, see migrate.go; one of a
// newer layout is refused.
//
// The tables of plans, packs and orders (wb_accounts, wb_packs, wb_orders) and
// those that help to trace a problem (wb_traffic_hours, wb_traffic_days,
// wb_direct, wb_facts, wb_events, wb_logins) came after layout 2 and did not
// change its number: they stand beside the older tables, so a program from
// before them starts on the same database and simply does not look at them.
// The same goes for the one column that was added to an older table, see
// widen: every statement names its columns, and this one may be left out.
const hubSchemaVersion = "2"

const Schema = `
CREATE TABLE IF NOT EXISTS wb_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_users (id BIGINT PRIMARY KEY, login TEXT NOT NULL, name TEXT NOT NULL, avatar TEXT NOT NULL,
 created BIGINT NOT NULL, seen BIGINT NOT NULL, disabled BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_sessions (hash TEXT PRIMARY KEY, uid BIGINT NOT NULL, created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_keys (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, hash TEXT NOT NULL, scopes TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0, used_count BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_devices (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, name TEXT NOT NULL, fingerprint TEXT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, seen BIGINT NOT NULL DEFAULT 0, platform TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '',
 UNIQUE (uid, name));
CREATE TABLE IF NOT EXISTS wb_services (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, device TEXT NOT NULL, name TEXT NOT NULL, proto TEXT NOT NULL,
 mode TEXT NOT NULL, paused BIGINT NOT NULL DEFAULT 0, link TEXT NOT NULL DEFAULT '', host TEXT NOT NULL DEFAULT '', allow TEXT NOT NULL DEFAULT '',
 created BIGINT NOT NULL, UNIQUE (device, name));
CREATE TABLE IF NOT EXISTS wb_totals (route TEXT PRIMARY KEY, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_usage (uid BIGINT NOT NULL, period TEXT NOT NULL, bytes BIGINT NOT NULL, PRIMARY KEY (uid, period));
CREATE TABLE IF NOT EXISTS wb_audit (at BIGINT NOT NULL, uid BIGINT NOT NULL, action TEXT NOT NULL, subject TEXT NOT NULL, origin TEXT NOT NULL,
 name TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS wb_accounts (uid BIGINT PRIMARY KEY, plan TEXT NOT NULL DEFAULT '', plan_until BIGINT NOT NULL DEFAULT 0,
 own TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS wb_packs (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, bytes BIGINT NOT NULL, used BIGINT NOT NULL DEFAULT 0,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, source TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS wb_device_packs (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, count BIGINT NOT NULL,
 created BIGINT NOT NULL, expires BIGINT NOT NULL, source TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS wb_orders (id TEXT PRIMARY KEY, uid BIGINT NOT NULL, kind TEXT NOT NULL, product TEXT NOT NULL, title TEXT NOT NULL,
 months BIGINT NOT NULL, bytes BIGINT NOT NULL DEFAULT 0, days BIGINT NOT NULL DEFAULT 0, amount BIGINT NOT NULL, channel TEXT NOT NULL,
 status TEXT NOT NULL, trade TEXT NOT NULL DEFAULT '', created BIGINT NOT NULL, paid BIGINT NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS wb_traffic_hours (service TEXT NOT NULL, at BIGINT NOT NULL, uid BIGINT NOT NULL, device TEXT NOT NULL,
 device_name TEXT NOT NULL, service_name TEXT NOT NULL, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL,
 direct_up BIGINT NOT NULL, direct_down BIGINT NOT NULL, PRIMARY KEY (service, at));
CREATE TABLE IF NOT EXISTS wb_traffic_days (service TEXT NOT NULL, at BIGINT NOT NULL, uid BIGINT NOT NULL, device TEXT NOT NULL,
 device_name TEXT NOT NULL, service_name TEXT NOT NULL, up BIGINT NOT NULL, down BIGINT NOT NULL, streams BIGINT NOT NULL,
 direct_up BIGINT NOT NULL, direct_down BIGINT NOT NULL, PRIMARY KEY (service, at));
CREATE TABLE IF NOT EXISTS wb_direct (service TEXT NOT NULL, boot TEXT NOT NULL, up BIGINT NOT NULL, down BIGINT NOT NULL, since BIGINT NOT NULL,
 PRIMARY KEY (service, boot));
CREATE TABLE IF NOT EXISTS wb_facts (device TEXT PRIMARY KEY, uid BIGINT NOT NULL, first TEXT NOT NULL, first_at BIGINT NOT NULL,
 latest TEXT NOT NULL, latest_at BIGINT NOT NULL, enrolled_at BIGINT NOT NULL, enrolled_from TEXT NOT NULL,
 called_at BIGINT NOT NULL, called_from TEXT NOT NULL,
 linked_at BIGINT NOT NULL, linked_from TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_events (id TEXT PRIMARY KEY, at BIGINT NOT NULL, uid BIGINT NOT NULL, device TEXT NOT NULL, name TEXT NOT NULL,
 kind TEXT NOT NULL, code TEXT NOT NULL, detail TEXT NOT NULL, args TEXT NOT NULL, origin TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS wb_logins (uid BIGINT PRIMARY KEY, first_at BIGINT NOT NULL, first_from TEXT NOT NULL, first_agent TEXT NOT NULL,
 latest_at BIGINT NOT NULL, latest_from TEXT NOT NULL, latest_agent TEXT NOT NULL, count BIGINT NOT NULL,
 joined BIGINT NOT NULL, email TEXT NOT NULL, page TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS wb_events_at ON wb_events (at);
CREATE INDEX IF NOT EXISTS wb_events_device ON wb_events (device, at);
CREATE INDEX IF NOT EXISTS wb_events_uid ON wb_events (uid, at);
CREATE INDEX IF NOT EXISTS wb_audit_at ON wb_audit (at);
CREATE INDEX IF NOT EXISTS wb_traffic_hours_at ON wb_traffic_hours (at);
CREATE INDEX IF NOT EXISTS wb_traffic_hours_uid ON wb_traffic_hours (uid, at);
CREATE INDEX IF NOT EXISTS wb_traffic_days_at ON wb_traffic_days (at);
CREATE INDEX IF NOT EXISTS wb_traffic_days_uid ON wb_traffic_days (uid, at);
CREATE INDEX IF NOT EXISTS wb_packs_uid ON wb_packs (uid);
CREATE INDEX IF NOT EXISTS wb_device_packs_uid ON wb_device_packs (uid);
CREATE INDEX IF NOT EXISTS wb_orders_uid ON wb_orders (uid, created);
CREATE INDEX IF NOT EXISTS wb_sessions_uid ON wb_sessions (uid);
CREATE INDEX IF NOT EXISTS wb_keys_uid ON wb_keys (uid);
CREATE INDEX IF NOT EXISTS wb_devices_uid ON wb_devices (uid);
CREATE INDEX IF NOT EXISTS wb_services_device ON wb_services (device);
`

var errHubStore = errors.New("门户数据库不可用，请检查数据库地址、口令、权限和磁盘空间")

func OpenStore(dsn, dir string) (*hubStore, error) {
	s := &hubStore{pg: dsn != ""}
	s.patience.Store(int64(answerTime))
	var e error
	if s.pg {
		if s.DB, e = openPostgres(dsn, &s.patience); e != nil {
			return nil, errHubStore
		}
		s.DB.SetMaxOpenConns(8)
		s.DB.SetMaxIdleConns(2)
		s.DB.SetConnMaxIdleTime(5 * time.Minute)
	} else {
		file := filepath.Join(dir, "hub.db")
		if os.MkdirAll(dir, 0700) != nil {
			return nil, errHubStore
		}
		f, e := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil || f.Close() != nil {
			return nil, errHubStore
		}
		// Part of the address and not a statement of its own: a statement that
		// ran out of time takes its connection with it, and the one opened in
		// its place would not wait for a lock at all.
		address := file + "?_pragma=busy_timeout(3000)"
		if testing.Testing() {
			// The database of a test does not have to last through a power
			// cut, and a test must not wait for the disk: see
			// platform.Lasting. Outside a test every change is flushed.
			address += "&_pragma=synchronous(OFF)"
		}
		if s.DB, e = sql.Open("sqlite", address); e != nil {
			return nil, errHubStore
		}
		s.DB.SetMaxOpenConns(1)
	}
	// A database that is still starting is given a little time.
	for attempt := 0; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		e = s.DB.PingContext(ctx)
		cancel()
		if e == nil {
			break
		}
		if attempt == 4 {
			s.DB.Close()
			return nil, errHubStore
		}
		time.Sleep(2 * time.Second)
	}
	for _, stmt := range strings.Split(Schema, ";\n") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if e = s.Exec(stmt); e != nil {
			s.DB.Close()
			return nil, errHubStore
		}
	}
	// A database nobody has opened before is of this layout. One that says it
	// is of an older layout is brought up to this one, once, in one step.
	version, e := s.meta("schema", hubSchemaVersion)
	if e == nil && version == "1" {
		if e = s.migrate1(); e == nil {
			version = hubSchemaVersion
		} else {
			s.DB.Close()
			return nil, fmt.Errorf("门户数据库没能从旧版本的格式升级，原来的数据没有改动：%w", e)
		}
	}
	if e != nil {
		s.DB.Close()
		return nil, errHubStore
	}
	if version != hubSchemaVersion {
		s.DB.Close()
		return nil, errors.New("门户数据库来自更新的版本，请使用对应版本的程序")
	}
	if e = s.widen(); e != nil {
		s.DB.Close()
		return nil, e
	}
	return s, nil
}

// widen gives the audit records of an older hub the column that names what each
// is about. It looks first whether that is there: PostgreSQL would wait for
// everybody who reads the table, a backup for one, even with nothing to add.
// Where it does have to wait, whoever starts the hub is told for what.
func (s *hubStore) widen() error {
	have := "SELECT COUNT(*) FROM pragma_table_info('wb_audit') WHERE name = 'name'"
	if s.pg {
		have = "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'wb_audit' AND column_name = 'name'"
	}
	var n int
	if s.Row([]any{&n}, have) != nil {
		return errHubStore
	}
	if n == 0 && s.Exec("ALTER TABLE wb_audit ADD COLUMN name TEXT NOT NULL DEFAULT ''") != nil {
		return errors.New("门户数据库没能升级：操作记录表 wb_audit 要加一列，5 秒之内没有等到。多半是有备份（pg_dump）或别的程序正在读这张表，请等它结束再启动一次；如果没有，请检查数据库账号能不能改表。原来的数据没有改动")
	}
	return nil
}

// q turns the ? placeholders into the numbered ones PostgreSQL wants.
func (s *hubStore) q(query string) string {
	if !s.pg {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Every statement handed to the store is written out in this program, joined
// at most with a constant list of columns or a formatted number. What comes
// from outside travels in args.
func (s *hubStore) Exec(query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	_, e := s.DB.ExecContext(ctx, s.q(query), args...)
	return e
}

// tx runs several statements as one change.
func (s *hubStore) tx(f func(run func(query string, args ...any) error) error) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	return s.txWithin(ctx, f)
}

func (s *hubStore) txWithin(ctx context.Context, f func(run func(query string, args ...any) error) error) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	if e = f(func(query string, args ...any) error {
		_, e := tx.ExecContext(ctx, s.q(query), args...)
		return e
	}); e != nil {
		_ = tx.Rollback() // the statement's own failure is the one to report
		return e
	}
	return tx.Commit()
}

func (s *hubStore) Row(dest []any, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	return s.DB.QueryRowContext(ctx, s.q(query), args...).Scan(dest...)
}

func (s *hubStore) rows(scan func(*sql.Rows) error, query string, args ...any) error {
	ctx, cancel := hubDeadline()
	defer cancel()
	rows, e := s.DB.QueryContext(ctx, s.q(query), args...)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		if e = scan(rows); e != nil {
			return e
		}
	}
	return rows.Err()
}

// meta returns a stored setting, storing the given value first when there is
// none yet.
func (s *hubStore) meta(key, initial string) (string, error) {
	if e := s.Exec("INSERT INTO wb_meta (k, v) VALUES (?, ?) ON CONFLICT (k) DO NOTHING", key, initial); e != nil {
		return "", e
	}
	var v string
	e := s.Row([]any{&v}, "SELECT v FROM wb_meta WHERE k = ?", key)
	return v, e
}
