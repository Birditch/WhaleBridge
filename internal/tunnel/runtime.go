package tunnel

import (
	"context"
	"crypto/subtle"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"whalebridge/internal/datagram"
	"whalebridge/internal/direct"
	"whalebridge/internal/logs"
	"whalebridge/internal/power"
	"whalebridge/internal/version"
)

type Service struct {
	mu         sync.RWMutex
	current    *Engine
	listeners  []net.Listener
	packets    map[string]*net.UDPConn // access: the local sockets of routes that carry datagrams
	reflector  *net.UDPConn            // relay: where it answers the question a datagram came from, nil when it does not
	http       *http.Server
	bad        bool
	management *management
	Journal    *logs.Journal
	Hub        Control
	authMu     sync.Mutex
	authFails  map[string]authWindow
}

type authWindow struct {
	from time.Time
	n    int
}

func (s *Service) allowAdminAuth(host string) bool {
	if host == "" {
		return true
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	w, ok := s.authFails[host]
	if !ok || time.Since(w.from) >= time.Minute {
		return true
	}
	return w.n < 30
}

func (s *Service) recordAdminFail(host string) {
	if host == "" {
		return
	}
	now := time.Now()
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.authFails == nil {
		s.authFails = map[string]authWindow{}
	}
	if len(s.authFails) > 1024 {
		for k, v := range s.authFails {
			if now.Sub(v.from) >= time.Minute {
				delete(s.authFails, k)
			}
		}
	}
	w := s.authFails[host]
	if now.Sub(w.from) >= time.Minute {
		w = authWindow{from: now}
	}
	w.n++
	s.authFails[host] = w
}

// Control is the hub a relay runs beside itself: the part that knows
// accounts, and answers the engine's questions about who may do what. The
// relay knows it by what it asks of it and by nothing else, so the two can
// be built, read and replaced apart.
type Control interface {
	directory
	// Authority is where the certificates of enrolled devices come from. The
	// relay accepts them beside those of its own configuration.
	Authority() *x509.Certificate
	// Listen opens the hub's own address, start begins its housekeeping.
	Listen(container bool) error
	Start()
	// Apply takes settings read anew, as load handed them over. It refuses
	// what cannot change while running.
	Apply(next any) error
	// Settle is called with an engine that has stopped serving, final when
	// its routes are not coming back, to account for what it carried.
	Settle(old *Engine, final bool)
	Close()
}

// Controls is how a relay comes by its hub: load reads the hub's settings
// from the directory of a relay's configuration, nil when there are none,
// and open starts a hub with them. The hub's own source fills both in. A
// program built without it runs relays that have no hub.
var Controls struct {
	Load func(dir string) (any, error)
	Open func(with any, relay *Settings, dir string, svc *Service) (Control, error)
}

// Engine returns the engine currently serving, nil while shutting down.
func (s *Service) Engine() *Engine {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// Kick closes every admitted connection the predicate selects without taking
// s.mu, so it is safe to call from Hub.Apply while Service.Reload holds s.mu.
func (s *Service) Kick(match func(route, identity string) bool) {
	if s.management != nil {
		s.management.Kick(match)
	}
}

type report struct {
	Version      string
	ReloadFailed bool
	Expires      time.Time
	Routes       []Status
	Rules        map[string]Rule
	Limit        int
}

func (s *Service) report() report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g := s.current
	if g == nil {
		return report{ReloadFailed: true}
	}
	r := report{Limit: g.Limit, Version: version.Current, ReloadFailed: s.bad, Expires: g.Leaf.NotAfter}
	if s.management != nil {
		r.Rules = s.management.list(g.Config)
	}
	for _, route := range g.Routes {
		st := g.ByRoute[route.Name].Snapshot()
		available := false
		for _, id := range route.Access {
			if !r.Rules["peer/"+id].Paused {
				available = true
			}
		}
		rule := r.Rules["route/"+route.Name]
		st.Ready = st.Ready && available && !rule.Paused && !r.Rules["peer/"+route.Device].Paused && (rule.Cap == 0 || st.Active+st.Waiting < rule.Cap)
		r.Routes = append(r.Routes, st)
	}
	return r
}
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	s.mu.RLock()
	if s.current == nil {
		s.mu.RUnlock()
		w.WriteHeader(503)
		return
	}
	token := s.current.Token
	s.mu.RUnlock()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !s.allowAdminAuth(host) {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	u, p, ok := r.BasicAuth()
	if !ok || u != "admin" || subtle.ConstantTimeCompare([]byte(token), []byte(p)) != 1 {
		s.recordAdminFail(host)
		w.Header().Set("WWW-Authenticate", `Basic realm="WhaleBridge"`)
		w.WriteHeader(401)
		return
	}
	if r.URL.Path != "/rule" && r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/health":
		w.Write([]byte("ok\n"))
	case "/diagnose":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(s.report())
	case "/metrics":
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		s.Vitals().exposition(w)
	case "/vitals":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(s.Vitals().Operational())
	default:
		s.admin(w, r)
	}
}
func (s *Service) Close() {
	for _, l := range s.listeners {
		l.Close()
	}
	for _, pc := range s.packets {
		_ = pc.Close()
	}
	if s.reflector != nil {
		_ = s.reflector.Close()
	}
	if s.http != nil {
		s.http.Close()
	}
	s.mu.Lock()
	old := s.current
	s.current = nil
	s.mu.Unlock()
	if old != nil {
		old.Stop(true)
	}
	if s.Hub != nil {
		if old != nil {
			s.Hub.Settle(old, true)
		}
		s.Hub.Close()
	}
	if s.management != nil {
		s.management.db.Close()
	}
}
func endpoints(c Config) map[string]string {
	m := map[string]string{}
	if c.Role == "relay" {
		m[""] = c.Listen
	}
	if c.Role == "access" {
		for _, r := range c.Routes {
			m[r.Name] = r.Local
			if r.Datagrams() {
				m[r.Name] = udpPrefix + r.Local
			}
		}
	}
	return m
}

