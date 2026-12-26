package direct

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"

	"whalebridge/internal/datagram"
)

// protocol is what the two ends of a session agree to speak. It is not the
// protocol of the connections to the relay and is never offered there.
const protocol = "wbx1"

func init() {
	// The library asks the system for a large receive buffer and, where it is
	// refused one, says so once on standard error. That is where the command
	// line talks to its user, and a buffer of ordinary size is no news.
	if _, set := os.LookupEnv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING"); !set {
		_ = os.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true")
	}
}

// Params is what one end brings to a meeting.
type Params struct {
	// Secret signs the probes of this meeting. The access side draws it.
	Secret []byte
	// Remote is where the other end said it can be reached.
	Remote []netip.AddrPort
	// Certificate is this end's own, the one the relay knows it by.
	Certificate tls.Certificate
	// Roots is who signs the certificates of the peers.
	Roots *x509.CertPool
	// Name and Key are the other end as the relay named it: the name in its
	// certificate and the pin of its key. Nobody else is accepted.
	Name, Key string
	// Quiet is how long a path that carries nothing either way is kept, half
	// a minute when zero. A third of it apart, and never more than a quarter
	// of a minute, each end sends something of its own accord. A working path
	// never falls quiet for longer than that, the routers on it do not forget
	// it, and it is known to within that when it last carried, see Worked.
	Quiet time.Duration
	// Streams is how many streams the other end may have open at once. Zero
	// lets it open none.
	Streams int
	// Restless is for a session whose datagrams matter: how long it may go
	// on sending without hearing anything at all before it gives the path
	// up, where the round trip is short. Zero leaves that to Quiet. See
	// Session.watch.
	Restless time.Duration
	// Avoid is addresses of the other end that are not to be connected to,
	// whatever answers there: the end that dials leaves them out.
	Avoid []netip.Addr
}

var errPeer = errors.New("not the peer the relay named")

// KeyPin names the key a certificate was issued for, the way the relay and
// the hub name it.
func KeyPin(cert *x509.Certificate) string {
	return fmt.Sprintf("%x", sha256.Sum256(cert.RawSubjectPublicKeyInfo))
}

// verify accepts the one peer the relay named: a certificate with that name
// and that key, signed by who signs the peers. The relay vouched for it
// before this end opened a socket. Checking the signature again here means
// that a relay which names somebody else is found out, unless it also holds
// the authority's key.
func (w Params) verify(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 || w.Roots == nil || w.Name == "" {
		return errPeer
	}
	leaf := cs.PeerCertificates[0]
	if leaf.Subject.CommonName != w.Name || subtle.ConstantTimeCompare([]byte(KeyPin(leaf)), []byte(w.Key)) != 1 {
		return errPeer
	}
	between := x509.NewCertPool()
	for _, c := range cs.PeerCertificates[1:] {
		between.AddCert(c)
	}
	// Both ends hold a certificate for connecting to the relay, which is all
	// a certificate of theirs is ever for. Here one of them has to take the
	// listening part, and its certificate is checked for what it is.
	if _, e := leaf.Verify(x509.VerifyOptions{Roots: w.Roots, Intermediates: between, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); e != nil {
		return errPeer
	}
	return nil
}

func (w Params) tls(listening bool) *tls.Config {
	c := &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{protocol},
		Certificates:     []tls.Certificate{w.Certificate},
		VerifyConnection: w.verify,
	}
	if listening {
		c.ClientAuth = tls.RequireAnyClientCert
	} else {
		// The other end has no host name to check a certificate against, and
		// its certificate is not one for listening. verify checks all there is
		// to check, and the handshake fails when it does.
		c.InsecureSkipVerify = true //nolint:gosec // G402: see above, VerifyConnection does the verifying
	}
	return c
}

func (w Params) quic() *quic.Config {
	quiet := w.Quiet
	if quiet <= 0 {
		quiet = 30 * time.Second
	}
	streams := int64(w.Streams)
	if streams <= 0 {
		streams = -1
	}
	return &quic.Config{
		HandshakeIdleTimeout:  handshakeLimit,
		MaxIdleTimeout:        quiet,
		KeepAlivePeriod:       min(quiet/3, keepAliveMost),
		EnableDatagrams:       true,
		MaxIncomingStreams:    streams,
		MaxIncomingUniStreams: 1, // the one that says goodbye, see Leave
	}
}

// Session is a connection between the two ends of a meeting. It owns the
// socket it was made on.
type Session struct {
	ep     *Endpoint
	conn   *quic.Conn
	remote netip.AddrPort
	serial atomic.Uint32
	joiner datagram.Joiner
	once   sync.Once

	leaving chan struct{} // closed when the other end has said that it is about to go
	left    sync.Once
	gaveUp  atomic.Bool // this end closed it because the path had stopped carrying

	born  time.Time
	heard atomic.Int64 // how long after that something last arrived, as far as watch has seen
}

