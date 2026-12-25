package tunnel

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// outwardAddress is one of this computer's own network addresses other than the
// loopback ones, or nil where it has none.
func outwardAddress() net.IP {
	list, _ := net.InterfaceAddrs()
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && inScope(n.IP, ScopeLAN) && !n.IP.IsLoopback() {
			return n.IP
		}
	}
	return nil
}

// The rule holds for the address a connection is opened to, whatever was
// checked before.
func TestReachIsHeldToItsScope(t *testing.T) {
	ctx := context.Background()
	near := listener(t)
	defer near.Close()
	go echoServer(near)
	_, port, _ := net.SplitHostPort(near.Addr().String())
	for _, target := range []string{near.Addr().String(), "localhost:" + port} {
		c, e := Route{Target: target, Scope: ScopeLoop}.Reach(ctx, time.Second)
		if e != nil {
			t.Fatalf("本机的 %s 应当连得上：%v", target, e)
		}
		c.Close()
	}
	// Never opened, wherever it would have led.
	for _, scope := range []int{ScopeLoop, ScopeLAN} {
		if _, e := (Route{Target: "169.254.169.254:80", Scope: scope}).Reach(ctx, time.Second); !errors.Is(e, errOutOfScope) {
			t.Fatalf("链路本地地址不应被连接：%v", e)
		}
	}
	ip := outwardAddress()
	if ip == nil {
		t.Skip("这台电脑没有回环以外的私有网段地址，没有办法监听一个越界的目标")
	}
	far, e := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
	if e != nil {
		t.Skipf("不能在 %s 上监听：%v", ip, e)
	}
	defer far.Close()
	go echoServer(far)
	// It answers, so it is the scope that keeps the first one out.
	for scope, want := range map[int]error{ScopeLoop: errOutOfScope, ScopeLAN: nil, scopeAny: nil} {
		c, e := Route{Target: far.Addr().String(), Scope: scope}.Reach(ctx, 2*time.Second)
		if !errors.Is(e, want) {
			t.Fatalf("范围 %d 连接 %s 应当得到 %v：%v", scope, far.Addr(), want, e)
		}
		if e == nil {
			c.Close()
		}
	}
}
