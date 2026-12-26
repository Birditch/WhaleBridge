// Command natpeer is what talks through the tunnel in the NAT lab: "echo"
// plays the service behind the device, over TCP and UDP, and "ask" and "hold"
// play the application in front of the access side. They treat the tunnel as
// a black box and print what they saw as JSON.
//
// Only the standard library is used, so one static file runs in every
// container.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: natpeer echo|ask|hold [options]")
		os.Exit(2)
	}
	var e error
	switch os.Args[1] {
	case "echo":
		e = runEcho(os.Args[2:])
	case "ask":
		e = runAsk(os.Args[2:])
	case "hold":
		e = runHold(os.Args[2:])
	default:
		e = errors.New("unknown command " + os.Args[1])
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, "natpeer:", e)
		os.Exit(1)
	}
}

// runEcho sends back what it is sent, on a TCP and on a UDP port.
func runEcho(args []string) error {
	f := flag.NewFlagSet("echo", flag.ContinueOnError)
	tcp := f.String("tcp", "127.0.0.1:7001", "TCP address to listen on")
	udp := f.String("udp", "127.0.0.1:7002", "UDP address to listen on")
	if e := f.Parse(args); e != nil {
		return e
	}
	l, e := net.Listen("tcp", *tcp)
	if e != nil {
		return e
	}
	at, e := net.ResolveUDPAddr("udp", *udp)
	if e != nil {
		return e
	}
	pc, e := net.ListenUDP("udp", at)
	if e != nil {
		return e
	}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, e := pc.ReadFromUDPAddrPort(buf)
			if e != nil {
				return
			}
			_, _ = pc.WriteToUDPAddrPort(buf[:n], from)
		}
	}()
	for {
		c, e := l.Accept()
		if e != nil {
			return e
		}
		go func() {
			defer c.Close()
			_, _ = io.Copy(c, c)
		}()
	}
}

