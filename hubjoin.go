package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// join enrols this machine with a hub: it generates a key here, has the hub
// sign it for one bridge, and writes a ready configuration directory. The
// private key never leaves the machine, and the target address never leaves
// the device's own file.

type joinOptions struct {
	hub, bridge, role, target, local, dir, label string
	replace                                      bool
}

// joined is the note join leaves in the directory it wrote, so that running
// it again is harmless.
type joined struct {
	Hub      string    `json:"hub"`
	Bridge   string    `json:"bridge"`
	Name     string    `json:"name"`
	Identity string    `json:"identity"`
	Role     string    `json:"role"`
	At       time.Time `json:"at"`
}

func homeFor(role string) (string, error) {
	if runtime.GOOS == "windows" {
		base, e := os.UserConfigDir()
		if e != nil {
			return "", errors.New("找不到用户配置目录，请用 -dir 指定")
		}
		return filepath.Join(base, "WhaleBridge", role), nil
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", errors.New("找不到用户主目录，请用 -dir 指定")
	}
	return filepath.Join(home, ".config", "whalebridge", role), nil
}

func join(o joinOptions) error {
	u, e := url.Parse(strings.TrimRight(o.hub, "/"))
	if e != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
		return errors.New("hub 请填写门户地址，例如 https://bridge.example.com")
	}
	if local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"; u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return errors.New("hub 必须是 https 地址")
	}
	name, ok := cleanName(o.bridge, 48)
	if !ok {
		return errors.New("bridge 请填写隧道名称（1–48 个字符）")
	}
	c := defaults()
	c.Role = o.role
	route := Route{}
	switch o.role {
	case "device":
		if !addr(o.target, false) {
			return errors.New("target 请填写这台电脑上要接出去的固定服务，例如 127.0.0.1:6768")
		}
		c.BurstPool = 16
		route.Target = o.target
	case "access":
		if !addr(o.local, true) {
			return errors.New("local 请填写本机监听地址，例如 127.0.0.1:17681")
		}
		route.Local = o.local
	default:
		return errors.New("role 请填 device（被访问的电脑）或 access（发起访问的电脑）")
	}
	if o.label == "" {
		o.label, _ = os.Hostname()
		o.label = strings.TrimSuffix(o.label, ".local")
	}
	if clean, ok := cleanName(o.label, 48); ok {
		o.label = clean
	} else {
		o.label = ""
	}
	if o.dir == "" {
		if o.dir, e = homeFor(o.role); e != nil {
			return e
		}
	}
	if note, e := os.ReadFile(filepath.Join(o.dir, "join.json")); e == nil {
		var was joined
		if json.Unmarshal(note, &was) == nil && was.Hub == u.String() && was.Role == o.role && (was.Name == name || was.Bridge == name) {
			if s, e := load(filepath.Join(o.dir, "bridge.yaml")); e == nil {
				if !o.replace {
					fmt.Printf("这台电脑已经登记过隧道“%s”（%s），证书到期 %s，无需重复登记。\n配置目录：%s\n", was.Name, was.Role, s.leaf.NotAfter.Format("2006-01-02"), o.dir)
					return nil
				}
			}
		}
	}
	if _, e := os.Lstat(o.dir); e == nil {
		return fmt.Errorf("目录 %s 已经存在，不会覆盖。请用 -dir 换一个目录，或确认不再需要后自行移走它", o.dir)
	}
	key := strings.TrimSpace(os.Getenv("WHALE_KEY"))
	if !validKey.MatchString(key) {
		return errors.New("请先把 API 密钥放进环境变量 WHALE_KEY（形如 wbk_…），不要写在命令行里")
	}
	_, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return e
	}
	csr, e := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "whalebridge"}}, priv)
	if e != nil {
		return e
	}
	body, _ := json.Marshal(map[string]any{"bridge": name, "role": o.role, "csr": string(encode("CERTIFICATE REQUEST", csr)), "label": o.label, "create": true, "replace": o.replace})
	req, e := http.NewRequest("POST", u.String()+"/api/v1/enroll", bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "whale/"+version)
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	res, e := client.Do(req)
	if e != nil {
		return errors.New("连不上门户，请检查网络和 hub 地址")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if e != nil {
		return errors.New("门户的回答没有读完，请重试")
	}
	if res.StatusCode != 201 {
		var fail struct {
			Error struct{ Message string } `json:"error"`
		}
		if json.Unmarshal(raw, &fail) == nil && fail.Error.Message != "" {
			return errors.New("门户拒绝了登记：" + plain(fail.Error.Message))
		}
		return fmt.Errorf("门户返回 HTTP %d，请确认 hub 地址指向鲸桥门户", res.StatusCode)
	}
	var out struct {
		Bridge                  struct{ ID, Name string }
		Identity, Route, Server string
		Certificate, CA, Issuer string
		Expires                 time.Time
		Pool                    int
	}
	if json.Unmarshal(raw, &out) != nil || !validID.MatchString(out.Route) || !validID.MatchString(out.Identity) || !addr(out.Server, false) {
		return errors.New("门户的回答格式不对，请确认两边版本一致")
	}
	c.Server = out.Server
	if out.Pool > 0 && out.Pool < c.Pool {
		c.Pool = out.Pool
	}
	route.Name = out.Route
	c.Routes = []Route{route}
	if e = c.validate(); e != nil {
		return e
	}
	pk, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		return e
	}
	// Everything is written beside the final place and moved in one step, so
	// a failure never leaves half a configuration behind.
	if e = os.MkdirAll(filepath.Dir(o.dir), 0700); e != nil {
		return errors.New("不能创建配置目录的上级目录，请检查权限")
	}
	suffix := make([]byte, 4)
	rand.Read(suffix)
	tmp := o.dir + ".tmp-" + hex.EncodeToString(suffix)
	if e = os.Mkdir(tmp, 0700); e != nil {
		return errors.New("不能创建配置目录，请检查权限")
	}
	done := false
	defer func() {
		if !done {
			os.RemoveAll(tmp)
		}
	}()
	note, _ := json.MarshalIndent(joined{Hub: u.String(), Bridge: out.Bridge.ID, Name: out.Bridge.Name, Identity: out.Identity, Role: o.role, At: time.Now().UTC().Truncate(time.Second)}, "", "  ")
	for _, f := range []struct {
		name string
		data []byte
	}{{"identity.key", encode("PRIVATE KEY", pk)}, {"identity.crt", []byte(out.Certificate)}, {"ca.crt", []byte(out.CA)}, {"issuer.crt", []byte(out.Issuer)}, {"join.json", append(note, '\n')}} {
		if e = save(tmp, f.name, f.data); e != nil {
			return e
		}
	}
	if e = saveConfig(tmp, c); e != nil {
		return e
	}
	s, e := load(filepath.Join(tmp, "bridge.yaml"))
	if e != nil {
		return fmt.Errorf("门户签发的材料没有通过本机校验：%w", e)
	}
	if e = os.Rename(tmp, o.dir); e != nil {
		return fmt.Errorf("目录 %s 无法就位，请检查它是否已被占用", o.dir)
	}
	done = true
	config := filepath.Join(o.dir, "bridge.yaml")
	fmt.Printf("已登记：隧道“%s”，角色 %s，身份 %s，证书到期 %s\n配置目录：%s\n", out.Bridge.Name, o.role, out.Identity, s.leaf.NotAfter.Format("2006-01-02"), o.dir)
	if o.role == "device" {
		fmt.Printf("这台电脑会把 %s 接到隧道上；目标地址只保存在本机。\n", o.target)
	} else {
		fmt.Printf("启动后，本机的 %s 就是对面那台电脑上的服务。\n", o.local)
	}
	fmt.Printf("下一步，启动它：\n  whale run -config %s\n", quoted(config))
	return nil
}

// plain makes text from the network safe to print: no control characters,
// and no more than a few lines' worth.
func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// quoted wraps a path for a POSIX shell when it needs it.
func quoted(s string) string {
	if !strings.ContainsAny(s, " \t'\"$`\\!*?&|;<>()[]{}~#") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// initializeHub writes what a relay with a hub needs: an offline authority
// that vouches for the relay only, the relay's own files, and a hub.yaml to
// fill in. Bridges and their machines are then registered through the hub.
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
	c.Limit = 1024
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
		Limits: HubLimits{Bridges: 5, Access: 8, Keys: 10, Streams: 32}}
	text, e := yaml.Marshal(h)
	if e != nil {
		return e
	}
	head := "# 鲸桥门户配置。此文件存在即启用门户。\n# 填好 github.client_id，并把 Client secret 单独写进同目录的 github.secret（权限 600）。\n# admins 填你的 GitHub 用户名；allow 留空表示任何 GitHub 账号都可以登录使用。\n"
	return save(o.dir, "hub.yaml", append([]byte(head), text...))
}
