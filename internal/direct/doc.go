// Package direct is the way between two computers that does not lead through
// the relay.
//
// Nothing here decides who may meet whom. The relay does, as for everything
// else: it is asked for a meeting on a route, lets in whoever it would let in
// for a stream, and tells each end the name and the key of the other. What
// this package does begins there. Both ends open a UDP socket and find out
// under which addresses it can be reached: those of the machine itself, and
// the one the relay sees its datagrams come from (reflect.go). They exchange
// the addresses through the relay and send each other small signed probes
// until one gets through in both directions (probe.go), which is also what
// makes the routers in between let the answers in. On the pair of addresses
// that worked a QUIC connection is made, in which each end shows the
// certificate the relay knows it by and accepts nobody but the one the relay
// named (session.go).
//
// A session carries streams, each of them a connection to the service, and
// datagrams, each of them a packet as internal/datagram frames it. When no
// probe gets through, as between two routers that give every destination a
// different port, there is no session, and the caller goes on through the
// relay as before.
package direct
