package datagram

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func random(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		t.Fatal(e)
	}
	return b
}

func eventually(t *testing.T, f func() bool) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("等待状态超时")
}

// A datagram of any size a socket can take comes out of its pieces as it went
// in, whatever order they arrive in.
func TestPiecesAddUpToTheDatagram(t *testing.T) {
	for _, size := range []int{0, 1, 1190, 1191, 1200, 9000, Most} {
		payload := random(t, size)
		whole := Data(7, payload)
		pieces, e := Split(whole, uint16(size), 1200)
		if e != nil {
			t.Fatal(size, e)
		}
		if len(whole) <= 1200 && (len(pieces) != 1 || &pieces[0][0] != &whole[0]) {
			t.Fatal("装得下的数据报不该被切开", size)
		}
		mrand.Shuffle(len(pieces), func(i, j int) { pieces[i], pieces[j] = pieces[j], pieces[i] })
		var j Joiner
		var got []byte
		for i, p := range pieces {
			if len(p) > 1200 {
				t.Fatalf("一片有 %d 字节，超过了 1200", len(p))
			}
			out, ok := j.Add(p)
			if ok != (i == len(pieces)-1) {
				t.Fatalf("%d 字节：第 %d 片（共 %d 片）之后 ok=%v", size, i, len(pieces), ok)
			}
			got = out
		}
		flow, back, ok := Open(got)
		if !ok || flow != 7 || !bytes.Equal(back, payload) {
			t.Fatalf("%d 字节的数据报拼回来不一样", size)
		}
	}
}

// One piece lost is the datagram lost, and what is left of it does not stay
// for ever. A piece that comes twice changes nothing.
func TestALostPieceLosesItsDatagramOnly(t *testing.T) {
	var j Joiner
	first, _ := Split(Data(1, random(t, 5000)), 1, 1200)
	second, _ := Split(Data(1, random(t, 5000)), 2, 1200)
	for _, p := range first[1:] {
		if _, ok := j.Add(p); ok {
			t.Fatal("少了一片的数据报不该拼出来")
		}
	}
	if _, ok := j.Add(first[1]); ok {
		t.Fatal("重复的一片不该让数据报拼出来")
	}
	for i, p := range second {
		if _, ok := j.Add(p); ok != (i == len(second)-1) {
			t.Fatal("另一个数据报应当照常拼出来")
		}
	}
	for serial := range uint16(4 * joinPending) {
		pieces, _ := Split(Data(2, random(t, 3000)), serial, 1200)
		j.Add(pieces[0])
	}
	if len(j.partial) > joinPending || len(j.order) != len(j.partial) {
		t.Fatalf("没拼完的数据报留了 %d 个，上限是 %d", len(j.partial), joinPending)
	}
	for _, bad := range [][]byte{nil, {kindPiece}, {kindPiece, 0, 0, 0, 1, 0, 1, 3, 2, 9}, {kindPiece, 0, 0, 0, 1, 0, 1, 0, 1, 9}, {9, 0, 0, 0, 0, 0}, {kindData, 0}} {
		if _, ok := j.Add(bad); ok {
			t.Fatalf("不成样子的包被当成了数据报：%v", bad)
		}
	}
	if _, e := Split(Data(1, random(t, 5000)), 1, pieceHead); e == nil {
		t.Fatal("一片连头都装不下时应当拒绝")
	}
	if _, e := Split(Data(1, random(t, Most)), 1, pieceHead+100); e == nil {
		t.Fatal("要切成 255 片以上时应当拒绝")
	}
}

