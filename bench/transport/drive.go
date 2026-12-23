package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// Record is one line of raw results.
type Record struct {
	Exp       string       `json:"exp"`
	Block     int          `json:"block"`
	Round     int          `json:"round"`
	Lane      int          `json:"lane"`
	At        string       `json:"at"`
	Carrier   string       `json:"carrier"`
	Net       string       `json:"net"`
	Streams   int          `json:"streams"`
	Bulk      int          `json:"bulk"`
	Open      string       `json:"open,omitempty"`
	Failed    bool         `json:"failed,omitempty"`
	Lat       *Latency     `json:"lat,omitempty"`
	PerStream [][3]float64 `json:"per_stream,omitempty"` // P50, P95, max
	DownMbps  float64      `json:"down_mbps,omitempty"`
	UpMbps    float64      `json:"up_mbps,omitempty"`
	FetchKB   int          `json:"fetch_kb,omitempty"`
	Fetch     []float64    `json:"fetch_ms,omitempty"`
	Cuts      [][2]float64 `json:"cuts_ms,omitempty"` // outages as applied by the client side
	CutMS     int          `json:"cut_ms,omitempty"`  // planned length of the first outage
	OneFlow   bool         `json:"one_flow,omitempty"`
	Quiet     bool         `json:"quiet,omitempty"`
	Roam      string       `json:"roam,omitempty"`
	Recovery  []Recovery   `json:"recovery,omitempty"`
	Took      []float64    `json:"took_ms,omitempty"`
	Resumed   int          `json:"resumed,omitempty"`
	Early     int          `json:"early,omitempty"`
	Seconds   float64      `json:"seconds,omitempty"` // length of the window
	Client    *Side        `json:"client,omitempty"`
	Server    *Side        `json:"server,omitempty"`
	LagP99    float64      `json:"lag_p99_ms"`
	BusyCores float64      `json:"busy_cores"` // whole VM, all containers, softirq included
	Errors    []string     `json:"errors,omitempty"`
	Hist      [][2]float64 `json:"hist,omitempty"` // latency samples as [ms, count]
}

type driver struct {
	peer string
	pki  *PKI
	lane int
	runs int
	http http.Client
}

