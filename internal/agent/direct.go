package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/platform"
)

// A command that carries one connection and ends, as "whale connect --stdio"
// does for ssh, lets that connection wait a moment for a direct connection
// to the other computer. Where none can be made, between two routers that
// will not let the other's packets in, every such command would wait that
// moment for nothing. So the outcome is remembered for a while in direct.json
// in the state directory, together with the network it was found on: on
// another network it says nothing.
//
// It is a note and no more. Damaged or missing, it counts as nothing
// remembered, and two commands that write it at once lose nothing that
// matters.

// directMemoFor is how long a direct connection that could not be made is
// not waited for again.
const directMemoFor = 30 * time.Minute

type directMemo struct {
	Network string               `json:"network"`
	None    map[string]time.Time `json:"none,omitempty"`
}

// network names the network this computer is on by the addresses it has
// there. It tells one network from another and nothing about either.
func network() string {
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return ""
	}
	var list []string
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			list = append(list, n.String())
		}
	}
	slices.Sort(list)
	sum := sha256.Sum256([]byte(strings.Join(list, ",")))
	return hex.EncodeToString(sum[:8])
}

func readDirectMemo(dir string) (m directMemo) {
	raw, e := platform.ReadFile(filepath.Join(dir, "direct.json"))
	if e != nil || json.Unmarshal(raw, &m) != nil || m.Network != network() {
		return directMemo{Network: network()}
	}
	return m
}

// DirectLikely reports whether a direct connection on a route is worth
// waiting for: nothing says that it could not be made, here, a while ago.
func DirectLikely(dir, route string) bool {
	at, failed := readDirectMemo(dir).None[route]
	return !failed || time.Since(at) > directMemoFor || time.Until(at) > 0
}

// RememberDirect notes how the attempt on a route went.
func RememberDirect(dir, route string, worked bool) {
	m := readDirectMemo(dir)
	if _, noted := m.None[route]; worked && !noted {
		return
	}
	if m.None == nil {
		m.None = map[string]time.Time{}
	}
	now := time.Now()
	for r, at := range m.None {
		if now.Sub(at) > directMemoFor {
			delete(m.None, r)
		}
	}
	if worked {
		delete(m.None, route)
	} else {
		m.None[route] = now.UTC().Truncate(time.Second)
	}
	if text, e := json.Marshal(m); e == nil {
		_ = platform.WriteFile(filepath.Join(dir, "direct.json"), append(text, '\n'), 0600) // a note that is not kept is asked for again
	}
}