// What goes into one stream comes out of the other packet by packet, however
// the bytes in between are cut up.
func TestStreamKeepsPacketsApart(t *testing.T) {
	var mu sync.Mutex
	var got [][]byte
	near := NewStream(func([]byte) {})
	far := NewStream(func(p []byte) {
		mu.Lock()
		got = append(got, append([]byte(nil), p...))
		mu.Unlock()
	})
	var sent [][]byte
	for _, size := range []int{1, 2, 300, 4096, 65535, 7, 1} {
		p := random(t, size)
		sent = append(sent, p)
		if !near.Send(p) {
			t.Fatal("队列还空着，不该丢")
		}
	}
	if near.Send(nil) || near.Send(make([]byte, 65536)) {
		t.Fatal("空包和过大的包不该收下")
	}
	near.End()
	if near.Send([]byte{1}) {
		t.Fatal("结束之后不该再收")
	}
	// Carried the way a connection would: in reads of odd sizes.
	buf := make([]byte, 409)
	for {
		n, e := near.Read(buf[:1+mrand.IntN(len(buf))])
		if n > 0 {
			if _, e := far.Write(buf[:n]); e != nil {
				t.Fatal(e)
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	if len(got) != len(sent) {
		t.Fatalf("送出 %d 个包，收到 %d 个", len(sent), len(got))
	}
	for i := range sent {
		if !bytes.Equal(sent[i], got[i]) {
			t.Fatalf("第 %d 个包变了", i)
		}
	}
	if _, e := far.Write([]byte{0, 0}); e == nil {
		t.Fatal("长度为零的帧应当算错")
	}
	// The far side having finished ends this side as well.
	if far.CloseWrite() != nil {
		t.Fatal("CloseWrite 不该失败")
	}
	if _, e := far.Read(buf); e != io.EOF {
		t.Fatalf("对端结束之后应当读到结束，得到 %v", e)
	}
	select {
	case <-far.Done():
	default:
		t.Fatal("结束了的流应当让等它的人知道")
	}
}

// A stream that is given up reads as closed, at once, and one that is full
// drops what is sent instead of holding the sender.
func TestStreamNeverHoldsTheSender(t *testing.T) {
	s := NewStream(func([]byte) {})
	for range streamQueue {
		if !s.Send([]byte{1}) {
			t.Fatal("队列未满时不该丢")
		}
	}
	done := make(chan bool, 1)
	go func() { done <- s.Send([]byte{2}) }()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("队列满了应当丢掉")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("队列满时 Send 卡住了")
	}
	idle := NewStream(func([]byte) {})
	read := make(chan error, 1)
	go func() { _, e := idle.Read(make([]byte, 8)); read <- e }()
	time.Sleep(20 * time.Millisecond)
	idle.Close()
	select {
	case e := <-read:
		if !errors.Is(e, net.ErrClosed) {
			t.Fatalf("放弃的流应当读到已关闭，得到 %v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("放弃之后 Read 没有返回")
	}
	if _, e := idle.Write([]byte{0, 1, 1}); !errors.Is(e, net.ErrClosed) {
		t.Fatal("放弃之后不该再收")
	}
}

// service answers every datagram with the datagram and the port it came from,
// so that a test can tell the flows apart the way a service would.
func service(t *testing.T) *net.UDPConn {
	t.Helper()
	c, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, Most+1)
		for {
			n, from, e := c.ReadFromUDPAddrPort(buf)
			if e != nil {
				return
			}
			out := append([]byte{byte(from.Port() >> 8), byte(from.Port())}, buf[:n]...)
			_, _ = c.WriteToUDPAddrPort(out, from)
		}
	}()
	return c
}

type collector struct {
	mu   sync.Mutex
	got  [][]byte
	name string
	log  *[]string
}

func (c *collector) Send(p []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, append([]byte(nil), p...))
	if c.log != nil {
		*c.log = append(*c.log, c.name)
	}
	return true
}

func (c *collector) take() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.got
	c.got = nil
	return out
}

// settle waits until every flow of the table that was beginning has its
// socket.
func settle(t *testing.T, tables ...*Table) {
	t.Helper()
	for _, tb := range tables {
		eventually(t, func() bool {
			tb.mu.Lock()
			defer tb.mu.Unlock()
			return len(tb.opening) == 0
		})
	}
}

func tableFor(t *testing.T, target net.Addr, ages Ages) *Table {
	t.Helper()
	tb := NewTable(func() (net.Conn, error) { return net.Dial("udp", target.String()) }, ages, nil)
	t.Cleanup(tb.Close)
	return tb
}

