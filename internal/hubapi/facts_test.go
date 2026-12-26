package hubapi

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestFactsAreTheseAndNoMore: what a computer says about itself is a promise
// to the person at it, written down in docs/security.md. A field that is added
// here has to be added there, and to what "whale login" tells them.
func TestFactsAreTheseAndNoMore(t *testing.T) {
	raw, _ := json.Marshal(Facts{})
	var got map[string]any
	if e := json.Unmarshal(raw, &got); e != nil {
		t.Fatal(e)
	}
	want := []string{"arch", "cpus", "direct", "kernel", "locale", "manager", "memoryGiB", "offset", "package", "release", "scope", "system", "update", "version", "virtual", "zone"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Fatalf("上报的字段应当正好是\n%v\n得到\n%v", want, keys)
	}
	if n := len((&Facts{}).texts()) + len((&Facts{}).numbers()); n != len(want) {
		t.Fatalf("清理和合并只管到 %d 个字段，一共有 %d 个", n, len(want))
	}
}

func TestFactsAreCleaned(t *testing.T) {
	f := Facts{Release: strings.Repeat("长", 300), Kernel: "6.1\x1b[31m", Zone: " Asia/Shanghai ", CPUs: -1, MemoryGiB: 1 << 40, Arch: "arm64"}.Clean()
	if len([]rune(f.Release)) != factLength || f.Kernel != "" || f.Zone != "Asia/Shanghai" || f.CPUs != 0 || f.MemoryGiB != 0 || f.Arch != "arm64" {
		t.Fatalf("清理的结果不对：%+v", f)
	}
	if f.Clean() != f {
		t.Fatal("清理过的再清理一次不应有变化")
	}
	// Unknown is no news, and a change is.
	old := Facts{Locale: "zh_CN.UTF-8", Version: "0.5.0", CPUs: 8, MemoryGiB: 16}
	// A zone and its offset are told together, or neither is.
	there := Facts{Zone: "Asia/Shanghai", Offset: "+08:00"}
	for _, c := range []struct{ now, want Facts }{
		{Facts{Zone: "Asia/Tokyo", Offset: "+09:00"}, Facts{Zone: "Asia/Tokyo", Offset: "+09:00"}},
		{Facts{Offset: "+02:00"}, Facts{Offset: "+02:00"}},
		{Facts{Zone: "Asia/Tokyo"}, Facts{Zone: "Asia/Tokyo"}},
		{Facts{}, there},
	} {
		if got := c.now.Over(there); got != c.want {
			t.Fatalf("时区和偏移应当成对：%+v 盖在 %+v 上应当是 %+v，得到 %+v", c.now, there, c.want, got)
		}
	}
	if got := (Facts{Version: "0.6.0", CPUs: 4}).Over(old); got != (Facts{Locale: "zh_CN.UTF-8", Version: "0.6.0", CPUs: 4, MemoryGiB: 16}) {
		t.Fatalf("合并的结果不对：%+v", got)
	}
}
