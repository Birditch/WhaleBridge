package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

type pendingSignIn struct{ Secret, Code, URL string }

// begin is the command line asking to be let in.
func (r *hubRig) begin(name string) (s pendingSignIn) {
	r.t.Helper()
	if code := r.do(nil, "POST", "/api/v1/cli/start", map[string]any{"name": name, "platform": "darwin/arm64", "version": version.Current}, &s); code != 201 || !hubapi.ValidPoll.MatchString(s.Secret) {
		r.t.Fatalf("发起登录返回 %d：%+v", code, s)
	}
	return s
}

// beginFrom is begin with everything the command line may say, arriving from
// the given address when one is named.
func (r *hubRig) beginFrom(from string, body map[string]any) (code int, s pendingSignIn) {
	r.t.Helper()
	raw, e := json.Marshal(body)
	must(r.t, e)
	req, e := http.NewRequest("POST", r.base+"/api/v1/cli/start", bytes.NewReader(raw))
	must(r.t, e)
	req.Header.Set("Content-Type", "application/json")
	if from != "" {
		req.Header.Set("X-Real-IP", from)
	}
	res, e := browser().Do(req)
	must(r.t, e)
	defer res.Body.Close()
	json.NewDecoder(res.Body).Decode(&s)
	return res.StatusCode, s
}

// ask is the command line asking whether somebody has agreed yet.
func (r *hubRig) ask(s pendingSignIn) (code int, state, ticket string) {
	r.t.Helper()
	var got struct{ State, Ticket string }
	code = r.do(nil, "POST", "/api/v1/cli/poll", map[string]string{"secret": s.Secret}, &got)
	return code, got.State, got.Ticket
}

// agree is a person saying yes, in a signed-in browser, to a sign-in that
// makes a new device.
func (r *hubRig) agree(b *http.Client, s pendingSignIn) {
	r.t.Helper()
	var out map[string]any
	// Typed the way people type: lower case, a space for the dash.
	typed := strings.ToLower(strings.ReplaceAll(s.Code, "-", " "))
	if code := r.do(b, "POST", "/api/v1/cli/approve", map[string]any{"code": typed, "allow": true}, &out); code != 204 {
		r.t.Fatalf("批准返回 %d：%v", code, out)
	}
}

func requestFor(t *testing.T) string {
	t.Helper()
	_, key, e := ed25519.GenerateKey(rand.Reader)
	must(t, e)
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, key)
	must(t, e)
	return string(tunnel.Encode("CERTIFICATE REQUEST", csr))
}

