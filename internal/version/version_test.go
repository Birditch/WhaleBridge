package version

import "testing"

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.2.4", "1.2.3", true},
		{"1.3.0", "1.2.9", true},
		{"2.0.0", "1.9.9", true},
		{"1.2.10", "1.2.9", true}, // numbers, not text
		{"1.2.3", "1.2.3", false},
		{"1.2.3", "1.2.4", false},
		// A candidate is earlier than the release it leads to, and than all after it.
		{"1.2.3", "1.2.3-rc.1", true},
		{"1.2.3", "1.2.3-rc.12", true},
		{"1.2.4", "1.2.3-rc.1", true},
		{"1.2.2", "1.2.3-rc.1", false},
		// Only a release is ever offered: a candidate is later than nothing.
		{"1.2.3-rc.2", "1.2.3-rc.1", false},
		{"1.2.4-rc.1", "1.2.3", false},
		// What is not a version at all is neither earlier nor later.
		{"1.2.3", "", false},
		{"", "1.2.3", false},
		{"1.2.3", "1.2", false},
		{"1.2.3", "1.2.3-beta.1", false},
		{"1.2.3", "1.2.3-rc.0", false},
		{"1.2.3", "1.2.3-rc.01", false},
		{"1.2.3", "v1.2.2", false},
		{"1.2.3", "01.2.2", false},
		{"1.2.3", "1.2.2\n", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestBase(t *testing.T) {
	for v, want := range map[string]string{
		"1.2.3": "1.2.3", "0.4.0-rc.1": "0.4.0", "10.20.30-rc.999999": "10.20.30",
		"": "", "1.2": "", "1.2.3-rc": "", "1.2.3-rc.": "", "1.2.3-rc.0": "", "1.2.3-rc.1.2": "", "1.2.3-RC.1": "",
		"1.2.3-rc.1-dirty": "", " 1.2.3": "", "1.2.3-rc.1234567": "",
	} {
		if got := Base(v); got != want {
			t.Errorf("Base(%q) = %q, want %q", v, got, want)
		}
	}
}
