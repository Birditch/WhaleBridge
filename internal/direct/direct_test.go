package direct

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"whalebridge/internal/datagram"
)

// authority is who signs the certificates of a test's peers.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newAuthority(t *testing.T) *authority {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, e)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test authority"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	must(t, e)
	cert, e := x509.ParseCertificate(der)
	must(t, e)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &authority{cert: cert, key: key, pool: pool}
}

// issue makes the certificate of one peer, as the relay's authority makes
// them: for connecting, not for listening.
func (a *authority) issue(t *testing.T, name string) (tls.Certificate, string) {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, e)
	serial, e := rand.Int(rand.Reader, big.NewInt(1<<62))
	must(t, e)
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	must(t, e)
	leaf, e := x509.ParseCertificate(der)
	must(t, e)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, KeyPin(leaf)
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func endpoint(t *testing.T) *Endpoint {
	t.Helper()
	ep, e := Open("127.0.0.1")
	must(t, e)
	t.Cleanup(ep.Close)
	return ep
}

// pair is the two ends of a meeting on this machine.
type pair struct {
	access, device     *Endpoint
	toDevice, toAccess Params
}

func newPair(t *testing.T) *pair {
	t.Helper()
	ca := newAuthority(t)
	laptop, laptopKey := ca.issue(t, "laptop")
	desktop, desktopKey := ca.issue(t, "desktop")
	p := &pair{access: endpoint(t), device: endpoint(t)}
	secret := NewSecret()
	p.toDevice = Params{Secret: secret, Remote: p.device.Local(netip.Addr{}), Certificate: laptop, Roots: ca.pool, Name: "desktop", Key: desktopKey, Streams: 0}
	p.toAccess = Params{Secret: secret, Remote: p.access.Local(netip.Addr{}), Certificate: desktop, Roots: ca.pool, Name: "laptop", Key: laptopKey, Streams: 16}
	return p
}

// meet runs both halves and returns the two sessions, or the errors.
func (p *pair) meet(t *testing.T, wait time.Duration) (access, device *Session, ea, ed error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	done := make(chan struct{})
	go func() {
		device, ed = p.device.Accept(ctx, p.toAccess)
		close(done)
	}()
	access, ea = p.access.Dial(ctx, p.toDevice)
	if ea != nil {
		cancel()
	}
	<-done
	if access != nil {
		t.Cleanup(access.Close)
	}
	if device != nil {
		t.Cleanup(device.Close)
	}
	return access, device, ea, ed
}

func (p *pair) met(t *testing.T) (access, device *Session) {
	t.Helper()
	access, device, ea, ed := p.meet(t, 10*time.Second)
	must(t, ea)
	must(t, ed)
	return access, device
}

func TestRelayTellsWhereADatagramCameFrom(t *testing.T) {
	relay, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	defer relay.Close()
	go Reflect(relay)
	ep := endpoint(t)
	got := ep.Reflexive(context.Background(), relay.LocalAddr().String(), 3*time.Second)
	want := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), ep.Port())
	if len(got) != 1 || got[0] != want {
		t.Fatalf("中继看到的地址应当是 %v，得到 %v", want, got)
	}
	// With nobody answering, it gives up when told to and returns nothing.
	silent, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	defer silent.Close()
	began := time.Now()
	if got := ep.Reflexive(context.Background(), silent.LocalAddr().String(), 400*time.Millisecond); got != nil || time.Since(began) > 2*time.Second {
		t.Fatalf("没有人回答时应当在限期内空手而归，得到 %v，用了 %s", got, time.Since(began))
	}
}

// A relay with an address of each family, on a network that carries only
// one of them: the family that answers is not held up by the one that never
// will. Every meeting begins with this question.
func TestSilentFamilyDoesNotHoldUpTheOther(t *testing.T) {
	if list, e := net.LookupIP("localhost"); e != nil || len(list) < 2 {
		t.Skip("这台机器上 localhost 只有一个地址，摆不出两个地址族")
	}
	relay, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	defer relay.Close()
	go Reflect(relay)
	ep, e := Open("")
	must(t, e)
	defer ep.Close()
	_, port, _ := net.SplitHostPort(relay.LocalAddr().String())
	began := time.Now()
	got := ep.Reflexive(context.Background(), net.JoinHostPort("localhost", port), 5*time.Second)
	if len(got) != 1 || !got[0].Addr().Is4() || got[0].Port() != ep.Port() {
		t.Fatalf("应当得到 IPv4 上的那一个地址，得到 %v", got)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("一个地址族已经回答，不该再为另一个等满限期：用了 %s", took)
	}
}

