package integration

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/tunnel"
)

// What the tests of the engine and the tests of the whole program both
// lean on. This file is kept in both places, word for word apart from the
// package it names things in: a test cannot use what another package's tests
// declare.

// listener listens on a free port of this computer. Many tests give the port
// back and have the program listen on it a moment later, or count on nothing
// being there, so it must not go to anybody else in between. The system does
// not hand it out: a connection going out gets its port from 32768 up on Linux
// and from 49152 up elsewhere. The tests of another package, which run at the
// same time, look in a range of their own, see portsFrom. And this process
// takes one port after the other, and none a second time before all have had
// their turn.
func listener(t *testing.T) net.Listener {
	t.Helper()
	var l net.Listener
	var e error
	for range 200 {
		at := fmt.Sprintf("127.0.0.1:%d", portsFrom+int(nextPort.Add(1)%portsEach))
		// macOS lets this in beside somebody who listens on every address of
		// the computer, and would then send here what is meant for them.
		if runtime.GOOS == "darwin" {
			if c, e := net.DialTimeout("tcp", at, time.Second); e == nil {
				c.Close()
				continue
			}
		}
		if l, e = net.Listen("tcp", at); e == nil {
			return l
		}
	}
	t.Fatalf("找不到空闲的端口：%v", e)
	return nil
}

// portsEach is how many ports the tests of one package have to themselves.
const portsEach = 3500

// nextPort starts somewhere else each time, for a run that begins while
// another one of the same tests is still going on.
var nextPort = func() *atomic.Uint32 {
	var n atomic.Uint32
	n.Store(rand.Uint32N(portsEach))
	return &n
}()

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func eventually(t *testing.T, f func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("等待状态超时")
}

func echoServer(l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		go func() { defer c.Close(); io.Copy(c, c) }()
	}
}

func loadTest(t *testing.T, file string) *tunnel.Settings {
	t.Helper()
	s, e := tunnel.Load(file)
	must(t, e)
	return s
}

func writeTest(t *testing.T, path string, c tunnel.Config) {
	t.Helper()
	b, e := yaml.Marshal(c)
	must(t, e)
	must(t, os.WriteFile(path, b, 0600))
}

// launch starts what a file describes. Its ports were found free and given
// back a moment before, and until they are listened on again another program
// on this computer may take one of them, see listener. That passes, so a port
// that is taken is asked for again.
func launch(t *testing.T, path string) *tunnel.Service {
	t.Helper()
	var s *tunnel.Service
	var e error
	for range 20 {
		if s, e = tunnel.Serve(loadTest(t, path), false); e == nil || !strings.Contains(e.Error(), "监听失败") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(t, e)
	return s
}

func call(addr string, b []byte) error {
	c, e := net.DialTimeout("tcp", addr, 2*time.Second)
	if e != nil {
		return e
	}
	defer c.Close()
	tunnel.Timeout(c, 4*time.Second)
	if _, e = c.Write(b); e != nil {
		return e
	}
	if e = c.(*net.TCPConn).CloseWrite(); e != nil {
		return e
	}
	out, e := io.ReadAll(c)
	if e != nil {
		return e
	}
	if !bytes.Equal(out, b) {
		return fmt.Errorf("expected %d, got %d", len(b), len(out))
	}
	return nil
}

func isTimeout(e error) bool {
	ne, ok := e.(net.Error)
	return ok && ne.Timeout()
}
