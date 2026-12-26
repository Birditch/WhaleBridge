//go:build unix

package term

import (
	"os"
	"testing"

	"whalebridge/internal/platform"
)

// On a real terminal colour is on by itself, and what the environment says
// to every program is heeded.
func TestOnATerminal(t *testing.T) {
	tty, e := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if e != nil {
		t.Skip("这里开不了终端：", e)
	}
	defer tty.Close()
	if !platform.Terminal(tty) {
		t.Skip("这个系统不把终端的主端当作终端")
	}
	asking(t, "")
	t.Setenv("TERM", "xterm")
	if !For(tty).on {
		t.Fatal("在终端上应当有颜色")
	}
	t.Setenv("TERM", "dumb")
	if For(tty).on {
		t.Fatal("TERM=dumb 时不应有颜色")
	}
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "1")
	if For(tty).on {
		t.Fatal("设了 NO_COLOR 时不应有颜色")
	}
	Asked = Always
	if !For(tty).on {
		t.Fatal("--color=always 应当盖过 NO_COLOR")
	}
}
