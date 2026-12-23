package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

// All shaping happens on eth0 inside the network namespace of the container.
const dev = "eth0"

func command(args ...string) (string, error) {
	b, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return string(b), fmt.Errorf("%s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(b)))
	}
	return string(b), nil
}

func tc(line string) error {
	_, err := command(append([]string{"tc"}, strings.Fields(line)...)...)
	return err
}

// netem returns the delay and loss stage. The queue limit is far above the
// bandwidth-delay product, so only the bottleneck stage below can overflow.
func (n Net) netem(dead bool, seed uint64) string {
	loss := ""
	switch {
	case dead:
		loss = " loss 100%"
	case n.Burst:
		// Simple Gilbert model: every packet in the bad state is lost, the mean
		// bad run is four packets and the long-term average equals LossPct.
		const leave = 0.25
		avg := n.LossPct / 100
		loss = fmt.Sprintf(" loss gemodel %.4f%% %.0f%% 100%% 0%%", 100*avg*leave/(1-avg), 100*leave)
	case n.LossPct > 0:
		loss = fmt.Sprintf(" loss %g%%", n.LossPct)
	}
	return fmt.Sprintf("dev %s root handle 1: netem limit 200000 delay %dus%s seed %d", dev, n.RTTms*500, loss, seed)
}

func (n Net) clear() {
	tc("qdisc del dev " + dev + " root")
	tc("qdisc del dev " + dev + " clsact")
	command("ip", "tcp_metrics", "flush", "all")
}

// apply installs delay and loss first and the bottleneck with its finite buffer
// behind it. Loss decisions are made per queue entry, hence super packets have
// to be disabled: otherwise one decision would drop up to 64 KiB at once.
func (n Net) apply(seed uint64) error {
	n.clear()
	segs := "65535"
	if !n.Offload {
		segs = "1"
	}
	if _, err := command("ip", "link", "set", "dev", dev, "gso_max_segs", segs); err != nil {
		return err
	}
	if n.RTTms == 0 {
		return nil
	}
	if err := tc("qdisc add " + n.netem(false, seed)); err != nil {
		return err
	}
	if n.Mbit == 0 {
		return nil
	}
	burst := "16kb"
	if n.Mbit < 50 {
		burst = "4kb"
	}
	return tc(fmt.Sprintf("qdisc add dev %s parent 1:1 handle 10: tbf rate %dmbit burst %s limit %d", dev, n.Mbit, burst, n.Mbit*125*n.BufferMS))
}

// Outage schedules blackholes at absolute times on one side of the path.
type Outage struct {
	Windows []Window `json:"windows"`
	Net     Net      `json:"net"`
	Seed    uint64   `json:"seed"`
	// Port limits the outage to one flow. It is dropped on arrival, because a
	// drop on the sending host would be visible to the local TCP stack.
	Port   int    `json:"port,omitempty"`
	Proto  string `json:"proto,omitempty"`
	Server bool   `json:"server,omitempty"`
}

// run blocks until the last outage is over and returns when each one really
// started and ended.
func (o Outage) run() (actual []Window, err error) {
	on, off := "qdisc change "+o.Net.netem(true, o.Seed), "qdisc change "+o.Net.netem(false, o.Seed)
	if o.Port > 0 {
		if err := tc("qdisc add dev " + dev + " clsact"); err != nil {
			return nil, err
		}
		key := "dst_port"
		if o.Server {
			key = "src_port"
		}
		on = fmt.Sprintf("filter add dev %s ingress protocol ip flower ip_proto %s %s %d action drop", dev, o.Proto, key, o.Port)
		off = "filter del dev " + dev + " ingress"
	}
	for _, w := range o.Windows {
		time.Sleep(time.Until(time.Unix(0, w.T0)))
		if err := tc(on); err != nil {
			return actual, err
		}
		began := time.Now().UnixNano()
		time.Sleep(time.Until(time.Unix(0, w.T1)))
		if err := tc(off); err != nil {
			return actual, err
		}
		actual = append(actual, Window{began, time.Now().UnixNano()})
	}
	return actual, nil
}

// Ways to change the network of the client during an outage.
const (
	roamSame = "same" // the address vanishes and comes back: Wi-Fi drops out briefly
	roamNew  = "new"  // another address comes back: another Wi-Fi
	roamNAT  = "nat"  // the address changes in one step, unnoticed by the client host: the home router dials in again
)