// What a sign-in leaves in memory goes when it runs out, and one address
// cannot keep the table to itself.
func TestHubSignInBookkeeping(t *testing.T) {
	r := hubStage(t, nil)
	h := r.hub
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	waiting := func() (grants, polls, tickets, replays int) {
		h.Fmu.Lock()
		defer h.Fmu.Unlock()
		return len(h.Grants), len(h.Polls), len(h.Tickets), len(h.Replays)
	}

	// One address keeps a few sign-ins waiting. A newer one takes the place
	// of the oldest, so whoever tries again is served.
	var all []pendingSignIn
	for i := range hub.GrantsPerOrigin + 1 {
		all = append(all, r.begin(fmt.Sprintf("电脑 %d", i)))
		if i == 0 {
			// Which one is the oldest shows once the clock has moved on, which
			// on Windows takes longer than starting a sign-in.
			for began := time.Now(); !time.Now().After(began); {
				time.Sleep(time.Millisecond)
			}
		}
	}
	if g, p, _, _ := waiting(); g != hub.GrantsPerOrigin || p != hub.GrantsPerOrigin {
		t.Fatalf("同一来源等待确认的登录应当有上限：%d / %d", g, p)
	}
	if code, _, _ := r.ask(all[0]); code != 404 {
		t.Fatalf("最旧的那次登录应当已经让位：%d", code)
	}
	if code, state, _ := r.ask(all[1]); code != 200 || state != "waiting" {
		t.Fatalf("其余的登录应当还在等待：%d %s", code, state)
	}

	// A sign-in somebody has answered no longer counts as waiting.
	r.agree(alice, all[1])
	more := r.begin("再来一台")
	if code, state, _ := r.ask(all[2]); code != 200 || state != "waiting" {
		t.Fatalf("已经批准的登录不占等待的名额：%d %s", code, state)
	}

	// What ran out is forgotten by the housekeeping, and only that.
	grants, _, _, _ := waiting()
	h.Fmu.Lock()
	h.Grants[hub.Spoken(more.Code)].Expires = time.Now().Add(-time.Second)
	h.Tickets["过期的"] = &hub.Ticket{Expires: time.Now().Add(-time.Second)}
	h.Tickets["还有效的"] = &hub.Ticket{Expires: time.Now().Add(time.Minute)}
	h.Replays["过期的"] = time.Now().Add(-time.Second)
	h.Replays["还有效的"] = time.Now().Add(time.Minute)
	h.Fmu.Unlock()
	h.Sweep(time.Now())
	h.Fmu.Lock()
	_, stale := h.Tickets["过期的"]
	_, fresh := h.Tickets["还有效的"]
	_, staleMark := h.Replays["过期的"]
	_, freshMark := h.Replays["还有效的"]
	left, leftPolls := len(h.Grants), len(h.Polls)
	h.Fmu.Unlock()
	if left != grants-1 || leftPolls != left || stale || !fresh || staleMark || !freshMark {
		t.Fatalf("过期的应当清掉，没过期的应当留着：%d→%d %v %v %v %v", grants, left, stale, fresh, staleMark, freshMark)
	}
	if code, _, _ := r.ask(more); code != 404 {
		t.Fatalf("过期的登录应当查不到：%d", code)
	}

	// The windows of the rate limits are given back as soon as they are over.
	h.Meter.Allow("测试/短", 1, time.Millisecond)
	h.Meter.Allow("测试/长", 1, time.Hour)
	time.Sleep(5 * time.Millisecond)
	h.Meter.Sweep(time.Now())
	h.Meter.Mu.Lock()
	_, short := h.Meter.Hits["测试/短"]
	_, long := h.Meter.Hits["测试/长"]
	h.Meter.Mu.Unlock()
	if short || !long {
		t.Fatalf("限流窗口到期就应当释放：%v %v", short, long)
	}

	// Asking too often is told apart from having run out: the command line
	// keeps waiting instead of giving up.
	h.Fmu.Lock()
	from := h.Grants[hub.Spoken(all[2].Code)].From
	h.Fmu.Unlock()
	for h.Meter.Allow("poll/"+from, 600, time.Minute) {
	}
	if code, _, _ := r.ask(all[2]); code != 429 {
		t.Fatalf("轮询过快应当返回 429：%d", code)
	}
	h.Fmu.Lock()
	still := h.Grants[hub.Spoken(all[2].Code)] != nil
	h.Fmu.Unlock()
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
	if u, e := url.Parse(one.URL); e != nil || u.Path != "/link" || u.Query().Get("code") != one.Code {
		t.Fatalf("命令行应当打开的地址不对：%q（验证码 %s）", one.URL, one.Code)
	}
	r.agree(alice, one)
	// The ticket: asked for once, good for one computer.
	code, state, ticket := r.ask(one)
	if code != 200 || state != "approved" || !hubapi.ValidTicket.MatchString(ticket) {
		t.Fatalf("批准后应当拿到登记凭据：%d %s", code, state)
	}
	if code, _, _ := r.ask(one); code != 404 {
		t.Fatalf("凭据只发一次：%d", code)
	}
	// While one request holds it, no other does; a request that came to
	// nothing gives it back.
	_, held, fail := h.TicketOwner(ticket)
	if fail != nil {
		t.Fatalf("凭据应当有效：%v", fail)
	}
	if _, _, fail = h.TicketOwner(ticket); fail == nil {
		t.Fatal("同一张凭据不能同时用于两个请求")
	}
	h.Spend(held, false)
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
	if list := r.devicesOf(alice); made != 1 || len(list) != 1 {
		t.Fatalf("一张凭据只能登记一台电脑：%v，账号里有 %d 台", codes, len(list))
	}
	if code := r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": requestFor(t)}, nil); code != 401 {
		t.Fatalf("用过的凭据应当失效：%d", code)
	}
	h.Fmu.Lock()
	tickets := len(h.Tickets)
	h.Fmu.Unlock()
	if tickets != 0 {
		t.Fatalf("用过的凭据不应留在内存里：%d", tickets)
	}
}

