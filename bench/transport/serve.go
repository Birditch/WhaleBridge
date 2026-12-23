package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"runtime/debug"
)

// Stream modes. The first byte of a stream selects the peer behaviour and is
// always answered with '+', which doubles as the end-to-end readiness signal.
const (
	modeEcho     = 'E' // echo everything
	modeDownload = 'D' // wait for one more byte, then send until the stream dies
	modeUpload   = 'U' // discard and count
	modeOpen     = 'O' // nothing else, used to time stream creation
	modeFetch    = 'F' // read a 32 bit size, send that many bytes
)

// blockSize equals the copy buffer of WhaleBridge.
const blockSize = 32 << 10

// Job is the only input of a child process, sent as one JSON line on stdin.
type Job struct {
	Spec Spec   `json:"spec"`
	PKI  *PKI   `json:"pki"`
	Addr string `json:"addr"`
	Port int    `json:"port,omitempty"` // first local port on the client side
}

// Window is a measurement interval in unix nanoseconds.
type Window struct {
	T0 int64 `json:"t0"`
	T1 int64 `json:"t1"`
}

// ServeOut is printed by the server process when the run is over.
type ServeOut struct {
	Usage   Usage `json:"usage"`
	UpBytes int64 `json:"up_bytes"`
}

func fatal(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serveChild() {
	in := json.NewDecoder(bufio.NewReader(os.Stdin))
	var job Job
	fatal(in.Decode(&job))
	conf, _, err := job.PKI.configs()
	fatal(err)
	var s sampler
	go s.run()
	h := host{moved: &s, block: noise()}
	go func() {
		early := job.Spec.Open == "quic-0rtt"
		fatal(carriers[job.Spec.Carrier].listen(job.Addr, conf, early, func(net.Addr) { fmt.Println("READY") }, h.handle))
	}()
	// The second line closes the run and names the window to report.
	var w Window
	fatal(in.Decode(&w))
	if job.Spec.Idle {
		debug.FreeOSMemory()
		w.T1 = s.take().at
	}
	u, up := s.between(w.T0, w.T1)
	fatal(json.NewEncoder(os.Stdout).Encode(ServeOut{Usage: u, UpBytes: up}))
}

func noise() []byte {
	b := make([]byte, blockSize)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

type host struct {
	moved *sampler
	block []byte
}

func (h host) handle(s io.ReadWriteCloser) {
	defer s.Close()
	var mode [1]byte
	if _, err := io.ReadFull(s, mode[:]); err != nil {
		return
	}
	if _, err := s.Write([]byte{'+'}); err != nil {
		return
	}
	switch mode[0] {
	case modeEcho:
		buf := make([]byte, blockSize)
		for {
			n, err := s.Read(buf)
			if n > 0 {
				if _, e := s.Write(buf[:n]); e != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	case modeDownload:
		if _, err := io.ReadFull(s, mode[:]); err != nil {
			return
		}
		for {
			if _, err := s.Write(h.block); err != nil {
				return
			}
		}
	case modeUpload:
		buf := make([]byte, blockSize)
		for {
			n, err := s.Read(buf)
			h.moved.moved.Add(int64(n))
			if err != nil {
				return
			}
		}
	case modeFetch:
		var size [4]byte
		if _, err := io.ReadFull(s, size[:]); err != nil {
			return
		}
		for left := int(binary.BigEndian.Uint32(size[:])); left > 0; left -= blockSize {
			if _, err := s.Write(h.block[:min(left, blockSize)]); err != nil {
				return
			}
		}
		s.Read(mode[:])
	case modeOpen:
		// Leave the closing side to the client.
		s.Read(mode[:])
	}
}