// Every flow reaches the service from a socket of its own, and what the
// service answers comes back under the number of the flow it answers.
func TestEachFlowIsAPeerOfItsOwn(t *testing.T) {
	svc := service(t)
	tb := tableFor(t, svc.LocalAddr(), Ages{})
	back := &collector{}
	leave := tb.Join(back, 0)
	tb.Receive(Data(1, []byte("one")))
	tb.Receive(Data(2, []byte("two")))
	tb.Receive(Data(1, []byte("again")))
	ports := map[uint32]uint16{}
	seen := 0
	eventually(t, func() bool {
		for _, p := range back.take() {
			flow, payload, ok := Open(p)
			if !ok || len(payload) < 2 {
				t.Fatalf("回来的不是数据报：%v", p)
			}
			port := uint16(payload[0])<<8 | uint16(payload[1])
			if was, known := ports[flow]; known && was != port {
				t.Fatalf("流 %d 换了端口", flow)
			}
			ports[flow] = port
			seen++
		}
		return seen == 3
	})
	if len(ports) != 2 || ports[1] == ports[2] {
		t.Fatalf("两条流应当各用一个端口：%v", ports)
	}
	if tb.Flows() != 2 {
		t.Fatalf("应当有 2 条流，有 %d 条", tb.Flows())
	}
	if _, vacant := tb.Vacant(); vacant {
		t.Fatal("还有载体在，不该算空着")
	}
	leave()
	if _, vacant := tb.Vacant(); !vacant {
		t.Fatal("载体都走了，应当算空着")
	}
	// Nobody to answer through: the answer is dropped and nothing breaks.
	tb.Receive(Data(1, []byte("unheard")))
	tb.Receive([]byte{kindPiece, 0, 0, 0, 1, 0, 0, 0, 2, 1})
	tb.Receive(nil)
}

// What the service answers leaves through the carrier that ranks highest at
// that moment, and through another one as soon as that one is gone.
func TestAnswersTakeTheBestCarrier(t *testing.T) {
	svc := service(t)
	tb := tableFor(t, svc.LocalAddr(), Ages{})
	var mu sync.Mutex
	var order []string
	note := func(name string) *collector { return &collector{name: name, log: &order} }
	relay, direct := note("relay"), note("direct")
	// Both write to one log; serialise them.
	guard := func(c *collector) Carrier {
		return carrierFunc(func(p []byte) bool { mu.Lock(); defer mu.Unlock(); return c.Send(p) })
	}
	tb.Join(guard(relay), 0)
	say := func(want string, n int) {
		t.Helper()
		tb.Receive(Data(9, []byte("ping")))
		eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == n })
		mu.Lock()
		defer mu.Unlock()
		if order[n-1] != want {
			t.Fatalf("第 %d 个应答应当走 %s，走了 %s", n, want, order[n-1])
		}
	}
	say("relay", 1)
	gone := tb.Join(guard(direct), 1)
	say("direct", 2)
	say("direct", 3)
	gone()
	say("relay", 4)
}

type carrierFunc func([]byte) bool

func (f carrierFunc) Send(p []byte) bool { return f(p) }

// A flow that has gone quiet is closed, sooner when it never went back and
// forth, and a table that is full makes room.
func TestQuietFlowsEnd(t *testing.T) {
	svc := service(t)
	tb := tableFor(t, svc.LocalAddr(), Ages{Young: 150 * time.Millisecond, Settled: 600 * time.Millisecond})
	back := &collector{}
	tb.Join(back, 0)
	tb.Receive(Data(1, []byte("once")))
	for range 3 {
		tb.Receive(Data(2, []byte("often")))
		time.Sleep(20 * time.Millisecond)
	}
	if tb.Flows() != 2 {
		t.Fatal("两条流都该在")
	}
	time.Sleep(300 * time.Millisecond)
	if n := tb.Flows(); n != 1 {
		t.Fatalf("只有一问一答的那条该结束了，还剩 %d 条", n)
	}
	eventually(t, func() bool { return tb.Flows() == 0 })

	full := tableFor(t, svc.LocalAddr(), Ages{})
	full.Join(back, 0)
	for id := range uint32(FlowLimit + 5) {
		full.Receive(Data(id, []byte{1}))
	}
	if n := full.Flows(); n != FlowLimit {
		t.Fatalf("流表应当停在上限 %d，有 %d 条", FlowLimit, n)
	}
	full.Close()
	full.Receive(Data(1, []byte{1}))
	if full.Flows() != 0 {
		t.Fatal("关闭之后不该再有流")
	}
}

