package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestQuantileIsNearestRank(t *testing.T) {
	row := make([]float64, 100)
	for i := range row {
		row[i] = float64(i + 1)
	}
	for p, want := range map[float64]float64{.5: 50, .95: 95, .99: 99, 1: 100, .001: 1} {
		if got := quantile(row, p); got != want {
			t.Errorf("p%v of 1..100 = %v, want %v", p, got, want)
		}
	}
	// ceil(0.95*24) = 23, the rule documented for the older measurements.
	if got := quantile(row[:24], .95); got != 23 {
		t.Errorf("p95 of 24 values = item %v, want 23", got)
	}
	if got := quantile([]float64{7}, .99); got != 7 {
		t.Errorf("single value = %v", got)
	}
	if got := summarize([]float64{3, 1, 2}); got.P50 != 2 || got.Max != 3 || got.N != 3 {
		t.Errorf("unsorted input: %+v", got)
	}
}

func TestHeaderRoundTrip(t *testing.T) {
	id := ident{0xdeadbeef, 7, 1 << 31}
	b := header(modeRecord, id, 4096)
	if len(b) != headerSize {
		t.Fatalf("header has %d bytes", len(b))
	}
	mode, got, size, err := parseHeader(b)
	if err != nil || mode != modeRecord || got != id || size != 4096 {
		t.Fatalf("%c %v %d %v", mode, got, size, err)
	}
	b[20] = 'x'
	if _, _, _, err = parseHeader(b); err == nil {
		t.Fatal("damaged header accepted")
	}
}

func TestCheckerFindsEveryKindOfDamage(t *testing.T) {
	data := make([]byte, 3*blockSize+100)
	fill(data, 0)
	pieces := func(b []byte) bool {
		k := checker{}
		for step := 1; len(b) > 0; step = step*3 + 1 {
			n := min(step, len(b))
			if !k.check(b[:n]) {
				return false
			}
			b = b[n:]
		}
		return true
	}
	if !pieces(data) {
		t.Fatal("intact stream rejected")
	}
	lost := append(bytes.Clone(data[:5000]), data[5001:]...)
	repeated := append(bytes.Clone(data[:blockSize]), data[:2*blockSize]...)
	swapped := bytes.Clone(data)
	copy(swapped, data[blockSize:2*blockSize])
	copy(swapped[blockSize:], data[:blockSize])
	flipped := bytes.Clone(data)
	flipped[2*blockSize+9] ^= 1
	for name, b := range map[string][]byte{"lost byte": lost, "repeated block": repeated, "swapped blocks": swapped, "flipped bit": flipped} {
		if pieces(b) {
			t.Error(name, "not noticed")
		}
	}
}

func TestLedgerCountsReplaysAcrossRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ledger")
	l, err := openLedger(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range []uint64{0, 1, 3, 3} {
		l.begin(ident{1, 0, seq})
		l.complete(ident{1, 0, seq}, 64)
	}
	l.broken(ident{1, 0, 3}, 10)
	// Reopen without closing: a killed process does not close either.
	f, _ := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	io.WriteString(f, "H 00000001000") // torn line
	f.Close()
	again, err := openLedger(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, book := range map[string]*ledger{"live": l, "restored": again} {
		r := book.export("00000001").Runs["00000001"]["0"]
		if r.Unique != 3 || r.Duplicates != 1 || len(r.Repeated) != 1 || r.Repeated[0] != 3 || r.Next != 4 || r.Partial != 1 || r.Bytes != 256 {
			t.Errorf("%s: %+v", name, r)
		}
		if len(r.Missing) != 1 || r.Missing[0] != [2]uint64{2, 3} {
			t.Errorf("%s: missing %v", name, r.Missing)
		}
	}
	if len(l.export("00000002").Runs) != 0 {
		t.Error("foreign run exported")
	}
}

func TestWebSocketFrames(t *testing.T) {
	// Accept value from RFC 6455 section 1.3.
	if got := acceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatal(got)
	}
	for _, n := range []int{0, 1, 125, 126, 65535, 65536} {
		for _, masked := range []bool{true, false} {
			var b bytes.Buffer
			want := bytes.Repeat([]byte{'k'}, n)
			if err := writeFrame(&b, opBinary, want, masked); err != nil {
				t.Fatal(err)
			}
			if masked && n > 100 && bytes.Contains(b.Bytes(), want[:100]) {
				t.Error("client payload is not masked")
			}
			op, got, err := readFrame(bufio.NewReader(&b), masked)
			if err != nil || op != opBinary || !bytes.Equal(got, want) {
				t.Errorf("n=%d masked=%v: %v", n, masked, err)
			}
		}
	}
}

