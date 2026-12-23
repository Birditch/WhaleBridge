package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// Net describes the emulated path. Delay and loss are applied on the egress of
// both containers: every direction carries half of the RTT and drops packets
// independently, so a round trip sees roughly twice LossPct.
type Net struct {
	Name     string  `json:"name"`
	RTTms    int     `json:"rtt_ms"`
	LossPct  float64 `json:"loss_pct"`        // average loss per direction
	Burst    bool    `json:"burst,omitempty"` // simple Gilbert model, mean burst of four packets
	Mbit     int     `json:"mbit"`            // bottleneck rate per direction, 0 = unshaped
	BufferMS int     `json:"buffer_ms"`       // bottleneck buffer, as time at line rate
	Offload  bool    `json:"offload"`         // keep GSO super packets; false = one skb per MTU
}

// Carrier is one way to map application streams onto transport connections.
type Carrier struct {
	Kind   string `json:"kind"`             // tcp | yamux | smux | quic
	Conns  int    `json:"conns,omitempty"`  // underlying connections, multiplexers only
	Window int    `json:"window,omitempty"` // per-stream window, 0 = library default
	Frame  int    `json:"frame,omitempty"`  // largest smux frame, 0 = library default (32 KiB)
	LowAt  int    `json:"lowat,omitempty"`  // TCP_NOTSENT_LOWAT, 0 = kernel default
	Thin   bool   `json:"thin,omitempty"`   // TCP_THIN_LINEAR_TIMEOUTS
	Relay  bool   `json:"relay,omitempty"`  // socket options on the accepting side only
	CC     string `json:"cc,omitempty"`     // TCP_CONGESTION, empty = kernel default
	IdleS  int    `json:"idle_s,omitempty"` // QUIC idle timeout in seconds, 0 = library default (30)
	Shield bool   `json:"shield,omitempty"` // hide send errors of an offline host from QUIC
}

var carriers = map[string]Carrier{
	// Main candidates.
	"tcp":    {Kind: "tcp"},
	"yamux":  {Kind: "yamux", Conns: 1},
	"yamux4": {Kind: "yamux", Conns: 4},
	"quic":   {Kind: "quic"},
	// Ablations: give the multiplexer its best shot and isolate single factors.
	"yamux-4m":    {Kind: "yamux", Conns: 1, Window: 4 << 20},
	"yamux-tuned": {Kind: "yamux", Conns: 1, Window: 4 << 20, LowAt: 16 << 10},
	"smux-32k":    {Kind: "smux", Conns: 1, Window: 1 << 20, LowAt: 16 << 10},
	"smux-4k":     {Kind: "smux", Conns: 1, Window: 1 << 20, LowAt: 16 << 10, Frame: 4 << 10},
	"tcp-reno":    {Kind: "tcp", CC: "reno"},
	"tcp-thin":    {Kind: "tcp", Thin: true},
	// What a Linux relay can do on its own, the option does not exist on macOS.
	"tcp-thin-relay": {Kind: "tcp", Thin: true, Relay: true},
	// Survives long outages like TCP does, at the price of slow failure detection.
	"quic-patient": {Kind: "quic", IdleS: 600},
	// Survives the moment without any route, which ends a plain connection.
	"quic-shielded": {Kind: "quic", Shield: true},
}

// Spec is one measured run. Client and server processes are started fresh for
// every run, so CPU, RSS and congestion state never leak between carriers.
type Spec struct {
	Exp     string `json:"exp"`
	Block   int    `json:"block"` // runs of one block are compared against each other
	Round   int    `json:"round"`
	Carrier string `json:"carrier"`
	Net     Net    `json:"net"`
	Streams int    `json:"streams"`
	Bulk    int    `json:"bulk"` // 0, 1 = download, 2 = download + upload
	Idle    bool   `json:"idle,omitempty"`
	// FetchKB adds bursts of agent output: transfers of this size, one at a
	// time, on a warm connection (tcp) or on a new stream (shared carriers).
	FetchKB int `json:"fetch_kb,omitempty"`
	WarmMS  int `json:"warm_ms"`
	DurMS   int `json:"dur_ms"`
	GraceMS int `json:"grace_ms"`
	// Outages are full bidirectional blackholes, relative to the window start.
	Outages [][2]int `json:"outages,omitempty"`
	// OneFlow restricts the outages to the connection that carries stream 0.
	OneFlow bool `json:"one_flow,omitempty"`
	// Quiet stops typing one second into an outage and resumes right after it.
	Quiet bool `json:"quiet,omitempty"`
	// Roam changes the network of the client during the first outage.
	Roam  string `json:"roam,omitempty"`
	Open  string `json:"open,omitempty"` // stream-open benchmark mode
	Count int    `json:"count,omitempty"`
	Seed  uint64 `json:"seed"`
}

