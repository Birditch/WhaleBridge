package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"sync"
	"testing"
	"time"
)

type pendingSignIn struct{ Secret, Code, URL string }

// begin is the command line asking to be let in.
func (r *hubRig) begin(name string) (s pendingSignIn) {
	r.t.Helper()
	if code := r.do(nil, "POST", "/api/v1/cli/start", map[string]any{"name": name, "platform": "darwin/arm64", "version": version}, &s); code != 201 || !validPoll.MatchString(s.Secret) {
		r.t.Fatalf("发起登录返回 %d：%+v", code, s)
	}
	return s
}

// ask is the command line asking whether somebody has agreed yet.
func (r *hubRig) ask(s pendingSignIn) (code int, state, ticket string) {
	r.t.Helper()
	var got struct{ State, Ticket string }
	code = r.do(nil, "POST", "/api/v1/cli/poll", map[string]string{"secret": s.Secret}, &got)
	return code, got.State, got.Ticket
}

func requestFor(t *testing.T) string {
	t.Helper()
	_, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, key)
	must(t, e)
	return string(encode("CERTIFICATE REQUEST", csr))
}

// What a sign-in leaves in memory goes when it runs out, and one address
// cannot keep the table to itself.
func TestHubSignInBookkeeping(t *testing.T) {
	r := hubStage(t, nil)
	h := r.hub
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	waiting := func() (grants, polls, tickets, replays int) {
		h.fmu.Lock()
		defer h.fmu.Unlock()
		return len(h.grants), len(h.polls), len(h.tickets), len(h.replays)
	}

	// One address keeps a few sign-ins waiting. A newer one takes the place
	// of the oldest, so whoever tries again is served.
	var all []pendingSignIn
	for i := range grantsPerOrigin + 1 {
		all = append(all, r.begin(fmt.Sprintf("电脑 %d", i)))
	}
	if g, p, _, _ := waiting(); g != grantsPerOrigin || p != grantsPerOrigin {
		t.Fatalf("同一来源等待确认的登录应当有上限：%d / %d", g, p)
	}
	if code, _, _ := r.ask(all[0]); code != 404 {
		t.Fatalf("最旧的那次登录应当已经让位：%d", code)
	}
	if code, state, _ := r.ask(all[1]); code != 200 || state != "waiting" {
		t.Fatalf("其余的登录应当还在等待：%d %s", code, state)
	}

	// A sign-in somebody has answered no longer counts as waiting.
	r.approve(alice, true, func(code int, seen map[string]any) {
		if code != 204 {
			t.Errorf("批准返回 %d：%v", code, seen)
		}
	})(all[1].URL)
	more := r.begin("再来一台")
	if code, state, _ := r.ask(all[2]); code != 200 || state != "waiting" {
		t.Fatalf("已经批准的登录不占等待的名额：%d %s", code, state)
	}

	// What ran out is forgotten by the housekeeping, and only that.
	grants, _, _, _ := waiting()
	h.fmu.Lock()
	h.grants[spoken(more.Code)].expires = time.Now().Add(-time.Second)
	h.tickets["过期的"] = &hubTicket{expires: time.Now().Add(-time.Second)}
	h.tickets["还有效的"] = &hubTicket{expires: time.Now().Add(time.Minute)}
	h.replays["过期的"] = time.Now().Add(-time.Second)
	h.replays["还有效的"] = time.Now().Add(time.Minute)
	h.fmu.Unlock()
	h.sweep(time.Now())
	h.fmu.Lock()
	_, stale := h.tickets["过期的"]
	_, fresh := h.tickets["还有效的"]
	_, staleMark := h.replays["过期的"]
	_, freshMark := h.replays["还有效的"]
	left, leftPolls := len(h.grants), len(h.polls)
	h.fmu.Unlock()
	if left != grants-1 || leftPolls != left || stale || !fresh || staleMark || !freshMark {
		t.Fatalf("过期的应当清掉，没过期的应当留着：%d→%d %v %v %v %v", grants, left, stale, fresh, staleMark, freshMark)
	}
	if code, _, _ := r.ask(more); code != 404 {
		t.Fatalf("过期的登录应当查不到：%d", code)
	}

	// The windows of the rate limits are given back as soon as they are over.
	h.meter.allow("测试/短", 1, time.Millisecond)
	h.meter.allow("测试/长", 1, time.Hour)
	time.Sleep(5 * time.Millisecond)
	h.meter.sweep(time.Now())
	h.meter.mu.Lock()
	_, short := h.meter.hits["测试/短"]
	_, long := h.meter.hits["测试/长"]
	h.meter.mu.Unlock()
	if short || !long {
		t.Fatalf("限流窗口到期就应当释放：%v %v", short, long)
	}

	// Asking too often is told apart from having run out: the command line
	// keeps waiting instead of giving up.
	h.fmu.Lock()
	from := h.grants[spoken(all[2].Code)].from
	h.fmu.Unlock()
	for h.meter.allow("poll/"+from, 600, time.Minute) {
	}
	if code, _, _ := r.ask(all[2]); code != 429 {
		t.Fatalf("轮询过快应当返回 429：%d", code)
	}
	h.fmu.Lock()
	still := h.grants[spoken(all[2].Code)] != nil
	h.fmu.Unlock()
	if !still {
		t.Fatal("被限流的那次登录应当还在")
	}
}

