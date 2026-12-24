package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// How the command line talks to a hub, and what it makes of the answers.

// joined is the note whale 0.3 left in the directory of an enrolled computer.
// It is only read now, to take such a computer over; see state.go.
type joined struct {
	Hub      string    `json:"hub"`
	Bridge   string    `json:"bridge"`
	Name     string    `json:"name"`
	Identity string    `json:"identity"`
	Role     string    `json:"role"`
	At       time.Time `json:"at"`
	Update   string    `json:"update,omitempty"`
}

// apiError is a refusal the hub explained.
type apiError struct {
	status        int
	code, message string
}

func (e *apiError) Error() string { return e.message }

// portal is a hub as the command line talks to it.
type portal struct {
	base   string
	client *http.Client
}

func newPortal(address string) (*portal, error) {
	u, e := url.Parse(strings.TrimRight(strings.TrimSpace(address), "/"))
	if e != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("hub 请填写门户地址，例如 https://bridge.example.com")
	}
	if local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"; u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, errors.New("hub 必须是 https 地址")
	}
	return &portal{base: u.Scheme + "://" + u.Host, client: &http.Client{Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// send posts one request and decodes the answer. A refusal comes back as an
// *apiError carrying the hub's own words.
func (p *portal) send(path string, head map[string]string, body []byte, out any) error {
	req, e := http.NewRequest("POST", p.base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whale/"+version)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	res, e := p.client.Do(req)
	if e != nil {
		return errors.New("连不上门户 " + p.base + "，请检查网络")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil {
		return errors.New("门户的回答没有读完，请重试")
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var fail struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(raw, &fail) == nil && fail.Error.Message != "" {
			return &apiError{res.StatusCode, fail.Error.Code, plain(fail.Error.Message)}
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 %s 是鲸桥门户", res.StatusCode, p.base)
	}
	if out != nil && len(raw) > 0 && json.Unmarshal(raw, out) != nil {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return nil
}

// plain makes text from the network safe to print: no control characters,
// and no more than a few lines' worth.
func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// quoted wraps a path for a POSIX shell when it needs it.
func quoted(s string) string {
	if !strings.ContainsAny(s, " \t'\"$`\\!*?&|;<>()[]{}~#") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
