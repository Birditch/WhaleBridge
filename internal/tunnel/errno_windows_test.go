//go:build windows

package tunnel

import (
	"net"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// A socket on Windows reports Winsock's numbers, which are not the ones the
// Unix names stand for here. They are told apart the same way.
func TestWinsockErrorsAreToldApart(t *testing.T) {
	failed := func(op, call string, errno syscall.Errno) error {
		return &net.OpError{Op: op, Net: "tcp", Err: os.NewSyscallError(call, errno)}
	}
	for _, errno := range []syscall.Errno{windows.WSAECONNRESET, windows.WSAECONNABORTED} {
		e := failed("read", "wsarecv", errno)
		if !cut(e) || offline(e) {
			t.Errorf("%d 应当算作连接被掐断", errno)
		}
		if code, _, broken := ending(e); code != "peer_reset" || broken {
			t.Errorf("%d 结束的数据连接应当记作被重置：%s %v", errno, code, broken)
		}
		if causeOf(e) != (Cause{"reset", "连接被重置"}) {
			t.Errorf("%d 的说明不对：%s", errno, lapse(e))
		}
	}
	for _, errno := range []syscall.Errno{windows.WSAENETUNREACH, windows.WSAEHOSTUNREACH, windows.WSAENETDOWN} {
		if e := failed("dial", "connectex", errno); !offline(e) || !unheard(e) || cut(e) {
			t.Errorf("%d 应当算作没有出本机的失败", errno)
		}
	}
	e := failed("read", "wsarecv", windows.WSAETIMEDOUT)
	if code, _, broken := ending(e); code != "stream_timeout" || !broken {
		t.Errorf("对端失联结束的数据连接应当记作超时：%s %v", code, broken)
	}
	if causeOf(e) != (Cause{"silent", "对端不再应答"}) {
		t.Errorf("对端失联的说明不对：%s", lapse(e))
	}
	// A port that is closed is none of these.
	if e := failed("dial", "connectex", windows.WSAECONNREFUSED); offline(e) || cut(e) || !unheard(e) {
		t.Error("端口关着应当只算作没有连上")
	}
}
