//go:build darwin || linux

package facts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestWhereaboutsAgree: the name of the zone and the offset come from the same
// place, and a name that is not known is not made up.
func TestWhereaboutsAgree(t *testing.T) {
	const zones = "/usr/share/zoneinfo"
	if _, e := os.Stat(filepath.Join(zones, "Asia/Shanghai")); e != nil {
		t.Skip("这台机器上没有时区数据")
	}
	// What Go itself takes for the zone has no part in it.
	was := time.Local
	time.Local = time.FixedZone("elsewhere", (13*60+37)*60)
	defer func() { time.Local = was }()
	const shanghai, london = "Asia/Shanghai", "Europe/London"
	summer := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		what         string
		link, copied string
		timezone, tz string
		set          bool
		name, offset string
	}{
		{what: "链接", link: shanghai, name: "Asia/Shanghai", offset: "+08:00"},
		{what: "复制的文件，没有 /etc/timezone", copied: shanghai, name: "", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 是空的", copied: shanghai, timezone: "\n", name: "", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 有名字", copied: shanghai, timezone: "Asia/Shanghai\n", name: "Asia/Shanghai", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 是旧的", copied: shanghai, timezone: "Europe/Berlin\n", name: "", offset: "+08:00"},
		{what: "复制的文件，眼下和 UTC 一样，没有名字", copied: "Atlantic/Reykjavik", name: "", offset: "+00:00"},
		{what: "复制的文件，夏令时", copied: london, timezone: london, name: london, offset: "+01:00"},
		{what: "什么都没有", name: "UTC", offset: "+00:00"},
		{what: "TZ 有名字", link: shanghai, tz: "Europe/Berlin", set: true, name: "Europe/Berlin", offset: "+02:00"},
		{what: "TZ 是空的", link: shanghai, set: true, name: "UTC", offset: "+00:00"},
		{what: "TZ 是一条规则", link: shanghai, tz: "CST-8", set: true},
		{what: "TZ 是自己的文件", link: shanghai, tz: ":/home/alice/zone", set: true},
	} {
		etc := t.TempDir()
		var e error
		if c.link != "" {
			e = os.Symlink(filepath.Join(zones, c.link), filepath.Join(etc, "localtime"))
		} else if c.copied != "" {
			var raw []byte
			if raw, e = os.ReadFile(filepath.Join(zones, c.copied)); e == nil {
				e = os.WriteFile(filepath.Join(etc, "localtime"), raw, 0600)
			}
		}
		if e == nil && c.timezone != "" {
			e = os.WriteFile(filepath.Join(etc, "timezone"), []byte(c.timezone), 0600)
		}
		if e != nil {
			t.Fatal(e)
		}
		if name, offset := whereabouts(etc, c.tz, c.set, summer); name != c.name || offset != c.offset {
			t.Errorf("%s：应当是 %q %q，得到 %q %q", c.what, c.name, c.offset, name, offset)
		}
	}
}