func TestRelayAnswersNoMoreThanItWasSent(t *testing.T) {
	relay, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	defer relay.Close()
	go Reflect(relay)
	c, e := net.DialUDP("udp", nil, relay.LocalAddr().(*net.UDPAddr))
	must(t, e)
	defer c.Close()
	whole, _ := request()
	// A request cut short, a request with the wrong length in it, and noise.
	for _, p := range [][]byte{whole[:20], whole[:len(whole)-4], bytes.Repeat([]byte{0x1f}, 60), {}} {
		_, e = c.Write(p)
		must(t, e)
	}
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	buf := make([]byte, 1500)
	if n, e := c.Read(buf); e == nil {
		t.Fatalf("不完整的请求不应当得到回答，得到 %d 字节", n)
	}
	_, e = c.Write(whole)
	must(t, e)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, e := c.Read(buf)
	must(t, e)
	if n > len(whole) {
		t.Fatalf("回答有 %d 字节，比请求的 %d 字节长", n, len(whole))
	}
	// The longest answer there is, to an IPv6 address, is still no longer.
	if long := reply([12]byte{}, netip.MustParseAddrPort("[2001:db8::1]:443")); len(long) > len(whole) {
		t.Fatalf("对 IPv6 地址的回答有 %d 字节，比请求的 %d 字节长", len(long), len(whole))
	}
}

// One asker gets so many answers a second and no more, and what it asks
// beyond that is not taken from what the others get.
func TestOneAskerDoesNotUseUpTheRelaysAnswers(t *testing.T) {
	var a askers
	now := time.Now()
	count := func(from string, n int, at time.Time) (answered int) {
		for range n {
			if a.allow(netip.MustParseAddr(from), at) {
				answered++
			}
		}
		return answered
	}
	if got := count("203.0.113.5", 100000, now); got != reflectBurst {
		t.Fatalf("一个地址一下子问了十万次，应当只回答 %d 次，回答了 %d 次", reflectBurst, got)
	}
	if got := count("203.0.113.6", 3, now); got != 3 {
		t.Fatalf("别的地址应当照常得到回答，3 次里回答了 %d 次", got)
	}
	// The same computer by its other name, and its neighbours in one /64.
	if got := count("::ffff:203.0.113.5", 5, now); got != 0 {
		t.Fatalf("同一个地址换一种写法不应当另算，回答了 %d 次", got)
	}
	if got := count("2001:db8:1:2::1", reflectBurst, now) + count("2001:db8:1:2:ffff::9", 5, now); got != reflectBurst {
		t.Fatalf("一个 /64 里的地址应当合在一起算，回答了 %d 次", got)
	}
	if got := count("2001:db8:1:3::1", 2, now); got != 2 {
		t.Fatalf("另一个 /64 应当另算，2 次里回答了 %d 次", got)
	}
	// A second later it may ask again, as often as it may in a second, and
	// after a long while as often as it may at once.
	if got := count("203.0.113.5", 1000, now.Add(time.Second)); got != reflectEach {
		t.Fatalf("过了一秒应当又能回答 %d 次，回答了 %d 次", reflectEach, got)
	}
	if got := count("203.0.113.5", 1000, now.Add(time.Hour)); got != reflectBurst {
		t.Fatalf("过了很久也只应当攒下 %d 次，回答了 %d 次", reflectBurst, got)
	}
	// Everybody together gets no more than the relay answers in all, and the
	// relay does not remember askers without end.
	a = askers{}
	all := 0
	for i := range 3 * reflectKnown {
		from := netip.AddrFrom4([4]byte{198, byte(18 + i>>16), byte(i >> 8), byte(i)})
		if a.allow(from, now) {
			all++
		}
	}
	if all != reflectRate {
		t.Fatalf("所有地址加在一起，一秒应当只回答 %d 次，回答了 %d 次", reflectRate, all)
	}
	if len(a.each) > reflectKnown {
		t.Fatalf("记着的地址应当有上限，现在记了 %d 个", len(a.each))
	}
}

