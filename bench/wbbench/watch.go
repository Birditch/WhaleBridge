package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"time"
)

// diagnosis reads the relay's own view of the tunnel, either over the
// documented loopback GET /diagnose or through the "diagnose" command.
type diagnosis struct {
	url, tokenFile, cli string
	client              *http.Client
}

func (d *diagnosis) register(f *flag.FlagSet) {
	f.StringVar(&d.url, "url", "http://127.0.0.1:19441/diagnose", "relay diagnosis endpoint")
	f.StringVar(&d.tokenFile, "token", "/etc/whalebridge/admin.token", "file with the lab relay's generated admin token")
	f.StringVar(&d.cli, "cli", "", "run this command instead, for builds without the HTTP endpoint")
}

type diagnosed struct {
	Version string
	Routes  []map[string]any
}

func (d *diagnosis) read() (*diagnosed, error) {
	var body []byte
	if d.cli != "" {
		argv := strings.Fields(d.cli)
		b, err := exec.Command(argv[0], argv[1:]...).Output()
		if err != nil {
			return nil, errors.New("diagnose command failed")
		}
		body = b
	} else {
		if d.client == nil {
			d.client = &http.Client{Timeout: 2 * time.Second}
		}
		token, err := os.ReadFile(d.tokenFile)
		if err != nil {
			return nil, errors.New("admin token not readable")
		}
		req, err := http.NewRequest("GET", d.url, nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth("admin", strings.TrimSpace(string(token)))
		res, err := d.client.Do(req)
		if err != nil {
			return nil, errors.New(classify(err))
		}
		defer res.Body.Close()
		if body, err = io.ReadAll(io.LimitReader(res.Body, 4<<20)); err != nil {
			return nil, errors.New(classify(err))
		}
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("status %d", res.StatusCode)
		}
	}
	var out diagnosed
	if json.Unmarshal(body, &out) != nil || len(out.Routes) == 0 {
		return nil, errors.New("unexpected diagnosis format")
	}
	return &out, nil
}

// Values that move all the time would turn every poll into a change. Unknown
// fields of newer relays are kept.
var volatile = []string{"Bytes", "RTTms", "LastOK", "Checked", "ErrorAt", "Expires", "Access", "Device", "Resumed"}

func runWatch(args []string) error {
	f := newFlags("watch")
	var d diagnosis
	d.register(f)
	interval := f.Duration("interval", 100*time.Millisecond, "polling interval")
	duration := f.Duration("duration", 0, "stop after this time, 0 = until stdin closes")
	out := f.String("out", "", "append to this file instead of stdout")
	ignore := f.String("ignore", "", "additional comma-separated fields that do not count as a change")
	if err := f.Parse(args); err != nil {
		return err
	}
	w, err := output(*out)
	if err != nil {
		return err
	}
	defer w.Close()
	stop := untilEOF(*duration == 0)
	var after <-chan time.Time
	if *duration > 0 {
		after = time.After(*duration)
	}
	drop := append(strings.Split(*ignore, ","), volatile...)
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	var previous any
	polls := 0
	for {
		at := time.Now()
		state, err := d.read()
		polls++
		var view any = map[string]any{"error": fmt.Sprint(err)}
		if err == nil {
			for _, r := range state.Routes {
				for _, k := range drop {
					delete(r, k)
				}
			}
			view = map[string]any{"routes": state.Routes}
		}
		if !reflect.DeepEqual(view, previous) {
			previous = view
			line := map[string]any{"k": "watch", "t": unixMS(at)}
			for k, v := range view.(map[string]any) {
				line[k] = v
			}
			if err := writeJSON(w, line); err != nil {
				return err
			}
		}
		select {
		case <-stop:
		case <-after:
		case <-tick.C:
			continue
		}
		return writeJSON(w, map[string]any{"k": "watch-end", "t": unixMS(time.Now()), "polls": polls, "interval_ms": ms(*interval)})
	}
}

// ready waits for the idle pool of every route. The thresholds are a wish: a
// build with another pool design only has to stay Ready for the grace period.
func runReady(args []string) error {
	f := newFlags("ready")
	var d diagnosis
	d.register(f)
	spare := f.Int("spare", 8, "wanted idle device slots per route")
	warm := f.Int("warm", 8, "wanted warmed access connections per route")
	grace := f.Duration("grace", 3*time.Second, "accept a ready route after this time even below the thresholds")
	timeout := f.Duration("timeout", 60*time.Second, "give up")
	if err := f.Parse(args); err != nil {
		return err
	}
	begin := time.Now()
	var since time.Time
	last := errors.New("no answer yet")
	for {
		state, err := d.read()
		all, full := err == nil, err == nil
		if err != nil {
			last = err
		} else {
			last = errors.New("route is not ready")
			for _, r := range state.Routes {
				ok, _ := r["Ready"].(bool)
				all = all && ok
				s, _ := r["Spare"].(float64)
				a, _ := r["Warm"].(float64)
				full = full && ok && int(s) >= *spare && int(a) >= *warm
			}
		}
		now := time.Now()
		if !all {
			since = time.Time{}
		} else if since.IsZero() {
			since = now
		}
		if full || all && now.Sub(since) >= *grace {
			return writeJSON(nopCloser{os.Stdout}, map[string]any{"ready_after_ms": round3(ms(now.Sub(begin))), "full": full, "routes": len(state.Routes), "version": state.Version})
		}
		if now.Sub(begin) > *timeout {
			return fmt.Errorf("not ready after %s: %w", *timeout, last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
