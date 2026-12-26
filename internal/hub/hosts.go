package hub

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"

	"whalebridge/internal/hubapi"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/wire"
)

// A service that speaks HTTP is given a host name of its own:
//
//	https://<label>.<tunnel domain>
//
// A browser keeps what belongs to one host name apart from every other:
// cookies, storage, scripts. So a page served there is the service's and
// nothing else's. It cannot touch the hub, which has a different name, and
// the hub's own cookies are never sent to it.
//
// Two ways of reaching such a service exist beside the private one.
//
//	login   only a browser signed in to the hub as the service's owner. The
//	        hub checks that on every request and passes nothing on before.
//	public  anyone. This is the one way a service is open to the internet,
//	        and it is only ever switched on by the device that offers it.
//
// What stays true for both: the hub ends TLS here and sees the requests in the
// clear, as any reverse proxy does. A service that must not be read by the
// relay stays private and carries its own encryption.
//
// Services under one tunnel domain are separate origins and still the same
// site: a page of one can set a cookie for the domain above them all, which
// reaches the others. Where people who do not trust each other get such
// names, the tunnel domain belongs on the public suffix list.

const (
	passPath   = "/_whale/pass"   // on a service's host: where the hub's answer comes back to
	passLife   = 12 * time.Hour   // how long a browser stays let in
	codeLife   = time.Minute      // how long the answer may take to come back
	passLimit  = 100000           // browsers let in at once, altogether
	stallLimit = 2 * time.Minute  // a browser that neither sends nor takes anything for this long is gone
	headerWait = 5 * time.Minute  // how long a service may take to begin its answer
	pooledIdle = 20 * time.Second // how long a stream to a service waits for the next request
)

var validLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// quiet takes what the standard library would print about one request.
var quiet = log.New(io.Discard, "", 0)

// hubPass is one browser that was let in to one service, or, while code is
// set, the hub's answer on its way back to that service's host.
type hubPass struct {
	user    int64
	label   string
	session string // the digest of the hub session it came from, and ends with
	expires time.Time
	code    bool
}

// hosted reports whether a host is a name under the tunnel domain, and which.
// The domain itself is nobody's: no service has it, and the hub is not served
// there either.
func (s *hubSettings) hosted(host string) (label string, ok bool) {
	d := s.Tunnel.Domain
	if d == "" {
		return "", false
	}
	if h, _, e := net.SplitHostPort(host); e == nil {
		host = h
	}
	if host = strings.TrimSuffix(strings.ToLower(host), "."); host == d {
		return "", true
	}
	return strings.CutSuffix(host, "."+d)
}

// hostOrigin is where a name under the tunnel domain is opened. The names of
// services share the scheme and the port people reach the hub on.
func (s *hubSettings) hostOrigin(label string) string {
	scheme, rest, _ := strings.Cut(s.Origin, "://")
	port := ""
	if _, p, e := net.SplitHostPort(rest); e == nil {
		port = ":" + p
	}
	return scheme + "://" + label + "." + s.Tunnel.Domain + port
}

// plainly answers in a line of text, on the hub's host or on a service's.
func plainly(w http.ResponseWriter, cfg *hubSettings, status int, text string) {
	secure(w, cfg)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text+"\n") //nolint:gosec // G705: served as text/plain with nosniff, so nothing in it is markup; a caller that left misses it
}

// local keeps a destination on the host it is given for: a path, and nothing
// that a browser would read as another host.
func local(next string) string {
	if len(next) > 512 || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	if u, e := url.Parse(next); e != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return next
}

// served finds the service a host name leads to.
func (h *Hub) served(label string) (id, mode string, owner int64) {
	if !validLabel.MatchString(label) {
		return "", "", 0
	}
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	// The name opens the service only in the ways a name is given out for.
	s := h.Services[h.hosts[label]]
	if s == nil || s.Proto != "http" || s.Mode != "login" && s.Mode != "public" {
		return "", "", 0
	}
	return s.ID, s.Mode, s.User
}