func (s Spec) load() string { return fmt.Sprintf("bulk%d", s.Bulk) }

func netOf(rtt int, loss float64) Net {
	return Net{Name: fmt.Sprintf("rtt%d-loss%g", rtt, loss), RTTms: rtt, LossPct: loss, Mbit: 100, BufferMS: 100}
}
func burstNet(rtt int) Net {
	n := netOf(rtt, 2)
	n.Name, n.Burst = fmt.Sprintf("rtt%d-burst2", rtt), true
	return n
}
func slowNet(rtt int) Net {
	n := netOf(rtt, 0)
	n.Name, n.Mbit = fmt.Sprintf("rtt%d-10mbit", rtt), 10
	return n
}

var rtts = []int{30, 100, 200}

func matrixNets() (all []Net) {
	for _, rtt := range rtts {
		for _, loss := range []float64{0, 0.5, 2} {
			all = append(all, netOf(rtt, loss))
		}
	}
	for _, rtt := range rtts {
		all = append(all, burstNet(rtt))
	}
	for _, rtt := range rtts {
		all = append(all, slowNet(rtt))
	}
	return all
}

var mainCarriers = []string{"tcp", "yamux", "yamux4", "quic"}
var openModes = []string{"tcp-warm", "tcp-full", "tcp-resume", "yamux-stream", "quic-stream", "quic-full", "quic-resume", "quic-0rtt"}

// around varies the length of an outage. TCP retransmits on a doubling schedule
// that starts with the outage, so one fixed length would favour some round trip
// times by chance.
func around(r *rand.Rand, mid, spread int) int { return mid - spread + r.IntN(2*spread+1) }

