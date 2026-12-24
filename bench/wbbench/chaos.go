package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// shape is the remembered netem setting of one lab network, stored by "net"
// so that "chaos" can darken the link and later restore exactly the same
// conditions. Only interfaces inside the current network namespace exist here.
type shape struct {
	Tag  string `json:"tag"`
	CIDR string `json:"cidr"`
	Dev  string `json:"dev"`
	IP   string `json:"ip"`
	Base string `json:"base"` // netem arguments, empty = no shaping
	Dark string `json:"dark"` // same delay and limit with loss 100%
}

func deviceFor(cidr string) (dev, ip string, err error) {
	_, want, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", "", err
	}
	all, err := net.Interfaces()
	if err != nil {
		return "", "", err
	}
	for _, i := range all {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && want.Contains(n.IP) {
				return i.Name, n.IP.String(), nil
			}
		}
	}
	return "", "", fmt.Errorf("no interface inside %s", cidr)
}

func tool(name string, args ...string) (string, error) {
	b, err := exec.Command(name, args...).CombinedOutput()
	out := strings.TrimSpace(string(b))
	if err != nil {
		return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, out)
	}
	return out, nil
}

// netem applies a setting and reads it back. "change" and "replace" keep the
// packets already queued, but also every attribute the new setting does not
// mention: a bandwidth limit would silently outlive its test. Therefore the
// rate is always given.
func (s shape) netem(verb, spec string) error {
	args := append([]string{"qdisc", verb, "dev", s.Dev, "root", "netem"}, strings.Fields(spec)...)
	if verb != "add" && !slices.Contains(args, "rate") {
		args = append(args, "rate", "0bit")
	}
	if _, err := tool("tc", args...); err != nil {
		return err
	}
	shown, err := s.shown()
	if err != nil {
		return err
	}
	return sameNetem(spec, shown)
}

func (s shape) shown() (string, error) {
	return tool("tc", "qdisc", "show", "dev", s.Dev, "root")
}

// sameNetem compares which impairments were requested and which are active.
func sameNetem(want, shown string) error {
	a, b := strings.Fields(want), strings.Fields(shown)
	for _, word := range []string{"delay", "loss", "rate", "duplicate", "corrupt", "reorder"} {
		if slices.Contains(a, word) != slices.Contains(b, word) {
			return fmt.Errorf("the active netem setting differs from the requested one in %q: %s", word, shown)
		}
	}
	return nil
}

func (s shape) path(dir string) string { return filepath.Join(dir, s.Tag+".json") }

func loadShape(dir, tag string) (shape, error) {
	s := shape{Tag: tag}
	b, err := os.ReadFile(s.path(dir))
	if err != nil {
		return s, fmt.Errorf("network %q was not prepared with the net command", tag)
	}
	return s, json.Unmarshal(b, &s)
}

func runNet(args []string) error {
	f := newFlags("net")
	s := shape{}
	f.StringVar(&s.Tag, "tag", "", "short network name used by chaos steps")
	f.StringVar(&s.CIDR, "cidr", "", "subnet that identifies the interface")
	f.StringVar(&s.Base, "base", "", "netem arguments of the normal state, empty removes shaping")
	f.StringVar(&s.Dark, "dark", "", "netem arguments of a blackhole, default: loss 100%")
	dir := f.String("dir", "/run/wb/net", "state directory")
	segments := f.Bool("mtu-packets", true, "limit TCP segments to one MTU, so that loss and queue limits count wire packets instead of 64 KiB aggregates")
	if err := f.Parse(args); err != nil {
		return err
	}
	if s.Tag == "" {
		return errors.New("tag is required")
	}
	if s.Dark == "" {
		s.Dark = "loss 100%"
	}
	var err error
	if s.Dev, s.IP, err = deviceFor(s.CIDR); err != nil {
		return err
	}
	if *segments {
		if _, err = tool("ip", "link", "set", "dev", s.Dev, "gso_max_segs", "1"); err != nil {
			return err
		}
	}
	tool("tc", "qdisc", "del", "dev", s.Dev, "clsact") // left over from a blackhole
	tool("tc", "qdisc", "del", "dev", s.Dev, "root")
	if s.Base != "" {
		if err = s.netem("add", s.Base); err != nil {
			return err
		}
	}
	if err = os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(s)
	if err = os.WriteFile(s.path(*dir), b, 0o600); err != nil {
		return err
	}
	shown, err := s.shown()
	if err != nil {
		return err
	}
	return writeJSON(nopCloser{os.Stdout}, map[string]any{"tag": s.Tag, "dev": s.Dev, "qdisc": shown})
}

