// Command wbbench is the measuring side of the WhaleBridge lab. It treats the
// tunnel as a black box: "target" plays the fixed service behind the device,
// "load" and "probe" play the applications in front of the access listener, and
// the remaining commands supervise, disturb and observe the three processes.
//
// Only the standard library is used, so one static file runs in every container.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"time"
)

// schema is stored in every result so that old files stay interpretable.
const schema = 1

type command struct {
	name, help string
	run        func([]string) error
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	commands := []command{
		{"target", "simulated service: echo, sink, source, WebSocket and delivery ledger", runTarget},
		{"load", "closed or scheduled load scenarios, prints one JSON result", runLoad},
		{"probe", "open-loop accounted requests plus long sessions for recovery tests, prints JSON lines", runProbe},
		{"soak", "long mixed workload, prints one JSON line per window", runSoak},
		{"sample", "CPU, RSS, descriptors, threads and optional Go runtime counters, prints JSON lines", runSample},
		{"watch", "polls the relay diagnosis and prints a JSON line on every change", runWatch},
		{"ready", "waits until the relay reports a filled idle pool", runReady},
		{"agent", "starts, signals and restarts the processes of one lab node", runAgent},
		{"ctl", "sends one command to an agent", runCtl},
		{"net", "applies the base netem shape of one lab network (Linux)", runNet},
		{"chaos", "runs a timed list of faults and logs exact timestamps", runChaos},
		{"link", "userspace latency proxy for the local mode without Docker", runLink},
		{"dialer", "carries loopback connections through a public address, wss://hub/t/…, for load, probe and soak", runDialer},
		{"version", "prints the tool version", func([]string) error {
			fmt.Println("wbbench schema", schema, runtime.GOOS, runtime.GOARCH, runtime.Version())
			return nil
		}},
	}
	if len(os.Args) > 1 {
		for _, c := range commands {
			if c.name != os.Args[1] {
				continue
			}
			err := c.run(os.Args[2:])
			if errors.Is(err, flag.ErrHelp) {
				return
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "wbbench", c.name+":", err)
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintln(os.Stderr, "usage: wbbench <command> [flags], every command accepts -h")
	for _, c := range commands {
		fmt.Fprintf(os.Stderr, "  %-8s %s\n", c.name, c.help)
	}
	os.Exit(2)
}

func newFlags(name string) *flag.FlagSet {
	return flag.NewFlagSet("wbbench "+name, flag.ContinueOnError)
}

// unixMS is the wall clock in milliseconds. All containers of a lab share one
// kernel clock, which makes timestamps from different nodes comparable.
func unixMS(t time.Time) float64 { return float64(t.UnixMicro()) / 1000 }

func ms(d time.Duration) float64 { return float64(d.Nanoseconds()) / 1e6 }

// untilEOF returns a channel that closes when stdin does. Killing a local
// "docker exec" does not stop the process inside the container, closing its
// stdin does.
func untilEOF(enabled bool) <-chan struct{} {
	done := make(chan struct{})
	if enabled {
		go func() {
			io.Copy(io.Discard, os.Stdin)
			close(done)
		}()
	}
	return done
}

// output opens the result destination, "-" or "" means stdout.
func output(path string) (io.WriteCloser, error) {
	if path == "" || path == "-" {
		return nopCloser{os.Stdout}, nil
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}