func TestReflectionKeepsAnIPv6Address(t *testing.T) {
	for _, s := range []string{"[2001:db8::7]:40000", "203.0.113.9:65535", "[::ffff:192.0.2.1]:1"} {
		at := netip.MustParseAddrPort(s)
		var id [12]byte
		rand.Read(id[:])
		back, got, ok := answered(reply(id, at))
		want := netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
		if !ok || back != id || got != want {
			t.Fatalf("%s 往返之后是 %v（%v）", s, got, ok)
		}
	}
}

func TestProbeIsSignedForOneMeeting(t *testing.T) {
	secret, other := NewSecret(), NewSecret()
	nonce := [nonceSize]byte{1, 2, 3, 4, 5, 6, 7, 8}
	p := seal(secret, fromAccess, kindPing, nonce)
	if p[0] >= 0x40 || p[0] < 2 {
		t.Fatalf("探测包的首字节 %#x 会被当成 QUIC 包或向中继的询问", p[0])
	}
	if kind, got, ok := unseal(secret, p, fromAccess); !ok || kind != kindPing || got != nonce {
		t.Fatal("自己这次约见的探测包应当读得出来")
	}
	if _, _, ok := unseal(other, p, fromAccess); ok {
		t.Fatal("别的约见的密钥不应当通过")
	}
	if _, _, ok := unseal(secret, p, fromDevice); ok {
		t.Fatal("自己发出去又被送回来的探测包不应当算作对方的")
	}
	for i := range p {
		q := bytes.Clone(p)
		q[i] ^= 1
		if _, _, ok := unseal(secret, q, fromAccess); ok {
			t.Fatalf("改动第 %d 个字节之后仍然通过", i)
		}
	}
}

func TestOfferedAddressesAreSifted(t *testing.T) {
	ep, e := Open("")
	must(t, e)
	defer ep.Close()
	offered := []string{
		"192.168.1.7:40000", "192.168.1.7:40000", "127.0.0.1:9", "0.0.0.0:9", "224.0.0.1:9", "255.255.255.255:9",
		"[fe80::1]:9", "203.0.113.5:0", "nonsense", "203.0.113.5:4242",
	}
	got := ep.Usable(offered, false)
	want := []netip.AddrPort{netip.MustParseAddrPort("192.168.1.7:40000"), netip.MustParseAddrPort("203.0.113.5:4242")}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("应当只留下 %v，得到 %v", want, got)
	}
	// With the relay on this very machine, so may the other end be.
	if got := ep.Usable(offered, true); len(got) != 3 || got[1] != netip.MustParseAddrPort("127.0.0.1:9") {
		t.Fatalf("中继就在本机时应当留下回环地址，得到 %v", got)
	}
	var many []string
	for i := range 40 {
		many = append(many, netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)}), 5000).String())
	}
	if got := ep.Usable(many, false); len(got) != candidatesMost {
		t.Fatalf("最多只探测 %d 个地址，得到 %d 个", candidatesMost, len(got))
	}
	// A socket on loopback, as in these tests, does take a loopback address.
	if got := endpoint(t).Usable([]string{"127.0.0.1:9"}, false); len(got) != 1 {
		t.Fatalf("绑在回环地址上的端点应当接受回环地址，得到 %v", got)
	}
	// What this machine offers of itself leaves out what leads nowhere.
	for _, at := range ep.Local(netip.Addr{}) {
		if a := at.Addr(); a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() || at.Port() != ep.Port() {
			t.Fatalf("本机候选地址里不应当有 %v", at)
		}
	}
	// With one exception: the address this machine reaches the relay from,
	// when the relay is on this machine. It is listed first.
	loop := netip.MustParseAddr("127.0.0.1")
	if got := ep.Local(loop); len(got) == 0 || got[0] != netip.AddrPortFrom(loop, ep.Port()) {
		t.Fatalf("中继就在本机时，第一个候选地址应当是连中继用的回环地址，得到 %v", got)
	}
}

