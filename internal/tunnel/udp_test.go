package tunnel

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/datagram"
)

// packetPort finds a UDP port of this computer that nobody listens on.
func packetPort(t *testing.T) string {
	t.Helper()
	for range 200 {
		at := fmt.Sprintf("127.0.0.1:%d", portsFrom+int(nextPort.Add(1)%portsEach))
		ua, _ := net.ResolveUDPAddr("udp", at)
		if c, e := net.ListenUDP("udp", ua); e == nil {
			c.Close()
			return at
		}
	}
	t.Fatal("找不到空闲的 UDP 端口")
	return ""
}

// portEcho is a UDP service that answers every datagram with the port it came
// from and the datagram itself, so that a test sees the senders the way the
// service does.
func portEcho(t *testing.T) *net.UDPConn {
	t.Helper()
	c, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, e)
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, datagram.Most+1)
		for {
			n, from, e := c.ReadFromUDPAddrPort(buf)
			if e != nil {
				return
			}
			_, _ = c.WriteToUDPAddrPort(append([]byte{byte(from.Port() >> 8), byte(from.Port())}, buf[:n]...), from)
		}
	}()
	return c
}

type packetLab struct {
	Options
	relay, device, access *Service
	ages                  datagram.Ages
	t                     *testing.T
}

func (l *packetLab) path(role string) string { return filepath.Join(l.Dir, role, "bridge.yaml") }
func (l *packetLab) status() Status          { return l.relay.report().Routes[0] }

