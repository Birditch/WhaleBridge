package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/platform"
	"whalebridge/internal/version"
)

// How the command line talks to a hub, and what it makes of the answers.

// Joined is the note whale 0.3 left in the directory of an enrolled computer.
// It is only read now, to take such a computer over; see state.go.
type Joined struct {
	Hub      string    `json:"hub"`
	Bridge   string    `json:"bridge"`
	Name     string    `json:"name"`
	Identity string    `json:"identity"`
	Role     string    `json:"role"`
	At       time.Time `json:"at"`
	Update   string    `json:"update,omitempty"`
}

// APIError is a refusal the hub explained.
type APIError struct {
	Status        int
	Code, Message string
}

func (e *APIError) Error() string { return e.Message }

// Portal is a hub as the command line talks to it.
type Portal struct {
	Base   string
	Client *http.Client
}

func NewPortal(address string) (*Portal, error) {
	u, e := url.Parse(strings.TrimRight(strings.TrimSpace(address), "/"))
	if e != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("hub 请填写门户地址，例如 https://bridge.example.com")
	}
	if local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"; u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, errors.New("hub 必须是 https 地址")
	}
	return &Portal{Base: u.Scheme + "://" + u.Host, Client: &http.Client{Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Send posts one request and decodes the answer. A refusal comes back as an
// *apiError carrying the hub's own words.
func (p *Portal) Send(path string, head map[string]string, body []byte, out any) error {
	req, e := http.NewRequest("POST", p.Base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whale/"+version.Current)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	res, e := p.Client.Do(req)
	if e != nil {
		return errors.New("连不上门户 " + p.Base + "，请检查网络")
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
			return &APIError{res.StatusCode, fail.Error.Code, platform.Plain(fail.Error.Message)}
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 %s 是鲸桥门户", res.StatusCode, p.Base)
	}
	if out != nil && len(raw) > 0 && json.Unmarshal(raw, out) != nil {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return nil
}

// OfficialHub is where a freshly installed program signs in.
var OfficialHub = "https://bridge.birditch.net"

// NoHub stands in for the official hub inside a test: an address on this
// computer that nothing answers at.
const NoHub = "http://127.0.0.1:1"

// A command that is given no hub goes to the official one, and a test that
// forgets to give one would send what it made up to the real hub. Inside a
// test there is no official hub: the default leads nowhere.
func init() {
	if testing.Testing() {
		OfficialHub = NoHub
	}
}

// Ask posts one request like send does, and gives up as soon as ctx ends: a
// service that is told to stop does not sit out a slow answer.
func (p *Portal) Ask(ctx context.Context, path string, head map[string]string, body []byte, out any) error {
	return p.Do(ctx, "POST", path, head, body, out)
}

// Do sends one request of any method. A refusal comes back as an *apiError
// carrying the hub's own words, a request that got no answer as an
// *offlineError.
func (p *Portal) Do(ctx context.Context, method, path string, head map[string]string, body []byte, out any) error {
	req, e := http.NewRequestWithContext(ctx, method, p.Base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whale/"+version.Current)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	res, e := p.Client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return ErrStopped
		}
		return &OfflineError{"连不上门户 " + p.Base + "，请检查网络"}
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil {
		if ctx.Err() != nil {
			return ErrStopped
		}
		return &OfflineError{"门户的回答没有读完，请重试"}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var fail struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(raw, &fail) == nil && fail.Error.Message != "" {
			return &APIError{res.StatusCode, fail.Error.Code, platform.Plain(fail.Error.Message)}
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 %s 是鲸桥门户", res.StatusCode, p.Base)
	}
	if out != nil && len(raw) > 0 && json.Unmarshal(raw, out) != nil {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	return nil
}
