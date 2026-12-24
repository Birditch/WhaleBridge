package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/cli"
	"whalebridge/internal/hub"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/tunnel"
)

// view03 is what whale 0.3 reads the hub's answer into, copied from there.
type view03 struct {
	ID, Name, State, Address, Account, Hub, Offered string
	Paused                                          bool
	Device                                          *struct {
		Online bool
		Target string
		Since  *time.Time
	}
	Traffic struct{ Up, Down, Streams int64 }
}

// head03 signs a request the way whale 0.3 does. What is signed is written
// out here rather than taken from the program, which may change its own.
func head03(m *agent.Machine, path string, at time.Time, body []byte) map[string]string {
	sec, nonce, sum := strconv.FormatInt(at.Unix(), 10), hubapi.Token(16), sha256.Sum256(body)
	sig := ed25519.Sign(m.Key, []byte("whale-machine-v1\n"+m.Hub.Base+"\nPOST\n"+path+"\n"+sec+"\n"+nonce+"\n"+hex.EncodeToString(sum[:])))
	return map[string]string{"User-Agent": "whale/0.3.0", "X-Whale-Machine": m.State.Device.ID, "X-Whale-Time": sec, "X-Whale-Nonce": nonce,
		"X-Whale-Certificate": base64.StdEncoding.EncodeToString(m.Leaf.Raw), "X-Whale-Signature": base64.StdEncoding.EncodeToString(sig)}
}

func ask03(m *agent.Machine, what string, in, out any) error {
	body := []byte("{}")
	if in != nil {
		body, _ = json.Marshal(in)
	}
	path := "/api/v1/machine/" + what
	return m.Hub.Ask(context.Background(), path, head03(m, path, time.Now(), body), body, out)
}

func status03(t *testing.T, m *agent.Machine) (v view03) {
	t.Helper()
	var raw json.RawMessage
	must(t, ask03(m, "status", nil, &raw))
	must(t, json.Unmarshal(raw, &v))
	// A field that is missing would read as empty without a word.
	var has map[string]json.RawMessage
	must(t, json.Unmarshal(raw, &has))
	for _, name := range []string{"id", "name", "state", "address", "account", "hub", "offered", "paused", "device", "traffic"} {
		if _, ok := has[name]; !ok {
			t.Fatalf("回答里缺少 0.3 会读的 %s：%s", name, raw)
		}
	}
	return v
}

// renew03 is how whale 0.3 renews, with the checks it makes of the answer.
func renew03(m *agent.Machine) (*x509.Certificate, error) {
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, m.Key)
	if e != nil {
		return nil, e
	}
	var out struct{ Certificate string }
	if e = ask03(m, "renew", map[string]string{"csr": string(tunnel.Encode("CERTIFICATE REQUEST", csr))}, &out); e != nil {
		return nil, e
	}
	block, _ := pem.Decode([]byte(out.Certificate))
	if block == nil {
		return nil, errors.New("证书无法解析")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return nil, e
	}
	if pub, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || !pub.Equal(m.Key.Public()) || !leaf.NotAfter.After(m.Leaf.NotAfter) {
		return nil, errors.New("证书不属于这台电脑")
	}
	return leaf, nil
}

// expiring replaces a machine's certificate by one for the same key that ends
// at the given moment. It begins no earlier than the authority itself did.
func (r *hubRig) expiring(m *agent.Machine, at time.Time) {
	r.t.Helper()
	cert := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: m.State.Device.ID}, NotBefore: time.Now().Add(-4 * time.Minute), NotAfter: at,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, r.hub.CA.Cert, m.Key.Public(), r.hub.CA.Key)
	must(r.t, e)
	m.Leaf, e = x509.ParseCertificate(der)
	must(r.t, e)
	must(r.t, platform.WriteFile(filepath.Join(m.Dir, "identity.crt"), tunnel.Encode("CERTIFICATE", der), 0600))
}