func TestClassify(t *testing.T) {
	_, refused := net.Dial("tcp", "127.0.0.1:1")
	for want, err := range map[string]error{"refused": refused, "eof": io.ErrUnexpectedEOF, "reset": syscall.ECONNRESET, "timeout": os.ErrDeadlineExceeded, "mismatch": errMismatch, "local": syscall.EADDRNOTAVAIL, "other": errors.New("x"), "": nil} {
		if got := classify(err); got != want {
			t.Errorf("%v = %q, want %q", err, got, want)
		}
	}
}

func startTarget(t *testing.T) (string, *target) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	book, _ := openLedger("")
	s := &target{ledger: book}
	go s.serve(l)
	return l.Addr().String(), s
}

// relayed forwards to the target through a middlebox that may misbehave.
func relayed(t *testing.T, dest string, up func(dst io.Writer, b []byte) error) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			a, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer a.Close()
				b, err := net.Dial("tcp", dest)
				if err != nil {
					return
				}
				defer b.Close()
				go func() {
					buf := make([]byte, 4096)
					for {
						n, err := a.Read(buf)
						if n > 0 && up(b, buf[:n]) != nil {
							a.Close()
							b.Close()
							return
						}
						if err != nil {
							b.(*net.TCPConn).CloseWrite()
							return
						}
					}
				}()
				io.Copy(a, b)
			}()
		}
	}()
	return l.Addr().String()
}