type routeKey struct{}
type controllerKey struct{}

// host serves a name under the tunnel domain.
func (h *Hub) host(w http.ResponseWriter, r *http.Request, label string) {
	cfg := h.Cfg.Load()
	from := bucket(cfg.Caller(r))
	if !h.Meter.Allow("web/"+from, 2400, time.Minute) {
		plainly(w, cfg, 429, "请求过于频繁，请稍后再试。")
		return
	}
	id, mode, owner := h.served(label)
	if id == "" {
		// Guessing a name is slowed down like guessing an address.
		if !h.Meter.Allow("try/"+from, 60, time.Minute) {
			plainly(w, cfg, 429, "请求过于频繁，请稍后再试。")
			return
		}
		plainly(w, cfg, 404, "这个地址没有对应的服务，或者已经被更换。")
		return
	}
	// Everything below this path is the hub's on every service's host and is
	// never passed on.
	if strings.HasPrefix(r.URL.Path, "/_whale/") {
		if r.URL.Path == passPath && r.Method == http.MethodGet {
			h.admit(w, r, cfg, label)
			return
		}
		plainly(w, cfg, 404, "没有这个地址。")
		return
	}
	if mode == "login" && !h.passed(r, cfg, label, owner) {
		// A browser that is opening a page is sent to sign in and comes back.
		// Anything else is told, since it could not follow.
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !upgrading(r) && r.Header.Get("Sec-Fetch-Dest") != "empty" {
			secure(w, cfg)
			http.Redirect(w, r, cfg.Origin+"/auth/pass?host="+label+"&next="+url.QueryEscape(local(r.URL.RequestURI())), http.StatusFound) //nolint:gosec // G710: to the hub's own configured address; the label matched validLabel and the path is escaped
			return
		}
		plainly(w, cfg, 401, "这个服务只有它的主人能用，要先登录。请在浏览器里打开 "+cfg.hostOrigin(label)+"，用主人的 GitHub 账号登录。")
		return
	}
	if mode == "login" && foreign(r, cfg.hostOrigin(label)) {
		plainly(w, cfg, 403, "这个请求是别的网站的页面借这个浏览器发出的，没有转给服务。请直接打开 "+cfg.hostOrigin(label)+"。")
		return
	}
	if why := h.Refusal(id); why != 0 {
		status, text := declined(why)
		plainly(w, cfg, status, text)
		return
	}
	// The limits the hub's own pages are served under would cut a download or
	// an upload off after seconds. A request to a service may take as long as
	// it keeps moving. Deadlines are cleared only after the backend actually
	// responds 101 Switching Protocols (in ModifyResponse), never on request
	// headers alone.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(headerWait + stallLimit))
	ctx := context.WithValue(r.Context(), routeKey{}, id)
	ctx = context.WithValue(ctx, controllerKey{}, rc)
	r = r.WithContext(ctx)
	if r.Body != nil {
		r.Body = &pacedBody{r.Body, rc}
	}
	h.proxy.ServeHTTP(&paced{w, rc}, r)
}

// foreign reports whether a request to a service that takes signed-in
// browsers only was made by a page of another origin. The browser that was let
// in carries its pass on such a request too: the names of other services are
// the same site as this one, so the browser's own rule for cookies does not
// hold them back. A page elsewhere may still link here, which is a browser
// opening the page for its user; it may not send, fetch, embed or connect.
func foreign(r *http.Request, own string) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return false
	case "":
		// A browser that does not say names the page that is acting wherever
		// that page could do harm: on what it sends, and on a socket it opens.
		at := r.Header.Get("Origin")
		return at != "" && at != own
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead || upgrading(r) {
		return true
	}
	return r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document"
}

// paced gives every piece of an answer its own limit of time to be taken.
type paced struct {
	http.ResponseWriter
	rc *http.ResponseController
}