func TestMessagesAndBeats(t *testing.T) {
	var b bytes.Buffer
	must(t, Beat(&b))
	offer := Offer{Secret: NewSecret(), Session: bytes.Repeat([]byte{7}, 16), At: []string{"192.0.2.1:5", "[2001:db8::1]:6"}}
	must(t, Write(&b, offer))
	must(t, Beat(&b))
	must(t, Write(&b, Answer{At: []string{"198.51.100.2:7"}}))
	must(t, Beat(&b))
	must(t, Write(&b, More{At: []string{"203.0.113.9:8"}}))
	var got Offer
	must(t, Read(&b, &got))
	if !bytes.Equal(got.Secret, offer.Secret) || !bytes.Equal(got.Session, offer.Session) || len(got.At) != 2 {
		t.Fatalf("读回来的提议不一样：%+v", got)
	}
	var answer Answer
	must(t, Read(&b, &answer)) // the beat before it is passed over
	if len(answer.At) != 1 || answer.At[0] != "198.51.100.2:7" {
		t.Fatalf("读回来的答复不一样：%+v", answer)
	}
	// Next tells a beat from a message, which is how the wait afterwards is kept.
	var late More
	if message, e := Next(&b, &late); e != nil || message || late.At != nil {
		t.Fatalf("这一条应当是心跳：%v %v %+v", message, e, late)
	}
	if message, e := Next(&b, &late); e != nil || !message || len(late.At) != 1 || late.At[0] != "203.0.113.9:8" {
		t.Fatalf("这一条应当是补发的地址：%v %v %+v", message, e, late)
	}
	if _, e := Next(&b, &late); !errors.Is(e, io.EOF) {
		t.Fatalf("读完之后应当是 EOF，得到 %v", e)
	}
	if e := Write(io.Discard, Offer{At: make([]string, 1000)}); e == nil {
		t.Fatal("过长的消息应当发不出去")
	}
	if _, e := Next(bytes.NewReader([]byte{0xff, 0xff, 1, 2, 3}), &late); e == nil {
		t.Fatal("声称过长的消息应当被拒绝")
	}
	if e := Read(bytes.NewReader([]byte{0, 2, '{', '{'}), &late); e == nil {
		t.Fatal("读不懂的消息应当算错误")
	}
}

