package integration

import (
	"fmt"
	"net/http"
	"os"
	"runtime/pprof"
	"sync"
	"time"
)

// answerOverdue is how long a request of these tests may go without an answer
// before that is worth looking into. No answer here takes a second, and the
// program gives up on a hub after thirty.
const answerOverdue = 20 * time.Second

// overdue is the way every request of the tests goes out. When one has had no
// answer for answerOverdue it writes down, once, what every goroutine of the
// process is doing at that moment and for how long it has been waiting.
// Without it a test that fails this way says only that the hub could not be
// reached, and whoever reads that cannot tell a hub that is stuck from a
// machine that stood still.
type overdue struct {
	inner http.RoundTripper
	once  sync.Once
}

func (o *overdue) RoundTrip(q *http.Request) (*http.Response, error) {
	began := time.Now()
	late := time.AfterFunc(answerOverdue, func() {
		o.once.Do(func() {
			// The clock that timers go by and the one read here are the same:
			// a machine that stood still shows as a wait far longer than asked
			// for, a hub that is stuck as one of just that long.
			fmt.Fprintf(os.Stderr, "\n==== %s %s%s 已经等了 %v 还没有回答。这时每个协程在做什么：\n", q.Method, q.URL.Host, q.URL.Path, time.Since(began).Round(time.Millisecond))
			_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 2)
			fmt.Fprintln(os.Stderr, "==== 到此为止")
		})
	})
	defer late.Stop()
	return o.inner.RoundTrip(q)
}
