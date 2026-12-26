package hub

import (
	"encoding/json"
	"fmt"
	"time"

	"whalebridge/internal/tunnel"
)

// What events say. Each says it twice: in a Chinese sentence, for whoever
// reads the records as they are, and as a code with its arguments, for a page
// or a program that has words of its own. The codes and the names of the
// arguments are part of the API, listed in docs/operations.md: a sentence may
// be written better one day, a code stays.

// The kinds of events.
const (
	eventEnrolled = "enrolled"       // a machine took a place that was free
	eventReplaced = "replaced"       // a new login took the place of a machine that had it
	eventOnline   = "online"         // its presence connection was made
	eventOffline  = "offline"        // and lost
	eventVersion  = "version"        // it runs another version of whale
	eventRenewed  = "renewed"        // its certificate was renewed
	eventAddress  = "address"        // it comes from another address
	eventRevoked  = "revoked"        // its key was taken away
	eventRemoved  = "removed"        // it was taken out of the account
	eventDropped  = "dropped"        // how much was not written down, see eventsPerHour
	eventUsedUp   = "quota_used"     // the account used up its month; belongs to no one device
	eventRestored = "quota_restored" // and may move data again
)

// said is what one event says. The code begins with the kind, and is the kind
// where there is nothing to tell apart.
type said struct {
	kind, code, detail string
	args               string // a JSON object, or empty
}

// with is what an event says about the values it names.
func (s said) with(args map[string]any) said {
	b, _ := json.Marshal(args) // made of strings and numbers, here in this file
	s.args = string(b)
	return s
}

var (
	saidNew        = said{kind: eventEnrolled, code: "enrolled.new", detail: "新设备"}
	saidBack       = said{kind: eventEnrolled, code: "enrolled.back", detail: "重新登录，回到原来的位置"}
	saidReplaced   = said{kind: eventReplaced, code: "replaced", detail: "新的登录接替了它，原来的密钥失效"}
	saidOnline     = said{kind: eventOnline, code: "online"}
	saidOnlineOver = said{kind: eventOnline, code: "online.reconnected", detail: "接替了还没断开的旧连接"}
)

// saidOffline names the cause the relay knows of.
func saidOffline(why tunnel.Cause) said {
	return said{kind: eventOffline, code: "offline." + why.Code, detail: why.Text}
}

func saidVersion(from, to string) said {
	return said{kind: eventVersion, code: "version", detail: from + " → " + to}.with(map[string]any{"from": from, "to": to})
}

func saidAddress(from, to string) said {
	return said{kind: eventAddress, code: "address", detail: from + " → " + to}.with(map[string]any{"from": from, "to": to})
}

func saidRenewed(until time.Time) said {
	return said{kind: eventRenewed, code: "renewed", detail: "新的证书到 " + until.Format("2006-01-02") + " 为止"}.with(map[string]any{"until": tunnel.Stamp(until)})
}

// means is what a device, or its key, was taken away with.
type means string

const (
	byConsole means = "console"
	byKey     means = "key"
	byDevice  means = "device" // it did so itself
)

func (m means) detail(itself string) string {
	switch m {
	case byConsole:
		return "在控制台里"
	case byKey:
		return "用 API 密钥"
	}
	return itself
}

func saidRevoked(how means) said {
	return said{kind: eventRevoked, code: "revoked." + string(how), detail: how.detail("这台设备自己退出了登录")}
}

func saidRemoved(how means) said {
	return said{kind: eventRemoved, code: "removed." + string(how), detail: how.detail("由这台设备自己移除")}
}

func saidDropped(count int) said {
	return said{kind: eventDropped, code: "dropped", detail: fmt.Sprintf("变化太频繁，这一小时里另有 %d 条没有逐条记下", count)}.with(map[string]any{"count": count})
}

// saidQuota is of a month, as 2006-01.
func saidQuota(kind, period string) said {
	return said{kind: kind, code: kind, detail: period}.with(map[string]any{"period": period})
}
