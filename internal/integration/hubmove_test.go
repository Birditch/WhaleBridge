package integration

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/hub"
)

// moved takes the hub to another address, as its operator would: hub.yaml
// names the new one, with those it had before when given, and the relay is
// started again. It listens where it did: only the name changes.
func (r *hubRig) moved(to string, former ...string) {
	r.t.Helper()
	path := filepath.Join(r.root, "kit", "relay", "hub.yaml")
	raw, e := os.ReadFile(path)
	must(r.t, e)
	var c hub.Config
	must(r.t, yaml.Unmarshal(raw, &c))
	c.URL, c.Aliases = to, former
	raw, e = yaml.Marshal(c)
	must(r.t, e)
	must(r.t, os.WriteFile(path, raw, 0600))
	r.restart(nil)
}

// elsewhere is the rig's hub under its other name: the same listener,
// reached as localhost instead of by number.
func (r *hubRig) elsewhere() string {
	return "http://localhost" + r.base[strings.LastIndex(r.base, ":"):]
}

// A computer that logged in before the hub changed its address goes on
// being served at the old one for as long as the hub lists it, and is told
// where the hub is now.
func TestFormerAddressStillServesComputers(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	m, e := r.device(r.newKey(alice), "mini", false)
	must(t, e)
	if _, e = r.offer(m, "tcp", "db", ""); e != nil {
		t.Fatal(e)
	}
	before, after := r.base, r.elsewhere()

	// A hub that only changed its url has never heard of the address this
	// computer signs its requests for.
	r.moved(after)
	_, e = m.Status(context.Background())
	refused(t, e, 401, "unverified")

	// Listed as an address it had, the old one answers, and says where the
	// hub is now.
	r.moved(after, before)
	if v := r.seen(m); v.Hub != after || v.Device.ID != m.State.Device.ID || len(v.Device.Services) != 1 {
		t.Fatalf("老地址上应当照常回答，并说出新地址：%+v", v)
	}
}

// At an address it had before, the hub sends people who open a page to where
// it is now, and goes on answering programs: they cannot be sent anywhere.
// A program that asks to sign in there is given a link at that same address,
// the only one a release from before the move accepts.
func TestFormerAddressSendsPagesOnAndAnswersPrograms(t *testing.T) {
	r := hubStage(t, nil)
	before, after := r.base, r.elsewhere()
	r.moved(after, before)
	ask := func(method, address string) (int, string) {
		t.Helper()
		req, e := http.NewRequest(method, address, strings.NewReader("{}"))
		must(t, e)
		req.Header.Set("Content-Type", "application/json")
		res, e := browser().Do(req)
		must(t, e)
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Location")
	}
	for _, path := range []string{"/", "/app", "/admin", "/link?code=ABCD-EFGH", "/docs/guide?x=1&y=2", "/auth/github?next=%2Fapp", "/nothing-here"} {
		if code, to := ask("GET", before+path); code != 308 || to != after+path {
			t.Fatalf("老地址上的页面 %s 应当转到新地址：%d %s", path, code, to)
		}
	}
	if code, to := ask("HEAD", before+"/app"); code != 308 || to != after+"/app" {
		t.Fatalf("HEAD 也应当转到新地址：%d %s", code, to)
	}
	for _, path := range []string{"/healthz", "/api/v1/public/summary", "/install.sh", "/setup.md"} {
		if code, to := ask("GET", before+path); code != 200 || to != "" {
			t.Fatalf("老地址上给程序用的 %s 应当原地回答：%d %s", path, code, to)
		}
		if code, to := ask("GET", after+path); code != 200 || to != "" {
			t.Fatalf("新地址上的 %s：%d %s", path, code, to)
		}
	}
	for _, path := range []string{"/dl/whale-linux-amd64", "/t/abcdefghijklmnopqrstuvwxyz"} {
		if code, to := ask("GET", before+path); code == 308 || to != "" {
			t.Fatalf("老地址上的 %s 不应被转走：%d %s", path, code, to)
		}
	}
	// Nothing but a page that is read is sent on: what is posted stays.
	if code, to := ask("POST", before+"/app"); code == 308 || to != "" {
		t.Fatalf("POST 不应被转走：%d %s", code, to)
	}
	// The hub's own address is not one it had before.
	if code, to := ask("GET", after+"/app"); code == 308 || to != "" {
		t.Fatalf("新地址上的页面不应再被转走：%d %s", code, to)
	}
	for _, at := range []string{before, after} {
		var start struct{ Code, URL string }
		r.base = at
		if code := r.do(nil, "POST", "/api/v1/cli/start", map[string]any{"name": "mini", "platform": "linux/amd64", "version": "0.5.0"}, &start); code != 201 || start.URL != at+"/link?code="+start.Code {
			t.Fatalf("在 %s 上发起登录，给的链接应当是同一个地址上的：%d %+v", at, code, start)
		}
	}
}

func TestHubConfigFormerAddresses(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), []byte(text), 0600))
	}
	good := "url: https://whalebridge.example\nlisten: 127.0.0.1:19480\nrelay: relay.example.com:24443\n"
	// They are written the way url is, and read the same way.
	write(good + "aliases: [https://bridge.example.com/, \"https://Old.example.net:8443\", http://127.0.0.1:8080]\n")
	s, e := hub.Load(dir)
	must(t, e)
	if strings.Join(s.Aliases, " ") != "https://bridge.example.com https://Old.example.net:8443 http://127.0.0.1:8080" {
		t.Fatalf("以前用过的地址读得不对：%q", s.Aliases)
	}
	nine := ""
	for _, c := range "abcdefghi" {
		nine += "https://" + string(c) + ".example.com, "
	}
	for name, text := range map[string]string{
		"和 url 相同":   good + "aliases: [https://whalebridge.example]\n",
		"和 url 只差斜杠": good + "aliases: [https://whalebridge.example/]\n",
		"重复":         good + "aliases: [https://a.example.com, https://a.example.com/]\n",
		"明文公网地址":     good + "aliases: [http://bridge.example.com]\n",
		"带路径":        good + "aliases: [https://bridge.example.com/old]\n",
		"带查询":        good + "aliases: [\"https://bridge.example.com?x=1\"]\n",
		"带账号":        good + "aliases: [https://me@bridge.example.com]\n",
		"只有域名":       good + "aliases: [bridge.example.com]\n",
		"不是域名":       good + "aliases: [https://bridge_example]\n",
		"超过 8 个":     good + "aliases: [" + nine + "]\n",
	} {
		write(text)
		if _, e := hub.Load(dir); e == nil || !strings.Contains(e.Error(), "aliases") {
			t.Fatalf("%s 应被拒绝，并说出是 aliases：%v", name, e)
		}
	}
}
