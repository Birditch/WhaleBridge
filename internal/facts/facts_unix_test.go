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
	raw, e := os.ReadFile(filepath.Join(zones, "Asia/Shanghai"))
	if e != nil {
		t.Skip("这台机器上没有时区数据")
	}
	// What Go itself takes for the zone has no part in it.
	was := time.Local
	time.Local = time.FixedZone("elsewhere", (13*60+37)*60)
	defer func() { time.Local = was }()
	summer := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		what         string
		link, copied bool
		timezone, tz string
		set          bool
		name, offset string
	}{
		{what: "链接", link: true, name: "Asia/Shanghai", offset: "+08:00"},
		{what: "复制的文件，没有 /etc/timezone", copied: true, name: "", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 是空的", copied: true, timezone: "\n", name: "", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 有名字", copied: true, timezone: "Asia/Shanghai\n", name: "Asia/Shanghai", offset: "+08:00"},
		{what: "复制的文件，/etc/timezone 是旧的", copied: true, timezone: "Europe/Berlin\n", name: "", offset: "+08:00"},
		{what: "什么都没有", name: "UTC", offset: "+00:00"},
		{what: "TZ 有名字", link: true, tz: "Europe/Berlin", set: true, name: "Europe/Berlin", offset: "+02:00"},
		{what: "TZ 是空的", link: true, set: true, name: "UTC", offset: "+00:00"},
		{what: "TZ 是一条规则", link: true, tz: "CST-8", set: true},
		{what: "TZ 是自己的文件", link: true, tz: ":/home/alice/zone", set: true},
	} {
		etc := t.TempDir()
		if c.link {
			e = os.Symlink(filepath.Join(zones, "Asia/Shanghai"), filepath.Join(etc, "localtime"))
		} else if c.copied {
			e = os.WriteFile(filepath.Join(etc, "localtime"), raw, 0600)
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