// Whoever approves a sign-in is told where the computer will end up. Joining
// a place that already exists hands over what it offers and the addresses, so that needs their
// word for exactly that, and what they agreed to is what happens.
func TestApprovalNamesThePlace(t *testing.T) {
	r := hubStage(t, func(c *hub.Config) { c.Limits.Devices = 20 })
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	type shown struct {
		Blocked    string
		SameOrigin *bool `json:"same_origin"`
		Place      *struct {
			Kind, Name string
			Online     bool
			Services   []string
		}
	}
	view := func(s pendingSignIn) (v shown) {
		t.Helper()
		if code := r.do(alice, "GET", "/api/v1/cli/request?code="+url.QueryEscape(s.Code), nil, &v); code != 200 {
			t.Fatalf("读取登录请求返回 %d", code)
		}
		return v
	}
	approve := func(s pendingSignIn, confirm bool) (int, string) {
		var out map[string]any
		code := r.do(alice, "POST", "/api/v1/cli/approve", map[string]any{"code": s.Code, "allow": true, "confirm": confirm}, &out)
		return code, jsonText(out)
	}
	type landed struct{ Device agent.DeviceSeen }
	enrol := func(s pendingSignIn, csr string) (int, landed, string) {
		t.Helper()
		code, state, ticket := r.ask(s)
		if code != 200 || state != "approved" {
			t.Fatalf("应当已经批准：%d %s", code, state)
		}
		var raw map[string]any
		code = r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": csr}, &raw)
		var out landed
		text := jsonText(raw)
		json.Unmarshal([]byte(text), &out)
		return code, out, text
	}
	count := func() int { return len(r.devicesOf(alice)) }
	// offering gives a device a service with an address people can hold, and
	// returns the service.
	offering := func(device string) *hub.Service {
		t.Helper()
		r.hub.Mu.RLock()
		u := r.hub.Users[2001]
		r.hub.Mu.RUnlock()
		v, e := r.hub.AddService(u, device, hub.ServiceAsk{Name: "orca", Proto: "ws", Mode: "link"}, "")
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	// keeps reports whether an enrolment got the service with its address.
	keeps := func(l landed, v *hub.Service) bool {
		return len(l.Device.Services) == 1 && l.Device.Services[0].ID == v.ID && v.Link != "" && l.Device.Services[0].Address == r.hub.Cfg.Load().Address(v.Link)
	}
	// vacate takes the key of a device away, which leaves its place empty.
	vacate := func(device string) {
		t.Helper()
		if code := r.do(alice, "DELETE", "/api/v1/devices/"+device+"/key", nil, nil); code != 204 {
			t.Fatalf("吊销返回 %d", code)
		}
	}
	// empty makes a device nobody holds, the way one is left behind.
	key := r.newKey(alice, "enroll")
	empty := func(name string) string {
		t.Helper()
		var out landed
		if code := r.do(key, "POST", "/api/v1/enroll", map[string]any{"name": name, "csr": requestFor(t)}, &out); code != 201 || out.Device.Name != name {
			t.Fatalf("准备空位返回 %d：%+v", code, out)
		}
		offering(out.Device.ID)
		vacate(out.Device.ID)
		return out.Device.ID
	}

	// A new computer gets a place of its own. Nothing to confirm.
	first := r.begin("书房的 Mac mini")
	if v := view(first); v.Place == nil || v.Place.Kind != "new" || v.Place.Name != "书房的 Mac mini" || v.Blocked != "" || v.SameOrigin == nil || !*v.SameOrigin {
		t.Fatalf("新电脑应当得到自己的位置：%+v", v)
	}
	if code, text := approve(first, false); code != 204 {
		t.Fatalf("新电脑的批准不需要额外确认：%d %s", code, text)
	}
	code, one, text := enrol(first, requestFor(t))
	if code != 201 || one.Device.Name != "书房的 Mac mini" || len(one.Device.Services) != 0 {
		t.Fatalf("登记返回 %d：%s", code, text)
	}
	shared := offering(one.Device.ID)

	// A request that cannot be signed leaves nothing behind, and the ticket
	// is still good afterwards.
	second := r.begin("书房的 Mac mini")
	if v := view(second); v.Place == nil || v.Place.Kind != "new" || v.Place.Name != "书房的 Mac mini-2" {
		t.Fatalf("同名的另一台电脑应当另起一个名字：%+v", v)
	}
	if code, text := approve(second, false); code != 204 {
		t.Fatalf("批准返回 %d %s", code, text)
	}
	_, _, ticket := r.ask(second)
	if code := r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": "不是证书请求"}, nil); code != 422 || count() != 1 {
		t.Fatalf("签不了的请求不应留下空位：%d，账号里有 %d 台", code, count())
	}
	var two landed
	var raw map[string]any
	if code := r.do(ticket, "POST", "/api/v1/enroll", map[string]any{"csr": requestFor(t)}, &raw); code != 201 {
		t.Fatalf("登记返回 %d：%v", code, raw)
	}
	json.Unmarshal([]byte(jsonText(raw)), &two)
	if two.Device.Name != "书房的 Mac mini-2" || two.Device.ID == one.Device.ID || len(two.Device.Services) != 0 {
		t.Fatalf("第二台应当是另一个位置，不带第一台的服务：%+v / %+v", one, two)
	}
	other := offering(two.Device.ID)

	// Taking over says which computer goes, and needs the word.
	code, third := r.beginFrom("", map[string]any{"name": "书房的 Mac mini", "platform": "darwin/arm64", "version": version.Current, "replace": true, "named": true})
	if code != 201 {
		t.Fatalf("发起接管返回 %d", code)
	}
	if v := view(third); v.Place == nil || v.Place.Kind != "takeover" || v.Place.Name != "书房的 Mac mini" || v.Place.Online || !slices.Equal(v.Place.Services, []string{"orca"}) {
		t.Fatalf("接管时应当说明接管的是哪一台、它提供什么：%+v", v)
	}
	if code, text := approve(third, false); code != 409 || !strings.Contains(text, "勾选确认") || !strings.Contains(text, `"confirm"`) {
		t.Fatalf("接管必须额外确认：%d %s", code, text)
	}
	if code, text := approve(third, true); code != 204 {
		t.Fatalf("确认后应当能批准：%d %s", code, text)
	}
	code, taken, text := enrol(third, requestFor(t))
	if code != 201 || taken.Device.ID != one.Device.ID || !keeps(taken, shared) {
		t.Fatalf("接管后位置和地址都不变：%d %s", code, text)
	}

	// So does filling a place that has no computer.
	if got, _ := r.deviceOf(alice, two.Device.ID); got.Vacant {
		t.Fatal("第二台应当有登记")
	}
	vacate(two.Device.ID)
	fourth := r.begin("书房的 Mac mini-2")
	if v := view(fourth); v.Place == nil || v.Place.Kind != "fill" || v.Place.Name != "书房的 Mac mini-2" || !slices.Equal(v.Place.Services, []string{"orca"}) {
		t.Fatalf("填进空位时应当说明：%+v", v)
	}
	if code, _ := approve(fourth, false); code != 409 {
		t.Fatalf("沿用空位的地址必须额外确认：%d", code)
	}
	if code, text := approve(fourth, true); code != 204 {
		t.Fatalf("确认后应当能批准：%d %s", code, text)
	}
	if code, filled, text := enrol(fourth, requestFor(t)); code != 201 || filled.Device.ID != two.Device.ID || !keeps(filled, other) {
		t.Fatalf("填进空位后地址不变：%d %s", code, text)
	}

	// A place that turns up between the yes and the enrolment was not part
	// of the yes: the computer does not move into it.
	fifth := r.begin("客厅的电脑")
	if code, text := approve(fifth, false); code != 204 {
		t.Fatalf("批准返回 %d %s", code, text)
	}
	late := empty("客厅的电脑")
	code, aside, text := enrol(fifth, requestFor(t))
	if code != 201 || aside.Device.ID == late || len(aside.Device.Services) != 0 || aside.Device.Name != "客厅的电脑-2" {
		t.Fatalf("批准的是新位置，不应住进后来出现的空位：%d %s", code, text)
	}
	code, sixth := r.beginFrom("", map[string]any{"name": "卧室的电脑", "platform": "darwin/arm64", "version": version.Current, "named": true})
	if code != 201 {
		t.Fatalf("发起登录返回 %d", code)
	}
	if code, text := approve(sixth, false); code != 204 {
		t.Fatalf("批准返回 %d %s", code, text)
	}
	unasked := empty("卧室的电脑")
	before := count()
	if code, _, text := enrol(sixth, requestFor(t)); code != 409 || !strings.Contains(text, "重新运行 whale login") || count() != before {
		t.Fatalf("特意起的名字被占用时应当说明，而不是住进去或改名：%d %s", code, text)
	}
	if got, _ := r.deviceOf(alice, unasked); !got.Vacant {
		t.Fatalf("后来出现的空位不应被占用：%+v", got)
	}

	// The place that was agreed to is gone: nothing else is taken instead.
	code, seventh := r.beginFrom("", map[string]any{"name": "书房的 Mac mini", "platform": "darwin/arm64", "version": version.Current, "replace": true, "named": true})
	if code != 201 {
		t.Fatalf("发起接管返回 %d", code)
	}
	if code, text := approve(seventh, true); code != 204 {
		t.Fatalf("批准返回 %d %s", code, text)
	}
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+one.Device.ID, nil, nil); code != 204 {
		t.Fatalf("删除返回 %d", code)
	}
	before = count()
	if code, _, text := enrol(seventh, requestFor(t)); code != 404 || count() != before {
		t.Fatalf("批准时的那台已经不在了，不应另建：%d %s", code, text)
	}

	// What cannot be approved is said before anybody clicks.
	code, eighth := r.beginFrom("203.0.113.9", map[string]any{"name": "书房的 Mac mini-2", "platform": "darwin/arm64", "version": version.Current, "named": true})
	if code != 201 {
		t.Fatalf("发起登录返回 %d", code)
	}
	if v := view(eighth); v.Place != nil || !strings.Contains(v.Blocked, "--replace") || v.SameOrigin == nil || *v.SameOrigin {
		t.Fatalf("重名时应当事先说明，并指出来源与浏览器不同：%+v", v)
	}
	if code, text := approve(eighth, true); code != 409 || !strings.Contains(text, "--replace") {
		t.Fatalf("重名的批准应当被拒绝：%d %s", code, text)
	}

	// A name cannot hide what it is: nothing invisible, nothing that turns
	// the text around. Scripts and emoji that need a joiner are fine.
	for name, want := range map[string]int{
		"mini\u202egnp.exe": 422, "mi\u200bni": 422, "\u2066mini\u2069": 422, "mini\u00ad": 422, "mini\ufeff": 422, "mi\nni": 422, "mi/ni": 422,
		"家人 \U0001F468\u200d\U0001F469\u200d\U0001F467 的电脑": 201, "می\u200cخواهم": 201,
	} {
		if code, _ := r.beginFrom("198.51.100.7", map[string]any{"name": name, "platform": "darwin/arm64", "version": version.Current}); code != want {
			t.Fatalf("名字 %q 应当返回 %d，得到 %d", name, want, code)
		}
	}
}