func play(t *testing.T, addr string, o loadOptions) loadResult {
	t.Helper()
	file := filepath.Join(t.TempDir(), "result.json")
	args := []string{"-addr", addr, "-out", file, "-scenario", o.scenario, "-duration", o.duration.String(), "-run", "0000abcd", "-raw", "-timeout", "2s"}
	set := func(name string, v int) {
		if v > 0 {
			args = append(args, "-"+name, itoa(v))
		}
	}
	set("c", o.concurrency)
	set("size", o.size)
	set("count", o.count)
	set("bursts", o.bursts)
	if o.interval > 0 {
		args = append(args, "-interval", o.interval.String())
	}
	args = append(args, "-quiet", "20ms", "-idle", "100ms")
	if err := runLoad(args); err != nil {
		t.Fatal(o.scenario, err)
	}
	var r loadResult
	b, _ := os.ReadFile(file)
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestEveryScenarioAgainstTheBareTarget(t *testing.T) {
	addr, s := startTarget(t)
	for _, o := range []loadOptions{
		{scenario: "short", concurrency: 4, count: 40, duration: time.Second},
		{scenario: "short", concurrency: 2, count: 4, size: 70000, duration: time.Second},
		{scenario: "burst", concurrency: 8, bursts: 2, duration: time.Second},
		{scenario: "keys", concurrency: 2, interval: 5 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "msgs", concurrency: 2, size: 256, interval: 2 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "ws", concurrency: 3, size: 200, interval: 10 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "bulk", concurrency: 1, size: 3, duration: 5 * time.Second},
		{scenario: "bulk", concurrency: 1, size: 100000, duration: 200 * time.Millisecond}, // ends by time
		{scenario: "duplex", concurrency: 1, duration: 200 * time.Millisecond},
		{scenario: "mixed", concurrency: 2, interval: 10 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "idle", concurrency: 2, duration: time.Second},
		{scenario: "halfclose", concurrency: 2, count: 2, size: 900, duration: 5 * time.Second},
	} {
		r := play(t, addr, o)
		if len(r.Components) == 0 {
			t.Fatal(o.scenario, "has no result")
		}
		for name, c := range r.Components {
			if c.Failed != 0 || c.OK == 0 || len(c.Raw) == 0 {
				t.Errorf("%s/%s: ok %d failed %d errors %v extra %v", o.scenario, name, c.OK, c.Failed, c.Errors, c.Extra)
			}
			if n := c.Extra["sessions"]; n != nil && int(n.(float64)) != max(o.concurrency, 1) {
				t.Errorf("%s/%s: %v sessions for %d workers", o.scenario, name, n, o.concurrency)
			}
			if broken := c.Extra["sessions_broken"]; broken != nil {
				t.Errorf("%s/%s: %v sessions broken", o.scenario, name, broken)
			}
		}
	}
	if s.ledger.stats.BadData != 0 {
		t.Error("target saw damaged data")
	}
}

// publicAddress plays the proxy and hub in front of a tunnel: TLS, a secret in
// the path that the service never sees, and the habit of ending an upgraded
// connection as soon as the client half-closes.
func publicAddress(t *testing.T, dest string) *dialer {
	t.Helper()
	hub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/t/secret")
		if !ok {
			http.Error(w, "no such address", http.StatusNotFound)
			return
		}
		far, err := net.Dial("tcp", dest)
		if err != nil {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		defer far.Close()
		near, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer near.Close()
		r.URL.Path, r.RequestURI = rest, ""
		head := &bytes.Buffer{}
		head.WriteString("GET " + r.URL.RequestURI() + " HTTP/1.1\r\nHost: " + r.Host + "\r\n")
		r.Header.Write(head)
		head.WriteString("\r\n")
		far.Write(head.Bytes())
		go func() {
			io.Copy(far, rw.Reader)
			far.Close()
			near.Close()
		}()
		io.Copy(near, far)
	}))
	t.Cleanup(hub.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	d := &dialer{host: "hub.test", addr: hub.Listener.Addr().String(), path: "/t/secret/raw", linger: 100 * time.Millisecond, timeout: 5 * time.Second,
		tls: hub.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), out: &bytes.Buffer{}}
	d.tls.ServerName, d.tls.NextProtos = "example.com", []string{"http/1.1"}
	d.listen = l.Addr().String()
	go d.serve(context.Background(), l)
	return d
}

func TestScenariosThroughAPublicAddress(t *testing.T) {
	addr, s := startTarget(t)
	d := publicAddress(t, addr)
	for _, o := range []loadOptions{
		{scenario: "short", concurrency: 4, count: 40, duration: time.Second},
		{scenario: "burst", concurrency: 8, bursts: 2, duration: time.Second},
		{scenario: "keys", concurrency: 2, interval: 5 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "msgs", concurrency: 2, size: 256, interval: 2 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "ws", concurrency: 3, size: 200, interval: 10 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "bulk", concurrency: 1, size: 3, duration: 5 * time.Second},
		{scenario: "bulk", concurrency: 1, size: 100000, duration: 200 * time.Millisecond}, // ends by time
		{scenario: "duplex", concurrency: 1, duration: 200 * time.Millisecond},
		{scenario: "mixed", concurrency: 2, interval: 10 * time.Millisecond, duration: 200 * time.Millisecond},
		{scenario: "idle", concurrency: 2, duration: time.Second},
	} {
		r := play(t, d.listen, o)
		if len(r.Components) == 0 {
			t.Fatal(o.scenario, "has no result")
		}
		for name, c := range r.Components {
			if c.Failed != 0 || c.OK == 0 {
				t.Errorf("%s/%s: ok %d failed %d errors %v extra %v", o.scenario, name, c.OK, c.Failed, c.Errors, c.Extra)
			}
			if broken := c.Extra["sessions_broken"]; broken != nil {
				t.Errorf("%s/%s: %v sessions broken", o.scenario, name, broken)
			}
		}
	}
	if s.ledger.stats.BadData != 0 {
		t.Error("target saw damaged data")
	}
	if d.opened.Load() == 0 || d.refused.Load() != 0 {
		t.Errorf("%d carried, %d refused", d.opened.Load(), d.refused.Load())
	}
	noted := func() string {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.out.(*bytes.Buffer).String()
	}
	var first dialed
	line, _, _ := strings.Cut(noted(), "\n")
	if json.Unmarshal([]byte(line), &first) != nil || first.Status != 101 || first.TLS <= 0 || first.Upgrade <= 0 {
		t.Errorf("timings start with %q", line)
	}

	// An address that refuses is a failed request for the lab client, not a hang.
	wrong := publicAddress(t, addr)
	wrong.path = "/t/wrong/raw"
	l := newClient(wrong.listen, 0xabcd, 2*time.Second)
	if _, err := l.request(context.Background(), l.next(1), headerSize); err == nil || wrong.refused.Load() != 1 {
		t.Errorf("refused address: error %v, %d refused", err, wrong.refused.Load())
	}
	wrong.mu.Lock()
	defer wrong.mu.Unlock()
	if text := wrong.out.(*bytes.Buffer).String(); !strings.Contains(text, `"status":404`) {
		t.Error("the refusal is missing from the timings")
	}
}

