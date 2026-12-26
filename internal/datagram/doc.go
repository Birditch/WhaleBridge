// Package datagram carries datagrams where the rest of the program carries
// streams: what a UDP service sends and is sent.
//
// A datagram belongs to a flow, which is one conversation as the far side
// sees it: everything one local sender exchanges with the service. The side
// that people send from numbers the flows, and the side the service is on
// gives each of them a socket of its own, so that the service sees as many
// peers as there are senders and its answers find their way back.
//
// A packet is a datagram with its flow in front of it. Packets travel in
// whatever carries them, and nothing here knows what that is. Two things do
// today. A stream through the relay takes them one behind the other, each
// behind its length (Stream). A direct connection takes each in a datagram of
// its own, in pieces when it is larger than one of those may be (Split,
// Joiner). A flow is not tied to what carried its last packet: the next one
// may go another way, and the service notices nothing.
//
// Nothing here knows of relays, hubs or devices: the package imports nothing
// else of this program.
package datagram