// A service that cannot be opened to loses the datagram, and says so.
func TestNoSocketNoFlow(t *testing.T) {
	tb := NewTable(func() (net.Conn, error) { return nil, errors.New("out of scope") }, Ages{}, nil)
	defer tb.Close()
	tb.Receive(Data(1, []byte("x")))
	eventually(t, func() bool { return tb.Flows() == 0 && tb.Failures() == 1 })
}

// Each local sender is a flow, and an answer finds the sender it is for.
func TestSendersAreToldApart(t *testing.T) {
	type answer struct {
		payload string
		to      netip.AddrPort
	}
	var mu sync.Mutex
	var got []answer
	s := NewSenders(func(p []byte, to netip.AddrPort) {
		mu.Lock()
		got = append(got, answer{string(p), to})
		mu.Unlock()
	}, Ages{})
	defer s.Close()
	a, b := netip.MustParseAddrPort("127.0.0.1:1001"), netip.MustParseAddrPort("127.0.0.1:1002")
	pa, pb, pa2 := s.Outbound(a, []byte("a")), s.Outbound(b, []byte("b")), s.Outbound(a, []byte("a2"))
	fa, _, _ := Open(pa)
	fb, _, _ := Open(pb)
	fa2, payload, _ := Open(pa2)
	if fa == fb || fa != fa2 || string(payload) != "a2" {
		t.Fatalf("同一个发送方应当是同一条流，不同的不是：%d %d %d", fa, fb, fa2)
	}
	if !s.Inbound(Data(fb, []byte("to b"))) || !s.Inbound(Data(fa, []byte("to a"))) {
		t.Fatal("应答应当找得到发送方")
	}
	if s.Inbound(Data(fa+fb+1, []byte("nobody"))) || s.Inbound([]byte{kindHello}) {
		t.Fatal("没有这条流的应答应当丢掉")
	}
	if len(got) != 2 || got[0] != (answer{"to b", b}) || got[1] != (answer{"to a", a}) {
		t.Fatalf("应答送错了地方：%v", got)
	}
	if s.Outbound(a, make([]byte, Most+1)) != nil {
		t.Fatal("比 UDP 能装的还大的数据报应当丢掉")
	}
	if s.Flows() != 2 {
		t.Fatalf("应当有 2 条流，有 %d 条", s.Flows())
	}
	for port := range uint16(FlowLimit + 3) {
		s.Outbound(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), 2000+port), []byte{1})
	}
	if s.Flows() != FlowLimit {
		t.Fatalf("发送方应当停在上限 %d，有 %d 个", FlowLimit, s.Flows())
	}
}

func TestQuietSendersAreForgotten(t *testing.T) {
	s := NewSenders(func([]byte, netip.AddrPort) {}, Ages{Young: 100 * time.Millisecond, Settled: 400 * time.Millisecond})
	defer s.Close()
	p := s.Outbound(netip.MustParseAddrPort("127.0.0.1:1"), []byte("x"))
	if s.Flows() != 1 {
		t.Fatal("应当有一条流")
	}
	eventually(t, func() bool { return s.Flows() == 0 })
	if s.Inbound(p) {
		t.Fatal("结束了的流不该再收到应答")
	}
	if hello, ok := AsHello(Hello([SessionSize]byte{1, 2, 3})); !ok || hello[2] != 3 {
		t.Fatal("会话的开场包读不回来")
	}
	if _, ok := AsHello(Data(1, make([]byte, SessionSize-4))); ok {
		t.Fatal("数据报不该被当成开场包")
	}
}