// TestMachineOf03KeepsWorking: whale 0.3 on a machine that came through the
// migration can still ask after itself, renew and leave, and understands what
// it is told.
func TestMachineOf03KeepsWorking(t *testing.T) {
	r := stage03(t, nil)
	desk, away, visitor := r.enrolled03("h-desk"), r.enrolled03("h-away"), r.enrolled03("h-visitor")
	r.expiring(away, time.Now().Add(-time.Minute))
	r.from03(func(d records) {
		d.bridge03("b-desk", 2001, "书房", 1750000010, 0, linkA)
		d.identity03(desk, "b-desk", "device", "书房", tunnel.KeyPin(desk.Leaf), 1750000011)
		d.identity03(visitor, "b-desk", "access", "笔记本", tunnel.KeyPin(visitor.Leaf), 1750000012)
		d.bridge03("b-away", 2001, "外面", 1750000020, 1, linkB)
		d.identity03(away, "b-away", "device", "外面", tunnel.Pin(away.Leaf), 1750000021) // pinned as one certificate
		d.exec("INSERT INTO wb_totals VALUES ('b-desk', 1000, 2000, 3)")
	})
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	r.stock(map[string]string{"RELEASE.json": `{"version":"9.9.9","files":{}}`})

	host := "ws://" + strings.TrimPrefix(r.base, "http://") + "/t/"
	v := status03(t, desk)
	if v.ID != "b-desk" || v.Name != "书房" || v.State != "device_offline" || v.Address != host+linkA || v.Account != "alice" || v.Hub != r.base || v.Offered != "9.9.9" ||
		v.Paused || v.Device == nil || v.Device.Online || v.Device.Since != nil || v.Traffic.Up != 1000 || v.Traffic.Down != 2000 || v.Traffic.Streams != 3 {
		t.Fatalf("离线时的状态不对：%+v %+v", v, v.Device)
	}
	r.serve03(desk, "b-desk", r.echo.Addr().String())
	eventually(t, func() bool { v = status03(t, desk); return v.State == "ready" })
	if v.Device == nil || !v.Device.Online || v.Device.Target != "reachable" || v.Device.Since == nil {
		t.Fatalf("在线时的状态不对：%+v", v.Device)
	}
	if v = status03(t, away); v.State != "paused" || !v.Paused || v.ID != "b-away" || v.Address != host+linkB {
		t.Fatalf("暂停的电脑应当知道自己被暂停：%+v", v)
	}

	// One whose certificate ran out while it was away gets a new one for the
	// same key, and the relay takes that.
	if cfg, e := cli.AccessTo(away, "b-away", ""); e != nil {
		t.Fatal(e)
	} else if _, e = cli.ProbeRoute(context.Background(), cfg); e == nil {
		t.Fatal("过期的证书不应被中继接受，这个测试什么也没证明")
	}
	leaf, e := renew03(away)
	must(t, e)
	if leaf.Subject.CommonName != "h-away" || time.Until(leaf.NotAfter) < 300*24*time.Hour {
		t.Fatalf("续期得到的证书不对：%s %s", leaf.Subject.CommonName, leaf.NotAfter)
	}
	old := away.Leaf
	away.Leaf = leaf
	if code := r.do(alice, "PATCH", "/api/v1/services/b-away", map[string]any{"paused": false}, nil); code != 200 {
		t.Fatalf("恢复返回 %d", code)
	}
	r.serve03(away, "b-away", r.echo.Addr().String())
	eventually(t, func() bool { return status03(t, away).State == "ready" })
	r.restart(nil)
	eventually(t, func() bool { return status03(t, away).State == "ready" })
	// The answer to a renewal may get lost: the certificate before it is still
	// good for asking again.
	kept := away.Leaf
	away.Leaf = old
	if _, e = renew03(away); e != nil {
		t.Fatalf("续期的回答丢了之后应当能用原来的证书再要一次：%v", e)
	}
	away.Leaf = kept
	// Another key is not signed by asking to renew.
	theirs := *desk
	_, theirs.Key, e = ed25519.GenerateKey(rand.Reader)
	must(t, e)
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, theirs.Key)
	must(t, e)
	refused(t, ask03(desk, "renew", map[string]string{"csr": string(tunnel.Encode("CERTIFICATE REQUEST", csr))}, nil), 422, "invalid")
	refused(t, ask03(&theirs, "status", nil, nil), 401, "unverified")

	// Leaving takes the machine, its service and its address, and nothing else.
	must(t, ask03(desk, "leave", nil, nil))
	if _, code := r.deviceOf(alice, "h-desk"); code != 404 {
		t.Fatalf("离开之后设备应当没有了，得到 %d", code)
	}
	if _, code := r.serviceOf(alice, "b-desk"); code != 404 {
		t.Fatalf("离开之后服务应当没有了，得到 %d", code)
	}
	if code := r.status("/t/" + linkA); code != 404 {
		t.Fatalf("离开之后地址应为 404，得到 %d", code)
	}
	if list := r.devicesOf(alice); len(list) != 2 {
		t.Fatalf("离开只应带走自己：%s", asText(list))
	}
	eventually(t, func() bool { return status03(t, away).State == "ready" })
	// This is the one word that makes whale 0.3 clear its enrolment.
	for _, what := range []string{"status", "leave"} {
		refused(t, ask03(desk, what, nil, nil), 410, "machine_removed")
	}
	_, e = renew03(desk)
	refused(t, e, 410, "machine_removed")
}

