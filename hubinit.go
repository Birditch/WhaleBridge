package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// initializeHub writes what a relay with a hub needs: an offline authority
// that vouches for the relay only, the relay's own files, and a hub.yaml to
// fill in. Devices and what they offer are then registered through the hub.
func initializeHub(o options) error {
	u, e := url.Parse(o.hub)
	if e != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return errors.New("hub 请填写门户的访问地址，例如 https://bridge.example.com")
	}
	if !addr(o.server, false) || !addr(o.web, true) {
		return errors.New("server 请使用 host:port，web 请使用 127.0.0.1:端口")
	}
	if e := fresh(o.dir); e != nil {
		return e
	}
	offline := filepath.Join(o.dir, "offline")
	if e := fresh(offline); e != nil {
		return e
	}
	ca, e := createCert(offline, "WhaleBridge CA", nil, nil)
	if e != nil {
		return e
	}
	c := defaults()
	c.Role, c.BurstPool, c.Listen, c.Admin, c.hub = "relay", 16, o.listen, o.admin, true
	// Room for about a thousand computers: each keeps its idle pool and, in
	// use, as many connections again. See (*hub).room.
	c.Limit, c.Queue = 16384, 2048
	c.Routes = []Route{}
	if e = c.validate(); e != nil {
		return e
	}
	o.role, o.id, o.dir = "relay", "relay", filepath.Join(o.dir, "relay")
	if _, e = issue(o, ca); e != nil {
		return e
	}
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		return e
	}
	if e = save(o.dir, "admin.token", []byte(hex.EncodeToString(b)+"\n")); e != nil {
		return e
	}
	if e = saveConfig(o.dir, c); e != nil {
		return e
	}
	h := HubConfig{URL: u.Scheme + "://" + u.Host, Listen: o.web, Relay: o.server, Proxies: []string{"127.0.0.1"}, ProxyHeader: "X-Real-IP",
		Limits: HubLimits{Devices: 5, Services: 8, Keys: 10, Streams: 32}}
	text, e := yaml.Marshal(h)
	if e != nil {
		return e
	}
	head := "# 鲸桥门户配置。此文件存在即启用门户。\n# 填好 github.client_id，并把 Client secret 单独写进同目录的 github.secret（权限 600）。\n# admins 填你的 GitHub 用户名；allow 留空表示任何 GitHub 账号都可以登录使用。\n"
	return save(o.dir, "hub.yaml", append([]byte(head), text...))
}
