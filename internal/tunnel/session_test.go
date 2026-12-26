package tunnel

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
)

// TestCausesAreToldApart: whoever keeps a record of why a connection ended
// tells the reasons apart by these words, and they are not to change. What an
// error of the network is called depends on the system; those are tried where
// it brings them about.
func TestCausesAreToldApart(t *testing.T) {
	seen := map[string]string{}
	for _, c := range []struct {
		e    error
		code string
	}{
		{nil, "garbled"},
		{fmt.Errorf("读：%w", os.ErrDeadlineExceeded), "timeout"},
		{io.EOF, "closed"},
		{io.ErrUnexpectedEOF, "closed"},
		{&net.OpError{Op: "read", Err: net.ErrClosed}, "cut"},
		{&net.OpError{Op: "read", Err: syscall.EPERM}, "broken"},
		{errors.New("别的"), "broken"},
	} {
		why := causeOf(c.e)
		if why.Code != c.code || why.Text == "" || why.Text != lapse(c.e) {
			t.Errorf("%v 应当是 %s，得到 %+v", c.e, c.code, why)
		}
		if text, ok := seen[why.Code]; ok && text != why.Text {
			t.Errorf("%s 有两种说法：%s 和 %s", why.Code, text, why.Text)
		}
		seen[why.Code] = why.Text
	}
}
