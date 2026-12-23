package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// usage is one reading of a process from outside. Fields that a platform
// cannot provide stay at -1, so a report never confuses "unknown" with zero.
type usage struct {
	CPU     float64 `json:"cpu_s"`   // user + system seconds since process start
	RSS     int64   `json:"rss_kb"`  // current resident set
	Peak    int64   `json:"peak_kb"` // highest resident set so far
	FDs     int     `json:"fds"`
	Threads int     `json:"threads"`
}

type sampleLine struct {
	T       float64         `json:"t"`
	Name    string          `json:"name,omitempty"`
	PID     int             `json:"pid"`
	Restart int             `json:"restarts"` // PID changes seen by this sampler
	Percent float64         `json:"cpu_pct"`  // of one core, since the previous line
	Go      json.RawMessage `json:"go,omitempty"`
	Cgroup  map[string]any  `json:"cgroup,omitempty"`
	usage
}

func runSample(args []string) error {
	f := newFlags("sample")
	pid := f.Int("pid", 0, "process to watch")
	sock := f.String("sock", "", "agent socket, resolves -name to the current PID after every restart")
	name := f.String("name", "", "process name known to the agent")
	interval := f.Duration("interval", time.Second, "sampling interval")
	duration := f.Duration("duration", 0, "stop after this time, 0 = until stdin closes")
	debug := f.String("debug", "", "optional http://127.0.0.1:PORT/debug/stats of builds that support run -debug")
	cgroup := f.Bool("cgroup", false, "add cgroup v2 counters of the watched process (Linux)")
	out := f.String("out", "", "append to this file instead of stdout")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *pid == 0 && (*sock == "" || *name == "") {
		return errors.New("need -pid, or -sock with -name")
	}
	w, err := output(*out)
	if err != nil {
		return err
	}
	defer w.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	stop := untilEOF(*duration == 0)
	var after <-chan time.Time
	if *duration > 0 {
		after = time.After(*duration)
	}
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	line := sampleLine{Name: *name}
	var lastCPU float64
	var lastAt, debugRetry time.Time
	take := func() error {
		current := *pid
		if *sock != "" {
			s, err := askAgent(*sock, agentRequest{Op: "status", Name: *name})
			if err != nil || !s.Running {
				lastAt = time.Time{}
				return nil // down on purpose or restarting, the gap itself is data
			}
			current = s.PID
		}
		u, err := readUsage(current)
		if err != nil {
			lastAt = time.Time{}
			if *sock == "" {
				return err
			}
			return nil
		}
		now := time.Now()
		if line.PID != 0 && line.PID != current {
			line.Restart++
			lastAt = time.Time{}
		}
		line.T, line.PID, line.usage, line.Percent = unixMS(now), current, u, 0
		if !lastAt.IsZero() {
			line.Percent = round3(100 * (u.CPU - lastCPU) / now.Sub(lastAt).Seconds())
		}
		lastCPU, lastAt = u.CPU, now
		line.Go = nil
		if *debug != "" && now.After(debugRetry) {
			if line.Go = fetchStats(client, *debug); line.Go == nil {
				debugRetry = now.Add(15 * time.Second) // older build or still starting
			}
		}
		line.Cgroup = nil
		if *cgroup {
			line.Cgroup = readCgroup(current)
		}
		return writeJSON(w, line)
	}
	if err := take(); err != nil {
		return err
	}
	for {
		select {
		case <-stop:
			return take()
		case <-after:
			return take()
		case <-tick.C:
			if err := take(); err != nil {
				return err
			}
		}
	}
}

func fetchStats(client *http.Client, url string) json.RawMessage {
	res, err := client.Get(url)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var v map[string]any
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&v) != nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return b
}

// readCgroup looks through the watched process into its own mount namespace.
// This works from a sidecar that shares the PID namespace, so the observer is
// not billed to the resource limits of the observed container.
func readCgroup(pid int) map[string]any {
	root := filepath.Join("/proc", strconv.Itoa(pid), "root/sys/fs/cgroup")
	out := map[string]any{}
	for file, key := range map[string]string{"memory.current": "mem_bytes", "memory.peak": "mem_peak_bytes", "pids.current": "pids", "pids.peak": "pids_peak"} {
		if b, err := os.ReadFile(filepath.Join(root, file)); err == nil {
			if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
				out[key] = n
			}
		}
	}
	for file, keys := range map[string][]string{"cpu.stat": {"usage_usec", "nr_throttled", "throttled_usec"}, "memory.events": {"oom_kill", "max"}} {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			continue
		}
		for _, row := range strings.Split(string(b), "\n") {
			k, v, _ := strings.Cut(row, " ")
			for _, want := range keys {
				if k == want {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil {
						out[strings.TrimSuffix(file, ".stat")+"_"+k] = n
					}
				}
			}
		}
	}
	return out
}
