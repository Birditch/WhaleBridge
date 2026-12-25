package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// agent owns the processes of one lab node. Faults are injected through it, so
// every signal, exit and start has an exact timestamp from inside the lab
// instead of the unknown latency of a "docker exec" from the host.
type agent struct {
	mu     sync.Mutex
	procs  map[string]*process
	events *json.Encoder
}

type processSpec struct {
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Dir  string   `json:"dir"`
	Auto bool     `json:"auto"`
	Log  string   `json:"log"`
}

type process struct {
	processSpec
	cmd      *exec.Cmd
	done     chan struct{}
	started  time.Time
	exited   time.Time
	code     string
	expected bool
	starts   int
	crashes  int // exits nobody asked for
}

type agentRequest struct {
	Op      string  `json:"op"` // start, term, kill, wait, status, list
	Name    string  `json:"name"`
	Timeout float64 `json:"timeout_s,omitempty"`
}

type agentReply struct {
	Error     string       `json:"error,omitempty"`
	Name      string       `json:"name,omitempty"`
	T         float64      `json:"t"` // moment the operation took effect
	PID       int          `json:"pid,omitempty"`
	Running   bool         `json:"running"`
	Started   float64      `json:"started,omitempty"`
	Exited    float64      `json:"exited,omitempty"`
	Code      string       `json:"code,omitempty"`
	Starts    int          `json:"starts,omitempty"`
	Crashes   int          `json:"crashes,omitempty"`
	Processes []agentReply `json:"processes,omitempty"`
}

func runAgent(args []string) error {
	f := newFlags("agent")
	config := f.String("config", "", "JSON list of processes")
	sock := f.String("sock", "", "unix socket for ctl, sample and chaos")
	events := f.String("events", "", "append-only log of starts, signals and exits")
	parent := f.Bool("parent", false, "stop everything when stdin closes, protects the host from orphans")
	if err := f.Parse(args); err != nil {
		return err
	}
	raw, err := os.ReadFile(*config)
	if err != nil {
		return err
	}
	var specs []processSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return err
	}
	w, err := output(*events)
	if err != nil {
		return err
	}
	defer w.Close()
	a := &agent{procs: map[string]*process{}, events: json.NewEncoder(w)}
	for _, s := range specs {
		if s.Name == "" || len(s.Argv) == 0 || a.procs[s.Name] != nil {
			return errors.New("every process needs a unique name and a command")
		}
		a.procs[s.Name] = &process{processSpec: s}
	}
	os.Remove(*sock)
	l, err := net.Listen("unix", *sock)
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	for _, s := range specs {
		if s.Auto {
			if r := a.start(a.procs[s.Name]); r.Error != "" {
				return errors.New(s.Name + ": " + r.Error)
			}
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go a.answer(c)
		}
	}()
	select {
	case <-ctx.Done():
	case <-untilEOF(*parent):
	}
	a.shutdown()
	return nil
}

func (a *agent) event(kind string, p *process, at time.Time, more map[string]any) {
	line := map[string]any{"k": "agent", "ev": kind, "name": p.Name, "t": unixMS(at)}
	for k, v := range more {
		line[k] = v
	}
	a.events.Encode(line)
}

func (a *agent) answer(c net.Conn) {
	defer c.Close()
	var q agentRequest
	if json.NewDecoder(c).Decode(&q) != nil {
		return
	}
	json.NewEncoder(c).Encode(a.handle(q))
}

func (a *agent) handle(q agentRequest) agentReply {
	a.mu.Lock()
	p := a.procs[q.Name]
	a.mu.Unlock()
	if q.Op == "list" {
		a.mu.Lock()
		names := make([]string, 0, len(a.procs))
		for name := range a.procs {
			names = append(names, name)
		}
		a.mu.Unlock()
		slices.Sort(names)
		out := agentReply{T: unixMS(time.Now())}
		for _, name := range names {
			out.Processes = append(out.Processes, a.handle(agentRequest{Op: "status", Name: name}))
		}
		return out
	}
	if p == nil {
		return agentReply{Error: "unknown process " + q.Name}
	}
	switch q.Op {
	case "start":
		return a.start(p)
	case "term":
		return a.signal(p, syscall.SIGTERM)
	case "kill":
		return a.signal(p, syscall.SIGKILL)
	case "wait":
		a.mu.Lock()
		done := p.done
		a.mu.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(time.Duration(q.Timeout * float64(time.Second))):
				r := a.status(p)
				r.Error = "still running"
				return r
			}
		}
		return a.status(p)
	case "status":
		return a.status(p)
	}
	return agentReply{Error: "unknown operation " + q.Op}
}

func (a *agent) status(p *process) agentReply {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := agentReply{Name: p.Name, T: unixMS(time.Now()), Starts: p.starts, Crashes: p.crashes, Code: p.code}
	if !p.started.IsZero() {
		r.Started = unixMS(p.started)
	}
	if p.cmd != nil {
		r.Running, r.PID = true, p.cmd.Process.Pid
	} else if !p.exited.IsZero() {
		r.Exited = unixMS(p.exited)
	}
	return r
}

