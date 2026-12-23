package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// OpenOut holds the time from "a new stream is needed" to the first answer
// byte, for one way of creating streams.
type OpenOut struct {
	Window
	Took    []float64 `json:"took_ms"`
	Resumed int       `json:"resumed"` // connections that resumed a TLS session
	Early   int       `json:"early"`   // connections whose 0-RTT data was accepted
	Usage   Usage     `json:"usage"`
	Errors  []string  `json:"errors,omitempty"`
}

// ticketCache hands out an independent copy of the newest session. quic-go
// v0.67.0 modifies the session object while it resumes (crypto_setup.go, event
// QUICResumeSession), so concurrent dials that share the object of a plain LRU
// cache are a data race.
type ticketCache struct {
	mu   sync.Mutex
	last *tls.ClientSessionState
}

func (c *ticketCache) Put(_ string, s *tls.ClientSessionState) {
	if s != nil {
		c.mu.Lock()
		c.last = s
		c.mu.Unlock()
	}
}

func (c *ticketCache) Get(string) (*tls.ClientSessionState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ticket, state, err := c.last.ResumptionState()
	if err != nil || state == nil {
		return nil, false
	}
	raw, err := state.Bytes()
	if err != nil {
		return nil, false
	}
	if state, err = tls.ParseSessionState(raw); err != nil {
		return nil, false
	}
	fresh, err := tls.NewResumptionState(ticket, state)
	return fresh, err == nil
}

func openChild() {
	var job Job
	fatal(json.NewDecoder(os.Stdin).Decode(&job))
	_, conf, err := job.PKI.configs()
	fatal(err)
	out, err := runOpen(job.Spec, job.Addr, conf, func(w Window) { json.NewEncoder(os.Stdout).Encode(w) })
	fatal(err)
	fatal(json.NewEncoder(os.Stdout).Encode(out))
}

func runOpen(spec Spec, addr string, conf *tls.Config, started func(Window)) (*OpenOut, error) {
	var use sampler
	go use.run()
	out := &OpenOut{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var mu sync.Mutex
	note := func(state tls.ConnectionState, early bool) {
		mu.Lock()
		defer mu.Unlock()
		if state.DidResume {
			out.Resumed++
		}
		if early {
			out.Early++
		}
	}
	d := &dialer{Carrier: carriers[spec.Carrier], addr: addr, tls: conf}

	// attempt creates a stream the way the mode prescribes and returns it
	// together with the function that releases it.
	var attempt func(i int) (io.ReadWriter, func(), error)
	fromTCP := func(int) (io.ReadWriter, func(), error) {
		c, err := d.dialTCP(ctx, 0)
		if err != nil {
			return nil, nil, err
		}
		return c, func() { note(c.ConnectionState(), false); c.Close() }, nil
	}
	fromQUIC := func(early bool) func(int) (io.ReadWriter, func(), error) {
		return func(int) (io.ReadWriter, func(), error) {
			c, err := d.dialQUIC(ctx, early)
			if err != nil {
				return nil, nil, err
			}
			s, err := c.OpenStreamSync(ctx)
			if err != nil {
				return nil, nil, err
			}
			return s, func() {
				<-c.HandshakeComplete()
				note(c.ConnectionState().TLS, c.ConnectionState().Used0RTT)
				c.CloseWithError(quic.ApplicationErrorCode(0), "")
			}, nil
		}
	}
	// prime obtains a session ticket through one complete connection.
	prime := func(connect func(int) (io.ReadWriter, func(), error)) error {
		conf = conf.Clone()
		conf.ClientSessionCache = &ticketCache{}
		d.tls = conf
		s, done, err := connect(0)
		if err == nil {
			err = begin(s, modeOpen)
		}
		if err == nil {
			time.Sleep(500 * time.Millisecond)
			done()
			out.Resumed, out.Early = 0, 0
		}
		return err
	}
	var err error
	switch spec.Open {
	case "tcp-warm":
		pool := make([]*tls.Conn, spec.Count)
		errs := make(chan error, spec.Count)
		slots := make(chan struct{}, 16)
		for i := range pool {
			go func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				var err error
				pool[i], err = d.dialTCP(ctx, 0)
				errs <- err
			}()
		}
		for range pool {
			err = errors.Join(err, <-errs)
		}
		attempt = func(i int) (io.ReadWriter, func(), error) { return pool[i], func() { pool[i].Close() }, nil }
	case "tcp-full":
		attempt = fromTCP
	case "tcp-resume":
		attempt, err = fromTCP, prime(fromTCP)
	case "yamux-stream", "quic-stream":
		if d, err = dial(ctx, d.Carrier, addr, conf, 0); err == nil {
			attempt = func(i int) (io.ReadWriter, func(), error) {
				s, err := d.open(ctx, i)
				return s, func() { s.Close() }, err
			}
		}
	case "quic-full":
		attempt = fromQUIC(false)
	case "quic-resume":
		attempt, err = fromQUIC(false), prime(fromQUIC(false))
	case "quic-0rtt":
		attempt, err = fromQUIC(true), prime(fromQUIC(false))
	default:
		err = fmt.Errorf("unknown open mode %q", spec.Open)
	}
	if err != nil {
		return nil, err
	}

	time.Sleep(200 * time.Millisecond)
	out.T0 = time.Now().UnixNano()
	started(out.Window)
	var wg sync.WaitGroup
	for i := range spec.Count {
		wg.Go(func() {
			at := time.Now()
			s, done, err := attempt(i)
			if err == nil {
				err = begin(s, modeOpen)
			}
			took := ms(time.Since(at))
			mu.Lock()
			if err != nil {
				out.Errors = append(out.Errors, err.Error())
			} else {
				out.Took = append(out.Took, took)
			}
			mu.Unlock()
			if done != nil {
				done()
			}
		})
		time.Sleep(25 * time.Millisecond)
	}
	wg.Wait()
	out.T1 = time.Now().UnixNano()
	time.Sleep(110 * time.Millisecond)
	out.Usage, _ = use.between(out.T0, out.T1)
	return out, nil
}