func TestTwoEndsMeetAndCarryStreams(t *testing.T) {
	access, device := newPair(t).met(t)
	if !access.Near() || !device.Near() || access.Remote().Port() != device.ep.Port() {
		t.Fatalf("两端应当看到对方在本机：%v %v", access.Remote(), device.Remote())
	}
	// The device echoes every stream until it ends, then ends its own side.
	go func() {
		for {
			c, e := device.Accept(context.Background())
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, e := io.Copy(c, c); e == nil {
					_ = c.(interface{ CloseWrite() error }).CloseWrite()
				}
			}()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, size := range []int{1, 70_000, 3 << 20} {
		c, e := access.Open(ctx)
		must(t, e)
		sent := make([]byte, size)
		rand.Read(sent)
		go func() {
			c.Write(sent)
			c.(interface{ CloseWrite() error }).CloseWrite()
		}()
		c.SetReadDeadline(time.Now().Add(20 * time.Second))
		got, e := io.ReadAll(c)
		must(t, e)
		if !bytes.Equal(got, sent) {
			t.Fatalf("%d 字节的流回来之后不一样（%d 字节）", size, len(got))
		}
		must(t, c.Close())
	}
	if rtt := access.RTT(); rtt <= 0 || rtt > time.Second {
		t.Fatalf("本机上的往返时间不应当是 %s", rtt)
	}
}

func TestSessionCarriesDatagramsOfAnySize(t *testing.T) {
	access, device := newPair(t).met(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sizes := []int{0, 1, 1100, 1500, 9000, 30_000, datagram.Most}
	for i, size := range sizes {
		payload := make([]byte, size)
		rand.Read(payload)
		for _, way := range []struct{ from, to *Session }{{access, device}, {device, access}} {
			// One that is lost is sent again: these are datagrams.
			var got []byte
			for try := 0; got == nil && try < 5; try++ {
				if !way.from.Send(datagram.Data(uint32(i), payload)) {
					t.Fatal("会话没有接下这个包")
				}
				wait, stop := context.WithTimeout(ctx, time.Second)
				got, _ = way.to.Receive(wait)
				stop()
			}
			flow, back, ok := datagram.Open(got)
			if !ok || flow != uint32(i) || !bytes.Equal(back, payload) {
				t.Fatalf("%d 字节的数据报到了之后不一样（%d 字节，流 %d，%v）", size, len(back), flow, ok)
			}
		}
	}
	// A packet no datagram can hold is dropped, and the session goes on.
	if !access.Send(datagram.Data(1, make([]byte, 400_000))) {
		t.Fatal("装不下的包应当被丢掉，而不是让会话看起来断了")
	}
	if !access.Send(datagram.Data(2, []byte("after"))) {
		t.Fatal("丢掉一个包之后会话应当照常")
	}
}

func TestOnlyThePeerTheRelayNamedIsAccepted(t *testing.T) {
	ca, stranger := newAuthority(t), newAuthority(t)
	forged, forgedKey := stranger.issue(t, "desktop")
	cases := map[string]func(p *pair){
		"名字不对":         func(p *pair) { p.toDevice.Name = "nas" },
		"钥匙不对":         func(p *pair) { _, p.toDevice.Key = ca.issue(t, "desktop") },
		"设备端认不出接入端的钥匙": func(p *pair) { _, p.toAccess.Key = ca.issue(t, "laptop") },
		"设备端认不出接入端的名字": func(p *pair) { p.toAccess.Name = "phone" },
		"证书不是登记机构签的": func(p *pair) {
			// The relay was fooled into naming this key: the name and the pin
			// match, the signature does not.
			p.toAccess.Certificate, p.toDevice.Key = forged, forgedKey
		},
		"没有可信的登记机构": func(p *pair) { p.toDevice.Roots = nil },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			spoil(p)
			access, device, ea, ed := p.meet(t, 1500*time.Millisecond)
			if ea == nil || access != nil {
				t.Fatal("接入端不应当连上")
			}
			// The device may have seen a handshake complete on its side a
			// moment before the access side turned it down. Whatever it holds
			// then is over at once and has carried nothing.
			if ed == nil {
				select {
				case <-device.Done():
				case <-time.After(3 * time.Second):
					t.Fatal("设备端留下了一个没有被对方认可的会话")
				}
			}
		})
	}
}

func TestMeetingNeedsTheSecret(t *testing.T) {
	p := newPair(t)
	p.toAccess.Secret = NewSecret() // the device signs with something else
	began := time.Now()
	_, _, ea, ed := p.meet(t, 800*time.Millisecond)
	if !errors.Is(ea, ErrNoPath) || !errors.Is(ed, ErrNoPath) {
		t.Fatalf("密钥不同的两端不应当相遇：%v %v", ea, ed)
	}
	if time.Since(began) > 3*time.Second {
		t.Fatalf("应当在限期内放弃，用了 %s", time.Since(began))
	}
}

func TestAddressNobodyAnswersAtIsPassedOver(t *testing.T) {
	p := newPair(t)
	dead, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	gone := dead.LocalAddr().(*net.UDPAddr).AddrPort()
	dead.Close()
	p.toDevice.Remote = append([]netip.AddrPort{gone, netip.MustParseAddrPort("127.0.0.1:9")}, p.toDevice.Remote...)
	access, _ := p.met(t)
	if access.Remote().Port() != p.device.Port() {
		t.Fatalf("应当连到有人回答的那个地址，连到了 %v", access.Remote())
	}
}

func TestDeviceLearnsAnAddressItWasNotTold(t *testing.T) {
	// The access side is behind a router that gave this destination a port
	// of its own: what it offered leads nowhere. Its probe still arrives, and
	// the device answers where it came from.
	p := newPair(t)
	p.toAccess.Remote = []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9")}
	access, device := p.met(t)
	if device.Remote().Port() != p.access.Port() || access.Remote().Port() != p.device.Port() {
		t.Fatalf("两端应当在实际的地址上相遇：%v %v", access.Remote(), device.Remote())
	}
}