// attachment is the way the client is connected to the peer.
type attachment struct {
	own, spare *net.IPNet
	peer, hw   string
}

// attached finds the address of eth0 and a free one in the same network. Up to
// 14 container pairs never reach the upper part of the /26.
func attached(peer string) (a attachment, err error) {
	i, err := net.InterfaceByName(dev)
	if err != nil {
		return a, err
	}
	list, err := i.Addrs()
	if err != nil {
		return a, err
	}
	a.peer = peer
	for _, v := range list {
		if n, ok := v.(*net.IPNet); ok && n.IP.To4() != nil {
			ip := bytes.Clone(n.IP.To4())
			ip[3] += 30
			if n.Contains(ip) {
				a.own, a.spare = n, &net.IPNet{IP: ip, Mask: n.Mask}
				a.hw, err = neighbour(peer)
				return a, err
			}
		}
	}
	return a, fmt.Errorf("no spare address on %s: %v", dev, list)
}

func (a attachment) address(verb string, ip *net.IPNet) error {
	_, err := command("ip", "addr", verb, ip.String(), "dev", dev)
	return err
}

// keep restores the permanent neighbour entry of the peer, which disappears
// together with the last address.
func (a attachment) keep() error {
	_, err := command("ip", "neigh", "replace", a.peer, "lladdr", a.hw, "nud", "permanent", "dev", dev)
	return err
}

// roam changes the network during the given outage without telling the sockets.
func (a attachment) roam(kind string, cut Window) error {
	next := a.own
	switch kind {
	case roamNAT:
		time.Sleep(time.Until(time.Unix(0, (cut.T0+cut.T1)/2)))
		// The secondary address takes over, see promote_secondaries.
		return errors.Join(a.address("add", a.spare), a.address("del", a.own), a.keep())
	case roamNew:
		next = a.spare
	case roamSame:
	default:
		return fmt.Errorf("unknown network change %q", kind)
	}
	time.Sleep(time.Until(time.Unix(0, cut.T0)))
	if err := a.address("del", a.own); err != nil {
		return err
	}
	time.Sleep(time.Until(time.Unix(0, cut.T1)))
	return errors.Join(a.address("add", next), a.keep())
}

// back restores the original address, whatever happened before.
func (a attachment) back() {
	a.address("add", a.own)
	a.address("del", a.spare)
	a.keep()
}

// Link counts what one container put on the wire during a run.
type Link struct {
	Packets  int64 `json:"packets"`
	Bytes    int64 `json:"bytes"`
	Lost     int64 `json:"lost"`     // dropped by the loss model
	Overflow int64 `json:"overflow"` // dropped by the full bottleneck buffer
}

func readLink() (l Link) {
	text, err := command("tc", "-s", "-j", "qdisc", "show", "dev", dev)
	if err != nil {
		return l
	}
	var list []struct {
		Kind           string
		Packets, Bytes int64
		Drops          int64
	}
	if json.Unmarshal([]byte(text), &list) != nil {
		return l
	}
	for _, q := range list {
		switch q.Kind {
		case "netem":
			l.Packets, l.Bytes, l.Lost = q.Packets, q.Bytes, l.Lost+q.Drops
		case "tbf":
			// netem also counts the packets its child refused.
			l.Overflow, l.Lost = q.Drops, l.Lost-q.Drops
		}
	}
	return l
}

// counters returns selected protocol counters of this network namespace.
func counters() map[string]int64 {
	want := map[string]bool{
		"Tcp.RetransSegs": true, "Udp.RcvbufErrors": true, "TcpExt.TCPTimeouts": true,
		"TcpExt.TCPLossProbes": true, "TcpExt.TCPSpuriousRTOs": true,
	}
	out := map[string]int64{}
	for _, path := range []string{"/proc/net/snmp", "/proc/net/netstat"} {
		b, _ := os.ReadFile(path)
		lines := strings.Split(string(b), "\n")
		for i := 0; i+1 < len(lines); i += 2 {
			names, values := strings.Fields(lines[i]), strings.Fields(lines[i+1])
			for j := 1; j < len(names) && j < len(values); j++ {
				key := strings.TrimSuffix(names[0], ":") + "." + names[j]
				if want[key] {
					var n int64
					fmt.Sscan(values[j], &n)
					out[key] = n
				}
			}
		}
	}
	return out
}

func since(before map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for k, v := range counters() {
		if d := v - before[k]; d != 0 {
			out[k] = d
		}
	}
	return out
}
