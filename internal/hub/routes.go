package hub

import (
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// handler is every address the hub answers at: the pages, the API of a
// browser session or an API key, the API of a device, sign-in, downloads and
// the addresses of services reached by link.
func (h *Hub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.document("/"))
	mux.HandleFunc("GET /guide", h.document("/guide"))
	mux.HandleFunc("GET /app", h.document("/app"))
	mux.HandleFunc("GET /link", h.document("/link"))
	mux.HandleFunc("GET /admin", h.adminDocument("/admin"))
	mux.HandleFunc("GET /setup.md", func(w http.ResponseWriter, r *http.Request) {
		cfg := h.Cfg.Load()
		secure(w, cfg)
		w.Header().Set("Content-Security-Policy", PlainPolicy)
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(strings.NewReplacer("{{HUB}}", cfg.Origin, "{{REPO}}", cfg.Repo).Replace(hubGuide)))
	})
	mux.HandleFunc("GET /install.sh", h.installer)
	mux.HandleFunc("GET /dl/{name}", h.download)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		secure(w, h.Cfg.Load())
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		secure(w, h.Cfg.Load())
		w.Write([]byte("User-agent: *\nDisallow: /app\nDisallow: /link\nDisallow: /api/\nDisallow: /auth/\nDisallow: /t/\n"))
	})
	mux.HandleFunc("GET /auth/github", h.login)
	mux.HandleFunc("GET /auth/github/callback", h.callback)
	mux.HandleFunc("POST /auth/logout", h.wrap(needSession, (*hubCall).logout))
	mux.HandleFunc("GET /api/v1/public/summary", h.wrap(needNone, (*hubCall).summary))
	mux.HandleFunc("GET /api/v1/me", h.wrap(needRead, (*hubCall).me))
	mux.HandleFunc("GET /api/v1/keys", h.wrap(needSession, (*hubCall).listKeys))
	mux.HandleFunc("POST /api/v1/keys", h.wrap(needSession, (*hubCall).createKey))
	mux.HandleFunc("DELETE /api/v1/keys/{id}", h.wrap(needSession, (*hubCall).deleteKey))
	mux.HandleFunc("GET /api/v1/devices", h.wrap(needRead, (*hubCall).listDevices))
	mux.HandleFunc("GET /api/v1/devices/{id}", h.wrap(needRead, (*hubCall).getDevice))
	mux.HandleFunc("PATCH /api/v1/devices/{id}", h.wrap(needManage, (*hubCall).editDevice))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", h.wrap(needManage, (*hubCall).deleteDevice))
	mux.HandleFunc("DELETE /api/v1/devices/{id}/key", h.wrap(needManage, (*hubCall).revokeDevice))
	mux.HandleFunc("GET /api/v1/devices/{id}/events", h.wrap(needRead, (*hubCall).listEvents))
	mux.HandleFunc("GET /api/v1/services", h.wrap(needRead, (*hubCall).listServices))
	mux.HandleFunc("GET /api/v1/services/{id}", h.wrap(needRead, (*hubCall).getService))
	mux.HandleFunc("PATCH /api/v1/services/{id}", h.wrap(needManage, (*hubCall).editService))
	mux.HandleFunc("DELETE /api/v1/services/{id}", h.wrap(needManage, (*hubCall).deleteService))
	mux.HandleFunc("POST /api/v1/services/{id}/probe", h.wrap(needRead, (*hubCall).probe))
	mux.HandleFunc("POST /api/v1/services/{id}/address", h.wrap(needManage, (*hubCall).readdress))
	mux.HandleFunc("GET /api/v1/events", h.wrap(needRead, (*hubCall).accountEvents))
	mux.HandleFunc("GET /api/v1/traffic", h.wrap(needRead, (*hubCall).traffic))
	mux.HandleFunc("GET /api/v1/relays", h.wrap(needRead, (*hubCall).relays))
	mux.HandleFunc("/t/{link}", h.enter)
	mux.HandleFunc("/t/{link}/{rest...}", h.enter)
	mux.HandleFunc("GET /auth/pass", h.pass)
	mux.HandleFunc("POST /api/v1/enroll", h.wrap(needKey, (*hubCall).enroll))
	mux.HandleFunc("POST /api/v1/cli/start", h.wrap(needNone, (*hubCall).cliStart))
	mux.HandleFunc("POST /api/v1/cli/poll", h.wrap(needNone, (*hubCall).cliPoll))
	mux.HandleFunc("GET /api/v1/cli/request", h.wrap(needSession, (*hubCall).cliRequest))
	mux.HandleFunc("POST /api/v1/cli/approve", h.wrap(needSession, (*hubCall).cliApprove))
	// What an enrolled device asks for itself, signed with its own key.
	for path, f := range map[string]func(*deviceCall){
		"status": (*deviceCall).status, "renew": (*deviceCall).renew, "leave": (*deviceCall).leave, "logout": (*deviceCall).signOut,
		"rename": (*deviceCall).rename, "devices": (*deviceCall).devices, "relays": (*deviceCall).relays,
		"resolve": (*deviceCall).resolve, "probe": (*deviceCall).probe,
		"service/add": (*deviceCall).serviceAdd, "service/edit": (*deviceCall).serviceEdit,
		"service/remove": (*deviceCall).serviceRemove, "service/address": (*deviceCall).serviceAddress,
	} {
		mux.HandleFunc("POST /api/v1/device/"+path, h.signed(f))
	}
	// The same three as the whale of 0.3 asks for them.
	mux.HandleFunc("POST /api/v1/machine/status", h.signed((*deviceCall).legacyStatus))
	mux.HandleFunc("POST /api/v1/machine/renew", h.signed((*deviceCall).renew))
	mux.HandleFunc("POST /api/v1/machine/leave", h.signed((*deviceCall).leave))
	mux.HandleFunc("GET /api/v1/admin/users", h.wrap(needSession, (*hubCall).listUsers))
	mux.HandleFunc("GET /api/v1/admin/users/{id}", h.wrap(needSession, (*hubCall).getUser))
	mux.HandleFunc("GET /api/v1/admin/users/{id}/timeline", h.wrap(needSession, (*hubCall).timeline))
	mux.HandleFunc("GET /api/v1/admin/users/{id}/export", h.wrap(needSession, (*hubCall).export))
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", h.wrap(needSession, (*hubCall).editUser))
	mux.HandleFunc("GET /api/v1/admin/devices", h.wrap(needSession, (*hubCall).listAllDevices))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}", h.wrap(needSession, (*hubCall).showAnyDevice))
	mux.HandleFunc("GET /api/v1/admin/devices/{id}/events", h.wrap(needSession, (*hubCall).listAnyEvents))
	mux.HandleFunc("GET /api/v1/admin/audit", h.wrap(needSession, (*hubCall).listAudit))
	mux.HandleFunc("GET /api/v1/admin/traffic", h.wrap(needSession, (*hubCall).allTraffic))
	mux.HandleFunc("POST /api/v1/admin/lookup", h.wrap(needSession, (*hubCall).lookup))
	mux.HandleFunc("GET /api/v1/admin/overview", h.wrap(needSession, (*hubCall).overview))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/packs", h.wrap(needSession, (*hubCall).grantPack))
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}/packs/{pack}", h.wrap(needSession, (*hubCall).takePack))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/devices", h.wrap(needSession, (*hubCall).grantDevicePack))
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}/devices/{pack}", h.wrap(needSession, (*hubCall).takeDevicePack))
	mux.HandleFunc("GET /api/v1/admin/orders", h.wrap(needSession, (*hubCall).listOrders))
	// What an account holds beyond the limits of everybody, and buying more.
	mux.HandleFunc("GET /api/v1/billing", h.wrap(needSession, (*hubCall).billing))
	mux.HandleFunc("POST /api/v1/billing/orders", h.wrap(needSession, (*hubCall).buy))
	mux.HandleFunc("GET /api/v1/billing/orders/{id}", h.wrap(needSession, (*hubCall).orderState))
	mux.HandleFunc("POST /api/v1/billing/orders/{id}/pay", h.wrap(needSession, (*hubCall).payOrder))
	mux.HandleFunc("POST /api/v1/billing/orders/{id}/cancel", h.wrap(needSession, (*hubCall).cancelOrder))
	// The payment gateway reports here, and sends the person back here. Its
	// signature is what is believed, not who is asking.
	mux.HandleFunc("GET /api/v1/billing/epay/notify", h.wrap(needNone, (*hubCall).epayNotify))
	mux.HandleFunc("POST /api/v1/billing/epay/notify", h.wrap(needNone, (*hubCall).epayNotify))
	mux.HandleFunc("GET /billing/return", h.wrap(needNone, (*hubCall).epayReturn))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A name under the tunnel domain is a service's, and none of what
		// follows is served there.
		if label, ok := h.Cfg.Load().hosted(r.Host); ok {
			h.host(w, r, label)
			return
		}
		// A page opened at an address the hub had before is at its new one.
		if cfg := h.Cfg.Load(); cfg.moved(r) {
			secure(w, cfg)
			http.Redirect(w, r, cfg.Origin+r.URL.RequestURI(), http.StatusPermanentRedirect) //nolint:gosec // G710: to this hub's own address, as hub.yaml gives it, and the path that was asked for
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			// Not an address of the hub's own: a file of the pages, or nothing.
			if h.asset(w, r) || h.lost(w, r) {
				return
			}
			cfg := h.Cfg.Load()
			secure(w, cfg)
			c := &hubCall{h: h, w: w, r: r, cfg: cfg}
			c.fail(refusal(404, "not_found", "没有这个地址。"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Listen starts the hub's web server on its loopback address.
func (h *Hub) Listen(container bool) error {
	address := h.Cfg.Load().Listen
	if container {
		_, port, _ := net.SplitHostPort(address)
		address = net.JoinHostPort("0.0.0.0", port)
	}
	l, e := net.Listen("tcp", address)
	if e != nil {
		return errors.New("hub.yaml listen 监听失败，请检查端口")
	}
	h.web = &http.Server{Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 45 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		if e := h.web.Serve(l); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print("门户：网页服务停止应答：", e)
		}
	}()
	return nil
}