// An end says at once where its own machine has its socket, and where the
// relay sees it when the relay has answered. What comes late is probed as
// soon as it is known, whether the probing has begun by then or not.
func TestAddressToldLateIsProbed(t *testing.T) {
	nowhere := []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9")}
	for name, tell := range map[string]func(p *pair, real []netip.AddrPort){
		"探测开始之后": func(p *pair, real []netip.AddrPort) {
			time.AfterFunc(400*time.Millisecond, func() { p.access.Aim(real) })
		},
		"探测开始之前": func(p *pair, real []netip.AddrPort) { p.access.Aim(real) },
	} {
		p := newPair(t)
		real := p.toDevice.Remote
		// Neither knows where the other is: no probe of either arrives.
		p.toDevice.Remote, p.toAccess.Remote = nowhere, nowhere
		began := time.Now()
		tell(p, real)
		access, device := p.met(t)
		if access.Remote().Port() != p.device.Port() || device.Remote().Port() != p.access.Port() {
			t.Fatalf("%s：两端应当在后来说的地址上相遇：%v %v", name, access.Remote(), device.Remote())
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Fatalf("%s：补发的地址应当立刻被探测，花了 %s", name, took)
		}
		access.Close()
		device.Close()
	}
	// However many it is told of, an end probes no more than it would.
	ep := endpoint(t)
	var many []netip.AddrPort
	for i := range 3 * targetsMost {
		many = append(many, netip.AddrPortFrom(netip.MustParseAddr("192.0.2.1"), uint16(1000+i)))
	}
	ep.Aim(many)
	m := ep.begin(Params{Secret: NewSecret(), Remote: many[targetsMost:]}, fromAccess, fromDevice)
	defer ep.end()
	ep.Aim(many)
	ep.Aim(many[targetsMost:])
	m.mu.Lock()
	n := len(m.targets)
	m.mu.Unlock()
	if n != targetsMost {
		t.Fatalf("探测的地址应当到 %d 个为止，有 %d 个", targetsMost, n)
	}
}

func TestEndingOneSideEndsTheOther(t *testing.T) {
	access, device := newPair(t).met(t)
	c, e := access.Open(context.Background())
	must(t, e)
	_, e = c.Write([]byte("x"))
	must(t, e)
	peer, e := device.Accept(context.Background())
	must(t, e)
	device.Close()
	select {
	case <-access.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("一端结束之后另一端没有立刻知道")
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e := c.Read(make([]byte, 1)); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatalf("对方结束会话，流应当报告被对方切断，得到 %v", e)
	}
	if _, e := peer.Read(make([]byte, 2)); e == nil {
		t.Fatal("结束会话的一端自己的流也应当结束")
	}
	if access.Send(datagram.Data(1, []byte("x"))) {
		t.Fatal("结束了的会话不应当再接包")
	}
	if _, e := access.Open(context.Background()); e == nil {
		t.Fatal("结束了的会话不应当再开流")
	}
}

func TestStreamThatIsGivenUpIsSeenAsCut(t *testing.T) {
	access, device := newPair(t).met(t)
	c, e := access.Open(context.Background())
	must(t, e)
	_, e = c.Write([]byte("hello"))
	must(t, e)
	peer, e := device.Accept(context.Background())
	must(t, e)
	buf := make([]byte, 16)
	if n, e := io.ReadFull(peer, buf[:5]); e != nil || string(buf[:n]) != "hello" {
		t.Fatalf("设备端应当读到 hello：%q %v", buf[:n], e)
	}
	// Given up without an orderly end: the other side must not take it for one.
	must(t, c.Close())
	peer.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e := peer.Read(buf); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatalf("被放弃的流应当报告被对方切断，得到 %v", e)
	}
	// Ended in order and then closed: everything written still arrives.
	c, e = access.Open(context.Background())
	must(t, e)
	big := make([]byte, 600_000)
	rand.Read(big)
	done := make(chan []byte, 1)
	go func() {
		peer, e := device.Accept(context.Background())
		if e != nil {
			done <- nil
			return
		}
		got, _ := io.ReadAll(peer)
		done <- got
	}()
	_, e = c.Write(big)
	must(t, e)
	must(t, c.(interface{ CloseWrite() error }).CloseWrite())
	must(t, c.Close())
	select {
	case got := <-done:
		if !bytes.Equal(got, big) {
			t.Fatalf("先有序结束再关闭，写下的 %d 字节应当全部到达，到了 %d 字节", len(big), len(got))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("等不到设备端读完")
	}
}