func (d *driver) call(path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	resp, err := d.http.Post("http://"+net.JoinHostPort(d.peer, agentPort)+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", path, strings.TrimSpace(string(body)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// busy returns the CPU seconds the whole machine spent on user, nice, system,
// interrupt and softirq work since boot.
func busy() (total float64) {
	b, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	for _, i := range []int{1, 2, 3, 6, 7} {
		if i < len(f) {
			var n float64
			fmt.Sscan(f[i], &n)
			total += n / 100 // USER_HZ
		}
	}
	return total
}

func (d *driver) run(s Spec) (rec Record) {
	rec = Record{
		Exp: s.Exp, Block: s.Block, Round: s.Round, Lane: d.lane, At: time.Now().UTC().Format(time.RFC3339),
		Carrier: s.Carrier, Net: s.Net.Name, Streams: s.Streams, Bulk: s.Bulk, Open: s.Open, OneFlow: s.OneFlow, Quiet: s.Quiet, Roam: s.Roam, FetchKB: s.FetchKB,
	}
	fail := func(err error) Record {
		rec.Failed, rec.Errors = true, append(rec.Errors, err.Error())
		return rec
	}
	d.runs++
	job := Job{Spec: s, PKI: d.pki, Addr: "0.0.0.0:" + dataPort}
	s.Net.clear()
	if err := d.call("/start", job, nil); err != nil {
		return fail(err)
	}
	defer (Net{}).clear()
	if err := s.Net.apply(s.Seed*2 + 1); err != nil {
		return fail(err)
	}
	job.Addr = net.JoinHostPort(d.peer, dataPort)
	if s.OneFlow {
		// A known local port lets both sides single out the first connection.
		job.Port = 20000 + d.runs%1000*16
	}
	mode := "load"
	if s.Open != "" {
		mode = "open"
	}
	before := counters()
	c, err := spawn(mode, job)
	if err != nil {
		return fail(err)
	}
	defer c.stop()
	var w Window
	text, err := c.line(2 * handshakeLimit)
	if err == nil {
		err = json.Unmarshal([]byte(text), &w)
	}
	if err != nil {
		return fail(err)
	}

	var side sync.WaitGroup
	var cpu [2]float64
	if s.Open == "" {
		for i, t := range []int64{w.T0, w.T1} {
			side.Go(func() { time.Sleep(time.Until(time.Unix(0, t))); cpu[i] = busy() })
		}
	}
	var actual []Window
	var cutErr, moveErr error
	if s.Roam != "" {
		a, err := attached(d.peer)
		if err == nil {
			err = d.call("/pin", []string{a.spare.IP.String()}, nil)
		}
		if err != nil {
			return fail(err)
		}
		at := w.T0 + int64(s.Outages[0][0])*1e6
		side.Go(func() { moveErr = a.roam(s.Roam, Window{at, at + int64(s.Outages[0][1])*1e6}) })
		defer a.back()
	}
	if len(s.Outages) > 0 {
		rec.CutMS = s.Outages[0][1]
		o := Outage{Net: s.Net, Seed: s.Seed * 2, Server: true}
		for _, cut := range s.Outages {
			at := w.T0 + int64(cut[0])*1e6
			o.Windows = append(o.Windows, Window{at, at + int64(cut[1])*1e6})
		}
		if s.OneFlow {
			o.Port, o.Proto = job.Port, "tcp"
			if carriers[s.Carrier].Kind == "quic" {
				o.Proto = "udp"
			}
		}
		if err := d.call("/outage", o, nil); err != nil {
			return fail(err)
		}
		o.Server, o.Seed = false, s.Seed*2+1
		side.Go(func() { actual, cutErr = o.run() })
	}

	text, err = c.line(time.Duration(s.WarmMS+s.DurMS+s.GraceMS)*time.Millisecond + 2*time.Minute)
	if err != nil {
		return fail(err)
	}
	side.Wait()
	rec.Client = &Side{Link: readLink(), Counters: since(before)}
	s.Net.clear()
	if err := errors.Join(cutErr, moveErr); err != nil {
		return fail(err)
	}

	if s.Open != "" {
		var out OpenOut
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			return fail(err)
		}
		w, rec.Took, rec.Resumed, rec.Early = out.Window, out.Took, out.Resumed, out.Early
		rec.Client.Usage, rec.Errors = out.Usage, out.Errors
	} else {
		var out LoadOut
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			return fail(err)
		}
		w = out.Window
		rec.Client.Usage, rec.Errors, rec.LagP99 = out.Usage, out.Errors, out.LagP99
		rec.DownMbps, rec.Fetch = mbps(out.DownBytes, w), out.Fetch
		rec.BusyCores = round3((cpu[1] - cpu[0]) / (float64(w.T1-w.T0) / 1e9))
		if len(out.Echo) > 0 {
			var l Latency
			l, rec.PerStream, rec.Hist = summarise(out.Echo)
			rec.Lat = &l
		}
		for _, a := range actual {
			cut := [2]float64{float64(a.T0-w.T0) / 1e6, float64(a.T1-w.T0) / 1e6}
			rec.Cuts = append(rec.Cuts, [2]float64{math.Round(cut[0]), math.Round(cut[1])})
			rec.Recovery = append(rec.Recovery, recovery(out.Echo, out.Gaps, cut, s.Bulk > 0))
		}
	}
	rec.Seconds = round3(float64(w.T1-w.T0) / 1e9)
	var reply StopReply
	if err := d.call("/stop", w, &reply); err != nil {
		return fail(err)
	}
	rec.Server = &reply.Side
	rec.UpMbps = mbps(reply.UpBytes, w)
	rec.Errors = append(rec.Errors, reply.Errors...)
	return rec
}

func mbps(n int64, w Window) float64 { return round3(float64(n) * 8 / (float64(w.T1-w.T0) / 1e3)) }