// plan expands an experiment into runs. All carriers of a block share the seed,
// hence the same message schedule and the same netem random sequence.
func plan(exp string, rounds int) ([]Spec, error) {
	var out []Spec
	block := 0
	add := func(round int, names []string, s Spec) {
		s.Exp, s.Round, s.Block = exp, round, block
		s.Seed = uint64(round)*1_000_003 + uint64(block)*7919 + 1
		names = slices.Clone(names)
		r := rand.New(rand.NewPCG(s.Seed, 42))
		r.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
		for _, name := range names {
			s.Carrier = name
			if s.Count > 0 {
				s.Open, s.Carrier = name, strings.SplitN(name, "-", 2)[0]
			}
			out = append(out, s)
		}
		block++
	}
	for round := range rounds {
		r := rand.New(rand.NewPCG(uint64(round), 7))
		switch exp {
		case "smoke":
			add(round, mainCarriers, Spec{Net: netOf(30, 2), Streams: 8, Bulk: 2, WarmMS: 1000, DurMS: 3000, GraceMS: 8000})
			add(round, mainCarriers, Spec{Net: netOf(30, 0), Streams: 8, WarmMS: 1000, DurMS: 6000, GraceMS: 8000, Outages: [][2]int{{500, 1500}}})
			add(round, mainCarriers, Spec{Net: netOf(30, 0), Streams: 8, WarmMS: 1000, DurMS: 6000, GraceMS: 8000, Outages: [][2]int{{500, 1500}}, OneFlow: true})
			add(round, openModes, Spec{Net: netOf(30, 0), Count: 10})
		case "calibrate":
			// The same seeds on one and on many lanes show what parallel runs cost.
			add(round, mainCarriers, Spec{Net: netOf(30, 0), Streams: 8, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
			add(round, mainCarriers, Spec{Net: netOf(30, 0), Streams: 8, Bulk: 1, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
			add(round, mainCarriers, Spec{Net: netOf(100, 2), Streams: 8, Bulk: 1, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
		case "matrix":
			type cell struct {
				n    Net
				bulk int
			}
			var cells []cell
			for _, n := range matrixNets() {
				for bulk := range 3 {
					cells = append(cells, cell{n, bulk})
				}
			}
			r.Shuffle(len(cells), func(i, j int) { cells[i], cells[j] = cells[j], cells[i] })
			for _, c := range cells {
				add(round, mainCarriers, Spec{Net: c.n, Streams: 8, Bulk: c.bulk, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
			}
		case "ablation":
			names := []string{"tcp", "tcp-reno", "yamux", "yamux-4m", "yamux-tuned", "smux-32k", "smux-4k", "quic"}
			for _, n := range []Net{netOf(100, 0), netOf(100, 0.5), netOf(100, 2), netOf(200, 2), slowNet(100)} {
				add(round, names, Spec{Net: n, Streams: 8, Bulk: 1, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
			}
			// Window, buffer and congestion control are irrelevant without bulk data.
			for _, n := range []Net{netOf(100, 0.5), netOf(100, 2), netOf(200, 2)} {
				add(round, []string{"tcp", "yamux", "smux-4k", "quic"}, Spec{Net: n, Streams: 8, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
			}
		case "solo":
			// One terminal in use: nobody else keeps the loss detection of a
			// shared connection busy.
			for _, rtt := range rtts {
				for _, n := range []Net{netOf(rtt, 0.5), netOf(rtt, 2), burstNet(rtt)} {
					add(round, []string{"tcp", "yamux", "quic"}, Spec{Net: n, Streams: 1, WarmMS: 3000, DurMS: 40000, GraceMS: 15000})
				}
			}
		case "fetch":
			for _, rtt := range rtts {
				for _, loss := range []float64{0, 2} {
					for _, kb := range []int{64, 512} {
						add(round, mainCarriers, Spec{Net: netOf(rtt, loss), Streams: 8, FetchKB: kb, WarmMS: 4000, DurMS: 20000, GraceMS: 15000})
					}
				}
			}
		case "blackhole":
			names := []string{"tcp", "tcp-thin", "tcp-thin-relay", "yamux", "yamux4", "quic"}
			for _, rtt := range rtts {
				for bulk := range 2 {
					// Every third round lasts exactly three seconds, the others vary.
					at, long := 500+r.IntN(1000), 3000
					if round%3 > 0 {
						long = around(r, 3000, 1000)
					}
					add(round, names, Spec{Net: netOf(rtt, 0), Streams: 8, Bulk: bulk, WarmMS: 3000, DurMS: at + long + 9000, GraceMS: 15000, Outages: [][2]int{{at, long}}})
				}
			}
		case "longcut":
			// About 45 seconds without network, for example a train in a tunnel.
			for _, quiet := range []bool{false, true} {
				at, long := 500+r.IntN(1000), around(r, 45000, 10000)
				add(round, []string{"tcp", "yamux", "quic", "quic-patient"}, Spec{Net: netOf(100, 0), Streams: 8, WarmMS: 3000, DurMS: at + long + 75000, GraceMS: 5000, Outages: [][2]int{{at, long}}, Quiet: quiet})
			}
		case "flap":
			// Time-based bursts: 200 ms total outages, on average every four seconds.
			for _, rtt := range rtts {
				for bulk := range 2 {
					var cuts [][2]int
					for at := 500 + r.IntN(3000); at < 19000; at += 1000 + r.IntN(6000) {
						cuts = append(cuts, [2]int{at, 200})
					}
					add(round, mainCarriers, Spec{Net: netOf(rtt, 0), Streams: 8, Bulk: bulk, WarmMS: 4000, DurMS: 20000, GraceMS: 15000, Outages: cuts})
				}
			}
		case "flow":
			add(round, mainCarriers, Spec{Net: netOf(100, 0), Streams: 8, WarmMS: 3000, DurMS: 12000, GraceMS: 15000, Outages: [][2]int{{1000, 3000}}, OneFlow: true})
		case "roam":
			for _, kind := range []string{roamSame, roamNew, roamNAT} {
				at, long := 500+r.IntN(1000), around(r, 3000, 1000)
				add(round, []string{"tcp", "yamux", "quic", "quic-shielded"}, Spec{Net: netOf(100, 0), Streams: 8, WarmMS: 3000, DurMS: at + long + 20000, GraceMS: 3000, Outages: [][2]int{{at, long}}, Roam: kind})
			}
		case "open":
			for _, rtt := range rtts {
				for _, loss := range []float64{0, 2} {
					add(round, openModes, Spec{Net: netOf(rtt, loss), Count: 100})
				}
			}
		case "cpu":
			real := netOf(30, 0)
			real.Name, real.Offload = "rtt30-100mbit-gso", true
			for _, n := range []Net{{Name: "clean-gso", Offload: true}, {Name: "clean-mtu"}, real} {
				add(round, []string{"tcp", "yamux", "quic"}, Spec{Net: n, Bulk: 1, WarmMS: 3000, DurMS: 15000, GraceMS: 1000})
			}
			// CPU of pure keystroke traffic without any bulk transfer.
			add(round, []string{"tcp", "yamux", "quic"}, Spec{Net: netOf(30, 0), Streams: 8, WarmMS: 3000, DurMS: 20000, GraceMS: 5000})
		case "idle":
			for _, k := range []int{0, 8, 64, 256} {
				add(round, []string{"tcp", "yamux", "quic"}, Spec{Net: Net{Name: "clean-gso", Offload: true}, Streams: k, Idle: true, WarmMS: 1000, DurMS: 3000, GraceMS: 1000})
			}
		default:
			return nil, fmt.Errorf("unknown experiment %q", exp)
		}
	}
	return out, nil
}

// lane keeps whole blocks together so carriers are compared on the same pair of
// containers, back to back.
func lane(all []Spec, index, total int) (mine []Spec) {
	for _, s := range all {
		if s.Block%total == index {
			mine = append(mine, s)
		}
	}
	return mine
}