func TestDeadTunnelIsReported(t *testing.T) {
	addr, _ := startTarget(t)
	var mu sync.Mutex
	seen := 0
	// Cuts every connection that carries a request after the first ones.
	cut := relayed(t, addr, func(dst io.Writer, b []byte) error {
		mu.Lock()
		defer mu.Unlock()
		if seen++; seen > 3 {
			return io.ErrClosedPipe
		}
		_, err := dst.Write(b)
		return err
	})
	c := play(t, cut, loadOptions{scenario: "short", concurrency: 1, count: 5, duration: time.Second}).Components["short"]
	if c.Attempts != 5 || c.OK != 2 || c.Failed != 3 || c.Errors["eof"]+c.Errors["reset"] != 3 || c.Latency["fail_ms"].N != 3 {
		t.Errorf("%+v", c)
	}
}

func TestReplayingTunnelIsCaught(t *testing.T) {
	addr, s := startTarget(t)
	// Delivers every request a second time on a fresh connection, the way a
	// careless retry would.
	twice := relayed(t, addr, func(dst io.Writer, b []byte) error {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Write(b)
			c.(*net.TCPConn).CloseWrite()
			io.Copy(io.Discard, c)
			c.Close()
		}
		_, err := dst.Write(b)
		return err
	})
	r := play(t, twice, loadOptions{scenario: "short", concurrency: 1, count: 5, duration: time.Second})
	if r.Components["short"].Failed != 0 {
		t.Fatal("the client cannot see the replay, all requests should succeed")
	}
	if got := s.ledger.export("0000abcd").Runs["0000abcd"]["0"]; got.Unique != 5 || got.Duplicates != 5 {
		t.Errorf("replay not visible in the ledger: %+v", got)
	}
}

func TestDamagedEchoIsAMismatch(t *testing.T) {
	addr, _ := startTarget(t)
	// Loses the sixth keystroke of every session. The position in the stream
	// decides, because a busy machine delivers several keys with one read.
	var mu sync.Mutex
	seen := map[io.Writer]int{}
	drop := relayed(t, addr, func(dst io.Writer, b []byte) error {
		mu.Lock()
		defer mu.Unlock()
		at := headerSize + 5 - seen[dst]
		seen[dst] += len(b)
		if at >= 0 && at < len(b) {
			b = slices.Concat(b[:at], b[at+1:])
		}
		_, err := dst.Write(b)
		return err
	})
	c := play(t, drop, loadOptions{scenario: "keys", concurrency: 1, interval: 5 * time.Millisecond, duration: 300 * time.Millisecond}).Components["keys"]
	if c.Errors["mismatch"] == 0 || c.Extra["broken_mismatch"] == nil {
		t.Errorf("lost key not noticed: %+v", c.Errors)
	}
}