func (p *paced) WriteHeader(code int) {
	_ = p.rc.SetWriteDeadline(time.Now().Add(stallLimit))
	p.ResponseWriter.WriteHeader(code)
}

func (p *paced) Write(b []byte) (int, error) {
	_ = p.rc.SetWriteDeadline(time.Now().Add(stallLimit)) // a server without deadlines serves without them
	return p.ResponseWriter.Write(b)
}

func (p *paced) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// pacedBody does the same for what a browser sends.
type pacedBody struct {
	io.ReadCloser
	rc *http.ResponseController
}

func (p *pacedBody) Read(b []byte) (int, error) {
	_ = p.rc.SetReadDeadline(time.Now().Add(stallLimit))
	return p.ReadCloser.Read(b)
}

// --- letting a browser in ---------------------------------------------------------

// pass is asked on the hub's own host by a browser that a service's host sent
// here. Signed in as the owner of that service, the browser is sent back with
// an answer that is good once, within a minute, on that one host.
func (h *Hub) pass(w http.ResponseWriter, r *http.Request) {
	cfg := h.Cfg.Load()
	from := bucket(cfg.Caller(r))
	if !h.Meter.Allow("ip/"+from, 900, time.Minute) {
		plainly(w, cfg, 429, "请求过于频繁，请稍后再试。")
		return
	}
	label, next := r.URL.Query().Get("host"), local(r.URL.Query().Get("next"))
	const nowhere = "没有这个服务，或者它不对你登录的账号开放。"
	if cfg.Tunnel.Domain == "" || !validLabel.MatchString(label) {
		plainly(w, cfg, 404, nowhere)
		return
	}
	u, fail := h.sessionUser(r, cfg)
	if fail == errUnavailable {
		plainly(w, cfg, 503, fail.Text)
		return
	}
	if fail != nil {
		secure(w, cfg)
		// Signing in remembers a short way back only. A longer one is given
		// up for the service's first page, not for the hub's.
		back := "/auth/pass?host=" + label + "&next=" + url.QueryEscape(next)
		if SafeNext(back) != back {
			back = "/auth/pass?host=" + label
		}
		http.Redirect(w, r, "/auth/github?next="+url.QueryEscape(back), http.StatusFound)
		return
	}
	id, mode, owner := h.served(label)
	if id == "" || mode != "login" || owner != u.ID {
		// The same answer whether the name exists or not.
		plainly(w, cfg, 403, nowhere)
		return
	}
	session := ""
	if ck, e := r.Cookie(cfg.cookie("wb_session")); e == nil {
		session = Digest(ck.Value)
	}
	code := hubapi.Token(32)
	now := time.Now()
	h.Fmu.Lock()
	full := len(h.passes) >= passLimit
	if !full {
		h.passes[Digest(code)] = &hubPass{user: u.ID, label: label, session: session, expires: now.Add(codeLife), code: true}
	}
	h.Fmu.Unlock()
	if full {
		plainly(w, cfg, 503, "门户暂时繁忙，请稍后再试。")
		return
	}
	secure(w, cfg)
	http.Redirect(w, r, cfg.hostOrigin(label)+passPath+"?code="+code+"&next="+url.QueryEscape(next), http.StatusFound) //nolint:gosec // G710: to a name under the configured tunnel domain, whose label matched validLabel and belongs to a service of this account
}

// admit takes the hub's answer on the service's host and turns it into the
// cookie that lets this browser in. The answer is used up by that.
func (h *Hub) admit(w http.ResponseWriter, r *http.Request, cfg *hubSettings, label string) {
	code, next := r.URL.Query().Get("code"), local(r.URL.Query().Get("next"))
	now := time.Now()
	secret := hubapi.Token(32)
	h.Fmu.Lock()
	p := h.passes[Digest(code)]
	ok := p != nil && p.code && p.label == label && now.Before(p.expires)
	if p != nil && p.code {
		delete(h.passes, Digest(code))
	}
	if ok {
		h.passes[Digest(secret)] = &hubPass{user: p.user, label: label, session: p.session, expires: now.Add(passLife)}
	}
	h.Fmu.Unlock()
	if !ok {
		plainly(w, cfg, 403, "登录没有完成，或者已经过期。请重新打开这个地址。")
		return
	}
	secure(w, cfg)
	cfg.setCookie(w, "wb_pass", secret, passLife)
	http.Redirect(w, r, next, http.StatusFound) //nolint:gosec // G710: local() left a path on this host and nothing else
}

