package hub

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
)

// A database that is down says so at once. One that has gone silent, behind a
// network that swallows what is sent or behind somebody's lock, costs every
// statement its whole time. What is in this file keeps that from adding up.

const (
	// statementTime is what a statement, or a change of several, may take.
	statementTime = 5 * time.Second
	// answerTime is how long PostgreSQL may say nothing while it is waited
	// for. It is more than statementTime: a server that is there answers a
	// statement whose time is up, once it has been told to give it up.
	answerTime = statementTime + 2*time.Second
	// roundTime is about how long one round of writing down lasts at most:
	// a reload and the end of the program wait for it.
	roundTime = 8 * time.Second
	// silentAfter is how long a statement has to have taken for its failure
	// to mean that the next one would fare no better.
	silentAfter = 2 * time.Second
)

func hubDeadline() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), statementTime)
}

// openPostgres is sql.Open with connections that notice silence. The driver
// ends a statement whose time is up by asking the server to, and goes on
// reading until it answers: with nobody there, for ever.
func openPostgres(dsn string, patience *atomic.Int64) (*sql.DB, error) {
	c, e := pq.NewConnector(dsn)
	if e != nil {
		return nil, e
	}
	c.Dialer(patientDialer{patience})
	return sql.OpenDB(c), nil
}

type patientDialer struct{ patience *atomic.Int64 }

func (d patientDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, e := (&net.Dialer{}).DialContext(ctx, network, address)
	if e != nil {
		return nil, e
	}
	return &patientConn{Conn: c, patience: d.patience}, nil
}

func (d patientDialer) Dial(network, address string) (net.Conn, error) {
	return d.DialContext(context.Background(), network, address)
}

func (d patientDialer) DialTimeout(network, address string, limit time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return d.DialContext(ctx, network, address)
}

// patientConn gives up on an answer that does not come. The driver reads only
// while it waits for one, so a connection nobody uses may be quiet for long.
type patientConn struct {
	net.Conn
	patience *atomic.Int64 // a time.Duration
	bound    bool          // the driver has set a time itself, for connect_timeout
}

func (c *patientConn) SetDeadline(t time.Time) error {
	c.bound = !t.IsZero()
	return c.Conn.SetDeadline(t)
}

func (c *patientConn) limit() time.Time { return time.Now().Add(time.Duration(c.patience.Load())) }

func (c *patientConn) Read(b []byte) (int, error) {
	if !c.bound {
		if e := c.SetReadDeadline(c.limit()); e != nil {
			return 0, e
		}
	}
	return c.Conn.Read(b)
}

func (c *patientConn) Write(b []byte) (int, error) {
	if !c.bound {
		if e := c.SetWriteDeadline(c.limit()); e != nil {
			return 0, e
		}
	}
	return c.Conn.Write(b)
}

// round is a run of writing down that nobody waits for. All of it is owed
// until it is written, so what one round leaves out is made up for by the
// next. Once a statement has failed for want of an answer, or the round has
// lasted long enough, nothing more is tried in it.
type round struct {
	store *hubStore
	began time.Time
	over  bool
}

var errRoundOver = errors.New("the database has kept this round waiting for too long")

func (s *hubStore) round() *round { return &round{store: s, began: time.Now()} }

// spent reports whether nothing more is tried in this round.
func (r *round) spent() bool {
	r.over = r.over || time.Since(r.began) >= roundTime
	return r.over
}

func (r *round) try(f func() error) error {
	from := time.Now()
	if r.over = r.over || from.Sub(r.began) >= roundTime; r.over {
		return errRoundOver
	}
	e := f()
	r.over = e != nil && time.Since(from) >= silentAfter
	return e
}

func (r *round) Exec(query string, args ...any) error {
	return r.try(func() error { return r.store.Exec(query, args...) })
}

func (r *round) tx(f func(run func(query string, args ...any) error) error) error {
	return r.try(func() error { return r.store.tx(f) })
}

// rowsAtOnce is how many rows one statement writes. Each statement is a trip
// to the database and back, or two, and SQLite takes no more than 32766
// values in one.
const rowsAtOnce = 100

// put writes rows into a table, given with its columns. then says what is to
// happen with a row that is there already. No two of the rows may have the
// same key: PostgreSQL changes no row twice in one statement.
func put(run func(string, ...any) error, into, then string, rows [][]any) error {
	for part := range slices.Chunk(rows, rowsAtOnce) {
		one := "(?" + strings.Repeat(", ?", len(part[0])-1) + ")"
		if e := run("INSERT INTO "+into+" VALUES "+one+strings.Repeat(", "+one, len(part)-1)+" "+then, slices.Concat(part...)...); e != nil {
			return e
		}
	}
	return nil
}