func TestPathThatFallsSilentEndsTheSession(t *testing.T) {
	p := newPair(t)
	p.toDevice.Quiet, p.toAccess.Quiet = 1200*time.Millisecond, 1200*time.Millisecond
	access, device := p.met(t)
	// The device vanishes without a word: its socket is gone, as when the
	// machine loses its network.
	device.ep.Close()
	began := time.Now()
	select {
	case <-access.Done():
	case <-time.After(6 * time.Second):
		t.Fatal("对端失联之后会话没有在限期内结束")
	}
	if took := time.Since(began); took < 300*time.Millisecond {
		t.Fatalf("没有人告知的情况下不应当在 %s 内就结束", took)
	}
	if !access.Lost() {
		t.Fatal("什么都收不到而结束的会话，应当算作路径不通")
	}
}

// A session is lost when nothing came through any more. One that either end
// closed was not: the path carried the word.
func TestOnlyASilentPathIsALostOne(t *testing.T) {
	ended := func(s *Session) {
		t.Helper()
		select {
		case <-s.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("一端结束之后另一端没有立刻知道")
		}
	}
	access, device := newPair(t).met(t)
	if access.Lost() || device.Lost() {
		t.Fatal("还在的会话不算路径不通")
	}
	access.GiveUp()
	ended(device)
	if !access.Lost() || device.Lost() {
		t.Fatalf("放弃路径的一端应当算路径不通（%v），被告知结束的一端不算（%v）", access.Lost(), device.Lost())
	}
	access, device = newPair(t).met(t)
	device.Close()
	ended(access)
	if access.Lost() || device.Lost() {
		t.Fatal("由一端正常结束的会话不算路径不通")
	}
}

// An end that is about to go says so, and saying so ends nothing: the other
// end hears it, and the session and its streams go on until somebody closes.
func TestLeavingIsSaidAndEndsNothing(t *testing.T) {
	access, device := newPair(t).met(t)
	told := func(s *Session) bool {
		select {
		case <-s.Leaving():
			return true
		case <-time.After(300 * time.Millisecond):
			return false
		}
	}
	if told(access) || told(device) {
		t.Fatal("没有人说要走")
	}
	heard := device.Heard()
	access.Leave()
	access.Leave() // said once
	within := time.After(3 * time.Second)
	select {
	case <-device.Leaving():
	case <-within:
		t.Fatal("一端说了要走，另一端应当听到")
	}
	if device.Heard() <= heard {
		t.Fatal("收到了对方发来的东西，收到的包数应当增加")
	}
	if told(access) {
		t.Fatal("要走的是接入端，设备没有说")
	}
	c, e := access.Open(context.Background())
	must(t, e)
	_, e = c.Write([]byte("still here"))
	must(t, e)
	peer, e := device.Accept(context.Background())
	must(t, e)
	buf := make([]byte, 10)
	peer.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, e = io.ReadFull(peer, buf); e != nil || string(buf) != "still here" {
		t.Fatalf("说了要走之后，会话和流应当照常：%q %v", buf, e)
	}
	// Both may be stopping at once.
	device.Leave()
	select {
	case <-access.Leaving():
	case <-time.After(3 * time.Second):
		t.Fatal("两端可以都说要走")
	}
	select {
	case <-access.Done():
		t.Fatal("说要走不等于结束会话")
	default:
	}
}

// An address that is to be left out is not connected to, whatever answers
// there.
func TestAddressToAvoidIsNotConnectedTo(t *testing.T) {
	p := newPair(t)
	p.toDevice.Avoid = []netip.Addr{netip.MustParseAddr("192.0.2.1")}
	access, _ := p.met(t)
	here := access.Remote().Addr()
	p = newPair(t)
	p.toDevice.Avoid = []netip.Addr{here}
	if _, _, e, _ := p.meet(t, 1500*time.Millisecond); !errors.Is(e, ErrNoPath) {
		t.Fatalf("对方只有一个要避开的地址时应当约不成，得到 %v", e)
	}
}

// muted is a socket that can be told to lose everything it is given to send,
// without a word to whoever sends: a path that has stopped carrying one way.
type muted struct {
	*net.UDPConn
	on *atomic.Bool
}

func (m muted) WriteTo(p []byte, to net.Addr) (int, error) {
	if m.on.Load() {
		return len(p), nil
	}
	return m.UDPConn.WriteTo(p, to)
}