// darken drops packets silently. The local stack believes they were sent,
// which is what a dead middlebox or an unplugged uplink behind a router does.
//
// Every direction except "ip" swallows ARP as well. The neighbour entry of the
// peer then expires during a long blackhole, and afterwards the first packets
// wait for the kernel's next ARP request, which it repeats once per second.
// A fault behind the first router never does that: the router keeps answering.
// "ip" drops IP packets only, in both directions, and stands for that case.
func (s shape) darken(direction string) error {
	if direction == "ip" {
		for _, args := range [][]string{
			{"qdisc", "add", "dev", s.Dev, "clsact"},
			{"filter", "add", "dev", s.Dev, "ingress", "protocol", "ip", "matchall", "action", "drop"},
			// "trap" and not "drop", see withoutOldFlows.
			{"filter", "add", "dev", s.Dev, "egress", "protocol", "ip", "matchall", "action", "trap"},
		} {
			if _, err := tool("tc", args...); err != nil {
				return err
			}
		}
		return nil
	}
	if direction == "" || direction == "both" || direction == "egress" {
		verb := "change"
		if s.Base == "" {
			verb = "replace"
		}
		if err := s.netem(verb, s.Dark); err != nil {
			return err
		}
	}
	if direction == "" || direction == "both" || direction == "ingress" {
		if _, err := tool("tc", "qdisc", "add", "dev", s.Dev, "clsact"); err != nil {
			return err
		}
		if _, err := tool("tc", "filter", "add", "dev", s.Dev, "ingress", "matchall", "action", "drop"); err != nil {
			return err
		}
	}
	return nil
}

func (s shape) heal() error {
	tool("tc", "qdisc", "del", "dev", s.Dev, "clsact")
	if s.Base == "" {
		_, err := tool("tc", "qdisc", "del", "dev", s.Dev, "root")
		return err
	}
	return s.netem("change", s.Base)
}

// renumber gives new connections another source address and silently kills all
// flows of the old one, in both directions. That is what remains after a home
// router lost its NAT table or got a new public address: every process is
// alive, new connections work, old ones never hear anything again.
func (s shape) renumber() error {
	_, next, err := s.addresses()
	if err != nil {
		return err
	}
	source, _, _ := strings.Cut(next, "/")
	return s.withoutOldFlows([][]string{
		{"ip", "addr", "add", next, "dev", s.Dev},
		{"ip", "route", "replace", s.CIDR, "dev", s.Dev, "scope", "link", "src", source},
	})
}