func TestProbeReportsStallAndLoss(t *testing.T) {
	addr, _ := startTarget(t)
	var gate sync.RWMutex
	blocked := relayed(t, addr, func(dst io.Writer, b []byte) error {
		gate.RLock()
		defer gate.RUnlock()
		_, err := dst.Write(b)
		return err
	})
	file := filepath.Join(t.TempDir(), "probe.jsonl")
	time.AfterFunc(300*time.Millisecond, func() { gate.Lock(); time.Sleep(500 * time.Millisecond); gate.Unlock() })
	if err := runProbe([]string{"-addr", blocked, "-interval", "50ms", "-typing", "20ms", "-stall", "200ms", "-duration", "1500ms", "-out", file, "-run", "0000beef"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	stalls, ok, bad := 0, 0, 0
	for _, row := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var l probeLine
		if err := json.Unmarshal([]byte(row), &l); err != nil {
			t.Fatal(err, row)
		}
		switch {
		case l.Kind == "ses" && l.Event == "stall":
			stalls++
			if l.MS < 300 || l.MS > 700 {
				t.Errorf("stall of %v ms, expected about 500", l.MS)
			}
		case l.Kind == "req" && l.OK:
			ok++
		case l.Kind == "req":
			bad++
		}
	}
	if stalls != 1 || ok < 20 || bad != 0 {
		t.Errorf("stalls %d ok %d bad %d", stalls, ok, bad)
	}
}

func TestAgentLifecycle(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wbagent") // unix socket paths are short on macOS
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	log := filepath.Join(dir, "log")
	a := &agent{procs: map[string]*process{}, events: json.NewEncoder(io.Discard)}
	for _, name := range []string{"one", "two"} {
		a.procs[name] = &process{processSpec: processSpec{Name: name, Argv: []string{"sleep", "60"}, Log: log}}
	}
	a.procs["fail"] = &process{processSpec: processSpec{Name: "fail", Argv: []string{"false"}, Log: log}}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go a.answer(c)
		}
	}()
	if r, err := operate(sock, "start", "[ot]*", time.Second); err != nil || len(r) != 2 || !r[0].Running {
		t.Fatal(r, err)
	}
	if _, err := operate(sock, "start", "one", time.Second); err == nil {
		t.Error("started twice")
	}
	u, err := readUsage(a.procs["one"].cmd.Process.Pid)
	if err != nil || u.RSS <= 0 || u.FDs <= 0 || u.Threads < 1 {
		t.Errorf("usage %+v %v", u, err)
	}
	if r, err := operate(sock, "destroy", "one", 5*time.Second); err != nil || r[0].Running || r[0].Crashes != 0 || !strings.Contains(r[0].Code, "killed") {
		t.Error(r, err)
	}
	if r, err := operate(sock, "restart", "*o*", 5*time.Second); err != nil || len(r) != 2 || !r[0].Running || !r[1].Running {
		t.Error(r, err)
	}
	operate(sock, "start", "fail", time.Second)
	if r, err := operate(sock, "wait", "fail", 5*time.Second); err != nil || r[0].Crashes != 1 {
		t.Error("unexpected exit not counted", r, err)
	}
	a.shutdown()
	if r, _ := operate(sock, "status", "[ot]*", time.Second); r[0].Running || r[1].Running {
		t.Error("shutdown left processes behind")
	}
}