// An approval says which outcome it is an answer to. When the account changed
// between the page being read and the answer, what would happen now is not
// what was on the page, and the answer does not count for it.
func TestApprovalIsForWhatWasShown(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	key := r.newKey(alice, "enroll")
	type shown struct {
		Place *struct{ Kind, Name, Seen string }
	}
	view := func(s pendingSignIn) *struct{ Kind, Name, Seen string } {
		t.Helper()
		var v shown
		if code := r.do(alice, "GET", "/api/v1/cli/request?code="+url.QueryEscape(s.Code), nil, &v); code != 200 || v.Place == nil || len(v.Place.Seen) != 16 {
			t.Fatalf("读取登录请求返回 %d：%+v", code, v.Place)
		}
		return v.Place
	}
	approve := func(s pendingSignIn, seen string, confirm bool) (int, string) {
		var out map[string]any
		code := r.do(alice, "POST", "/api/v1/cli/approve", map[string]any{"code": s.Code, "allow": true, "confirm": confirm, "seen": seen}, &out)
		return code, jsonText(out)
	}
	// machine is another computer of the account coming in with an API key.
	machine := func(body map[string]any) string {
		t.Helper()
		var out struct{ Device struct{ ID, Name string } }
		body["csr"] = requestFor(t)
		if code := r.do(key, "POST", "/api/v1/enroll", body, &out); code != 201 {
			t.Fatalf("用密钥登记返回 %d", code)
		}
		return out.Device.ID
	}

	// The page showed a new device under the name that was asked for. Before
	// the answer, another machine takes that name.
	first := r.begin("laptop")
	before := view(first)
	if before.Kind != "new" || before.Name != "laptop" {
		t.Fatalf("应当是一台新设备：%+v", before)
	}
	laptop := machine(map[string]any{"name": "laptop"})
	if code, text := approve(first, before.Seen, false); code != 409 || !strings.Contains(text, `"changed"`) {
		t.Fatalf("结果变了的批准应被拒绝：%d %s", code, text)
	}
	// It is still waiting, and what would happen now has a mark of its own.
	after := view(first)
	if after.Kind != "new" || after.Name != "laptop-2" || after.Seen == before.Seen {
		t.Fatalf("重新读取应当给出现在的结果：%+v（原来 %+v）", after, before)
	}
	if code, text := approve(first, after.Seen, false); code != 204 {
		t.Fatalf("对着现在的结果批准应当成功：%d %s", code, text)
	}

	// The page showed a place nobody holds, to be taken up, and that was
	// ticked. Before the answer a machine is back in it. Saying yes to an empty
	// place is not saying yes to pushing a machine out.
	if code := r.do(alice, "DELETE", "/api/v1/devices/"+laptop+"/key", nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	// This is the machine that was signed out coming back with --replace: it
	// names the device it was.
	code, second := r.beginFrom("", map[string]any{"name": "laptop", "platform": "darwin/arm64", "version": version.Current, "replace": true, "resume": laptop})
	if code != 201 {
		t.Fatalf("发起登录返回 %d", code)
	}
	vacant := view(second)
	if vacant.Kind != "fill" || vacant.Name != "laptop" {
		t.Fatalf("应当是接替一个空位：%+v", vacant)
	}
	if back := machine(map[string]any{"name": "laptop", "resume": laptop}); back != laptop {
		t.Fatalf("原来的机器应当回到自己的位置：%s", back)
	}
	if code, text := approve(second, vacant.Seen, true); code != 409 || !strings.Contains(text, `"changed"`) {
		t.Fatalf("空位被占之后，原来的批准不应变成取代：%d %s", code, text)
	}
	held := view(second)
	if held.Kind != "takeover" || held.Seen == vacant.Seen {
		t.Fatalf("重新读取应当说明这是取代一台现有的设备：%+v", held)
	}
	// What the place offers is part of the outcome too.
	r.hub.Mu.RLock()
	owner := r.hub.Users[2001]
	r.hub.Mu.RUnlock()
	if _, e := r.hub.AddService(owner, laptop, hub.ServiceAsk{Name: "orca", Proto: "ws", Mode: "link"}, ""); e != nil {
		t.Fatal(e)
	}
	if code, text := approve(second, held.Seen, true); code != 409 || !strings.Contains(text, `"changed"`) {
		t.Fatalf("那台设备多了一个服务之后，原来的批准不应连它一起交出去：%d %s", code, text)
	}
	// Nothing came of the first sign-in yet, so the one device is the laptop.
	if n := len(r.devicesOf(alice)); n != 1 {
		t.Fatalf("被拒绝的批准不应改动设备：%d 台", n)
	}
	if code, state, _ := r.ask(second); code != 200 || state != "waiting" {
		t.Fatalf("被拒绝的批准不应了结这次登录：%d %s", code, state)
	}
	// Read once more and answered at once, it is the same outcome and goes through.
	if code, text := approve(second, view(second).Seen, true); code != 204 {
		t.Fatalf("对着现在的结果批准应当成功：%d %s", code, text)
	}
	if code, state, _ := r.ask(second); code != 200 || state != "approved" {
		t.Fatalf("批准之后应当可以登记：%d %s", code, state)
	}
}

// TestSignedRequestsAreCounted: a hub answers the signed requests of one
// machine so many times a minute and no more. Past that it says so, and the
// computer's status says that this is why nothing can be told. Every other
// test has this limit lifted, see unmetered.
func TestSignedRequestsAreCounted(t *testing.T) {
	if hub.SignedPerMinute != 240 {
		t.Fatalf("门户一分钟应答一台机器 240 个带签名的请求，现在是 %d", hub.SignedPerMinute)
	}
	r := hubStage(t, nil)
	d, dir, m := enrolDesk(t, r, "mini")
	d.serve(r)
	ctx := context.Background()
	eventually(t, func() bool { return agent.Survey(ctx, dir).Online })
	// From here on the hub counts as it does for everybody.
	hub.SignedPerMinute = 30
	r.hub.Meter.Mu.Lock()
	clear(r.hub.Meter.Hits)
	r.hub.Meter.Mu.Unlock()
	for i := 1; i <= 30; i++ {
		if _, e := m.Status(ctx); e != nil {
			t.Fatalf("第 %d 个请求就被拒绝了：%v", i, e)
		}
	}
	_, e := m.Status(ctx)
	if agent.ReasonOf(e) != "rate_limited" {
		t.Fatalf("超过之后应当说明是请求太频繁：%v", e)
	}
	if now := agent.Survey(ctx, dir); now.Online || now.Reason != "rate_limited" {
		t.Fatalf("状态里应当写明问不到的原因：%s", asText(now))
	}
}