func (m muted) WriteMsgUDP(p, oob []byte, to *net.UDPAddr) (int, int, error) {
	if m.on.Load() {
		return len(p), len(oob), nil
	}
	return m.UDPConn.WriteMsgUDP(p, oob, to)
}

// A session whose datagrams matter does not go on sending them into a path
// that carries nothing back: it ends within moments, long before the
// connection itself would give the path up, and whoever sent them can send
// the next ones another way. While both directions work, and while nothing is
// being sent, it stays.
func TestRestlessSessionGivesUpASilentPath(t *testing.T) {
	var lost atomic.Bool
	plain := socket
	socket = func(pc *net.UDPConn) net.PacketConn { return muted{pc, &lost} }
	p := newPair(t)
	socket = plain
	// Both ends send through such a socket. Once it is muted nothing arrives
	// either way, and it is the device, which has something to send, that
	// has to find out.
	p.toDevice.Quiet, p.toAccess.Quiet = 30*time.Second, 30*time.Second
	p.toAccess.Restless = 300 * time.Millisecond
	access, device := p.met(t)
	go func() {
		for {
			if _, e := access.Receive(context.Background()); e != nil {
				return
			}
		}
	}()
	chatter := func(d time.Duration) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if !device.Send([]byte("is anybody there")) {
				return false
			}
		}
		return true
	}
	if !chatter(1200 * time.Millisecond) {
		t.Fatal("两个方向都通的时候，会话不该结束")
	}
	// Nothing is being sent: a path that is merely idle is not given up.
	select {
	case <-device.Done():
		t.Fatal("没有在发东西的时候，会话不该结束")
	case <-time.After(900 * time.Millisecond):
	}
	lost.Store(true)
	// The first packets after that are still taken: nobody knows yet.
	began := time.Now()
	for chatter(50 * time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatal("发出去的东西没有任何回音，会话却一直没有结束")
		}
	}
	if took := time.Since(began); took < 250*time.Millisecond {
		t.Fatalf("只过了 %s 就放弃了这条路，太急", took)
	}
	select {
	case <-device.Done():
	case <-time.After(time.Second):
		t.Fatal("不再接收数据报的会话应当已经结束")
	}
}

// What the watching is made of, step by step: it takes several unanswered
// packets and the whole of the time, and anything heard starts it anew.
func TestSilenceTakesTimeAndSeveralPackets(t *testing.T) {
	at := time.Now()
	after := func(d time.Duration) time.Time { return at.Add(d) }
	const limit = time.Second
	var w silence
	for _, step := range []struct {
		after          time.Duration
		sent, received uint64
		over           bool
		why            string
	}{
		{0, 10, 10, false, "刚开始"},
		{100 * time.Millisecond, 10, 10, false, "什么都没发"},
		{200 * time.Millisecond, 11, 10, false, "发了一个，才刚发"},
		{1300 * time.Millisecond, 12, 10, false, "过了限期，但只有两个没回音"},
		{1400 * time.Millisecond, 13, 10, true, "三个没回音，也过了限期"},
		{1500 * time.Millisecond, 14, 11, false, "听到了一个，重新算"},
		{1600 * time.Millisecond, 20, 11, false, "又发了很多，才刚发"},
		{2500 * time.Millisecond, 30, 11, false, "还没到限期"},
		{2700 * time.Millisecond, 31, 11, true, "到了"},
	} {
		if got := w.over(after(step.after), step.sent, step.received, limit); got != step.over {
			t.Fatalf("%s：应当是 %v，得到 %v", step.why, step.over, got)
		}
	}
}

func TestSocketIsGivenBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上刚关闭的端口不一定能立刻重新绑定")
	}
	access, device := newPair(t).met(t)
	ports := []uint16{access.ep.Port(), device.ep.Port()}
	access.Close()
	device.Close()
	access.Close() // closing twice is harmless
	for _, port := range ports {
		var e error
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
			var pc *net.UDPConn
			if pc, e = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)}); e == nil {
				pc.Close()
				break
			}
		}
		if e != nil {
			t.Fatalf("会话结束之后端口 %d 应当已经还给系统：%v", port, e)
		}
	}
}
