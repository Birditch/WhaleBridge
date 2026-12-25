package integration

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/tunnel"
)

// What the tests of the engine and the tests of the whole program both
// lean on. This file is kept in both places, word for word apart from the
// package it names things in: a test cannot use what another package's tests
// declare.

func listener(t *testing.T) net.Listener {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	return l
}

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

func launch(t *testing.T, path string) *tunnel.Service {
	t.Helper()
	s, e := tunnel.Serve(loadTest(t, path), false)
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
