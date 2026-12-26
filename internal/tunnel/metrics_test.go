package tunnel

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"whalebridge/internal/version"
)

// A reading of the relay counts what really happened: the stream that was
// carried, the bytes it moved and the time it took to set up.
func TestVitalsCountWhatHappened(t *testing.T) {
	l := setup(t, 8)
	before := l.relay.Vitals()
	if before.Routes != 1 || before.Online != 1 || before.Ready != 1 || before.Slots == 0 || before.Limit != 8 {
		t.Fatalf("空闲时的读数不对：%+v", before)
	}
	if before.Streams != 0 || before.Setups != 0 || before.Up != 0 {
		t.Fatalf("还没有任何流，却已经有计数：%+v", before)
	}
	payload := bytes.Repeat([]byte("whale"), 2000)
	must(t, call(l.Local, payload))
	eventually(t, func() bool { return l.relay.Vitals().Active == 0 && l.relay.Vitals().Streams == 1 })
	after := l.relay.Vitals()
	// The clock of Windows moves in steps longer than a setup over this path
	// takes, and the time then reads as none: there zero is a reading.
	short := after.SetupSeconds < 0 || after.SetupSeconds == 0 && runtime.GOOS != "windows"
	if after.Setups != 1 || short || after.SetupSeconds > 5 {
		t.Fatalf("建连耗时没有记下来：%d 次，%v 秒", after.Setups, after.SetupSeconds)
	}
	if after.Up != int64(len(payload)) || after.Down != int64(len(payload)) {
		t.Fatalf("流量计数不对：上行 %d，下行 %d，应为 %d", after.Up, after.Down, len(payload))
	}
	if after.Routines == 0 || after.Memory == 0 || after.Heap == 0 || after.Uptime <= 0 || after.Version != version.Current {
		t.Fatalf("进程自身的读数缺失：%+v", after)
	}
	// A dial check is not a stream and does not count as one.
	l.relay.Engine().RunSelfTest(l.relay.Engine().ByRoute["orca"])
	if got := l.relay.Vitals(); got.Setups != 1 || got.Streams != 1 {
		t.Fatalf("自检被算成了一条流：%+v", got)
	}
}

// The collector's page is behind the same token as the rest of the admin
// port, and what it serves is the format a collector reads.
func TestMetricsPage(t *testing.T) {
	l := setup(t, 8)
	must(t, call(l.Local, []byte("x")))
	res, e := http.Get("http://" + l.Admin + "/metrics")
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("没有口令也能读指标：%d", res.StatusCode)
	}
	req, e := http.NewRequest("GET", "http://"+l.Admin+"/metrics", nil)
	must(t, e)
	req.SetBasicAuth("admin", loadTest(t, l.path("relay")).Token)
	res, e = http.DefaultClient.Do(req)
	must(t, e)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("指标页应答 %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	sample := regexp.MustCompile(`^[a-z_]+(\{[a-z]+="[^"]*"(,[a-z]+="[^"]*")*\})? -?[0-9.e+-]+$`)
	typed, seen := map[string]int{}, map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		switch {
		case strings.HasPrefix(line, "# TYPE "):
			f := strings.Fields(line)
			if typed[f[2]]++; f[3] != "gauge" && f[3] != "counter" {
				t.Fatalf("类型不对：%s", line)
			}
		case strings.HasPrefix(line, "# HELP "):
		case !sample.MatchString(line):
			t.Fatalf("这一行不是合法的样本：%q", line)
		default:
			name, _, _ := strings.Cut(strings.Fields(line)[0], "{")
			if seen[name] = true; typed[name] != 1 {
				t.Fatalf("%s 的类型声明应当恰好一次，且在样本之前", name)
			}
		}
	}
	for _, name := range []string{"whalebridge_build_info", "whalebridge_streams_total", "whalebridge_bytes_total", "whalebridge_connections",
		"whalebridge_stream_setup_seconds_sum", "whalebridge_stream_setup_seconds_count", "whalebridge_goroutines", "whalebridge_open_files",
		"whalebridge_direct_connections"} {
		if !seen[name] {
			t.Fatalf("指标页缺少 %s", name)
		}
	}
	if !strings.Contains(string(body), "whalebridge_streams_total 1\n") {
		t.Fatalf("刚才的那条流没有出现在指标里：\n%s", body)
	}
	// Nothing in it names a route, an identity or an address.
	for _, private := range []string{"orca", "japan", l.Local, l.Target, "127.0.0.1"} {
		if private != "" && strings.Contains(string(body), private) {
			t.Fatalf("指标页泄露了 %q", private)
		}
	}
}

// The summary the consoles read says what the relay is doing, the connections
// it arranged between two computers among it, and nothing about the computer
// it runs on.
func TestOperationalSummaryCountsDirectAndNamesNoHost(t *testing.T) {
	raw, e := json.Marshal(vitals{Version: "9.9.9", Platform: "plan9/amd64", Go: "go9.9", Memory: 1, Heap: 1, Routines: 1, Files: 1, FileLimit: 1, CPU: 1, Uptime: 1,
		Slots: 2, Direct: 3}.Operational())
	must(t, e)
	var got map[string]any
	must(t, json.Unmarshal(raw, &got))
	if got["slots"] != float64(2) || got["direct"] != float64(3) {
		t.Fatalf("汇总里应当有设备连接数和直连数：%s", raw)
	}
	for _, host := range []string{"version", "platform", "go", "memoryBytes", "heapBytes", "goroutines", "openFiles", "fileLimit", "cpuSeconds", "uptimeSeconds"} {
		if _, there := got[host]; there {
			t.Fatalf("汇总里不应当有运行它的这台机器的 %s：%s", host, raw)
		}
	}
}