// udpPrefix marks, among the addresses a service listens on, those where it
// listens for datagrams.
const udpPrefix = "udp:"

// reflecting answers whoever asks the relay where their datagrams come from.
// A variable, so that a test can have a relay that says nothing: one behind a
// firewall that lets no datagram in.
var reflecting = direct.Reflect

// hear passes the datagrams that arrive at a route's local address to
// whichever engine is serving at that moment.
func (s *Service) hear(route string, pc *net.UDPConn) {
	buf := make([]byte, datagram.Most+1)
	for {
		n, from, e := pc.ReadFromUDPAddrPort(buf)
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return
			}
			continue // one that was larger than any can be, or a sender that was told nobody listens
		}
		if g := s.Engine(); g != nil {
			g.Packet(route, netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), buf[:n])
		}
	}
}
func Serve(cfg *Settings, container bool) (*Service, error) {
	s := &Service{current: NewEngine(cfg), Journal: logs.NewJournal()}
	s.current.Log = s.Journal
	if cfg.Role == "relay" {
		// Fully loaded, every device slot and every visitor holds a file.
		//nolint:gosec // G115: limit and queue are bounded when the configuration is read
		if have, need := descriptors(), uint64(2*cfg.Limit+cfg.Queue+256); have != 0 && have < need {
			s.Journal.Add("warn", "", "", "file_limit", fmt.Sprintf("本进程最多能打开 %d 个文件，按 limit %d 满载需要约 %d 个：请调高 nofile（compose 的 ulimits、systemd 的 LimitNOFILE），或调低 limit", have, cfg.Limit, need))
		}
		dir := filepath.Join(cfg.Dir, "data")
		if container {
			dir = "/data"
		}
		m, e := openManagement(dir)
		if e != nil {
			return nil, e
		}
		s.management = m
		s.current.Management = m
		if cfg.Portal != nil {
			h, e := Controls.Open(cfg.Portal, cfg, dir, s)
			if e != nil {
				s.Close()
				return nil, e
			}
			s.Hub = h
			s.current.dir = h
			cfg.TLS.ClientCAs.AddCert(h.Authority())
		}
	}
	if cfg.Role == "relay" && cfg.Meets() {
		// Two ends that are to meet ask here where their datagrams come from:
		// the UDP port of the same number as the listener's. Without it they
		// still meet where the addresses of their own machines are enough, on
		// one network or with a public address, so a port that cannot be
		// opened is worth a line and no more.
		ua, e := net.ResolveUDPAddr("udp", cfg.Listen)
		var pc *net.UDPConn
		if e == nil {
			pc, e = net.ListenUDP("udp", ua)
		}
		if e != nil {
			s.Journal.Add("warn", "", "", "reflect_unavailable", "打不开与 listen 同号的 UDP 端口：同一网络内的两端仍可直连，跨网络的直连需要这个端口")
		} else {
			s.reflector, s.current.reflects = pc, true
			go reflecting(pc)
		}
	}
	for name, addr := range endpoints(cfg.Config) {
		if at, datagrams := strings.CutPrefix(addr, udpPrefix); datagrams {
			ua, e := net.ResolveUDPAddr("udp", at)
			var pc *net.UDPConn
			if e == nil {
				pc, e = net.ListenUDP("udp", ua)
			}
			if e != nil {
				s.Close()
				return nil, errors.New("listen/local 监听失败，请检查端口或权限")
			}
			if s.packets == nil {
				s.packets = map[string]*net.UDPConn{}
			}
			s.packets[name] = pc
			s.current.listenPackets(name, pc)
			go s.hear(name, pc)
			continue
		}
		l, e := net.Listen("tcp", addr)
		if e != nil {
			s.Close()
			return nil, errors.New("listen/local 监听失败，请检查端口或权限")
		}
		s.listeners = append(s.listeners, l)
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				s.mu.RLock()
				if s.current == nil {
					c.Close()
				} else {
					s.current.Accept(c, name)
				}
				s.mu.RUnlock()
			}
		}()
	}
	if cfg.Role == "relay" {
		addr := cfg.Admin
		if container {
			if _, e := os.Stat("/.dockerenv"); e != nil {
				s.Close()
				return nil, errors.New("container 标志仅供 Docker 网络命名空间")
			}
			_, p, _ := net.SplitHostPort(addr)
			addr = net.JoinHostPort("0.0.0.0", p)
		}
		l, e := net.Listen("tcp", addr)
		if e != nil {
			s.Close()
			return nil, errors.New("admin 监听失败，请检查端口")
		}
		s.http = &http.Server{Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0)}
		go func() {
			if e := s.http.Serve(l); e != nil && !errors.Is(e, http.ErrServerClosed) {
				log.Print("管理端停止应答：", e)
			}
		}()
		if s.Hub != nil {
			if e := s.Hub.Listen(container); e != nil {
				s.Close()
				return nil, e
			}
			s.Hub.Start()
		}
	}
	s.current.Start()
	return s, nil
}
func (s *Service) Reload(path string) error {
	next, e := Load(path)
	s.mu.Lock()
	old := s.current
	if e == nil && (old.Role != next.Role || old.Admin != next.Admin || !maps.Equal(endpoints(old.Config), endpoints(next.Config))) {
		e = errors.New("监听地址或角色变化，请重新启动")
	}
	if e == nil && (s.Hub == nil) != (next.Portal == nil) {
		e = errors.New("增加或移除 hub.yaml 需要重新启动")
	}
	if e == nil && old.Role == "relay" && old.Meets() != next.Meets() {
		e = errors.New("中继的 direct 变化需要重新启动")
	}
	if e == nil && s.Hub != nil {
		e = s.Hub.Apply(next.Portal)
	}
	s.bad = e != nil
	if e != nil || old.digest == next.digest {
		s.mu.Unlock()
		return e
	}
	s.current = NewEngine(next)
	s.current.Log = s.Journal
	s.current.Management = s.management
	s.current.reflects = s.reflector != nil
	for name, pc := range s.packets {
		s.current.listenPackets(name, pc)
	}
	if s.Hub != nil {
		s.current.dir = s.Hub
		next.TLS.ClientCAs.AddCert(s.Hub.Authority())
	}
	s.current.Start()
	s.mu.Unlock()
	old.Stop(false)
	if s.Hub != nil {
		s.Hub.Settle(old, true)
	}
	return nil
}
func Run(ctx context.Context, cfg *Settings, path string, container bool) error {
	svc, e := Serve(cfg, container)
	if e != nil {
		return e
	}
	defer svc.Close()
	log.Printf("WhaleBridge %s 已启动，角色 %s", version.Current, cfg.Role)
	// A device run by hand is kept from idle sleep for as long as it runs,
	// except on battery with the lid closed or the battery nearly empty:
	// there it sleeps as it would without this program.
	vigil := power.Vigil{On: power.Idle}
	defer vigil.Rest()
	awake := func() {
		if cfg.Role == "device" {
			if note := vigil.Keep(time.Now(), cfg.AllowSleep, true, false); note != "" {
				log.Print(note)
			}
		}
	}
	if awake(); cfg.Role == "device" && !cfg.AllowSleep {
		if mains, battery := vigil.Holding(); mains || battery {
			log.Print("已请求系统在本进程运行期间不进入空闲睡眠（用电池并且合上盖子、或电量不足时除外）；如需允许睡眠，设置 allow_sleep: true")
		}
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			awake()
			e := svc.Reload(path)
			if e != nil && !failed {
				log.Print("更新失败，保留上一份配置，请执行 check")
			}
			if e == nil && failed {
				log.Print("配置校验已恢复")
			}
			failed = e != nil
		}
	}
}
func Inspect(s *Settings, cmd string) error {
	if s.Role != "relay" {
		return errors.New("health/diagnose 需指定 relay 的配置文件")
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, e := http.NewRequest("GET", "http://"+s.Admin+"/"+cmd, nil)
	if e != nil {
		return errors.New("admin 地址无效")
	}
	req.SetBasicAuth("admin", s.Token)
	res, e := client.Do(req)
	if e != nil {
		return errors.New("管理端不可达，请检查中继和 admin")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("管理端拒绝，请检查 admin.token")
	}
	if cmd == "health" {
		fmt.Println("ok")
		return nil
	}
	var r report
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r) != nil {
		return errors.New("诊断响应格式错误")
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