func TestLinkAddsRoundTrip(t *testing.T) {
	addr, _ := startTarget(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	k := &link{dial: addr, rtt: 40 * time.Millisecond, wake: make(chan struct{}), live: map[net.Conn]bool{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go k.serve(c.(*net.TCPConn))
		}
	}()
	c := newClient(l.Addr().String(), 1, 5*time.Second)
	got, err := c.request(context.Background(), c.next(0), headerSize)
	// One round trip stands in for the TCP handshake, one carries the echo.
	if err != nil || got.total < 80*time.Millisecond || got.total > 200*time.Millisecond {
		t.Errorf("%v %v, expected about 80 ms", got.total, err)
	}
	s, _, err := c.openEcho(context.Background(), c.next(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	s.send(0)
	if err := s.recv(0); err != nil || time.Since(at) < 40*time.Millisecond {
		t.Errorf("echo after %v, %v", time.Since(at), err)
	}
	if err := s.finish(); err != nil {
		t.Error("half-close is not forwarded:", err)
	}
}

func TestNetemReadback(t *testing.T) {
	// Real output of tc after replacing a 10 Mbit/s setting without naming a rate.
	leftover := "qdisc netem 809d: root refcnt 9 limit 200000 delay 15ms rate 10Mbit seed 16800720288185011868"
	for _, c := range []struct {
		want, shown string
		ok          bool
	}{
		{"delay 15ms limit 200000", leftover, false},
		{"delay 15ms rate 10mbit limit 200000", leftover, true},
		{"delay 25ms loss 2% limit 200000", "qdisc netem 1: root refcnt 9 limit 200000 delay 25ms loss 2% seed 1", true},
		{"delay 25ms loss 2% limit 200000", "qdisc netem 1: root refcnt 9 limit 200000 delay 25ms seed 1", false},
		{"delay 25ms limit 200000", "qdisc noqueue 0: root refcnt 2", false},
	} {
		if err := sameNetem(c.want, c.shown); (err == nil) != c.ok {
			t.Errorf("%q against %q: %v", c.want, c.shown, err)
		}
	}
}

func TestSampleAddsGoCountersOnlyWhenOffered(t *testing.T) {
	stats := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"goroutines":12,"heapBytes":3456,"gcCount":2,"gcPauseTotalMs":0.5}`)
	}))
	defer stats.Close()
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	for url, want := range map[string]bool{stats.URL: true, missing.URL: false, "http://127.0.0.1:1/debug/stats": false, "": false} {
		file := filepath.Join(t.TempDir(), "s")
		if err := runSample([]string{"-pid", itoa(os.Getpid()), "-interval", "200ms", "-duration", "300ms", "-debug", url, "-out", file}); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(file)
		rows := strings.Split(strings.TrimSpace(string(b)), "\n")
		var last struct {
			sampleLine
			Go map[string]float64 `json:"go"`
		}
		if err := json.Unmarshal([]byte(rows[len(rows)-1]), &last); err != nil || len(rows) < 2 {
			t.Fatal(len(rows), err)
		}
		if (last.Go["goroutines"] == 12) != want {
			t.Errorf("%q: go counters %v", url, last.Go)
		}
		if last.RSS <= 0 || last.FDs <= 0 || last.Threads <= 0 || last.CPU <= 0 {
			t.Errorf("%q: outside view incomplete: %+v", url, last.usage)
		}
	}
}

func TestSoakWindowsAndTotals(t *testing.T) {
	addr, s := startTarget(t)
	dir := t.TempDir()
	out, lanes := filepath.Join(dir, "o"), filepath.Join(dir, "l")
	if err := runSoak([]string{"-addr", addr, "-duration", "900ms", "-window", "300ms", "-typing", "10ms", "-message", "20ms", "-short", "50ms", "-bulk", "200ms", "-bulk-mib", "1", "-out", out, "-lanes", lanes, "-run", "0000cafe"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	rows := strings.Split(strings.TrimSpace(string(b)), "\n")
	var end struct {
		K      string
		Totals map[string]totals
	}
	if err := json.Unmarshal([]byte(rows[len(rows)-1]), &end); err != nil || end.K != "end" || len(rows) < 4 {
		t.Fatal(len(rows), end.K, err)
	}
	for _, part := range []string{"keys", "ws", "short", "down", "up"} {
		if v := end.Totals[part]; v.OK == 0 || v.Failed != 0 {
			t.Errorf("%s: %+v", part, v)
		}
	}
	for lane, r := range s.ledger.export("0000cafe").Runs["0000cafe"] {
		if r.Duplicates != 0 {
			t.Errorf("lane %s has duplicates", lane)
		}
	}
	if b, err := os.ReadFile(lanes); err != nil || !json.Valid(b) {
		t.Error("lane book missing", err)
	}
}