// PingCheck proves that the emulated path has the configured properties.
type PingCheck struct {
	Exp    string  `json:"exp"`
	Net    Net     `json:"net"`
	Expect float64 `json:"expected_loss_pct"` // both directions
	Sent   int     `json:"sent"`
	Got    int     `json:"received"`
	Loss   float64 `json:"loss_pct"`
	Min    float64 `json:"min_ms"`
	Avg    float64 `json:"avg_ms"`
	Max    float64 `json:"max_ms"`
	Mdev   float64 `json:"mdev_ms"`
	// Mean number of consecutive lost probes, close to 1 for independent loss.
	LossRun float64 `json:"mean_loss_run"`
	Raw     string  `json:"raw"`
}

func (d *driver) ping(n Net, seed uint64) (p PingCheck, err error) {
	keep := 1 - n.LossPct/100
	p = PingCheck{Exp: "ping", Net: n, Expect: round3(100 * (1 - keep*keep))}
	if err = d.call("/shape", Spec{Net: n, Seed: seed}, nil); err != nil {
		return p, err
	}
	defer d.call("/shape", Spec{}, nil)
	if err = n.apply(seed*2 + 1); err != nil {
		return p, err
	}
	defer n.clear()
	text, err := command("ping", "-n", "-c", "6000", "-i", "0.005", "-W", "2", d.peer)
	if err != nil {
		return p, err
	}
	last, missing, runs := 0, 0, 0
	for _, line := range strings.Split(text, "\n") {
		if _, v, ok := strings.Cut(line, "icmp_seq="); ok {
			var seq int
			fmt.Sscan(v, &seq)
			if seq > last+1 {
				missing, runs = missing+seq-last-1, runs+1
			}
			last = max(last, seq)
		}
		if strings.Contains(line, "transmitted") {
			fmt.Sscanf(line, "%d packets transmitted, %d received, %f%%", &p.Sent, &p.Got, &p.Loss)
			p.Raw = line
		}
		if _, v, ok := strings.Cut(line, "mdev = "); ok {
			fmt.Sscanf(v, "%f/%f/%f/%f", &p.Min, &p.Avg, &p.Max, &p.Mdev)
			p.Raw += "; " + line
		}
	}
	if runs > 0 {
		p.LossRun = round3(float64(missing) / float64(runs))
	}
	return p, nil
}

// environment documents what the numbers depend on.
func environment() map[string]any {
	read := func(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
	env := map[string]any{
		"exp": "env", "at": time.Now().UTC().Format(time.RFC3339), "go": runtime.Version(),
		"arch": runtime.GOOS + "/" + runtime.GOARCH, "gomaxprocs": runtime.GOMAXPROCS(0),
		"kernel": read("/proc/version"), "loadavg": read("/proc/loadavg"),
		"cpus_online": read("/sys/devices/system/cpu/online"), "carriers": carriers, "nets": matrixNets(),
	}
	sysctl := map[string]string{}
	for _, k := range []string{
		"net.ipv4.tcp_congestion_control", "net.ipv4.tcp_available_congestion_control", "net.ipv4.tcp_rmem", "net.ipv4.tcp_wmem",
		"net.ipv4.tcp_sack", "net.ipv4.tcp_recovery", "net.ipv4.tcp_early_retrans", "net.ipv4.tcp_slow_start_after_idle",
		"net.ipv4.tcp_thin_linear_timeouts", "net.ipv4.tcp_notsent_lowat", "net.ipv4.tcp_ecn", "net.ipv4.tcp_no_metrics_save",
	} {
		sysctl[k] = read("/proc/sys/" + strings.ReplaceAll(k, ".", "/"))
	}
	env["sysctl"] = sysctl
	tools := map[string]string{}
	for _, t := range [][]string{{"tc", "-V"}, {"ping", "-V"}} {
		text, _ := command(t...)
		tools[t[0]], _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	}
	env["tools"] = tools
	modules := map[string]string{}
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, m := range b.Deps {
			modules[m.Path] = m.Version
		}
	}
	env["modules"] = modules
	return env
}