func (a *agent) start(p *process) agentReply {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.cmd != nil {
		return agentReply{Name: p.Name, Error: "already running"}
	}
	logs, err := os.OpenFile(p.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return agentReply{Name: p.Name, Error: err.Error()}
	}
	defer logs.Close()
	cmd := exec.Command(p.Argv[0], p.Argv[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = p.Dir, logs, logs
	// Runtime settings that keep this supervisor small must never leak into the
	// process under test.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GOMAXPROCS=") || strings.HasPrefix(kv, "GOGC=") || strings.HasPrefix(kv, "GOMEMLIMIT=")
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return agentReply{Name: p.Name, Error: err.Error()}
	}
	p.cmd, p.done, p.started, p.expected, p.code = cmd, make(chan struct{}), time.Now(), false, ""
	p.starts++
	a.event("start", p, p.started, map[string]any{"pid": cmd.Process.Pid})
	go func() {
		cmd.Wait()
		a.mu.Lock()
		defer a.mu.Unlock()
		p.exited, p.code, p.cmd = time.Now(), cmd.ProcessState.String(), nil
		if !p.expected {
			p.crashes++
		}
		a.event("exit", p, p.exited, map[string]any{"pid": cmd.Process.Pid, "code": p.code, "expected": p.expected})
		close(p.done)
	}()
	return agentReply{Name: p.Name, T: unixMS(p.started), PID: cmd.Process.Pid, Running: true, Started: unixMS(p.started)}
}

func (a *agent) signal(p *process, sig syscall.Signal) agentReply {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.cmd == nil {
		return agentReply{Name: p.Name, T: unixMS(time.Now()), Error: "not running"}
	}
	p.expected = true
	at := time.Now()
	err := p.cmd.Process.Signal(sig)
	a.event("signal", p, at, map[string]any{"pid": p.cmd.Process.Pid, "signal": sig.String()})
	r := agentReply{Name: p.Name, T: unixMS(at), PID: p.cmd.Process.Pid, Running: true}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

func (a *agent) shutdown() {
	a.mu.Lock()
	var running []*process
	for _, p := range a.procs {
		if p.cmd != nil {
			running = append(running, p)
		}
	}
	a.mu.Unlock()
	for _, p := range running {
		a.signal(p, syscall.SIGTERM)
	}
	limit := time.After(3 * time.Second)
	for _, p := range running {
		select {
		case <-p.done:
		case <-limit:
			// Draining builds may take 20 s. A lab teardown does not wait.
			for _, q := range running {
				a.signal(q, syscall.SIGKILL)
			}
			for _, q := range running {
				<-q.done
			}
			return
		}
	}
}

func askAgent(sock string, q agentRequest) (agentReply, error) {
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return agentReply{}, errors.New("agent is not reachable")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5*time.Second + time.Duration(q.Timeout*float64(time.Second))))
	if err := json.NewEncoder(c).Encode(q); err != nil {
		return agentReply{}, err
	}
	var r agentReply
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return agentReply{}, errors.New("agent gave no answer")
	}
	if r.Error != "" {
		return r, errors.New(q.Name + ": " + r.Error)
	}
	return r, nil
}

// matching expands a pattern such as "device*" to the names an agent knows.
func matching(sock, pattern string) ([]string, error) {
	if !strings.ContainsAny(pattern, "*?[") {
		return []string{pattern}, nil
	}
	all, err := askAgent(sock, agentRequest{Op: "list"})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range all.Processes {
		if ok, err := path.Match(pattern, p.Name); err != nil {
			return nil, err
		} else if ok {
			out = append(out, p.Name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no process matches %q", pattern)
	}
	return out, nil
}

// operate applies one operation to all matching processes. "stop" and
// "restart" are sequences: signal everything first, then wait for each exit.
func operate(sock, op, pattern string, timeout time.Duration) ([]agentReply, error) {
	names, err := matching(sock, pattern)
	if err != nil {
		return nil, err
	}
	each := func(op string) ([]agentReply, error) {
		var out []agentReply
		var failed []error
		for _, name := range names {
			r, err := askAgent(sock, agentRequest{Op: op, Name: name, Timeout: timeout.Seconds()})
			out = append(out, r)
			failed = append(failed, err)
		}
		return out, errors.Join(failed...)
	}
	switch op {
	case "stop", "destroy", "restart":
		sig := "term"
		if op == "destroy" {
			sig = "kill"
		}
		running := names[:0:0]
		for _, name := range names {
			if s, err := askAgent(sock, agentRequest{Op: "status", Name: name}); err != nil {
				return nil, err
			} else if s.Running {
				running = append(running, name)
			}
		}
		all := names
		names = running
		if _, err := each(sig); err != nil {
			return nil, err
		}
		out, err := each("wait")
		names = all
		if err != nil || op != "restart" {
			return out, err
		}
		return each("start")
	}
	return each(op)
}

func runCtl(args []string) error {
	f := newFlags("ctl")
	sock := f.String("sock", "/run/wb/agent.sock", "agent socket")
	timeout := f.Duration("timeout", 40*time.Second, "limit while waiting for an exit")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() < 1 {
		return errors.New("usage: ctl list | ctl start|term|kill|wait|status|stop|destroy|restart NAME...")
	}
	op := f.Arg(0)
	if op == "list" {
		r, err := askAgent(*sock, agentRequest{Op: "list"})
		if err != nil {
			return err
		}
		return writeJSON(nopCloser{os.Stdout}, r.Processes)
	}
	var all []agentReply
	for _, pattern := range f.Args()[1:] {
		r, err := operate(*sock, op, pattern, *timeout)
		if err != nil {
			log.Print(err)
			return errors.New("operation failed")
		}
		all = append(all, r...)
	}
	return writeJSON(nopCloser{os.Stdout}, all)
}
