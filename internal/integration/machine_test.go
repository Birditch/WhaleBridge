package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"whalebridge/internal/agent"
)

// A request the computer signs is given up as soon as its caller is told to
// stop, and a hub that cannot be reached is told apart from one that refuses.
func TestMachineCallsFollowTheirContext(t *testing.T) {
	hold := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hold }))
	defer slow.Close()
	defer close(hold)
	p, e := agent.NewPortal(slow.URL)
	must(t, e)
	_, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	m := &agent.Machine{State: &agent.LocalState{Device: agent.LocalDevice{ID: "d-test"}}, Key: key, Leaf: selfSigned(t, key, "d-test"), Hub: p}

	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, e = m.Status(ctx); !errors.Is(e, agent.ErrStopped) || time.Since(start) > 5*time.Second {
		t.Fatalf("被叫停的请求应当立即放弃：%v（%s）", e, time.Since(start))
	}
	if e = m.Renew(ctx); !errors.Is(e, agent.ErrStopped) {
		t.Fatalf("已经停下的调用方不应再发请求：%v", e)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if m.Hub, e = agent.NewPortal(gone.URL); e != nil {
		t.Fatal(e)
	}
	var offline *agent.OfflineError
	if _, e = m.Status(context.Background()); !errors.As(e, &offline) || agent.Forgotten(e) {
		t.Fatalf("连不上门户应当报告为网络问题：%v", e)
	}
}
