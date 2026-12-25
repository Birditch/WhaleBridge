package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
)

// Minimal RFC 6455 framing: single-frame messages, masked client frames, ping,
// pong and close. No extensions, no fragmentation, payloads up to 1 MiB.
const (
	opText   = 1
	opBinary = 2
	opClose  = 8
	opPing   = 9
	opPong   = 10

	maxFrame = 1 << 20
)

func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func writeFrame(w io.Writer, op byte, payload []byte, masked bool) error {
	b := make([]byte, 0, len(payload)+14)
	b = append(b, 0x80|op)
	flag := byte(0)
	if masked {
		flag = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		b = append(b, flag|byte(n))
	case n < 1<<16:
		b = append(b, flag|126)
		b = binary.BigEndian.AppendUint16(b, uint16(n))
	default:
		b = append(b, flag|127)
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	if masked {
		var key [4]byte
		rand.Read(key[:])
		b = append(b, key[:]...)
		at := len(b)
		b = append(b, payload...)
		for i := range payload {
			b[at+i] ^= key[i%4]
		}
	} else {
		b = append(b, payload...)
	}
	_, err := w.Write(b)
	return err
}

func readFrame(r *bufio.Reader, masked bool) (op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	if h[0]&0x80 == 0 || (h[1]&0x80 != 0) != masked {
		return 0, nil, errors.New("unsupported WebSocket frame")
	}
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var x [2]byte
		if _, err = io.ReadFull(r, x[:]); err != nil {
			return 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(x[:]))
	case 127:
		var x [8]byte
		if _, err = io.ReadFull(r, x[:]); err != nil {
			return 0, nil, err
		}
		n = binary.BigEndian.Uint64(x[:])
	}
	if n > maxFrame {
		return 0, nil, errors.New("WebSocket frame too large")
	}
	var key [4]byte
	if masked {
		if _, err = io.ReadFull(r, key[:]); err != nil {
			return 0, nil, err
		}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= key[i%4]
		}
	}
	return h[0] & 0x0f, payload, nil
}

// serveWebSocket answers the upgrade and echoes data frames until close.
func (t *target) serveWebSocket(c net.Conn, br *bufio.Reader) error {
	req, err := http.ReadRequest(br)
	if err != nil {
		return err
	}
	if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || req.Header.Get("Sec-WebSocket-Key") == "" {
		_, err = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 3\r\nConnection: close\r\n\r\nok\n")
		return err
	}
	accepted := fmt.Sprintf("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", acceptKey(req.Header.Get("Sec-WebSocket-Key")))
	if req.URL.Path == "/raw" {
		// The dialer command asks for this: the handshake of a public address,
		// then the lab's own protocols instead of WebSocket frames.
		if _, err = io.WriteString(c, accepted); err != nil {
			return err
		}
		tcp, ok := c.(*net.TCPConn)
		if !ok {
			return errors.New("/raw needs a TCP connection")
		}
		return t.dispatch(tcp, br)
	}
	if id, e := parseIdent(req.URL.Query().Get("id")); e == nil {
		t.ledger.begin(id)
	}
	t.ledger.count(func(s *ledgerStats) { s.WebSocket++ })
	if _, err = io.WriteString(c, accepted); err != nil {
		return err
	}
	for {
		op, payload, err := readFrame(br, true)
		if err != nil {
			return err
		}
		switch op {
		case opText, opBinary:
			err = writeFrame(c, op, payload, false)
		case opPing:
			err = writeFrame(c, opPong, payload, false)
		case opPong:
		case opClose:
			return writeFrame(c, opClose, payload, false)
		default:
			err = errors.New("unknown WebSocket opcode")
		}
		if err != nil {
			return err
		}
	}
}

// upgrade performs the client side of the handshake.
func upgrade(c net.Conn, br *bufio.Reader, id ident) error {
	var raw [16]byte
	rand.Read(raw[:])
	key := base64.StdEncoding.EncodeToString(raw[:])
	if _, err := fmt.Fprintf(c, "GET /ws?id=%s HTTP/1.1\r\nHost: bench.invalid\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", id, key); err != nil {
		return err
	}
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		return fmt.Errorf("WebSocket upgrade refused with status %d", res.StatusCode)
	}
	return nil
}