func newSession(ep *Endpoint, conn *quic.Conn, remote netip.AddrPort, restless time.Duration) *Session {
	s := &Session{ep: ep, conn: conn, remote: remote, leaving: make(chan struct{}), born: time.Now()}
	go s.hearLeave()
	go s.watch(restless)
	return s
}

// Leave tells the other end that this one has nothing more to send and is
// about to go. It does not end the session: the other end does, once it has
// passed on everything it was sent. An end that closes the session the moment
// its own streams are written takes with it whatever is still on the way, and
// whatever has arrived and has not been read yet.
func (s *Session) Leave() {
	s.left.Do(func() {
		st, e := s.conn.OpenUniStream()
		if e != nil {
			return
		}
		if _, e = st.Write([]byte{1}); e == nil {
			_ = st.Close()
		}
	})
}

// Leaving is closed when the other end has said that it is about to go.
func (s *Session) Leaving() <-chan struct{} { return s.leaving }

func (s *Session) hearLeave() {
	st, e := s.conn.AcceptUniStream(context.Background())
	if e != nil {
		return
	}
	var b [1]byte
	if _, e = io.ReadFull(st, b[:]); e == nil {
		close(s.leaving)
	}
	st.CancelRead(0)
}

// Heard is how many packets have arrived from the other end so far. Anything
// it sends counts, an acknowledgement included: a path on which this number
// stands still while this end sends carries nothing back.
func (s *Session) Heard() uint64 { return s.conn.ConnectionStats().PacketsReceived }

// Nudge has the other end acknowledge something: Heard moves within a round
// trip on a path that works, and stands still on one that does not. What is
// sent is an empty datagram, which nobody at the other end is handed.
func (s *Session) Nudge() { _ = s.conn.SendDatagram(nil) }

// silence finds a path that has stopped carrying while it is in use: packets
// go out, and none comes back.
type silence struct {
	received uint64    // packets heard when last looked
	answered uint64    // packets sent when something was last heard
	since    time.Time // when it was first seen that more had gone out than that
}

// unanswered is how many packets must have gone out unanswered before a path
// is given up, however long it has been.
const unanswered = 3

// over reports whether the path is to be given up.
func (w *silence) over(now time.Time, sent, received uint64, limit time.Duration) bool {
	switch {
	case received != w.received:
		w.received, w.answered, w.since = received, sent, time.Time{}
	case sent == w.answered:
	case w.since.IsZero():
		w.since = now
	default:
		return sent-w.answered >= unanswered && now.Sub(w.since) >= limit
	}
	return false
}

// keepAliveMost is the longest either end goes without sending anything.
const keepAliveMost = 15 * time.Second

// Worked is for how long the path carried: from the beginning of the session
// to the last time anything arrived from the other end. On a path that is
// idle that is what the other end sends of its own accord, so the answer may
// fall short by as much as those are apart, keepAliveMost at the most. It is
// not how long the session lasted. One that ends because nothing came
// for as long as Quiet lasted that much longer than its path did, and where
// Quiet is long, a path that died in its first seconds would pass for one
// that held a while.
func (s *Session) Worked() time.Duration { return time.Duration(s.heard.Load()) }

// watch notes when the session last heard anything, and ends one whose path
// has stopped carrying while it is in use, where least says how soon.
//
// The connection finds that out by itself only after Quiet, which is as long
// as a stream is given to outlast a short loss of the network. For a stream
// that is right: it is held up for the moment and goes on. A datagram sent
// into such a path is lost, and so is every one after it. Everything this end
// sends that carries anything is acknowledged within a round trip. So when
// packets have gone out for a while and nothing has come back, not even
// that, the session is over: whoever sent the datagrams can send the next
// ones another way.
//
// A path that is merely idle is not given up here. Nothing goes out on it
// but the occasional sign of life, and a path that swallows those is found
// out by them a few seconds later, or by Quiet.
func (s *Session) watch(least time.Duration) {
	every := time.Second
	if least > 0 {
		every = max(least/6, 20*time.Millisecond)
	}
	look := time.NewTicker(every)
	defer look.Stop()
	var w silence
	var received uint64
	for {
		select {
		case <-s.Done():
			return
		case now := <-look.C:
			st := s.conn.ConnectionStats()
			if st.PacketsReceived != received {
				received = st.PacketsReceived
				s.heard.Store(int64(now.Sub(s.born)))
			}
			if least > 0 && w.over(now, st.PacketsSent, st.PacketsReceived, min(max(least, 8*st.SmoothedRTT), 4*least)) {
				s.GiveUp()
				return
			}
		}
	}
}