// The tables of one service share the room for flows, and each has a few
// besides that are its own. A table that needs one more than there is room
// for makes it among its own, and what the others hold stays theirs. A table
// that comes when the room is full still has its own. Flows that end give
// their room back.
func TestTablesOfOneServiceShareTheirRoom(t *testing.T) {
	svc := service(t)
	room := NewRoom(3, 1)
	ages := Ages{Young: 1500 * time.Millisecond, Settled: 1500 * time.Millisecond}
	table := func(ages Ages) *Table {
		tb := NewTable(func() (net.Conn, error) { return net.Dial("udp", svc.LocalAddr().String()) }, ages, room)
		t.Cleanup(tb.Close)
		tb.Join(&collector{}, 0)
		return tb
	}
	a, b, c := table(Ages{}), table(ages), table(Ages{})
	for id := range uint32(4) {
		a.Receive(Data(id, []byte("a")))
	}
	if a.Flows() != 4 || room.Left() != 0 {
		t.Fatalf("一条自己的加三条共用的，应当正好用完余量：%d 条，还剩 %d", a.Flows(), room.Left())
	}
	settle(t, a)
	// One more for a takes the place of one of a's, once it has its socket.
	a.Receive(Data(4, []byte("a")))
	settle(t, a)
	if a.Flows() != 4 || a.Failures() != 0 || room.Left() != 0 {
		t.Fatalf("再来一条应当顶掉自己最久没动的那条：%d 条，失败 %d 次，还剩 %d", a.Flows(), a.Failures(), room.Left())
	}
	// The room is full, and all of it is a's. b and c have their own all the
	// same, one each, and a second takes the place of the first.
	b.Receive(Data(1, []byte("b1")))
	c.Receive(Data(1, []byte("c1")))
	settle(t, c)
	c.Receive(Data(2, []byte("c2")))
	settle(t, b, c)
	if a.Flows() != 4 || b.Flows() != 1 || c.Flows() != 1 || b.Failures()+c.Failures() != 0 {
		t.Fatalf("余量被别人占满时，每个会话仍应当有自己的一条：%d、%d、%d 条，失败 %d 次", a.Flows(), b.Flows(), c.Flows(), b.Failures()+c.Failures())
	}
	// A table that is closed gives back all it had, and the others can have it.
	a.Close()
	if room.Left() != 3 {
		t.Fatalf("表关闭之后余量应当全部还回，还剩 %d", room.Left())
	}
	b.Receive(Data(2, []byte("b2")))
	b.Receive(Data(3, []byte("b3")))
	if b.Flows() != 3 || c.Flows() != 1 || room.Left() != 1 {
		t.Fatalf("有了余量应当能开流：%d、%d 条，还剩 %d", b.Flows(), c.Flows(), room.Left())
	}
	// b's flows fall quiet and end, and what they took of the room is there
	// for c.
	eventually(t, func() bool { return b.Flows() == 0 })
	if room.Left() != 3 {
		t.Fatalf("流结束之后应当还回余量，还剩 %d", room.Left())
	}
	for id := range uint32(6) {
		c.Receive(Data(10+id, []byte("c")))
		settle(t, c)
	}
	if c.Flows() != 4 || c.Failures() != 0 || room.Left() != 0 {
		t.Fatalf("c 应当有自己的一条加共用的三条：%d 条，失败 %d 次，还剩 %d", c.Flows(), c.Failures(), room.Left())
	}
	c.Close()
	if room.Left() != 3 {
		t.Fatalf("表关闭之后余量应当全部还回，还剩 %d", room.Left())
	}
}

