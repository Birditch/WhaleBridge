package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A request the computer signs is given up as soon as its caller is told to
// stop, and a hub that cannot be reached is told apart from one that refuses.
func TestMachineCallsFollowTheirContext(t *testing.T) {
	hold := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hold }))
	defer slow.Close()
	defer close(hold)
	p, e := newPortal(slow.URL)
	must(t, e)
	_, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	m := &machine{state: &localState{Device: localDevice{ID: "d-test"}}, key: key, leaf: selfSigned(t, key, "d-test"), hub: p}

	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, e = m.status(ctx); !errors.Is(e, errStopped) || time.Since(start) > 5*time.Second {
		t.Fatalf("被叫停的请求应当立即放弃：%v（%s）", e, time.Since(start))
	}
	if e = m.renew(ctx); !errors.Is(e, errStopped) {
		t.Fatalf("已经停下的调用方不应再发请求：%v", e)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if m.hub, e = newPortal(gone.URL); e != nil {
		t.Fatal(e)
	}
	var offline *offlineError
	if _, e = m.status(context.Background()); !errors.As(e, &offline) || forgotten(e) {
		t.Fatalf("连不上门户应当报告为网络问题：%v", e)
	}
}