type leg struct {
	OK      bool    `json:"ok"`
	FirstMs float64 `json:"firstMs,omitempty"` // from the first attempt to the first answer
	Tries   int     `json:"tries,omitempty"`   // attempts it took to get that first answer
	P50Ms   float64 `json:"p50Ms,omitempty"`   // round trips after that
	MaxMs   float64 `json:"maxMs,omitempty"`
	Rounds  int     `json:"rounds,omitempty"`
	Lost    int     `json:"lost,omitempty"`
	Error   string  `json:"error,omitempty"`
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func summary(l *leg, took []time.Duration) {
	if len(took) == 0 {
		return
	}
	slices.Sort(took)
	l.P50Ms, l.MaxMs, l.Rounds = ms(took[len(took)/2]), ms(took[len(took)-1]), len(took)
}

// once sends a few bytes and waits for them to come back.
func once(c net.Conn, payload []byte, limit time.Duration) (time.Duration, error) {
	start := time.Now()
	_ = c.SetDeadline(start.Add(limit))
	if _, e := c.Write(payload); e != nil {
		return 0, e
	}
	got := make([]byte, len(payload))
	if _, e := io.ReadFull(c, got); e != nil {
		return 0, e
	}
	if string(got) != string(payload) {
		return 0, errors.New("answer differs from what was sent")
	}
	return time.Since(start), nil
}

// askTCP connects until a first answer comes back, then measures round trips
// on that connection.
func askTCP(addr string, rounds int, wait time.Duration) (l leg) {
	begun := time.Now()
	payload := []byte("natlab-round-trip-over-tcp")
	for time.Since(begun) < wait {
		l.Tries++
		c, e := net.DialTimeout("tcp", addr, 2*time.Second)
		if e != nil {
			l.Error = e.Error()
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if _, e = once(c, payload, min(wait, 20*time.Second)); e != nil {
			l.Error = e.Error()
			c.Close()
			time.Sleep(100 * time.Millisecond)
			continue
		}
		l.OK, l.Error, l.FirstMs = true, "", ms(time.Since(begun))
		var took []time.Duration
		for range rounds {
			d, e := once(c, payload, 5*time.Second)
			if e != nil {
				l.Lost++
				l.Error = e.Error()
				break
			}
			took = append(took, d)
			time.Sleep(10 * time.Millisecond)
		}
		c.Close()
		summary(&l, took)
		return l
	}
	return l
}

// askUDP sends datagrams until a first one comes back, then measures round
// trips.
func askUDP(addr string, rounds int, wait time.Duration) (l leg) {
	c, e := net.Dial("udp", addr)
	if e != nil {
		l.Error = e.Error()
		return l
	}
	defer c.Close()
	begun := time.Now()
	n := 0
	one := func(limit time.Duration) (time.Duration, error) {
		n++
		payload := fmt.Appendf(nil, "natlab-datagram-%06d", n)
		start := time.Now()
		if _, e := c.Write(payload); e != nil {
			return 0, e
		}
		got := make([]byte, 2048)
		for {
			_ = c.SetReadDeadline(start.Add(limit))
			k, e := c.Read(got)
			if e != nil {
				return 0, e
			}
			if string(got[:k]) == string(payload) { // an answer to an earlier one may still arrive
				return time.Since(start), nil
			}
		}
	}
	for time.Since(begun) < wait {
		l.Tries++
		if _, e := one(500 * time.Millisecond); e != nil {
			l.Error = e.Error()
			continue
		}
		l.OK, l.Error, l.FirstMs = true, "", ms(time.Since(begun))
		break
	}
	if !l.OK {
		return l
	}
	var took []time.Duration
	for range rounds {
		d, e := one(time.Second)
		if e != nil {
			l.Lost++
			continue
		}
		took = append(took, d)
		time.Sleep(10 * time.Millisecond)
	}
	summary(&l, took)
	return l
}

func runAsk(args []string) error {
	f := flag.NewFlagSet("ask", flag.ContinueOnError)
	tcp := f.String("tcp", "", "TCP address to connect to")
	udp := f.String("udp", "", "UDP address to send to")
	rounds := f.Int("n", 30, "round trips to measure after the first answer")
	wait := f.Duration("wait", 20*time.Second, "how long to try for a first answer")
	if e := f.Parse(args); e != nil {
		return e
	}
	out := map[string]leg{}
	if *tcp != "" {
		out["tcp"] = askTCP(*tcp, *rounds, *wait)
	}
	if *udp != "" {
		out["udp"] = askUDP(*udp, *rounds, *wait)
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

// runHold keeps one TCP connection and sends a round trip over it every so
// often, for as long as told. It prints a line when the connection is made
// and one when it ends: by itself at the end of the time, or broken before.
func runHold(args []string) error {
	f := flag.NewFlagSet("hold", flag.ContinueOnError)
	tcp := f.String("tcp", "", "TCP address to connect to")
	span := f.Duration("for", 30*time.Second, "how long to hold the connection")
	every := f.Duration("every", 200*time.Millisecond, "pause between round trips")
	if e := f.Parse(args); e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	c, e := net.DialTimeout("tcp", *tcp, 5*time.Second)
	if e != nil {
		return e
	}
	defer c.Close()
	begun := time.Now()
	rounds := 0
	if _, e = once(c, []byte("natlab-held"), 20*time.Second); e != nil {
		return e
	}
	_ = enc.Encode(map[string]any{"event": "held", "at": time.Now().UTC().Format(time.RFC3339Nano)})
	for time.Since(begun) < *span {
		time.Sleep(*every)
		if _, e = once(c, []byte("natlab-held"), 30*time.Second); e != nil {
			return enc.Encode(map[string]any{"event": "broken", "afterMs": ms(time.Since(begun)), "rounds": rounds, "error": e.Error(), "at": time.Now().UTC().Format(time.RFC3339Nano)})
		}
		rounds++
	}
	return enc.Encode(map[string]any{"event": "kept", "afterMs": ms(time.Since(begun)), "rounds": rounds})
}