// TestMachineOf03IsToldWhy: each thing the hub may hold against a machine
// reaches whale 0.3 in a word it knows. Only a machine that is out for good is
// told the word that makes it clear its enrolment.
func TestMachineOf03IsToldWhy(t *testing.T) {
	r := stage03(t, nil)
	desk, spare := r.enrolled03("h-desk"), r.enrolled03("h-spare")
	r.from03(func(d records) {
		d.bridge03("b-desk", 2001, "书房", 1750000010, 0, linkA)
		d.identity03(desk, "b-desk", "device", "书房", tunnel.KeyPin(desk.Leaf), 1750000011)
		d.bridge03("b-spare", 2001, "备用", 1750000020, 0, linkB)
		d.identity03(spare, "b-spare", "device", "备用", tunnel.KeyPin(spare.Leaf), 1750000021)
	})
	alice, captain := browser(), browser()
	r.signIn(captain, 1001, "captain", "")

	// A request is good once, for one path, while it is fresh.
	ctx, body, path := context.Background(), []byte("{}"), "/api/v1/machine/status"
	head := head03(desk, path, time.Now(), body)
	refused(t, desk.Hub.Ask(ctx, "/api/v1/machine/leave", head, body, nil), 401, "unverified")
	refused(t, desk.Hub.Ask(ctx, path, head, []byte(`{"x":1}`), nil), 401, "unverified")
	must(t, desk.Hub.Ask(ctx, path, head, body, nil))
	refused(t, desk.Hub.Ask(ctx, path, head, body, nil), 401, "unverified")
	for _, off := range []time.Duration{-time.Hour, time.Hour} {
		refused(t, desk.Hub.Ask(ctx, path, head03(desk, path, time.Now().Add(off), body), body, nil), 401, "clock")
	}
	// A certificate of its own making is none.
	forged := *desk
	other := &hubRig{t: t, hub: &hub.Hub{CA: &tunnel.Authority{}}}
	var e error
	other.hub.CA, _, e = hub.OpenCA(t.TempDir())
	must(t, e)
	forged.Dir = t.TempDir()
	other.expiring(&forged, time.Now().Add(time.Hour))
	refused(t, ask03(&forged, "leave", nil, nil), 401, "unverified")

	// Switched off is not removed.
	for _, off := range []bool{true, false} {
		if code := r.do(captain, "PATCH", "/api/v1/admin/users/2001", map[string]any{"disabled": off}, nil); code != 200 {
			t.Fatalf("停用或恢复返回 %d", code)
		}
		if off {
			for _, what := range []string{"status", "leave"} {
				refused(t, ask03(desk, what, nil, nil), 403, "account_disabled")
			}
		}
	}
	status03(t, desk)

	// Its key was taken away: to whale 0.3, which knows no other way to say
	// it, that is removed. Its place and its address are still there.
	r.signIn(alice, 2001, "alice", "")
	if code := r.do(alice, "DELETE", "/api/v1/devices/h-desk/key", nil, nil); code != 204 {
		t.Fatalf("吊销返回 %d", code)
	}
	for _, what := range []string{"status", "leave"} {
		refused(t, ask03(desk, what, nil, nil), 410, "machine_removed")
	}
	_, e = renew03(desk)
	refused(t, e, 410, "machine_removed")
	refused(t, desk.Call(ctx, "/api/v1/device/status", nil, nil), 410, "device_revoked")
	if s, code := r.serviceOf(alice, "b-desk"); code != 200 || !strings.HasSuffix(s.Address, linkA) {
		t.Fatalf("被吊销的电脑不应能带走它的位置：%d %+v", code, s)
	}

	// Its only service was removed in the console: still enrolled, nothing to
	// reach.
	if code := r.do(alice, "DELETE", "/api/v1/services/b-spare", nil, nil); code != 204 {
		t.Fatalf("移除服务返回 %d", code)
	}
	if v := status03(t, spare); v.ID != "h-spare" || v.State != "new" || v.Address != "" || v.Device != nil || v.Account != "alice" {
		t.Fatalf("没有服务的电脑得到的状态不对：%+v", v)
	}
}