// passed reports whether a request comes from a browser that was let in to
// this service, by an account that still may be.
func (h *Hub) passed(r *http.Request, cfg *hubSettings, label string, owner int64) bool {
	ck, e := r.Cookie(cfg.cookie("wb_pass"))
	if e != nil || len(ck.Value) < 40 || len(ck.Value) > 64 {
		return false
	}
	h.Fmu.Lock()
	p := h.passes[Digest(ck.Value)]
	ok := p != nil && !p.code && p.label == label && p.user == owner && time.Now().Before(p.expires)
	h.Fmu.Unlock()
	if !ok {
		return false
	}
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	return !h.barred(h.Users[owner])
}

// unpass ends what a hub session let in. Signing out of the hub signs out of
// the services too.
func (h *Hub) unpass(session string) {
	h.Fmu.Lock()
	for k, p := range h.passes {
		if p.session == session {
			delete(h.passes, k)
		}
	}
	h.Fmu.Unlock()
}

// unpassUser ends every pass belonging to uid when the account is disabled.
func (h *Hub) unpassUser(uid int64) {
	h.Fmu.Lock()
	for k, p := range h.passes {
		if p.user == uid {
			delete(h.passes, k)
		}
	}
	h.Fmu.Unlock()
}

// --- passing requests on -----------------------------------------------------------

// declinedError is a stream the relay did not open, with its reason.
type declinedError struct{ why byte }

func (e *declinedError) Error() string { return wire.Reason(e.why) }