// The socket of a new flow is opened by somebody else than whoever brings
// the datagrams. Nothing waits for it: not the flows there are, not whoever
// asks the table a question, and not the one who brought the datagram. What
// arrives for the flow meanwhile reaches the service once the socket is
// there, in the order it came in, and is one flow with the room of one.
func TestOpeningAFlowHoldsNothingUp(t *testing.T) {
	svc := service(t)
	room := NewRoom(8, 0)
	var dials, open atomic.Int32
	hold := make(chan struct{})
	var held atomic.Bool
	tb := NewTable(func() (net.Conn, error) {
		dials.Add(1)
		if held.Load() {
			<-hold
		}
		c, e := net.Dial("udp", svc.LocalAddr().String())
		if e == nil {
			open.Add(1)
			c = closing{c, &open}
		}
		return c, e
	}, Ages{}, room)
	defer tb.Close()
	out := &collector{}
	tb.Join(out, 0)
	tb.Receive(Data(1, []byte("one")))
	eventually(t, func() bool { return len(out.take()) == 1 })
	held.Store(true)
	brought := make(chan int, 1)
	go func() {
		for _, word := range []string{"a", "b", "c"} {
			tb.Receive(Data(2, []byte(word)))
		}
		tb.Receive(Data(1, []byte("one again")))
		brought <- tb.Flows()
	}()
	select {
	case n := <-brought:
		if n != 2 {
			t.Fatalf("此时应当有 1 条流和 1 条正在开的，共 %d 条", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("开新流的套接字时，送数据报来的一方和表上别的事都不应当等着")
	}
	// The flow that was there got its datagram and answered.
	eventually(t, func() bool { return len(out.take()) == 1 })
	eventually(t, func() bool { return dials.Load() == 2 })
	if room.Left() != 6 {
		t.Fatalf("同一条流的几个数据报应当只占一条流的余量，还剩 %d", room.Left())
	}
	close(hold)
	var got string
	eventually(t, func() bool {
		for _, p := range out.take() {
			if flow, payload, ok := Open(p); ok && flow == 2 && len(payload) > 2 {
				got += string(payload[2:])
			}
		}
		return len(got) == 3
	})
	if got != "abc" {
		t.Fatalf("等套接字的数据报应当按到达的顺序送到服务，送成了 %q", got)
	}
	if tb.Flows() != 2 || room.Left() != 6 || dials.Load() != 2 || open.Load() != 2 {
		t.Fatalf("应当是 2 条流、2 个套接字：%d 条流，余量还剩 %d，开了 %d 次，现有 %d 个", tb.Flows(), room.Left(), dials.Load(), open.Load())
	}
}

// Datagrams wait for a socket only up to a point. When the socket cannot be
// opened, those that waited are lost and counted, and the flow gives back
// the room it took.
func TestDatagramsWaitForASocketOnlySoLong(t *testing.T) {
	room := NewRoom(4, 0)
	hold := make(chan struct{})
	tb := NewTable(func() (net.Conn, error) {
		<-hold
		return nil, errors.New("nobody there")
	}, Ages{}, room)
	defer tb.Close()
	big := make([]byte, 60000)
	fit := heldMost / (len(big) + heldOver)
	for range fit + 3 {
		tb.Receive(Data(7, big))
	}
	if tb.Failures() != 3 || tb.Flows() != 1 || room.Left() != 3 {
		t.Fatalf("等不下的 3 个数据报应当丢掉并记数：丢了 %d 个，%d 条流，余量还剩 %d", tb.Failures(), tb.Flows(), room.Left())
	}
	close(hold)
	eventually(t, func() bool { return tb.Flows() == 0 })
	if tb.Failures() != int64(fit+3) || room.Left() != 4 {
		t.Fatalf("套接字开不了时，等着的数据报都应当记为丢失，余量还回：丢了 %d 个，余量还剩 %d", tb.Failures(), room.Left())
	}
}

// Datagrams that are empty take memory while they wait as well, and count.
func TestEmptyDatagramsDoNotWaitWithoutBound(t *testing.T) {
	hold := make(chan struct{})
	tb := NewTable(func() (net.Conn, error) {
		<-hold
		return nil, errors.New("nobody there")
	}, Ages{}, nil)
	defer tb.Close()
	defer close(hold)
	const sent = 3 * heldMost / heldOver
	for range sent {
		tb.Receive(Data(7, nil))
	}
	if lost := tb.Failures(); lost != sent-heldMost/heldOver {
		t.Fatalf("空的数据报也应当算进排队的上限：%d 个里丢了 %d 个", sent, lost)
	}
}

// A flow for which there is no free place takes the place of another once
// its socket is open. One whose socket cannot be opened ends no other.
func TestFlowThatCannotBeginEndsNoOther(t *testing.T) {
	svc := service(t)
	var down atomic.Bool
	tb := NewTable(func() (net.Conn, error) {
		if down.Load() {
			return nil, errors.New("nobody there")
		}
		return net.Dial("udp", svc.LocalAddr().String())
	}, Ages{}, NewRoom(0, 2))
	defer tb.Close()
	out := &collector{}
	tb.Join(out, 0)
	answered := func(id uint32) bool {
		tb.Receive(Data(id, []byte("ping")))
		ok := false
		eventually(t, func() bool {
			for _, p := range out.take() {
				if flow, _, _ := Open(p); flow == id {
					ok = true
				}
			}
			return ok
		})
		return ok
	}
	if !answered(1) || !answered(2) {
		t.Fatal("两条流都应当通")
	}
	down.Store(true)
	for id := range uint32(8) {
		tb.Receive(Data(10+id, []byte("no way")))
	}
	eventually(t, func() bool { return tb.Failures() == 8 })
	settle(t, tb)
	if tb.Flows() != 2 || !answered(1) || !answered(2) {
		t.Fatalf("开不了套接字的新流不应当顶掉已有的流：还有 %d 条", tb.Flows())
	}
	// With a socket to be had, the new flow takes the place of the one that
	// has been quiet the longest.
	down.Store(false)
	time.Sleep(50 * time.Millisecond) // more than a clock steps, on any system
	if !answered(2) || !answered(3) {
		t.Fatal("能开套接字时新流应当开得成")
	}
	settle(t, tb)
	tb.mu.Lock()
	_, first := tb.flows[1]
	_, second := tb.flows[2]
	_, third := tb.flows[3]
	tb.mu.Unlock()
	if first || !second || !third || tb.Flows() != 2 {
		t.Fatalf("新流应当顶掉最久没动的那条：%v %v %v，共 %d 条", first, second, third, tb.Flows())
	}
}

// A table that is closed while a flow is beginning gives back what the flow
// took and closes the socket that arrives too late.
func TestTableClosedWhileAFlowBegins(t *testing.T) {
	svc := service(t)
	room := NewRoom(4, 0)
	var open atomic.Int32
	hold := make(chan struct{})
	tb := NewTable(func() (net.Conn, error) {
		<-hold
		c, e := net.Dial("udp", svc.LocalAddr().String())
		if e == nil {
			open.Add(1)
			c = closing{c, &open}
		}
		return c, e
	}, Ages{}, room)
	tb.Receive(Data(1, []byte("one")))
	tb.Receive(Data(1, []byte("more")))
	if tb.Flows() != 1 || room.Left() != 3 {
		t.Fatalf("正在开的流应当已经占了一个名额：%d 条，余量还剩 %d", tb.Flows(), room.Left())
	}
	tb.Close()
	if tb.Flows() != 0 || room.Left() != 4 {
		t.Fatalf("表关闭之后应当都还回去：%d 条，余量还剩 %d", tb.Flows(), room.Left())
	}
	close(hold)
	time.Sleep(100 * time.Millisecond)
	eventually(t, func() bool { return open.Load() == 0 })
	tb.mu.Lock()
	held, own, unplaced := tb.held, tb.own, tb.unplaced
	tb.mu.Unlock()
	if tb.Flows() != 0 || room.Left() != 4 || held != 0 || own != 0 || unplaced != 0 {
		t.Fatalf("来晚了的套接字应当关掉，账上什么都不留：%d 条，余量 %d，排队 %d，自己的 %d，未入座 %d", tb.Flows(), room.Left(), held, own, unplaced)
	}
}

// closing counts a socket out when it is closed.
type closing struct {
	net.Conn
	open *atomic.Int32
}

func (c closing) Close() error {
	c.open.Add(-1)
	return c.Conn.Close()
}
