package tunnel

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What the program says while it runs goes to its log: a file the system
// appends to on macOS and Windows, the journal on Linux. Two settings of the
// environment change how it is written.
//
//	WHALE_LOG_LEVEL   debug, info (when unset), warn or error. What is less
//	                  important than that is left out.
//	WHALE_LOG_FORMAT  text (when unset) or json. With json every line is one
//	                  object with time, level and msg, and for the events of
//	                  a connection code, route and peer as well.
//
// Whatever the setting, the log names routes and devices by their ids and
// never an address somebody connected from, a key, or what was carried.

const (
	levelDebug = iota
	levelInfo
	levelWarn
	levelError
)

var levelNames = []string{"debug", "info", "warn", "error"}

// logWriter stands between the standard logger and the place the log goes.
// Every line reaches it whole and without a time, which it adds itself.
type logWriter struct {
	mu     sync.Mutex
	to     io.Writer
	least  int
	asJSON bool
	ready  bool // setupLog has run: the standard logger writes through here
}

var logs = &logWriter{to: os.Stderr, least: levelInfo}

// SetupLog reads the two settings and puts logWriter in place. A setting
// nobody understands is said once and left at its default: a service does
// not refuse to start over how it logs.
func SetupLog() {
	level, format := strings.ToLower(os.Getenv("WHALE_LOG_LEVEL")), strings.ToLower(os.Getenv("WHALE_LOG_FORMAT"))
	logs.least, logs.asJSON = levelInfo, format == "json"
	known := level == ""
	for i, name := range levelNames {
		if level == name {
			logs.least, known = i, true
		}
	}
	log.SetFlags(0)
	log.SetOutput(logs)
	logs.ready = true
	if !known {
		log.Print("[warn] 环境变量 WHALE_LOG_LEVEL 请填 debug、info、warn 或 error，现在按 info 处理")
	}
	if format != "" && format != "text" && format != "json" {
		log.Print("[warn] 环境变量 WHALE_LOG_FORMAT 请填 text 或 json，现在按 text 处理")
	}
}

// LogTo sends the log somewhere else than standard error.
func LogTo(w io.Writer) {
	logs.mu.Lock()
	logs.to = w
	logs.mu.Unlock()
	if !logs.ready {
		log.SetOutput(w)
	}
}

// levelOf takes the level a line starts with off it. A line that names none
// is plain information.
func levelOf(line string) (int, string) {
	if rest, ok := strings.CutPrefix(line, "["); ok {
		for i, name := range levelNames {
			if after, ok := strings.CutPrefix(rest, name+"] "); ok {
				return i, after
			}
		}
	}
	return levelInfo, line
}

func (w *logWriter) Write(p []byte) (int, error) {
	level, text := levelOf(strings.TrimRight(string(p), "\n"))
	w.put(time.Now(), level, text, nil)
	return len(p), nil
}

// put writes one line. In text it reads as it always has: the time, the level
// where the line named one, and what is said.
func (w *logWriter) put(at time.Time, level int, text string, e *Event) {
	if level < w.least {
		return
	}
	var line []byte
	if w.asJSON {
		record := struct {
			Time  string `json:"time"`
			Level string `json:"level"`
			Msg   string `json:"msg"`
			Code  string `json:"code,omitempty"`
			Route string `json:"route,omitempty"`
			Peer  string `json:"peer,omitempty"`
		}{Time: at.UTC().Format(time.RFC3339Nano), Level: levelNames[level], Msg: text}
		if e != nil {
			record.Code, record.Route, record.Peer = e.Code, e.Route, e.Peer
		}
		line, _ = json.Marshal(record) // strings only: it cannot fail
	} else {
		line = at.Local().AppendFormat(nil, "2006/01/02 15:04:05 ")
		if level != levelInfo || e != nil {
			line = append(line, "["+levelNames[level]+"] "...)
		}
		line = append(line, text...)
	}
	w.mu.Lock()
	_, _ = w.to.Write(append(line, '\n')) // a log that cannot be written has nowhere to say so
	w.mu.Unlock()
}

// event writes an event of the journal, with what it is about kept apart
// where the format has a place for that.
func (w *logWriter) event(e Event, skipped int) {
	level := levelInfo
	for i, name := range levelNames {
		if e.Level == name {
			level = i
		}
	}
	text := e.Text
	if w.asJSON {
		if skipped > 0 {
			text += "（此前 " + strconv.Itoa(skipped) + " 条同类已省略）"
		}
		w.put(e.At, level, text, &e)
		return
	}
	where := e.Route
	if e.Peer != "" {
		where += "/" + e.Peer
	}
	if where != "" {
		text = where + " " + text
	}
	if skipped > 0 {
		text += " (" + e.Code + "，此前 " + strconv.Itoa(skipped) + " 条同类已省略)"
	} else {
		text += " (" + e.Code + ")"
	}
	if !w.ready {
		// Nothing was set up, as in a test: the standard logger says it, the
		// way it would have.
		log.Printf("[%s] %s", levelNames[level], text)
		return
	}
	w.put(e.At, level, text, &e)
}

// Debugf says what only somebody looking for a fault wants to read.
func Debugf(format string, a ...any) {
	if logs.least <= levelDebug {
		log.Printf("[debug] "+format, a...)
	}
}