// newProxy builds what carries the requests of web services. A request is
// rewritten and sent over a relay stream to the device; nothing in it names a
// destination, which the device alone knows.
func (h *Hub) newProxy() *httputil.ReverseProxy {
	carrier := &http.Transport{
		DialContext:        h.dialService,
		DisableCompression: true, // what the service encodes is passed on as it is
		// A stream is kept for the next request to the same service for a
		// moment, which saves a page with many parts most of its waiting. Each
		// one held counts towards the service's streams.
		MaxIdleConns: 512, MaxIdleConnsPerHost: 4, IdleConnTimeout: pooledIdle,
		ResponseHeaderTimeout: headerWait, ExpectContinueTimeout: time.Second,
	}
	return &httputil.ReverseProxy{
		Transport:     carrier,
		FlushInterval: -1, // an answer that trickles is passed on as it comes
		Rewrite: func(pr *httputil.ProxyRequest) {
			cfg := h.Cfg.Load()
			route, _ := pr.In.Context().Value(routeKey{}).(string)
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", route+".whale"
			pr.Out.Host = pr.In.Host // the name the browser used: applications build their links from it
			// What says where the request came from is said by the hub, never
			// taken from the request.
			for name := range pr.Out.Header {
				if strings.HasPrefix(name, "X-Whale-") || name == "X-Real-Ip" || name == "X-Forwarded-Port" || name == "Via" || name == http.CanonicalHeaderKey(cfg.ProxyHeader) {
					pr.Out.Header.Del(name)
				}
			}
			scheme, _, _ := strings.Cut(cfg.Origin, "://")
			pr.Out.Header.Set("X-Forwarded-For", cfg.Caller(pr.In))
			pr.Out.Header.Set("X-Forwarded-Proto", scheme)
			pr.Out.Header.Set("X-Forwarded-Host", pr.In.Host)
			// The cookie that lets the browser in is the hub's business. The
			// service gets its own cookies, each as the browser sent it, and
			// not this one.
			own := cfg.cookie("wb_pass")
			var keep []string
			for _, line := range pr.In.Header.Values("Cookie") {
				for part := range strings.SplitSeq(line, ";") {
					part = strings.TrimSpace(part)
					if name, _, _ := strings.Cut(part, "="); part != "" && strings.TrimSpace(name) != own {
						keep = append(keep, part)
					}
				}
			}
			pr.Out.Header.Del("Cookie")
			if len(keep) > 0 {
				pr.Out.Header.Set("Cookie", strings.Join(keep, "; "))
			}
		},
		ModifyResponse: func(res *http.Response) error {
			// The name is served from here and from nowhere else.
			res.Header.Del("Alt-Svc")
			// Never let a backend service overwrite or shadow the hub pass cookie.
			if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
				keptCookies := cookies[:0]
				for _, c := range cookies {
					name, _, _ := strings.Cut(strings.TrimSpace(c), "=")
					low := strings.ToLower(strings.TrimSpace(name))
					if low == "wb_pass" || low == "__host-wb_pass" {
						continue
					}
					keptCookies = append(keptCookies, c)
				}
				if len(keptCookies) == 0 {
					res.Header.Del("Set-Cookie")
				} else {
					res.Header["Set-Cookie"] = keptCookies
				}
			}
			// Clear HTTP stall deadlines only once the backend truly switches
			// protocols (101); from here on the relay tracks the stream's idle limit.
			if res.StatusCode == http.StatusSwitchingProtocols && res.Request != nil {
				if rc, ok := res.Request.Context().Value(controllerKey{}).(*http.ResponseController); ok {
					_ = rc.SetReadDeadline(time.Time{})
					_ = rc.SetWriteDeadline(time.Time{})
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
			cfg := h.Cfg.Load()
			var declinedBy *declinedError
			switch {
			case errors.As(e, &declinedBy):
				status, text := declined(declinedBy.why)
				plainly(w, cfg, status, text)
			case errors.Is(e, context.Canceled):
				// The browser left. There is nobody to tell.
			default:
				plainly(w, cfg, 502, "设备上的这个服务没有给出有效的 HTTP 应答。")
			}
		},
		ErrorLog: quiet,
	}
}

// dialService opens a relay stream to a service and returns this end of it.
func (h *Hub) dialService(ctx context.Context, _, address string) (net.Conn, error) {
	host, _, _ := net.SplitHostPort(address)
	route := strings.TrimSuffix(host, ".whale")
	g := h.svc.Engine()
	if g == nil {
		return nil, &declinedError{wire.WhyClosing}
	}
	t := g.Peek(route)
	// As for an address reached by link: a relay that has only just started
	// gives the device a moment to return.
	if t == nil && time.Since(g.Epoch) <= tunnel.AwayGrace {
		t = g.Adopt(route, false)
	}
	if t == nil {
		return nil, &declinedError{wire.WhyOffline}
	}
	// The service may be closed to the web while this stream is on its way.
	still := func() bool {
		h.Mu.RLock()
		defer h.Mu.RUnlock()
		s := h.Services[route]
		return s != nil && s.Host != "" && (s.Mode == "login" || s.Mode == "public")
	}
	near, far := tunnel.Duplex()
	outcome := make(chan byte, 1)
	go func() {
		defer far.Close()
		if why := g.CarryContext(ctx, t, far, h.Cfg.Load().Limits.Streams, still, func() { outcome <- 0 }); why != 0 {
			outcome <- why // nothing was carried: ready was never called
		}
	}()
	select {
	case why := <-outcome:
		if why != 0 {
			_ = near.Close() // one end of a pipe inside this process
			return nil, &declinedError{why}
		}
		return near, nil
	case <-ctx.Done():
		// Whoever asked has left. A stream that still comes about finds this
		// end closed and ends at once.
		_ = near.Close() // one end of a pipe inside this process
		return nil, ctx.Err()
	}
}
