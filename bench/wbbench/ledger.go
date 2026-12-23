package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// ledger answers one question: how often did the target application receive
// each request ID? A tunnel that never replays keeps every counter at one.
// The journal survives a killed target process, because each line is one
// write(2) into the page cache.
type ledger struct {
	mu      sync.Mutex
	runs    map[uint32]map[uint32]*lane
	journal *os.File
	stats   ledgerStats
}

type ledgerStats struct {
	Connections int64 `json:"connections"`
	Empty       int64 `json:"empty_connections"` // target health checks send nothing
	Raw         int64 `json:"raw_connections"`
	WebSocket   int64 `json:"websocket_connections"`
	Aborted     int64 `json:"aborted_connections"`
	BadData     int64 `json:"bad_data_connections"`
	Restored    int64 `json:"journal_lines_restored"`
}

type lane struct {
	seen       []uint64 // bitmap of delivered sequence numbers
	next       uint64
	unique     int64
	duplicates int64
	repeated   []uint64
	partial    int64
	bytes      int64
}

const (
	maxSeq      = 1 << 32
	maxRepeated = 50
)

func openLedger(path string) (*ledger, error) {
	l := &ledger{runs: map[uint32]map[uint32]*lane{}}
	if path == "" {
		return l, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	in := bufio.NewScanner(f)
	for in.Scan() {
		var kind string
		var id ident
		var n int64
		p := strings.Fields(in.Text())
		if len(p) != 3 {
			continue // a torn final line after a crash
		}
		kind = p[0]
		if id, err = parseIdent(p[1]); err != nil {
			continue
		}
		if n, err = strconv.ParseInt(p[2], 10, 64); err != nil {
			continue
		}
		l.stats.Restored++
		switch kind {
		case "H":
			l.arrive(id)
		case "F":
			l.lane(id).bytes += n
		case "P":
			l.lane(id).partial++
		}
	}
	if err := in.Err(); err != nil {
		return nil, err
	}
	l.journal = f
	return l, nil
}

func (l *ledger) lane(id ident) *lane {
	run := l.runs[id.run]
	if run == nil {
		run = map[uint32]*lane{}
		l.runs[id.run] = run
	}
	v := run[id.lane]
	if v == nil {
		v = &lane{}
		run[id.lane] = v
	}
	return v
}

func (l *ledger) arrive(id ident) {
	v := l.lane(id)
	word, bit := id.seq/64, uint64(1)<<(id.seq%64)
	for uint64(len(v.seen)) <= word {
		v.seen = append(v.seen, 0)
	}
	if v.seen[word]&bit != 0 {
		v.duplicates++
		if len(v.repeated) < maxRepeated {
			v.repeated = append(v.repeated, id.seq)
		}
		return
	}
	v.seen[word] |= bit
	v.unique++
	v.next = max(v.next, id.seq+1)
}

func (l *ledger) log(kind string, id ident, n int64) {
	if l.journal != nil {
		fmt.Fprintf(l.journal, "%s %s %d\n", kind, id, n)
	}
}

// begin records the arrival of a request header, before anything is echoed.
func (l *ledger) begin(id ident) bool {
	if id.seq >= maxSeq {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.log("H", id, 0)
	l.arrive(id)
	return true
}

func (l *ledger) complete(id ident, n int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.log("F", id, n)
	l.lane(id).bytes += n
}

func (l *ledger) broken(id ident, n int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.log("P", id, n)
	l.lane(id).partial++
}

func (l *ledger) count(f func(*ledgerStats)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f(&l.stats)
}

func (l *ledger) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.runs = map[uint32]map[uint32]*lane{}
	l.stats = ledgerStats{}
	if l.journal != nil {
		l.journal.Truncate(0)
	}
}

type laneReport struct {
	Next       uint64      `json:"next"`
	Unique     int64       `json:"unique"`
	Duplicates int64       `json:"duplicates"`
	Repeated   []uint64    `json:"repeated,omitempty"`
	Partial    int64       `json:"partial"`
	Bytes      int64       `json:"bytes"`
	Missing    [][2]uint64 `json:"missing,omitempty"` // half-open ranges below next
}

type ledgerReport struct {
	Stats ledgerStats                      `json:"stats"`
	Runs  map[string]map[string]laneReport `json:"runs"`
}

func (l *ledger) export(only string) ledgerReport {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := ledgerReport{Stats: l.stats, Runs: map[string]map[string]laneReport{}}
	for run, lanes := range l.runs {
		name := fmt.Sprintf("%08x", run)
		if only != "" && only != name {
			continue
		}
		rows := map[string]laneReport{}
		for id, v := range lanes {
			r := laneReport{Next: v.next, Unique: v.unique, Duplicates: v.duplicates, Repeated: v.repeated, Partial: v.partial, Bytes: v.bytes}
			for seq := uint64(0); seq < v.next; seq++ {
				if v.seen[seq/64]&(1<<(seq%64)) != 0 {
					continue
				}
				if n := len(r.Missing); n > 0 && r.Missing[n-1][1] == seq {
					r.Missing[n-1][1]++
				} else {
					r.Missing = append(r.Missing, [2]uint64{seq, seq + 1})
				}
			}
			rows[strconv.FormatUint(uint64(id), 10)] = r
		}
		out.Runs[name] = rows
	}
	return out
}
