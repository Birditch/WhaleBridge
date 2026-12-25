package main

import (
	"context"
	"math"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestQuantileIsNearestRank(t *testing.T) {
	v := make([]float64, 0, 100)
	for i := 100; i > 0; i-- {
		v = append(v, float64(i))
	}
	for q, want := range map[float64]float64{0.5: 50, 0.95: 95, 0.99: 99, 1: 100, 0: 1} {
		if got := quantile(v, q); got != want {
			t.Errorf("quantile(%v) = %v, want %v", q, got, want)
		}
	}
	if v[0] != 100 {
		t.Error("input was reordered")
	}
	if quantile(nil, 0.5) != 0 {
		t.Error("empty input")
	}
}

func TestHistogramKeepsCountAndPrecision(t *testing.T) {
	in := []float64{30.123, 30.149, 101.6, 1234.5, 0.0421, 101.6}
	h := histogram(in)
	want := [][2]float64{{0.0421, 1}, {30.1, 2}, {102, 2}, {1230, 1}}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("got %v", h)
	}
	if got := expand(h, h); len(got) != 2*len(in) {
		t.Fatalf("expanded to %d samples", len(got))
	}
}

func TestSummariseCountsUnanswered(t *testing.T) {
	l, per, _ := summarise([][][2]float64{{{0, 10}, {50, 20}}, {{0, 30}, {60, -15000}}})
	if l.N != 4 || l.Lost != 1 || l.P50 != 20 || l.Max != 15000 || len(per) != 2 || per[0][2] != 20 {
		t.Fatalf("%+v %v", l, per)
	}
}

func TestRecovery(t *testing.T) {
	echo := [][][2]float64{
		// Answered at 90, 1000+250 (sent during the outage) and later.
		{{60, 30}, {200, 1050}, {1300, 30}},
		// Not affected at all.
		{{60, 30}, {500, 30}, {980, 30}, {1300, 30}},
		// Never answered again.
		{{60, 30}, {400, -20000}},
	}
	r := recovery(echo, [][2]float64{{80, 1400}}, [2]float64{100, 1000}, true)
	if !reflect.DeepEqual(r.First, []float64{250, 10, never}) {
		t.Errorf("first %v", r.First)
	}
	if !reflect.DeepEqual(r.Caught, []float64{250, 10, never}) {
		t.Errorf("caught %v", r.Caught)
	}
	if r.Stall[0] != 1160 || r.Stall[1] != 480 || r.Bulk == nil || *r.Bulk != 400 {
		t.Errorf("stall %v bulk %v", r.Stall, r.Bulk)
	}
}

func TestPlanIsFairAndComplete(t *testing.T) {
	for _, exp := range []string{"smoke", "calibrate", "matrix", "solo", "ablation", "fetch", "blackhole", "longcut", "roam", "flap", "flow", "open", "cpu", "idle"} {
		all, err := plan(exp, 3)
		if err != nil {
			t.Fatal(err)
		}
		type cell struct {
			seed uint64
			net  Net
			bulk int
		}
		blocks := map[int]cell{}
		for _, s := range all {
			c := cell{s.Seed, s.Net, s.Bulk}
			if old, ok := blocks[s.Block]; ok && old != c {
				t.Fatalf("%s: block %d compares different conditions", exp, s.Block)
			}
			blocks[s.Block] = c
			if _, ok := carriers[s.Carrier]; !ok {
				t.Fatalf("%s: unknown carrier %q", exp, s.Carrier)
			}
		}
		n := 0
		for i := range 4 {
			n += len(lane(all, i, 4))
		}
		if n != len(all) {
			t.Fatalf("%s: lanes cover %d of %d runs", exp, n, len(all))
		}
	}
	if _, err := plan("nonsense", 1); err == nil {
		t.Fatal("unknown experiment accepted")
	}
}

func TestBurstModelHasTheConfiguredAverage(t *testing.T) {
	// enter/(enter+leave) is the long-term share of the bad state.
	const leave = 0.25
	avg := burstNet(100).LossPct / 100
	enter := avg * leave / (1 - avg)
	if got := enter / (enter + leave); math.Abs(got-avg) > 1e-12 {
		t.Fatalf("average loss %v", got)
	}
}

// The same load runs over every carrier on loopback. Echo contents are checked
// byte by byte inside the talkers.
func TestCarriersOnLoopback(t *testing.T) {
	p, err := newPKI()
	if err != nil {
		t.Fatal(err)
	}
	server, client, err := p.configs()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tcp", "yamux", "yamux4", "smux", "quic"} {
		t.Run(name, func(t *testing.T) {
			c := carriers[name]
			if name == "smux" {
				c = Carrier{Kind: "smux", Conns: 1, Window: 1 << 20}
			}
			addr := make(chan net.Addr, 1)
			var up sampler
			go c.listen("127.0.0.1:0", server, false, func(a net.Addr) { addr <- a }, host{&up, noise()}.handle)
			target := (<-addr).String()
			spec := Spec{Streams: 8, Bulk: 2, FetchKB: 100, DurMS: 600, GraceMS: 5000, Seed: 1}
			out, err := runLoad(spec, func() (*dialer, error) {
				return dial(context.Background(), c, target, client, 0)
			}, func(Window) {})
			if err != nil {
				t.Fatal(err)
			}
			l, per, _ := summarise(out.Echo)
			if len(out.Errors) > 0 || l.Lost > 0 || l.N < 40 || len(per) != 8 {
				t.Fatalf("%+v errors=%v", l, out.Errors)
			}
			if len(out.Fetch) == 0 {
				t.Fatal("no fetch completed")
			}
			if out.DownBytes == 0 || up.moved.Load() == 0 {
				t.Fatalf("no bulk data: down=%d up=%d", out.DownBytes, up.moved.Load())
			}
		})
	}
}

func TestOpenModesOnLoopback(t *testing.T) {
	p, err := newPKI()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range openModes {
		t.Run(mode, func(t *testing.T) {
			server, client, err := p.configs()
			if err != nil {
				t.Fatal(err)
			}
			specs, _ := plan("open", 1)
			i := 0
			for specs[i].Open != mode {
				i++
			}
			spec := specs[i]
			spec.Count = 5
			addr := make(chan net.Addr, 1)
			go carriers[spec.Carrier].listen("127.0.0.1:0", server, mode == "quic-0rtt", func(a net.Addr) { addr <- a }, host{&sampler{}, nil}.handle)
			begin := time.Now()
			out, err := runOpen(spec, (<-addr).String(), client, func(Window) {})
			if err != nil {
				t.Fatal(err)
			}
			resumed, early := 0, 0
			switch mode {
			case "tcp-resume", "quic-resume":
				resumed = 5
			case "quic-0rtt":
				resumed, early = 5, 5
			}
			if len(out.Took) != 5 || len(out.Errors) > 0 || out.Resumed != resumed || out.Early != early {
				t.Fatalf("%+v after %v", out, time.Since(begin))
			}
		})
	}
}
