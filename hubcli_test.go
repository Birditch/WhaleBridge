package main

import (
	"fmt"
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
