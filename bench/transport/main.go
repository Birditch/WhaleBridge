// Command transport compares ways to carry many tunnel streams over a long,
// lossy path: one TLS connection per stream, multiplexing over TCP, and QUIC.
//
// It never touches WhaleBridge itself. See README.md for the method.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: transport agent|idle|drive|merge|repack|report|plan  (normally started by run.sh)")
		os.Exit(2)
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "agent": // controls the server container
		agentMain()
	case "idle": // keeps the client container alive between experiments
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
		<-stop
	case "drive": // runs one lane of an experiment
		driveMain(args)
	case "serve", "load", "open": // measured child processes, job on stdin
		map[string]func(){"serve": serveChild, "load": loadChild, "open": openChild}[os.Args[1]]()
	case "merge":
		mergeMain(args)
	case "repack":
		repackMain(args)
	case "report":
		reportMain(args)
	case "plan":
		planMain(args)
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}
