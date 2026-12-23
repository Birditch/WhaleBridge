package main

import (
	"bufio"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// point is one observation of the own process. Byte counters are cumulative.
type point struct {
	at         int64 // unix nanoseconds, comparable between containers of one kernel
	bytes      int64
	user, sys  float64 // CPU seconds
	rss, socks int64   // KiB
}

// sampler records a coarse time series so that both sides can report exactly
// the same measurement window after the fact.
type sampler struct {
	moved atomic.Int64 // payload bytes received by bulk streams
	mu    sync.Mutex
	list  []point
}

func (s *sampler) take() point {
	p := point{at: time.Now().UnixNano(), bytes: s.moved.Load()}
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) == nil {
		p.user = float64(r.Utime.Sec) + float64(r.Utime.Usec)/1e6
		p.sys = float64(r.Stime.Sec) + float64(r.Stime.Usec)/1e6
	}
	p.rss = field("/proc/self/status", "VmRSS:")
	p.socks = field("/sys/fs/cgroup/memory.stat", "sock") / 1024
	s.mu.Lock()
	s.list = append(s.list, p)
	s.mu.Unlock()
	return p
}

func (s *sampler) run() {
	s.take()
	for range time.Tick(100 * time.Millisecond) {
		s.take()
	}
}

// at interpolates the counters linearly between two neighbouring samples.
func (s *sampler) at(t int64) point {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := sort.Search(len(s.list), func(i int) bool { return s.list[i].at >= t })
	if i == 0 {
		return s.list[0]
	}
	if i == len(s.list) {
		return s.list[i-1]
	}
	a, b := s.list[i-1], s.list[i]
	f := float64(t-a.at) / float64(b.at-a.at)
	b.at, b.bytes = t, a.bytes+int64(f*float64(b.bytes-a.bytes))
	b.user, b.sys = a.user+f*(b.user-a.user), a.sys+f*(b.sys-a.sys)
	return b
}

// Usage covers one process over the measurement window.
type Usage struct {
	UserS   float64 `json:"user_s"`
	SysS    float64 `json:"sys_s"`
	RSSKiB  int64   `json:"rss_kib"`      // at the end of the window
	PeakKiB int64   `json:"rss_peak_kib"` // highest sample inside the window
	SockKiB int64   `json:"sock_kib"`     // kernel socket memory of the container, highest sample
}

func (s *sampler) between(t0, t1 int64) (Usage, int64) {
	a, b := s.at(t0), s.at(t1)
	u := Usage{UserS: b.user - a.user, SysS: b.sys - a.sys, RSSKiB: b.rss}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.at >= t0 && p.at <= t1+int64(100*time.Millisecond) {
			u.PeakKiB, u.SockKiB = max(u.PeakKiB, p.rss), max(u.SockKiB, p.socks)
		}
	}
	return u, b.bytes - a.bytes
}

// field returns the first number that follows a key in a "key value" file.
func field(path, key string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if v := strings.Fields(sc.Text()); len(v) > 1 && v[0] == key {
			n, _ := strconv.ParseInt(v[1], 10, 64)
			return n
		}
	}
	return 0
}