func (l *packetLab) start(role string) *Service {
	l.t.Helper()
	var s *Service
	var e error
	for range 20 {
		cfg := loadTest(l.t, l.path(role))
		cfg.Ages = l.ages
		if s, e = Serve(cfg, false); e == nil || !strings.Contains(e.Error(), "监听失败") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(l.t, e)
	return s
}

// packets sets up a relay, a device whose target is a UDP service and an
// access side that listens for datagrams.
func packets(t *testing.T, ages datagram.Ages, adjust func(role string, c *Config)) *packetLab {
	t.Helper()
	relay, admin := listener(t), listener(t)
	target := portEcho(t)
	l := &packetLab{Options: Options{Dir: filepath.Join(t.TempDir(), "kit"), Server: relay.Addr().String(), Listen: relay.Addr().String(),
		Target: target.LocalAddr().String(), Local: packetPort(t), Admin: admin.Addr().String(), Route: "game"}, ages: ages, t: t}
	must(t, Initialize(l.Options))
	for _, role := range []string{"device", "access", "relay"} {
		p := l.path(role)
		c := loadTest(t, p).Config
		c.Pool, c.BurstPool, c.Limit, c.Queue = 2, 0, 16, 8
		c.Heartbeat, c.Pong, c.Handshake, c.Dial = 120*time.Millisecond, time.Second, 2*time.Second, time.Second
		c.Wait, c.Drain, c.RetryMin, c.RetryMax = 2*time.Second, 250*time.Millisecond, 100*time.Millisecond, 400*time.Millisecond
		if role != "relay" {
			c.Routes[0].Proto = "udp"
		}
		c.Direct = "off" // through the relay, unless a test says otherwise
		if adjust != nil {
			adjust(role, &c)
		}
		writeTest(t, p, c)
	}
	relay.Close()
	admin.Close()
	t.Cleanup(func() {
		for _, s := range []*Service{l.access, l.device, l.relay} {
			if s != nil {
				s.Close()
			}
		}
	})
	l.relay, l.device, l.access = l.start("relay"), l.start("device"), l.start("access")
	eventually(t, func() bool { return l.status().Ready })
	return l
}

// sender is a local program that talks to the access side's address.
type sender struct {
	*net.UDPConn
	t *testing.T
}

func (l *packetLab) sender() *sender {
	l.t.Helper()
	to, e := net.ResolveUDPAddr("udp", l.Local)
	must(l.t, e)
	c, e := net.DialUDP("udp", nil, to)
	must(l.t, e)
	l.t.Cleanup(func() { c.Close() })
	return &sender{c, l.t}
}

// ask sends a datagram and waits for its answer: the port the service saw it
// come from. It asks again while nothing comes back, as a program that speaks
// UDP would.
func (s *sender) ask(payload []byte) (port int) {
	s.t.Helper()
	buf := make([]byte, datagram.Most+1)
	for until := time.Now().Add(8 * time.Second); time.Now().Before(until); {
		if _, e := s.Write(payload); e != nil {
			time.Sleep(20 * time.Millisecond) // nobody listened a moment ago
			continue
		}
		s.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		for {
			n, e := s.Read(buf)
			if e != nil {
				break
			}
			if n >= 2 && bytes.Equal(buf[2:n], payload) {
				return int(buf[0])<<8 | int(buf[1])
			}
		}
	}
	s.t.Fatalf("%d 字节的数据报没有等到应答", len(payload))
	return 0
}

// Datagrams of every size reach the service and its answers come back, each
// local sender is a peer of its own there, and all of them travel in one
// stream through the relay.
func TestDatagramsThroughTheRelay(t *testing.T) {
	l := packets(t, datagram.Ages{}, nil)
	a, b := l.sender(), l.sender()
	pa := a.ask([]byte("hello"))
	pb := b.ask([]byte("world"))
	if pa == pb || pa == 0 || pb == 0 {
		t.Fatalf("两个发送方在服务那里应当是两个对端：%d %d", pa, pb)
	}
	sizes := []int{0, 1, 1200, 1500, 9000}
	if runtime.GOOS == "linux" {
		// The largest a socket takes is the system's to say: macOS stops at
		// 9216 bytes unless it is told otherwise.
		sizes = append(sizes, 60000)
	}
	for _, size := range sizes {
		big := make([]byte, size)
		_, _ = rand.Read(big)
		if got := a.ask(big); got != pa {
			t.Fatalf("%d 字节：同一个发送方在服务那里换了端口 %d → %d", size, pa, got)
		}
	}
	if got := b.ask([]byte("again")); got != pb {
		t.Fatalf("另一个发送方换了端口 %d → %d", pb, got)
	}
	st := l.status()
	if st.Active != 1 || st.Streams != 1 {
		t.Fatalf("全部数据报应当走同一条流：进行中 %d，累计 %d", st.Active, st.Streams)
	}
	if st.Up < 11000 || st.Down < 11000 {
		t.Fatalf("中继应当数到了这些字节：上行 %d，下行 %d", st.Up, st.Down)
	}
	dev := l.device.Engine().ByRoute["game"]
	if n := dev.Flows(); n != 2 {
		t.Fatalf("设备上应当有 2 条流，有 %d 条", n)
	}
	if n := l.access.Engine().ByRoute["game"].Flows(); n != 2 {
		t.Fatalf("接入端应当有 2 条流，有 %d 条", n)
	}
	if got := dev.Snapshot().Target; got != "可达" {
		t.Fatalf("UDP 的目标没有办法探测，应当算可达，得到 %q", got)
	}
}

// The stream through the relay is given back once nothing has used it for a
// while, and the next datagram opens another.
func TestQuietDatagramStreamIsGivenBack(t *testing.T) {
	l := packets(t, datagram.Ages{Young: 200 * time.Millisecond, Settled: 400 * time.Millisecond}, nil)
	s := l.sender()
	s.ask([]byte("one"))
	eventually(t, func() bool { return l.status().Active == 1 })
	eventually(t, func() bool { return l.status().Active == 0 })
	eventually(t, func() bool { return l.device.Engine().ByRoute["game"].Flows() == 0 })
	s.ask([]byte("two"))
	if st := l.status(); st.Streams != 2 {
		t.Fatalf("应当另开了一条流，累计 %d 条", st.Streams)
	}
	// No stream ended in a way worth an operator's attention.
	for _, svc := range []*Service{l.relay, l.device, l.access} {
		for _, ev := range svc.Journal.Recent(256) {
			if ev.Level == "warn" && strings.HasPrefix(ev.Code, "stream_") {
				t.Fatalf("空闲回收不该记成异常：%+v", ev)
			}
		}
	}
}

// A relay that restarts takes the stream with it and not the flows: once the
// path is back the service still sees the sender it saw before.
func TestFlowsOutliveTheStream(t *testing.T) {
	l := packets(t, datagram.Ages{}, nil)
	s := l.sender()
	before := s.ask([]byte("before"))
	l.relay.Close()
	l.relay = l.start("relay")
	if after := s.ask([]byte("after")); after != before {
		t.Fatalf("中继重启之后，服务看到的发送方端口变了：%d → %d", before, after)
	}
}

func TestProtoIsForTheEnds(t *testing.T) {
	l := packets(t, datagram.Ages{}, nil)
	relay := loadTest(t, l.path("relay")).Config
	relay.Routes[0].Proto = "udp"
	if relay.Validate() == nil {
		t.Fatal("中继的路由不该写 proto")
	}
	device := loadTest(t, l.path("device")).Config
	device.Routes[0].Proto = "sctp"
	if device.Validate() == nil {
		t.Fatal("proto 只该是 tcp 或 udp")
	}
	device.Routes[0].Proto = "tcp"
	if e := device.Validate(); e != nil {
		t.Fatal(e)
	}
}