func driveMain(args []string) {
	f := flag.NewFlagSet("drive", flag.ExitOnError)
	exp := f.String("exp", "smoke", "experiment name")
	rounds := f.Int("rounds", 1, "repetitions")
	index := f.Int("lane", 0, "index of this container pair")
	total := f.Int("lanes", 1, "number of container pairs")
	host := f.String("peer", "server", "server container")
	dir := f.String("out", "/out", "result directory")
	f.Parse(args)

	name := filepath.Join(*dir, fmt.Sprintf("%s.lane%d", *exp, *index))
	out, err := os.Create(name + ".jsonl")
	fatal(err)
	enc := json.NewEncoder(out)
	finish := func(err error) {
		text := "ok\n"
		if err != nil {
			text = err.Error() + "\n"
		}
		out.Close()
		os.WriteFile(name+".done", []byte(text), 0o644)
		fatal(err)
	}
	pki, err := newPKI()
	if err != nil {
		finish(err)
	}
	ips, err := net.LookupHost(*host)
	if err != nil {
		finish(err)
	}
	d := &driver{peer: ips[0], pki: pki, lane: *index, http: http.Client{Timeout: time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}}
	(Net{}).clear()
	if err := errors.Join(d.call("/shape", Spec{}, nil), pin(d.peer), d.call("/pin", []string{}, nil)); err != nil {
		finish(err)
	}
	if *exp == "ping" {
		for i, n := range matrixNets() {
			if i%*total != *index {
				continue
			}
			p, err := d.ping(n, uint64(i)+1)
			if err != nil {
				finish(err)
			}
			enc.Encode(p)
			fmt.Printf("%s loss_run=%.2f %s\n", n.Name, p.LossRun, p.Raw)
		}
		if *index == 0 {
			enc.Encode(environment())
		}
		finish(nil)
		return
	}
	all, err := plan(*exp, *rounds)
	if err != nil {
		finish(err)
	}
	mine := lane(all, *index, *total)
	for i, s := range mine {
		var rec Record
		// A failed run stays in the raw data, the retry only keeps the number
		// of successful rounds equal between carriers.
		for range 2 {
			rec = d.run(s)
			if err := enc.Encode(rec); err != nil {
				finish(err)
			}
			if !rec.Failed {
				break
			}
			time.Sleep(time.Second)
		}
		line := fmt.Sprintf("[%d/%d] r%d %s bulk%d k%d %s%s", i+1, len(mine), s.Round, s.Net.Name, s.Bulk, s.Streams, s.Carrier, strings.TrimPrefix(s.Open, s.Carrier))
		if rec.Lat != nil {
			line += fmt.Sprintf(" n=%d lost=%d p50=%.1f p95=%.1f p99=%.1f max=%.1f", rec.Lat.N, rec.Lat.Lost, rec.Lat.P50, rec.Lat.P95, rec.Lat.P99, rec.Lat.Max)
		}
		if rec.Bulk > 0 {
			line += fmt.Sprintf(" down=%.1f up=%.1f", rec.DownMbps, rec.UpMbps)
		}
		if len(rec.Fetch) > 0 {
			line += fmt.Sprintf(" fetch%dk n=%d p50=%.0f max=%.0f", rec.FetchKB, len(rec.Fetch), quantile(rec.Fetch, .5), quantile(rec.Fetch, 1))
		}
		if len(rec.Took) > 0 {
			line += fmt.Sprintf(" n=%d p50=%.1f p95=%.1f max=%.1f resumed=%d early=%d", len(rec.Took), quantile(rec.Took, .5), quantile(rec.Took, .95), quantile(rec.Took, 1), rec.Resumed, rec.Early)
		}
		if len(rec.Recovery) > 0 {
			line += fmt.Sprintf(" first=%v", rec.Recovery[0].First)
		}
		fmt.Printf("%s busy=%.2f lag=%.2f %s\n", line, rec.BusyCores, rec.LagP99, strings.Join(rec.Errors, "; "))
		time.Sleep(200 * time.Millisecond)
	}
	finish(nil)
}
