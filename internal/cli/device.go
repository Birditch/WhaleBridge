package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/hubapi"
	"whalebridge/internal/platform"
	"whalebridge/internal/term"
)

func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	default:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	}
}

func deviceLine(p term.Paint, d agent.DeviceSeen) string {
	var state string
	switch {
	case d.Vacant:
		state = p.Warn("已退出登录") + "，等待重新登录"
	case d.Online:
		state = p.OK("在线")
	case d.Seen == nil || d.Seen.IsZero():
		// Signed in, and its service has not reached the relay once.
		state = p.Warn("离线") + "，还没有上线过"
	default:
		state = p.Warn("离线") + "，最后在线 " + ago(*d.Seen)
	}
	line := p.Bold(d.Name)
	if d.Self {
		line += "（这一台）"
	}
	line += "  " + state
	about := ""
	if d.Version != "" {
		about = "  whale " + platform.Plain(d.Version)
	}
	if d.Platform != "" {
		about += " " + platform.Plain(d.Platform)
	}
	return line + p.Dim(about)
}

func cmdDeviceList(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("device list", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale device list -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	list, e := devicesOf(ctx, m)
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(map[string]any{"devices": list})
	}
	p := term.For(os.Stdout)
	for _, d := range list {
		fmt.Printf("%s  %d 个服务\n", deviceLine(p, d), len(d.Services))
	}
	return nil
}

// deviceBy finds a device of the account by its name or id; none written
// means this one.
func deviceBy(list []agent.DeviceSeen, ref string) (*agent.DeviceSeen, error) {
	for i := range list {
		if d := &list[i]; ref == "" && d.Self || ref != "" && (d.ID == ref || d.Name == ref) {
			return d, nil
		}
	}
	return nil, &agent.APIError{Status: 404, Code: "not_found", Message: "账号里没有叫“" + platform.Plain(ref) + "”的设备。whale device list 列出全部"}
}

func cmdDeviceInfo(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("device info", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) > 1 {
		return exit.Misuse("多余参数，请查看 whale device info -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	list, e := devicesOf(ctx, m)
	if e != nil {
		return e
	}
	d, e := deviceBy(list, strings.Join(rest, ""))
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(d)
	}
	p := term.For(os.Stdout)
	line := func(k, v string) { fmt.Printf("  %s  %s\n", p.Dim(k), v) }
	fmt.Println(deviceLine(p, *d))
	line("ID  ", d.ID)
	if d.Created != nil {
		line("登记", d.Created.Local().Format("2006-01-02"))
	}
	if d.Expires != nil && !d.Vacant {
		line("证书", d.Expires.UTC().Format("2006-01-02")+" 到期，到期前自动续期")
	}
	if d.RTT != nil {
		line("延迟", fmt.Sprintf("到中继往返 %.0f ms", *d.RTT))
	}
	for _, s := range d.Services {
		line("服务", p.Bold(s.Name)+"（"+s.Proto+"，"+modeWord(s.Mode)+"）"+stateSeen(p, s.State))
	}
	if len(d.Services) == 0 {
		line("服务", "没有")
	}
	return nil
}

func cmdDeviceRename(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("device rename", flag.ContinueOnError)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明新的名字，例如 whale device rename office-mac")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	var seen agent.DeviceSeen
	if e = m.Call(ctx, "/api/v1/device/rename", map[string]string{"name": rest[0]}, &seen); e != nil {
		return e
	}
	if e = agent.Amend(m.Dir, func(s *agent.LocalState) (bool, error) {
		changed := s.Device.Name != seen.Name
		s.Device.Name = seen.Name
		return changed, nil
	}); e != nil {
		return e
	}
	say(term.OK, "这台设备现在叫 %s。", platform.Plain(seen.Name))
	return nil
}

func cmdDeviceRevoke(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("device revoke", flag.ContinueOnError)
	yes := f.Bool("yes", false, "不询问")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) > 1 {
		return exit.Misuse("多余参数，请查看 whale device revoke -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	list, e := devicesOf(ctx, m)
	if e != nil {
		return e
	}
	d, e := deviceBy(list, strings.Join(rest, ""))
	if e != nil {
		return e
	}
	if !*yes {
		if !agent.Interactive() {
			return exit.Misuse("吊销会让设备 %s 立刻断开，直到它重新登录。确认要继续，请加 --yes", d.Name)
		}
		if !confirm("吊销设备 " + d.Name + " 的密钥？它立刻断开，重新登录后才能再用。") {
			return errors.New("已取消，什么都没有改动")
		}
	}
	if d.Self {
		done, e := agent.Logout(ctx, false)
		for _, line := range done {
			say(term.Plain, "%s", line)
		}
		return e
	}
	// Another device. A device's key says who that device is, not what the
	// owner of the account wants: this takes the account's own credential.
	key := strings.TrimSpace(os.Getenv("WHALE_KEY"))
	if !hubapi.ValidKey.MatchString(key) {
		return &agent.APIError{Status: 403, Code: "forbidden", Message: "吊销另一台设备需要账号的凭据。请把带 manage 权限的 API 密钥放进环境变量 WHALE_KEY 再运行，或到 " + m.State.Hub + "/app 操作"}
	}
	if e = m.Hub.Do(ctx, "DELETE", "/api/v1/devices/"+d.ID+"/key", map[string]string{"Authorization": "Bearer " + key}, nil, nil); e != nil {
		return e
	}
	say(term.OK, "已吊销设备 %s 的密钥。它和它的服务留在账号里，在那台电脑上运行 whale login 即可重新接上。", platform.Plain(d.Name))
	return nil
}
