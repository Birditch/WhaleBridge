package direct

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
)

// What the two ends of a meeting say to each other goes through the relay,
// on the connection the relay joined them with. It is two messages: the
// access side's offer and the device's answer. After that the connection
// carries nothing but a beat now and then. It is kept for as long as the
// session is: the relay closes it when the access side loses the right to the
// route, and each end ends the session when it closes. That is how a pause, a
// revoked computer or a used-up month reach a connection the relay is no part
// of.
//
// A message is a length of two bytes and that many bytes of JSON. A beat is
// the length zero.

// SecretSize is the length of what signs the probes of one meeting.
const SecretSize = 32

// messageMost is the longest message either end accepts.
const messageMost = 2048

// Offer is what the access side opens a meeting with.
type Offer struct {
	// Secret signs the probes of this meeting.
	Secret []byte `json:"k"`
	// Session names the access side's flows of datagrams, on a route that
	// carries them: the same name it gives them through the relay.
	Session []byte `json:"s,omitempty"`
	// At is where the access side's socket can be reached.
	At []string `json:"at"`
}

// Answer is what the device replies.
type Answer struct {
	// At is where the device's socket can be reached.
	At []string `json:"at"`
}

// NewSecret draws the secret of one meeting.
func NewSecret() []byte {
	b := make([]byte, SecretSize)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return b
}

// Addresses writes addresses the way a message carries them.
func Addresses(list []netip.AddrPort) []string {
	out := make([]string, 0, len(list))
	for _, at := range list {
		out = append(out, at.String())
	}
	return out
}

// Write sends one message.
func Write(w io.Writer, v any) error {
	b, e := json.Marshal(v)
	if e != nil || len(b) == 0 || len(b) > messageMost {
		return errors.New("message too long")
	}
	_, e = w.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)) //nolint:gosec // G115: bounded above
	return e
}

// Beat sends the sign of life that follows the two messages.
func Beat(w io.Writer) error {
	_, e := w.Write([]byte{0, 0})
	return e
}

// Read waits for the next message and reads it into v. Beats before it are
// passed over. With a nil v it returns after one beat or one message of any
// kind, which is how an end waits on a connection that has said all it had to
// say.
func Read(r io.Reader, v any) error {
	for {
		var size [2]byte
		if _, e := io.ReadFull(r, size[:]); e != nil {
			return e
		}
		n := int(binary.BigEndian.Uint16(size[:]))
		if n > messageMost {
			return errors.New("message too long")
		}
		if n == 0 {
			if v == nil {
				return nil
			}
			continue
		}
		b := make([]byte, n)
		if _, e := io.ReadFull(r, b); e != nil {
			return e
		}
		if v == nil {
			return nil
		}
		return json.Unmarshal(b, v)
	}
}