// silence kills the TCP flows that exist at this moment, silently and in both
// directions, and changes nothing else: the address stays and new connections
// work. That is a router whose public address changed or a firewall that lost
// its state, seen from a machine behind it. For the peer it is the same as
// renumber. Here it leaves no trace at all, whereas renumber adds an address
// that a program watching its interfaces takes for a change of network.
//
// The flows are told apart by their local port, so a new connection that
// happens to get the port of an old one would be swallowed too.
func (s shape) silence() (int, error) {
	listed, err := tool("ss", "-H", "-t", "-n", "src", s.IP)
	if err != nil {
		return 0, err
	}
	ports := map[string]bool{}
	for _, line := range strings.Split(listed, "\n") {
		// State Recv-Q Send-Q Local:Port Peer:Port
		if f := strings.Fields(line); len(f) >= 5 {
			if _, port, e := net.SplitHostPort(f[3]); e == nil {
				ports[port] = true
			}
		}
	}
	batch := &strings.Builder{}
	fmt.Fprintf(batch, "qdisc add dev %s clsact\n", s.Dev)
	for port := range ports {
		// The offsets of "ip sport" and "ip dport" hold for headers without
		// options, which is all the lab sends.
		fmt.Fprintf(batch, "filter add dev %s ingress protocol ip u32 match ip dst %s/32 match ip protocol 6 0xff match ip dport %s 0xffff action drop\n", s.Dev, s.IP, port)
		fmt.Fprintf(batch, "filter add dev %s egress protocol ip u32 match ip src %s/32 match ip protocol 6 0xff match ip sport %s 0xffff action trap\n", s.Dev, s.IP, port)
	}
	// One call, so that the flows fall silent together.
	c := exec.Command("tc", "-batch", "-")
	c.Stdin = strings.NewReader(batch.String())
	if out, err := c.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("tc -batch: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return len(ports), nil
}

// readdress moves the machine to another network: its old address is gone, as
// after a change from Wi-Fi to a hotspot. For the peer this looks exactly like
// renumber, but here the local system has a chance to notice.
func (s shape) readdress() error {
	old, next, err := s.addresses()
	if err != nil {
		return err
	}
	// In this order, deleting a primary address takes the others with it.
	return s.withoutOldFlows([][]string{
		{"ip", "addr", "del", old, "dev", s.Dev},
		{"ip", "addr", "add", next, "dev", s.Dev},
	})
}

func (s shape) addresses() (old, next string, err error) {
	_, subnet, err := net.ParseCIDR(s.CIDR)
	if err != nil {
		return "", "", err
	}
	ip := net.ParseIP(s.IP).To4()
	ip[3]++
	if !subnet.Contains(ip) {
		return "", "", errors.New("no spare address in the subnet")
	}
	ones, _ := subnet.Mask.Size()
	return fmt.Sprintf("%s/%d", s.IP, ones), fmt.Sprintf("%s/%d", ip, ones), nil
}

// withoutOldFlows silences the old address in both directions first, so that
// neither side learns about the change from a reset or an ICMP message.
//
// The egress action must be "trap", which swallows a packet and reports it as
// sent. "drop" tells the local TCP about every loss. It takes that for a full
// local queue, tries again each 500 ms and closes the connection after 15
// attempts, about 8 s. A router that forgot a flow gives no such hint.
func (s shape) withoutOldFlows(then [][]string) error {
	for _, args := range append([][]string{
		{"tc", "qdisc", "add", "dev", s.Dev, "clsact"},
		{"tc", "filter", "add", "dev", s.Dev, "ingress", "protocol", "ip", "u32", "match", "ip", "dst", s.IP + "/32", "action", "drop"},
		{"tc", "filter", "add", "dev", s.Dev, "egress", "protocol", "ip", "u32", "match", "ip", "src", s.IP + "/32", "action", "trap"},
	}, then...) {
		if _, err := tool(args[0], args[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// original undoes renumber, readdress and silence. It is safe to call when
// nothing was changed.
func (s shape) original() error {
	tool("tc", "qdisc", "del", "dev", s.Dev, "clsact")
	old, next, err := s.addresses()
	if err != nil {
		return err
	}
	// The new address goes first. While it is the primary one, the old address
	// would only be added as its dependent and disappear together with it.
	tool("ip", "addr", "del", next, "dev", s.Dev)
	for _, args := range [][]string{
		{"ip", "addr", "replace", old, "dev", s.Dev},
		{"ip", "route", "replace", s.CIDR, "dev", s.Dev, "scope", "link", "src", s.IP},
	} {
		if _, err := tool(args[0], args[1:]...); err != nil {
			return err
		}
	}
	return nil
}

func runChaos(args []string) error {
	f := newFlags("chaos")
	sock := f.String("sock", "/run/wb/agent.sock", "agent socket")
	dir := f.String("dir", "/run/wb/net", "state directory of the net command")
	f.Usage = func() {
		fmt.Fprint(f.Output(), `usage: wbbench chaos [flags] STEP...
  mark:NAME            log a named moment
  wait:DURATION
  start|term|kill:NAME NAME may be a pattern such as device*
  stop:NAME            SIGTERM and wait for the exit
  dark:TAG[:egress|ingress|both]   drop packets silently, ARP included
  dark:TAG:ip          drop IP packets silently in both directions, ARP passes:
                       a blackhole behind the first router
  down:TAG, up:TAG     take the interface down, local calls fail at once
  heal:TAG             restore the prepared netem shape
  shape:TAG:ARGUMENTS  temporary netem arguments
  renumber:TAG         new connections get another source address, flows of the
                       old one die silently, as after a NAT table loss
  readdress:TAG        the same, and the old address is removed from this host,
                       as after switching to another network
  silence:TAG          the flows that exist now die silently and nothing else
                       changes: the address stays, new connections work
  original:TAG         undo renumber, readdress or silence
  forget:TAG           destroy the kernel's sockets on that interface address,
                       as a power loss would: no FIN is retransmitted later
`)
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() == 0 {
		return errors.New("no steps given")
	}
	for _, step := range f.Args() {
		begin := time.Now()
		detail, err := chaosStep(*sock, *dir, step)
		line := map[string]any{"k": "chaos", "step": step, "begin": unixMS(begin), "t": unixMS(time.Now())}
		if detail != nil {
			line["detail"] = detail
		}
		if err != nil {
			line["error"] = err.Error()
		}
		writeJSON(nopCloser{os.Stdout}, line)
		if err != nil {
			return errors.New("step " + step + " failed")
		}
	}
	return nil
}

func chaosStep(sock, dir, step string) (any, error) {
	p := strings.SplitN(step, ":", 3)
	if len(p) < 2 {
		return nil, errors.New("a step looks like verb:argument")
	}
	switch p[0] {
	case "mark":
		return nil, nil
	case "wait":
		d, err := time.ParseDuration(p[1])
		time.Sleep(d)
		return nil, err
	case "start", "term", "kill", "stop":
		return operate(sock, p[0], p[1], 40*time.Second)
	}
	s, err := loadShape(dir, p[1])
	if err != nil {
		return nil, err
	}
	switch p[0] {
	case "dark":
		direction := ""
		if len(p) == 3 {
			direction = p[2]
		}
		return nil, s.darken(direction)
	case "heal":
		return nil, s.heal()
	case "renumber":
		return nil, s.renumber()
	case "readdress":
		return nil, s.readdress()
	case "original":
		return nil, s.original()
	case "silence":
		n, err := s.silence()
		return map[string]int{"flows": n}, err
	case "down", "up":
		_, err := tool("ip", "link", "set", "dev", s.Dev, p[0])
		return nil, err
	case "shape":
		if len(p) != 3 {
			return nil, errors.New("shape needs netem arguments")
		}
		return nil, s.netem("replace", p[2])
	case "forget":
		killed, err := tool("ss", "-K", "-H", "-t", "-n", "src", s.IP)
		if err != nil {
			return nil, err
		}
		left, err := tool("ss", "-H", "-t", "-n", "src", s.IP)
		count := func(text string) int {
			if text == "" {
				return 0
			}
			return len(strings.Split(text, "\n"))
		}
		return map[string]int{"destroyed": count(killed), "left": count(left)}, err
	}
	return nil, fmt.Errorf("unknown step %q", p[0])
}