// A ticket is what the command line gets once somebody agreed in the browser.
// It is handed out once and enrols exactly one computer.
func TestHubTicketEnrolsOnce(t *testing.T) {
	r := hubStage(t, nil)
	h := r.hub
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	one := r.begin("书房的 Mac mini")
	r.approve(alice, true, func(code int, seen map[string]any) {
		if code != 204 {
			t.Errorf("批准返回 %d：%v", code, seen)
		}
	})(one.URL)
	// The ticket: asked for once, good for one computer.
	code, state, ticket := r.ask(one)
	if code != 200 || state != "approved" || !validTicket.MatchString(ticket) {
		t.Fatalf("批准后应当拿到登记凭据：%d %s", code, state)
	}
	if code, _, _ := r.ask(one); code != 404 {
		t.Fatalf("凭据只发一次：%d", code)
	}
	// While one request holds it, no other does; a request that came to
	// nothing gives it back.
	_, held, fail := h.ticketOwner(ticket)
	if fail != nil {
		t.Fatalf("凭据应当有效：%v", fail)
	}
	if _, _, fail = h.ticketOwner(ticket); fail == nil {
		t.Fatal("同一张凭据不能同时用于两个请求")
	}
	h.spend(held, false)
	if code := r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": "不是证书请求"}, nil); code != 422 {
		t.Fatalf("格式不对的登记返回 %d", code)
	}
	if code := r.do(ticket, "POST", "/api/v1/enroll", nil, nil); code != 400 && code != 422 {
		t.Fatalf("空的登记返回 %d", code)
	}
	// Several at once: one computer is enrolled, not one per request.
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		csr := requestFor(t)
		wg.Go(func() { codes[i] = r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": csr}, nil) })
	}
	wg.Wait()
	made := 0
	for _, code := range codes {
		switch code {
		case 201:
			made++
		case 401:
		default:
			t.Fatalf("并发登记返回了意外的状态：%v", codes)
		}
	}
	var list struct{ Bridges []bridgeJSON }
	if r.do(alice, "GET", "/api/v1/bridges", nil, &list); made != 1 || len(list.Bridges) != 1 {
		t.Fatalf("一张凭据只能登记一台电脑：%v，账号里有 %d 台", codes, len(list.Bridges))
	}
	if code := r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": requestFor(t)}, nil); code != 401 {
		t.Fatalf("用过的凭据应当失效：%d", code)
	}
	h.fmu.Lock()
	tickets := len(h.tickets)
	h.fmu.Unlock()
	if tickets != 0 {
		t.Fatalf("用过的凭据不应留在内存里：%d", tickets)
	}
}
