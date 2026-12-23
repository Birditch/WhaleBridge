package main

import (
	"math"
	"slices"
	"sort"
)

// quantile is the nearest-rank percentile: item ceil(q*n) in ascending order,
// the same definition as in docs/performance.md.
func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	return v[max(0, int(math.Ceil(q*float64(len(v))))-1)]
}

func median(v []float64) float64 { return quantile(v, 0.5) }

// Latency summarises the messages scheduled inside the measurement window.
// Unanswered messages enter with their age and are counted separately.
type Latency struct {
	N    int     `json:"n"`
	Lost int     `json:"lost"`
	Mean float64 `json:"mean"`
	P50  float64 `json:"p50"`
	P90  float64 `json:"p90"`
	P95  float64 `json:"p95"`
	P99  float64 `json:"p99"`
	Max  float64 `json:"max"`
}

func summarise(echo [][][2]float64) (l Latency, perStream [][3]float64, hist [][2]float64) {
	var all []float64
	for _, stream := range echo {
		var one []float64
		for _, e := range stream {
			if e[1] < 0 {
				l.Lost++
			}
			one = append(one, math.Abs(e[1]))
		}
		perStream = append(perStream, [3]float64{quantile(one, 0.5), quantile(one, 0.95), quantile(one, 1)})
		all = append(all, one...)
	}
	l.N = len(all)
	for _, v := range all {
		l.Mean += v / float64(len(all))
	}
	l.Mean = round3(l.Mean)
	l.P50, l.P90, l.P95, l.P99, l.Max = quantile(all, .5), quantile(all, .9), quantile(all, .95), quantile(all, .99), quantile(all, 1)
	return l, perStream, histogram(all)
}

// round3 keeps three significant digits. The error is below 0.5 %, which keeps
// raw files small while pooled percentiles stay exact enough.
func round3(v float64) float64 {
	if v == 0 {
		return 0
	}
	scale := math.Pow(10, 2-math.Floor(math.Log10(math.Abs(v))))
	return math.Round(v*scale) / scale
}

// histogram returns ascending [value, count] pairs.
func histogram(v []float64) (h [][2]float64) {
	count := map[float64]int{}
	for _, x := range v {
		count[round3(x)]++
	}
	for x, n := range count {
		h = append(h, [2]float64{x, float64(n)})
	}
	sort.Slice(h, func(i, j int) bool { return h[i][0] < h[j][0] })
	return h
}

// expand turns pooled histograms back into samples.
func expand(hists ...[][2]float64) (v []float64) {
	for _, h := range hists {
		for _, b := range h {
			for range int(b[1]) {
				v = append(v, b[0])
			}
		}
	}
	return v
}

// Recovery describes one blackhole. All values are milliseconds.
type Recovery struct {
	// First answer of every stream, counted from the end of the blackhole.
	First []float64 `json:"first"`
	// Time until everything sent before the end of the blackhole was answered.
	Caught []float64 `json:"caught"`
	// Longest silence of every stream that overlaps the blackhole.
	Stall []float64 `json:"stall"`
	// First bulk bytes after the blackhole, absent without a download.
	Bulk *float64 `json:"bulk,omitempty"`
}

const never = 1e9 // no recovery inside the observation period

func recovery(echo [][][2]float64, gaps [][2]float64, cut [2]float64, bulk bool) (r Recovery) {
	for _, stream := range echo {
		var arrivals []float64
		first, caught := float64(never), 0.0
		for _, e := range stream {
			at := e[0] + e[1]
			if e[1] < 0 {
				at = never
			}
			arrivals = append(arrivals, at)
			if at >= cut[1] {
				first = min(first, at-cut[1])
			}
			if e[0] < cut[1] {
				caught = max(caught, at-cut[1])
			}
		}
		slices.Sort(arrivals)
		stall := 0.0
		for i := 1; i < len(arrivals); i++ {
			if arrivals[i-1] < cut[1] && arrivals[i] > cut[0] {
				stall = max(stall, arrivals[i]-arrivals[i-1])
			}
		}
		r.First = append(r.First, round3(first))
		r.Caught = append(r.Caught, round3(caught))
		r.Stall = append(r.Stall, round3(stall))
	}
	if bulk {
		// The pause that covers the end of the blackhole ends with the first
		// bytes that arrive again.
		resume := 0.0
		for _, g := range gaps {
			if g[0] <= cut[1] && g[1] >= cut[1] {
				resume = round3(g[1] - cut[1])
			}
		}
		r.Bulk = &resume
	}
	return r
}
