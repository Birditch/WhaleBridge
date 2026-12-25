package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	agentPort = "7000"
	dataPort  = "7001"
	// Same unprivileged identity as the relay container: the measured processes
	// have no capabilities, only the agent and the driver may touch tc.
	worker = 65532
)

// child is one measured process, started from the same binary.
type child struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	errs bytes.Buffer
	dead chan struct{}
}

func spawn(name string, job Job) (*child, error) {
	c := &child{cmd: exec.Command("/proc/self/exe", name), dead: make(chan struct{})}
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: worker, Gid: worker}}
	c.cmd.Env = append(os.Environ(), "QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING=true")
	if !job.Spec.Net.Offload {
		c.cmd.Env = append(c.cmd.Env, "QUIC_GO_DISABLE_GSO=true")
	}
	c.cmd.Stderr = &c.errs
	var err error
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	// An explicit pipe keeps buffered output readable after the process ended.
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.cmd.Stdout, c.out = w, bufio.NewReaderSize(r, 1<<20)
	if err = c.cmd.Start(); err != nil {
		return nil, err
	}
	w.Close()
	go func() { c.cmd.Wait(); close(c.dead) }()
	return c, json.NewEncoder(c.in).Encode(job)
}

func (c *child) line(limit time.Duration) (string, error) {
	timer := time.AfterFunc(limit, func() { c.cmd.Process.Kill() })
	defer timer.Stop()
	s, err := c.out.ReadString('\n')
	if err != nil {
		<-c.dead
		return "", fmt.Errorf("child ended: %w: %s", err, strings.TrimSpace(c.errs.String()))
	}
	return s, nil
}

func (c *child) stop() string {
	c.cmd.Process.Kill()
	<-c.dead
	return strings.TrimSpace(c.errs.String())
}

// Side is everything one container reports about a run.
type Side struct {
	Usage    Usage            `json:"usage"`
	Link     Link             `json:"link"`
	Counters map[string]int64 `json:"counters,omitempty"`
}

// StopReply closes a run on the server side.
type StopReply struct {
	Side
	UpBytes int64    `json:"up_bytes"`
	Outages []Window `json:"outages,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

// agent controls the server container on behalf of the driver. It is reachable
// on the internal benchmark network only.
type agent struct {
	mu      sync.Mutex
	run     *child
	before  map[string]int64
	outages chan StopReply
}

func (a *agent) start(job Job) error {
	if a.run != nil {
		a.run.stop()
		a.run = nil
	}
	job.Spec.Net.clear()
	c, err := spawn("serve", job)
	if err != nil {
		return err
	}
	if s, err := c.line(10 * time.Second); err != nil || s != "READY\n" {
		c.stop()
		return errors.Join(errors.New("server not ready"), err)
	}
	a.run, a.before, a.outages = c, counters(), nil
	return job.Spec.Net.apply(job.Spec.Seed * 2)
}

func (a *agent) stop(w Window) (*StopReply, error) {
	if a.run == nil {
		return nil, errors.New("nothing is running")
	}
	link, count := readLink(), since(a.before)
	(Net{}).clear()
	var out ServeOut
	err := json.NewEncoder(a.run.in).Encode(w)
	if err == nil {
		var s string
		if s, err = a.run.line(10 * time.Second); err == nil {
			err = json.Unmarshal([]byte(s), &out)
		}
	}
	text := a.run.stop()
	a.run = nil
	if err != nil {
		return nil, err
	}
	r := &StopReply{Side: Side{out.Usage, link, count}, UpBytes: out.UpBytes}
	if text != "" {
		r.Errors = append(r.Errors, text)
	}
	if a.outages != nil {
		done := <-a.outages
		r.Outages, r.Errors = done.Outages, append(r.Errors, done.Errors...)
	}
	return r, nil
}

// pin replaces the learned neighbour entry with a permanent one. Address
// resolution would otherwise fail during a blackhole and add a delay that a
// routed path does not have.
func pin(ip string, aliases ...string) error {
	if _, err := command("ping", "-c", "2", "-i", "0.2", ip); err != nil {
		return err
	}
	hw, err := neighbour(ip)
	if err != nil {
		return err
	}
	for _, a := range append(aliases, ip) {
		if _, err := command("ip", "neigh", "replace", a, "lladdr", hw, "nud", "permanent", "dev", dev); err != nil {
			return err
		}
	}
	return nil
}

func neighbour(ip string) (hw string, err error) {
	text, err := command("ip", "neigh", "show", ip, "dev", dev)
	if err != nil {
		return "", err
	}
	f := strings.Fields(text)
	for i := range len(f) - 1 {
		if f[i] == "lladdr" {
			return f[i+1], nil
		}
	}
	return "", fmt.Errorf("no neighbour entry for %s: %q", ip, text)
}

func handle[In, Out any](a *agent, f func(In, *http.Request) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		var in In
		err := json.NewDecoder(r.Body).Decode(&in)
		var out Out
		if err == nil {
			out, err = f(in, r)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(out)
	}
}

func agentMain() {
	a := &agent{}
	type none struct{}
	http.HandleFunc("/start", handle(a, func(job Job, _ *http.Request) (none, error) { return none{}, a.start(job) }))
	http.HandleFunc("/stop", handle(a, func(w Window, _ *http.Request) (*StopReply, error) { return a.stop(w) }))
	http.HandleFunc("/outage", handle(a, func(o Outage, _ *http.Request) (none, error) {
		done := make(chan StopReply, 1)
		a.outages = done
		go func() {
			actual, err := o.run()
			r := StopReply{Outages: actual}
			if err != nil {
				r.Errors = []string{err.Error()}
			}
			done <- r
		}()
		return none{}, nil
	}))
	http.HandleFunc("/shape", handle(a, func(s Spec, _ *http.Request) (none, error) {
		if s.Net.Name == "" {
			s.Net.clear()
			return none{}, nil
		}
		return none{}, s.Net.apply(s.Seed * 2)
	}))
	http.HandleFunc("/pin", handle(a, func(aliases []string, r *http.Request) (none, error) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return none{}, err
		}
		return none{}, pin(ip, aliases...)
	}))
	fatal(http.ListenAndServe(":"+agentPort, nil))
}
