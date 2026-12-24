package tunnel

import (
	"bytes"
	"encoding/json"
	"log"
	"strings"
	"testing"
)

// logged sets the log up the way the environment says and returns what it
// writes, for one test.
func logged(t *testing.T, level, format string) *bytes.Buffer {
	t.Helper()
	t.Setenv("WHALE_LOG_LEVEL", level)
	t.Setenv("WHALE_LOG_FORMAT", format)
	to, least, asJSON, ready, flags, out := logs.to, logs.least, logs.asJSON, logs.ready, log.Flags(), log.Writer()
	var b bytes.Buffer
	logs.to = &b
	SetupLog()
	t.Cleanup(func() {
		logs.to, logs.least, logs.asJSON, logs.ready = to, least, asJSON, ready
		log.SetFlags(flags)
		log.SetOutput(out)
	})
	return &b
}

// The level that is asked for leaves out what is below it, for plain lines
// and for the events of a connection alike.
func TestLogLevel(t *testing.T) {
	for level, want := range map[string][]bool{ // debug line, plain line, info event, warn event, error event
		"debug": {true, true, true, true, true},
		"":      {false, true, true, true, true},
		"info":  {false, true, true, true, true},
		"warn":  {false, false, false, true, true},
		"ERROR": {false, false, false, false, true},
	} {
		b := logged(t, level, "")
		j := NewJournal()
		Debugf("调试 %d", 1)
		log.Print("平常的一行")
		j.Add("info", "s-1", "d-1", "device_online", "上线")
		j.Add("warn", "s-2", "", "monitor_lost", "中断")
		j.Add("error", "", "", "store_down", "坏了")
		got := b.String()
		for i, text := range []string{"[debug] 调试 1", " 平常的一行", "[info] s-1/d-1 上线 (device_online)", "[warn] s-2 中断 (monitor_lost)", "[error] 坏了 (store_down)"} {
			if strings.Contains(got, text) != want[i] {
				t.Fatalf("级别 %q 下 %q 出现与否不对：\n%s", level, text, got)
			}
		}
		for _, line := range strings.Split(strings.TrimSpace(got), "\n") {
			if len(line) < 20 || line[4] != '/' || line[13] != ':' {
				t.Fatalf("每一行都应当以时间开头：%q", line)
			}
		}
	}
	// A level nobody knows is said, and does not stop anything.
	if b := logged(t, "loud", "xml"); !strings.Contains(b.String(), "WHALE_LOG_LEVEL") || !strings.Contains(b.String(), "WHALE_LOG_FORMAT") {
		t.Fatalf("写错的设置应当说出来：%s", b.String())
	}
}

// Asked for JSON, every line is one object, and what an event is about is in
// fields of its own.
func TestLogAsJSON(t *testing.T) {
	b := logged(t, "debug", "json")
	j := NewJournal()
	log.Print("平常的一行，带 \"引号\" 和\t制表符")
	Debugf("调试")
	j.Add("warn", "s-2", "d-9", "monitor_lost", "中断")
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("应当是三行：%q", lines)
	}
	type record struct{ Time, Level, Msg, Code, Route, Peer string }
	var got []record
	for _, line := range lines {
		var r record
		d := json.NewDecoder(strings.NewReader(line))
		d.DisallowUnknownFields()
		if e := d.Decode(&r); e != nil || r.Time == "" || !strings.HasSuffix(r.Time, "Z") {
			t.Fatalf("这一行不是约定的 JSON：%q %v", line, e)
		}
		got = append(got, r)
	}
	if got[0].Level != "info" || got[0].Msg != "平常的一行，带 \"引号\" 和\t制表符" || got[0].Code != "" {
		t.Fatalf("平常的一行不对：%+v", got[0])
	}
	if got[1].Level != "debug" || got[1].Msg != "调试" {
		t.Fatalf("调试的一行不对：%+v", got[1])
	}
	if got[2] != (record{got[2].Time, "warn", "中断", "monitor_lost", "s-2", "d-9"}) {
		t.Fatalf("事件的字段不对：%+v", got[2])
	}
}
