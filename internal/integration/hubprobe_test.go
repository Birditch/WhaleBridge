package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
)

const statusPath = "/api/v1/device/status"

// TestProbeSaysNothingOfTheComputer: an address that somebody only claims to
// be the hub's is asked whether it knows this computer, and is told nothing
// of it: not what it is, and not what its services moved. What there was to
// say is still said to the hub, whole, wherever that turns out to be.
func TestProbeSaysNothingOfTheComputer(t *testing.T) {
	r := hubStage(t, nil)
	meets(t)
	ada := browser()
	r.signIn(ada, 7, "ada", "")
	key := r.newKey(ada, "enroll")
	home, e := r.device(key, "home", false)
	must(t, e)
	office, e := r.device(key, "office", false)
	must(t, e)
	_, e = r.offer(home, "tcp", "echo", "")
	must(t, e)
	k := agent.NewKeeper(home, true, filepath.Join(r.root, "whale"), false)
	k.Fleet = r.run(home)
	k.Fleet.Carried = k.Carried
	id := r.ready(home, "echo").ID
	r.run(office)
	local, e := r.reach(office, "home/echo")
	must(t, e)
	eventually(t, directNow(r.way()))
	payload := bytes.Repeat([]byte("straight-across "), 20000)
	must(t, call(local, payload))

	// From here on the computer asks a stand-in for its hub, which says that
	// it has moved to another address, and what answers there.
	answer := func(device, address string) map[string]any {
		return map[string]any{"device": map[string]any{"id": device, "name": "home", "services": []any{map[string]any{"id": id, "name": "echo", "proto": "tcp"}}}, "hub": address}
	}
	var there atomic.Value // the device the new address says it knows
	there.Store("d_someoneelse")
	var other *eavesdropper
	var asked atomic.Int32
	other = eavesdrop(t, func(w http.ResponseWriter, _ string) {
		asked.Add(1)
		device, _ := there.Load().(string)
		_ = json.NewEncoder(w).Encode(answer(device, other.URL))
	})
	known := eavesdrop(t, func(w http.ResponseWriter, _ string) {
		_ = json.NewEncoder(w).Encode(answer(home.State.Device.ID, other.URL))
	})
	home.Hub, e = agent.NewPortal(known.URL)
	must(t, e)
	carried := func(sent map[string]json.RawMessage) (n int64) {
		t.Helper()
		var d hubapi.DirectReport
		if sent["direct"] != nil {
			must(t, json.Unmarshal(sent["direct"], &d))
		}
		for _, b := range d.Services {
			n += b.Up
		}
		return n
	}
	bare := func(when string, before int32) {
		t.Helper()
		if asked.Load() == before {
			t.Fatalf("%s：应当到新地址去核对", when)
		}
		if sent := other.heard(statusPath); sent == nil || len(sent) != 0 {
			t.Fatalf("%s：核对新地址的请求里不应说到这台电脑：%v", when, slices.Sorted(maps.Keys(sent)))
		}
	}
	size := int64(len(payload))
	for range 2 {
		n := asked.Load()
		if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
			t.Fatal("服务不应停下")
		}
		// The hub is told, which is what makes the silence elsewhere mean
		// something.
		if sent := known.heard(statusPath); sent["facts"] == nil || carried(sent) < size {
			t.Fatalf("原来的门户应当照常得到报告：%v", slices.Sorted(maps.Keys(sent)))
		}
		bare("后台服务", n)
	}
	n := asked.Load()
	if home.Follow(context.Background(), other.URL) {
		t.Fatal("不认识这台电脑的地方，不应跟过去")
	}
	bare("whale login --hub", n)

	// Found there, the computer stays with it, and says there what it is and
	// everything that was moved since the process began.
	must(t, call(local, payload))
	there.Store(home.State.Device.ID)
	n = asked.Load()
	k.Consult(context.Background(), time.Now(), true)
	bare("搬过去之前的核对", n)
	if k.Machine.Hub.Base != other.URL {
		t.Fatalf("新地址认这台电脑时应当跟过去：%s", k.Machine.Hub.Base)
	}
	k.Consult(context.Background(), time.Now(), true)
	if sent := other.heard(statusPath); sent["facts"] == nil || carried(sent) < 2*size {
		t.Fatalf("搬过去之后应当在那里说全：%v，直连 %d 字节，应当不少于 %d", slices.Sorted(maps.Keys(sent)), carried(sent), 2*size)
	}
}

// doorway is an address of the hub's as a computer reaches it: a reverse
// proxy that says the request came from the address given.
func (r *hubRig) doorway(from string) *httptest.Server {
	r.t.Helper()
	at, e := url.Parse(r.base)
	must(r.t, e)
	s := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(at)
		p.Out.Host = p.In.Host
		p.Out.Header.Set("X-Forwarded-For", from)
	}})
	r.t.Cleanup(s.Close)
	return s
}

// TestProbeIsNoMove: looking for the hub at its new address is not taken for
// the computer having gone somewhere else. Where the new name leads over IPv6
// and the old one over IPv4, the hub sees an address it has not seen before,
// says so once, and that is the end of it.
func TestProbeIsNoMove(t *testing.T) {
	const four, six = "198.51.100.7", "2001:db8::7"
	r := hubStage(t, func(c *hub.Config) { c.ProxyHeader, c.Proxies = "X-Forwarded-For", []string{"127.0.0.1/32"} })
	first, second, third := r.doorway(four), r.doorway(four), r.doorway(six)
	r.moved(first.URL)
	r.base, r.app = first.URL, first.URL+"/auth/github/callback" // the OAuth App names the new address
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	home, e := r.device(r.newKey(alice, "enroll"), "home", false)
	must(t, e)
	id := home.State.Device.ID
	k := agent.NewKeeper(home, true, filepath.Join(r.root, "whale"), false)
	// follow has the hub move and the computer go after it, with everything a
	// quarter of an hour brings: it asks, and the relay sees it again.
	follow := func(to *httptest.Server, origin string, want ...string) {
		t.Helper()
		former := r.base
		r.moved(to.URL, former)
		r.base = to.URL
		for i := range 3 {
			r.hub.Came(id, four+":4000", false)
			if _, stop := k.Consult(context.Background(), time.Now(), true); stop {
				t.Fatal("服务不应停下")
			}
			if at := k.Machine.Hub.Base; at != to.URL {
				t.Fatalf("应当跟到 %s，却在 %s", to.URL, at)
			}
			var p profileSeen
			if code := r.do(alice, "GET", "/api/v1/devices/"+id, nil, &p); code != 200 || p.Called == nil || p.Called.Origin != origin {
				t.Fatalf("第 %d 次之后，最近一次查询应当来自 %s：%d %+v", i+1, origin, code, p.Called)
			}
		}
		moves := []string{}
		for _, e := range slices.Backward(r.happened(alice, "/api/v1/devices/"+id+"/events")) {
			if e.Kind == "address" {
				moves = append(moves, e.Detail)
			}
		}
		if !slices.Equal(moves, append([]string{}, want...)) {
			t.Fatalf("搬到 %s 之后，换来源地址的事件应当是 %q，得到 %q", to.URL, want, moves)
		}
	}
	_, e = home.Status(context.Background())
	must(t, e)
	follow(second, four)
	follow(third, six, four+" → "+six)
}
