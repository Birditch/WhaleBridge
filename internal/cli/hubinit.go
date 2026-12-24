package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"whalebridge/internal/tunnel"
)

// initializeHub writes what a relay with a hub needs: an offline authority
// that vouches for the relay only, the relay's own files, and a hub.yaml to
// fill in. Devices and what they offer are then registered through the hub.
func initializeHub(o tunnel.Options) error {
	u, e := url.Parse(o.Hub)
	if e != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return errors.New("hub 请填写门户的访问地址，例如 https://bridge.example.com")
	}
	if !tunnel.Addr(o.Server, false) || !tunnel.Addr(o.Web, true) {
		return errors.New("server 请使用 host:port，web 请使用 127.0.0.1:端口")
	}
	if e := tunnel.Fresh(o.Dir); e != nil {
		return e
	}
	offline := filepath.Join(o.Dir, "offline")
	if e := tunnel.Fresh(offline); e != nil {
		return e
	}
	ca, e := tunnel.CreateCert(offline, "WhaleBridge CA", nil, nil)
	if e != nil {
		return e
	}
	c := tunnel.Defaults()
	c.Role, c.BurstPool, c.Listen, c.Admin, c.Hub = "relay", 16, o.Listen, o.Admin, true
	// Room for about a thousand computers: each keeps its idle pool and, in
	// use, as many connections again. See (*hub).room.
	c.Limit, c.Queue = 16384, 2048
	c.Routes = []tunnel.Route{}
	if e = c.Validate(); e != nil {
		return e
	}
	o.Role, o.ID, o.Dir = "relay", "relay", filepath.Join(o.Dir, "relay")
	if _, e = tunnel.Issue(o, ca); e != nil {
		return e
	}
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		return e
	}
	if e = tunnel.Save(o.Dir, "admin.token", []byte(hex.EncodeToString(b)+"\n")); e != nil {
		return e
	}
	if e = tunnel.SaveConfig(o.Dir, c); e != nil {
		return e
	}
	h := HubConfig{URL: u.Scheme + "://" + u.Host, Listen: o.Web, Relay: o.Server, Proxies: []string{"127.0.0.1"}, ProxyHeader: "X-Real-IP",
		Limits: HubLimits{Devices: 5, Services: 8, Keys: 10, Streams: 32}}
	text, e := yaml.Marshal(h)
	if e != nil {
		return e
	}
	head := "# 鲸桥门户配置。此文件存在即启用门户。\n# 填好 github.client_id，并把 Client secret 单独写进同目录的 github.secret（权限 600）。\n# admins 填你的 GitHub 用户名；allow 留空表示任何 GitHub 账号都可以登录使用。\n"
	return tunnel.Save(o.Dir, "hub.yaml", append([]byte(head), text...))
}
