package facts

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/hubapi"
)

// TestThisComputer: whatever these tests run on can say the essentials of
// itself, at once, and says nothing that names its owner or a place on it.
func TestThisComputer(t *testing.T) {
	from := time.Now()
	f := Of()
	if took := time.Since(from); took > Patience {
		t.Fatalf("收集这几项不应花 %v", took)
	}
	if f.System != runtime.GOOS || f.CPUs < 1 || f.MemoryGiB < 1 || f.Kernel == "" || f.Release == "" || f.Arch == "" || f.Virtual == "" {
		t.Fatalf("这个系统上应当认得出的没有认出来：%+v", f)
	}
	if !regexp.MustCompile(`^[+-]\d\d:\d\d$`).MatchString(f.Offset) {
		t.Fatalf("时区偏移的写法不对：%q", f.Offset)
	}
	// Go looks for the zone once, when the program starts. What is told is of
	// now, whatever Go believes.
	was := time.Local
	time.Local = time.FixedZone("elsewhere", (13*60+37)*60)
	now := Of()
	time.Local = was
	if want := time.Now().Format("-07:00"); f.Offset != want || now.Offset != want || now.Zone != f.Zone {
		t.Fatalf("时区偏移应当是 %s，得到 %s；程序里的时区过时之后得到 %s（%s、%s）", want, f.Offset, now.Offset, f.Zone, now.Zone)
	}
	if f.Clean() != f {
		t.Fatalf("收集到的不应当还要清理：%+v 清理后 %+v", f, f.Clean())
	}
	raw, _ := json.Marshal(f)
	t.Logf("%s", raw)
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	for what, secret := range map[string]string{"主目录": home, "主机名": host, "用户名": os.Getenv("USER"), "Windows 用户名": os.Getenv("USERNAME")} {
		// A name of a few letters may well be part of a word.
		if len(secret) > 4 && !strings.EqualFold(secret, runtime.GOOS) && strings.Contains(strings.ToLower(string(raw)), strings.ToLower(secret)) {
			t.Fatalf("里面有%s：%s", what, raw)
		}
	}
}

// TestNoAnswerInTime: a system that does not answer does not hold anybody up.
func TestNoAnswerInTime(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	from := time.Now()
	f := within(20*time.Millisecond, func() hubapi.Facts { <-stuck; return hubapi.Facts{Release: "太晚了"} })
	if time.Since(from) > 5*time.Second || f.Release != "" || f.System != runtime.GOOS || f.Arch != runtime.GOARCH || f.CPUs < 1 || f.Zone != "" || f.Offset != "" {
		t.Fatalf("等不到回答时应当只说不用问就知道的：%+v", f)
	}
}

func TestReadingWhatSystemsSay(t *testing.T) {
	for raw, want := range map[string]string{
		"NAME=\"Debian GNU/Linux\"\nPRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\n": "Debian GNU/Linux 13 (trixie)",
		"PRETTY_NAME='Alpine Linux v3.22'\r\n":                                                 "Alpine Linux v3.22",
		"PRETTY_NAME=Arch\n":                                                                   "Arch",
		"NAME=\"nothing\"\n":                                                                   "",
		"":                                                                                     "",
	} {
		if got := prettyName(raw); got != want {
			t.Errorf("os-release %q 应当读出 %q，得到 %q", raw, want, got)
		}
	}
	for _, c := range []struct {
		tz   string
		set  bool
		link string
		want string
	}{
		{"", false, "/var/db/timezone/zoneinfo/Asia/Shanghai", "Asia/Shanghai"},
		{"", false, "../usr/share/zoneinfo/Etc/UTC", "Etc/UTC"},
		{"", false, "/usr/share/zoneinfo/posix/America/Argentina/Buenos_Aires", "America/Argentina/Buenos_Aires"},
		{"", false, "", ""},
		{"", false, "/home/alice/my-zone", ""},
		{"Europe/Berlin", true, "/usr/share/zoneinfo/Asia/Shanghai", "Europe/Berlin"},
		{":Europe/Berlin", true, "", "Europe/Berlin"},
		{"", true, "/usr/share/zoneinfo/Asia/Shanghai", "UTC"},
		// A path of the person's own never leaves the computer.
		{"/home/alice/zone", true, "", ""},
		{":/home/alice/zone", true, "", ""},
		{"alice/private/zone", true, "", ""},
		{"../../alice", true, "", ""},
	} {
		if got := zoneName(c.tz, c.set, c.link); got != c.want {
			t.Errorf("TZ=%q（设了=%v）、/etc/localtime → %q 应当是 %q，得到 %q", c.tz, c.set, c.link, c.want, got)
		}
	}
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "zh_CN.UTF-8"}, "zh_CN.UTF-8"},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "de_DE@euro"}, "de_DE@euro"},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "C"}, ""},
		{map[string]string{"LANG": "C.UTF-8"}, ""},
		{map[string]string{"LANG": "/home/alice"}, ""},
		{nil, ""},
	} {
		if got := localeOf(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v 的语言应当是 %q，得到 %q", c.env, c.want, got)
		}
	}
	for bytes, want := range map[uint64]int{0: 0, 200 << 20: 1, 1 << 30: 1, 8*1<<30 - 300<<20: 8, 64 << 30: 64} {
		if got := gib(bytes); got != want {
			t.Errorf("%d 字节应当是 %d GiB，得到 %d", bytes, want, got)
		}
	}
	if !emulated("QEMU", "Standard PC (Q35 + ICH9, 2009)") || !emulated("Microsoft Corporation", "Virtual Machine") || emulated("Dell Inc.", "PowerEdge R740") || emulated("Microsoft Corporation", "Surface Pro 9") {
		t.Error("虚拟机的判断不对")
	}
	if goArch("x86_64") != "amd64" || goArch("aarch64") != "arm64" || goArch("riscv64") != "riscv64" {
		t.Error("处理器架构的换算不对")
	}
}