// Close ends the session and gives the socket back.
func (s *Session) Close() {
	s.once.Do(func() {
		_ = s.conn.CloseWithError(0, "")
		s.ep.Close()
	})
}

// GiveUp ends a session whose path has stopped carrying.
func (s *Session) GiveUp() {
	s.gaveUp.Store(true)
	s.Close()
}

// Lost reports whether the session ended because nothing came through any
// more: this end gave it up, or the connection did after Quiet. A session the
// other end closed, or this end for a reason of its own, was not lost.
func (s *Session) Lost() bool {
	if s.gaveUp.Load() {
		return true
	}
	var idle *quic.IdleTimeoutError
	return errors.As(context.Cause(s.conn.Context()), &idle)
}

// Done is closed once the session is over, whoever ended it.
func (s *Session) Done() <-chan struct{} { return s.conn.Context().Done() }

// Remote is the address of the other end as this end sees it.
func (s *Session) Remote() netip.AddrPort { return s.remote }

// Near reports whether the other end is on a network of this end's own
// rather than across the internet.
func (s *Session) Near() bool { return near(s.remote.Addr()) }

// RTT is the round trip to the other end as the connection measures it.
func (s *Session) RTT() time.Duration { return s.conn.ConnectionStats().SmoothedRTT }

// Open begins a stream. The other end sees it once something is written.
func (s *Session) Open(ctx context.Context) (net.Conn, error) {
	st, e := s.conn.OpenStreamSync(ctx)
	if e != nil {
		return nil, plain(e)
	}
	return &stream{Stream: st, s: s}, nil
}

// Accept waits for a stream the other end began.
func (s *Session) Accept(ctx context.Context) (net.Conn, error) {
	st, e := s.conn.AcceptStream(ctx)
	if e != nil {
		return nil, plain(e)
	}
	return &stream{Stream: st, s: s}, nil
}

// Send sends one packet as internal/datagram frames it, in pieces when it
// does not fit into one datagram of the path. It reports whether the session
// took it: one that is over takes nothing. What it takes may still be lost on
// the way, as any datagram may.
func (s *Session) Send(p []byte) bool {
	e := s.conn.SendDatagram(p)
	var big *quic.DatagramTooLargeError
	if errors.As(e, &big) {
		pieces, bad := datagram.Split(p, uint16(s.serial.Add(1)), int(big.MaxDatagramPayloadSize)) //nolint:gosec // G115: the serial is meant to wrap
		if bad != nil {
			return true // larger than any datagram may be: lost, as on a network
		}
		for _, piece := range pieces {
			if e = s.conn.SendDatagram(piece); e != nil {
				break
			}
		}
		if errors.As(e, &big) {
			return true // the path narrowed between two pieces
		}
	}
	return e == nil
}

// Receive waits for one packet from the other end, whole.
func (s *Session) Receive(ctx context.Context) ([]byte, error) {
	for {
		b, e := s.conn.ReceiveDatagram(ctx)
		if e != nil {
			return nil, plain(e)
		}
		if whole, ok := s.joiner.Add(b); ok {
			return whole, nil
		}
	}
}

// plain turns the ways a stream or a session can end into the errors a TCP
// connection ends with, which is what the code above this package tells
// apart: closed by this end, cut by the other, or fallen silent.
func plain(e error) error {
	var se *quic.StreamError
	var ae *quic.ApplicationError
	var remote bool
	switch {
	case e == nil || e == io.EOF: //nolint:errorlint // the plain end of a stream is passed on as it is
		return e
	case errors.As(e, &se):
		remote = se.Remote
	case errors.As(e, &ae):
		remote = ae.Remote
	default:
		return e
	}
	if remote {
		return io.ErrUnexpectedEOF
	}
	return net.ErrClosed
}

// stream makes a stream of a session look like the connection it stands for.
type stream struct {
	*quic.Stream
	s   *Session
	fin atomic.Bool
}

func (c *stream) Read(p []byte) (int, error) {
	n, e := c.Stream.Read(p)
	return n, plain(e)
}

func (c *stream) Write(p []byte) (int, error) {
	n, e := c.Stream.Write(p)
	return n, plain(e)
}

// CloseWrite ends this end's direction in an orderly way. What was written
// still arrives, and the other end reads the end of the stream after it.
func (c *stream) CloseWrite() error {
	c.fin.Store(true)
	return plain(c.Stream.Close())
}

// Close gives the stream up. A direction that was ended in an orderly way
// stays that: what is on its way still arrives. Anything else is cut, and the
// other end is told at once.
func (c *stream) Close() error {
	c.CancelRead(0)
	if !c.fin.Load() {
		c.CancelWrite(0)
	}
	return nil
}

func (c *stream) LocalAddr() net.Addr  { return c.s.conn.LocalAddr() }
func (c *stream) RemoteAddr() net.Addr { return c.s.conn.RemoteAddr() }
