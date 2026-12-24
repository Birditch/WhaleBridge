package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/exit"

	"whalebridge/internal/hubapi"

	"whalebridge/internal/tunnel"

	"whalebridge/internal/templates"

	"whalebridge/internal/platform"

	"whalebridge/internal/agent"
)

// The commands about services and devices. Each change is made at the hub
// first and written on this computer after: the hub decides what exists and
// who may reach it, this computer alone knows where a service leads.

// --- adding -------------------------------------------------------------------------------------

type addOptions struct {
	template, target, name, mode string
	lan                          bool
	pool                         int
	yes                          bool // --yes was given: a public service is meant
}

// addition is a service that has just been added.
type addition struct {
	seen   agent.ServiceSeen
	target string
	lan    bool
	tmpl   templates.Template
	device string
	note   string // what was done differently from what was asked, and why
}

const publicWarning = "公开访问：任何知道地址的人都能打开这个服务，不需要登录，鲸桥只负责转发。\n这个服务自己必须有可靠的登录或鉴权；管理界面、终端、数据库一类的服务不要公开。"

// consent has the person agree to a service being open to everybody.
func consent(yes bool) error {
	if yes {
		return nil
	}
	if !agent.Interactive() {
		return exit.Misuse("%s\n确认要公开，请加 --yes", publicWarning)
	}
	fmt.Println(publicWarning)
	if !confirm("确认公开吗？") {
		return errors.New("已取消，什么都没有改动")
	}
	return nil
}

// addService offers one more service of this computer. The hub is asked
// first; what it made is taken back when it cannot be written down here.
func addService(ctx context.Context, m *agent.Machine, o addOptions) (*addition, error) {
	if why, ok := templates.Planned[o.template]; ok {
		return nil, exit.Misuse("%s", why)
	}
	if !templates.Known(o.template) {
		return nil, exit.Misuse("没有 %s 这个模板。可用的模板见 whale service templates", platform.Plain(o.template))
	}
	t := templates.Of(o.template)
	target, e := templates.TargetFrom(o.target, t)
	if e != nil {
		return nil, e
	}
	v := agent.LocalService{Target: target, Template: t.Name, Pool: o.pool, LAN: o.lan, Proto: t.Proto}
	if e = tunnel.Permitted(target, v.Scope()); e != nil {
		return nil, exit.Misuse("%s", e.Error())
	}
	if o.pool < 0 || o.pool > 64 {
		return nil, exit.Misuse("pool 请填 1 到 64，或不填")
	}
	name, mode := o.name, o.mode
	if name == "" {
		name = t.Name
	}
	if mode == "" {
		mode = t.Mode
	}
	if mode == "public" {
		if e = consent(o.yes); e != nil {
			return nil, e
		}
	}
	out := &addition{target: target, lan: o.lan, tmpl: t, device: m.State.Device.Name}
	ask := map[string]string{"name": name, "proto": t.Proto, "mode": mode}
	e = m.Call(ctx, "/api/v1/device/service/add", ask, &out.seen)
	if fail := (*agent.APIError)(nil); errors.As(e, &fail) && fail.Code == "unsupported" && o.mode == "" && mode != "private" {
		// The template would have given it an address, and this relay has
		// none to give. The service is still worth having, privately.
		out.note = "这台中继没有给网页服务配置域名，所以先按私有方式接出：同账号的设备用 whale connect 访问。"
		ask["mode"] = "private"
		e = m.Call(ctx, "/api/v1/device/service/add", ask, &out.seen)
	}
	if e != nil {
		return nil, e
	}
	v.ID, v.Name = out.seen.ID, out.seen.Name
	e = agent.Amend(m.Dir, func(s *agent.LocalState) (bool, error) {
		if s.Device.ID != m.State.Device.ID {
			return false, errors.New("这台电脑的登录在这条命令运行期间换过了，请重试")
		}
		s.Services = append(slices.DeleteFunc(s.Services, func(l agent.LocalService) bool { return l.ID == v.ID }), v)
		return true, nil
	})
	if e != nil {
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if m.Call(undo, "/api/v1/device/service/remove", map[string]string{"service": v.ID}, nil) != nil {
			return nil, fmt.Errorf("%w\n服务已经在门户上登记，却没能记在这台电脑上。请运行 whale service remove %s 后重试", e, name)
		}
		return nil, e
	}
	return out, nil
}

// reaching says how a service is reached, for whoever has just made or
// changed it.
func reaching(w io.Writer, s agent.ServiceSeen, t templates.Template, device string) {
	if s.Address != "" {
		_, _ = fmt.Fprintf(w, "  地址  %s\n", platform.Plain(s.Address))
	}
	switch s.Mode {
	case "private":
		if t.Next != "" && t.Mode == "private" {
			_, _ = fmt.Fprintln(w, t.Hint(s.Name, device))
			return
		}
		_, _ = fmt.Fprintf(w, "在另一台登录了同一账号的设备上：\n  whale connect %s/%s --listen 127.0.0.1:<端口>\n", device, s.Name)
	case "login":
		_, _ = fmt.Fprintln(w, "用登录了你账号的浏览器打开这个地址。没有登录的访问者会被带去登录，不是你的账号进不来。")
	case "link":
		_, _ = fmt.Fprintln(w, "地址等同于密码：拿到它的人就能连上这个服务，请只交给你自己的设备。泄露了就换一个：whale service address "+s.Name+" --renew")
		if t.Next != "" && t.Mode == "link" {
			_, _ = fmt.Fprintln(w, t.Hint(s.Name, device))
		}
	case "public":
		_, _ = fmt.Fprintln(w, "任何人都能打开这个地址。随时可以收回：whale service update "+s.Name+" --mode private")
	}
}

func (a *addition) print(w io.Writer) {
	to := a.target
	if a.lan {
		to += "（局域网目标）"
	}
	_, _ = fmt.Fprintf(w, "已接出服务 %s（%s，%s）→ %s\n", a.seen.Name, a.seen.Proto, agent.ModeText(a.seen.Mode), to)
	if a.note != "" {
		_, _ = fmt.Fprintln(w, a.note)
	}
	reaching(w, a.seen, a.tmpl, a.device)
}

func cmdServiceAdd(ctx context.Context, args []string) error {
	var o addOptions
	f := flag.NewFlagSet("service add", flag.ContinueOnError)
	f.StringVar(&o.name, "name", "", "服务的名字，默认用模板名；小写字母、数字和连字符")
	f.StringVar(&o.mode, "mode", "", "访问方式：private、login、link 或 public，默认由模板决定")
	f.BoolVar(&o.lan, "allow-lan", false, "允许目标是局域网里另一台设备，而不是这台电脑自己")
	f.IntVar(&o.pool, "pool", 0, "在中继上预先保持的连接数，默认由模板决定")
	f.BoolVar(&o.yes, "yes", false, "确认公开访问（--mode public）")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) < 1 || len(rest) > 2 {
		return exit.Misuse("请写明模板，例如 whale service add ssh。模板见 whale service templates")
	}
	if o.template = rest[0]; len(rest) == 2 {
		o.target = rest[1]
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	added, e := addService(ctx, m, o)
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(map[string]any{"id": added.seen.ID, "name": added.seen.Name, "proto": added.seen.Proto, "mode": added.seen.Mode,
			"address": added.seen.Address, "target": added.target, "allowLan": added.lan, "template": added.tmpl.Name, "note": added.note})
	}
	added.print(os.Stdout)
	if _, running, _ := agentState(); !running && !agent.Working(m.Dir) {
		fmt.Println("\n注意：后台服务没有在运行，这个服务现在还接不上。运行 whale start")
	}
	return nil
}

// agentState asks the service manager about the background service.
func agentState() (installed, running bool, pid int) {
	if b, e := platform.NewBackground(); e == nil {
		return b.State()
	}
	return false, false, 0
}

// --- looking -----------------------------------------------------------------------------------

// devicesOf asks the hub for every device of the account.
func devicesOf(ctx context.Context, m *agent.Machine) ([]agent.DeviceSeen, error) {
	var out struct {
		Devices []agent.DeviceSeen `json:"devices"`
	}
	if e := m.Call(ctx, "/api/v1/device/devices", nil, &out); e != nil {
		return nil, e
	}
	return out.Devices, nil
}

// lookup finds a service of the account by what a person wrote: its id, its
// name, or device/name. A name alone means the one this device offers when it
// offers one of that name.
func lookup(list []agent.DeviceSeen, ref string) (*agent.ServiceSeen, *agent.DeviceSeen, error) {
	ref = strings.TrimSpace(ref)
	var found []struct {
		s *agent.ServiceSeen
		d *agent.DeviceSeen
	}
	dev, name, split := strings.Cut(ref, "/")
	for i := range list {
		d := &list[i]
		for j := range d.Services {
			s := &d.Services[j]
			switch {
			case s.ID == ref:
				return s, d, nil
			case split && (d.Name == dev || d.ID == dev) && s.Name == name:
				return s, d, nil
			case !split && s.Name == ref && d.Self:
				return s, d, nil
			case !split && s.Name == ref:
				found = append(found, struct {
					s *agent.ServiceSeen
					d *agent.DeviceSeen
				}{s, d})
			}
		}
	}
	switch len(found) {
	case 0:
		return nil, nil, &agent.APIError{Status: 404, Code: "not_found", Message: "找不到服务“" + platform.Plain(ref) + "”。whale service list --all 列出账号里的全部服务"}
	case 1:
		return found[0].s, found[0].d, nil
	}
	var where []string
	for _, f := range found {
		where = append(where, f.d.Name+"/"+f.s.Name)
	}
	slices.Sort(where)
	return nil, nil, &agent.APIError{Status: 409, Code: "ambiguous", Message: "有不止一台设备提供叫 " + platform.Plain(ref) + " 的服务，请写明是哪一台：" + strings.Join(where, "、")}
}

func cmdServiceList(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("service list", flag.ContinueOnError)
	all := f.Bool("all", false, "列出账号里所有设备提供的服务")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale service list -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	if !*all {
		now := agent.Survey(ctx, m.Dir)
		if now.Problem != "" && len(now.Services) == 0 {
			return failure(now)
		}
		if *asJSON {
			return emit(map[string]any{"device": map[string]string{"id": now.ID, "name": now.Name}, "services": now.Services})
		}
		if now.Problem != "" {
			fmt.Fprintln(os.Stderr, "门户没有回答（"+now.Problem+"），下面只有本机记着的部分。")
		}
		if len(now.Services) == 0 {
			fmt.Println("这台设备还没有提供服务。添加一个：whale service add <模板> [端口]")
			return nil
		}
		for _, v := range now.Services {
			printOffered(os.Stdout, v)
		}
		return nil
	}
	list, e := devicesOf(ctx, m)
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(map[string]any{"devices": list})
	}
	for _, d := range list {
		fmt.Println(deviceLine(d))
		if len(d.Services) == 0 {
			fmt.Println("    （没有服务）")
		}
		for _, s := range d.Services {
			line := fmt.Sprintf("    %-14s %-5s %s，%s", s.Name, s.Proto, modeWord(s.Mode), stateWord(s.State))
			if s.Address != "" {
				line += "\n      " + platform.Plain(s.Address)
			}
			fmt.Println(line)
		}
	}
	return nil
}

// failure turns a status that could not be had into the error it was.
func failure(now *agent.Standing) error {
	switch now.Reason {
	case "unreachable":
		return &agent.OfflineError{Text: now.Problem}
	case "device_removed", "device_revoked":
		return &agent.APIError{Status: 410, Code: now.Reason, Message: now.Problem}
	case "account_disabled":
		return &agent.APIError{Status: 403, Code: now.Reason, Message: now.Problem}
	}
	return errors.New(now.Problem)
}

func modeWord(mode string) string {
	switch mode {
	case "private":
		return "私有"
	case "login":
		return "登录后访问"
	case "link":
		return "凭地址访问"
	case "public":
		return "公开"
	}
	return mode
}

func stateWord(state string) string {
	switch state {
	case "ready":
		return "可以访问"
	case "paused":
		return "已暂停"
	case "quota":
		return "流量额度已用完"
	case "not_served":
		return "设备没有接出它"
	case "device_offline", "new":
		return "设备不在线"
	case "target_down":
		return "目标没有在运行"
	case "no_slots":
		return "暂时没有空闲连接"
	case "":
		return "状态未知"
	}
	return state
}

func printOffered(w io.Writer, v agent.Offered) {
	_, _ = fmt.Fprintf(w, "%s（%s，%s）\n  状态  %s\n", v.Name, v.Proto, agent.ModeText(v.Mode), agent.StateText(v))
	if v.Target != "" {
		to := v.Target
		if v.AllowLAN {
			to += "（局域网目标）"
		}
		_, _ = fmt.Fprintf(w, "  目标  %s\n", to)
	}
	if v.Address != "" {
		_, _ = fmt.Fprintf(w, "  地址  %s\n", platform.Plain(v.Address))
	}
	if len(v.Allow) > 0 {
		_, _ = fmt.Fprintf(w, "  允许  %s\n", platform.Plain(strings.Join(v.Allow, "、")))
	}
	if v.Trouble != "" {
		_, _ = fmt.Fprintf(w, "  最近  %s\n", v.Trouble)
	}
	if v.Streams > 0 || v.Up+v.Down > 0 {
		_, _ = fmt.Fprintf(w, "  流量  收 %s，发 %s，共 %d 次连接\n", agent.Size(v.Up), agent.Size(v.Down), v.Streams)
	}
}

func cmdServiceInfo(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("service info", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明是哪个服务，例如 whale service info ssh")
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
	s, d, e := lookup(list, rest[0])
	if e != nil {
		return e
	}
	if d.Self {
		// This computer's own: what the hub says, and where it leads.
		now := agent.Survey(ctx, m.Dir)
		for _, v := range now.Services {
			if v.ID == s.ID {
				if *asJSON {
					return emit(v)
				}
				printOffered(os.Stdout, v)
				return nil
			}
		}
	}
	if *asJSON {
		return emit(s)
	}
	fmt.Printf("%s/%s（%s，%s）\n  状态  %s\n", d.Name, s.Name, s.Proto, agent.ModeText(s.Mode), stateWord(s.State))
	fmt.Println("  它由另一台设备提供：接到哪里、地址是什么，只有那台设备知道。")
	if s.Mode == "private" {
		fmt.Printf("  从这台电脑访问：whale connect %s/%s\n", d.Name, s.Name)
	}
	return nil
}

func cmdServiceTemplates(_ context.Context, args []string) error {
	f := flag.NewFlagSet("service templates", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale service templates -h")
	}
	if *asJSON {
		var out []map[string]any
		for _, t := range templates.All {
			out = append(out, map[string]any{"name": t.Name, "about": t.About, "proto": t.Proto, "mode": t.Mode, "port": t.Port, "pool": t.Pool})
		}
		return emit(map[string]any{"templates": out})
	}
	fmt.Println("模板只是一组默认值：协议、常用端口、默认的访问方式。用法：whale service add <模板> [端口|主机:端口]")
	fmt.Println()
	for _, t := range templates.All {
		port := "需要写明端口"
		if t.Port != 0 {
			port = fmt.Sprintf("默认 127.0.0.1:%d", t.Port)
		}
		fmt.Printf("  %-6s %s\n         %s，%s，%s\n", t.Name, t.About, t.Proto, modeWord(t.Mode), port)
	}
	fmt.Println("\n还没有实现：UDP。")
	return nil
}

// --- changing ----------------------------------------------------------------------------------

// mine finds a service this device offers, for a command that changes it.
func mine(ctx context.Context, m *agent.Machine, ref string) (*agent.ServiceSeen, error) {
	list, e := devicesOf(ctx, m)
	if e != nil {
		return nil, e
	}
	s, d, e := lookup(list, ref)
	if e != nil {
		return nil, e
	}
	if !d.Self {
		return nil, &agent.APIError{Status: 403, Code: "forbidden", Message: "服务 " + d.Name + "/" + s.Name + " 是另一台设备提供的，只有那台设备自己能改动它。暂停、改名和移除也可以在控制台里做"}
	}
	return s, nil
}

func cmdServiceUpdate(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("service update", flag.ContinueOnError)
	name := f.String("name", "", "新的名字")
	mode := f.String("mode", "", "访问方式：private、login、link 或 public")
	allow := f.String("allow", "", "只允许这些设备访问，逗号分隔的设备名；all 表示账号里的全部设备")
	target := f.String("target", "", "它在这台电脑上的端口，或 主机:端口")
	lan := f.Bool("allow-lan", false, "允许目标是局域网里另一台设备")
	pool := f.Int("pool", 0, "在中继上预先保持的连接数")
	yes := f.Bool("yes", false, "确认公开访问（--mode public）")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明是哪个服务，例如 whale service update web --mode login")
	}
	given := map[string]bool{}
	f.Visit(func(fl *flag.Flag) { given[fl.Name] = true })
	if !given["name"] && !given["mode"] && !given["allow"] && !given["target"] && !given["allow-lan"] && !given["pool"] {
		return exit.Misuse("请给出要改什么：--name、--mode、--allow、--target、--allow-lan 或 --pool")
	}
	if given["pool"] && (*pool < 1 || *pool > 64) {
		return exit.Misuse("pool 请填 1 到 64")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	s, e := mine(ctx, m, rest[0])
	if e != nil {
		return e
	}
	// What is kept on this computer is checked before the hub is asked for
	// anything, so that a command which cannot be carried out changes nothing.
	local := m.State.Find(s.ID)
	next := agent.LocalService{ID: s.ID, Name: s.Name, Proto: s.Proto}
	if local != nil {
		next = *local
	}
	if given["allow-lan"] {
		next.LAN = *lan
	}
	if given["pool"] {
		next.Pool = *pool
	}
	if given["target"] {
		if next.Target, e = templates.TargetFrom(*target, templates.Of(next.Template)); e != nil {
			return e
		}
	}
	if next.Target != "" {
		if e = tunnel.Permitted(next.Target, next.Scope()); e != nil {
			return exit.Misuse("%s", e.Error())
		}
	}
	edit := map[string]any{"service": s.ID}
	if given["name"] {
		edit["name"] = *name
	}
	if given["mode"] {
		if *mode == "public" && s.Mode != "public" {
			if e = consent(*yes); e != nil {
				return e
			}
		}
		edit["mode"] = *mode
	}
	if given["allow"] {
		list := []string{}
		if a := strings.TrimSpace(*allow); a != "" && a != "all" {
			for _, part := range strings.Split(a, ",") {
				if part = strings.TrimSpace(part); part != "" {
					list = append(list, part)
				}
			}
		}
		edit["allow"] = list
	}
	seen := *s
	if len(edit) > 1 {
		if e = m.Call(ctx, "/api/v1/device/service/edit", edit, &seen); e != nil {
			return e
		}
	}
	e = agent.Amend(m.Dir, func(st *agent.LocalState) (bool, error) {
		next.Name, next.Proto = seen.Name, seen.Proto
		for i := range st.Services {
			if st.Services[i].ID == next.ID {
				st.Services[i] = next
				return true, nil
			}
		}
		st.Services = append(st.Services, next)
		return true, nil
	})
	if e != nil {
		return e
	}
	if *asJSON {
		return emit(map[string]any{"id": seen.ID, "name": seen.Name, "proto": seen.Proto, "mode": seen.Mode, "paused": seen.Paused,
			"address": seen.Address, "allow": seen.Allow, "target": next.Target, "allowLan": next.LAN})
	}
	fmt.Printf("已更新服务 %s（%s，%s）", seen.Name, seen.Proto, agent.ModeText(seen.Mode))
	if next.Target != "" {
		fmt.Printf(" → %s", next.Target)
	}
	fmt.Println()
	if given["allow"] {
		if len(seen.Allow) == 0 {
			fmt.Println("  允许  账号里的全部设备")
		} else {
			fmt.Println("  允许  " + platform.Plain(strings.Join(seen.Allow, "、")))
		}
	}
	if given["mode"] || given["name"] {
		reaching(os.Stdout, seen, templates.Of(next.Template), m.State.Device.Name)
	}
	if given["target"] || given["allow-lan"] || given["pool"] {
		fmt.Println("后台服务几秒内自己换用新的设置，这个服务上进行中的连接会断开一次。")
	}
	return nil
}

func cmdServicePause(ctx context.Context, cmd string, args []string, paused bool) error {
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明是哪个服务，例如 whale %s ssh", cmd)
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	s, e := mine(ctx, m, rest[0])
	if e != nil {
		return e
	}
	var seen agent.ServiceSeen
	if e = m.Call(ctx, "/api/v1/device/service/edit", map[string]any{"service": s.ID, "paused": paused}, &seen); e != nil {
		return e
	}
	if paused {
		fmt.Printf("已暂停服务 %s：进行中的连接已经断开，地址保留。恢复：whale service enable %s\n", seen.Name, seen.Name)
	} else {
		fmt.Printf("已恢复服务 %s，后台服务一分钟内把它重新接上。\n", seen.Name)
	}
	return nil
}

func cmdServiceRemove(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("service remove", flag.ContinueOnError)
	yes := f.Bool("yes", false, "不询问，直接移除")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明是哪个服务，例如 whale service remove web")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	s, e := mine(ctx, m, rest[0])
	if e != nil {
		return e
	}
	if !*yes {
		if !agent.Interactive() {
			return exit.Misuse("移除服务 %s 会让它的地址永久作废。确认要继续，请加 --yes", s.Name)
		}
		if !confirm("移除服务 " + s.Name + "？它的地址会永久作废，进行中的连接立刻断开。") {
			return errors.New("已取消，什么都没有改动")
		}
	}
	if e = m.Call(ctx, "/api/v1/device/service/remove", map[string]string{"service": s.ID}, nil); e != nil {
		return e
	}
	e = agent.Amend(m.Dir, func(st *agent.LocalState) (bool, error) {
		n := len(st.Services)
		st.Services = slices.DeleteFunc(st.Services, func(l agent.LocalService) bool { return l.ID == s.ID })
		return len(st.Services) != n, nil
	})
	if e != nil {
		return fmt.Errorf("服务已经从账号里移除，但本机的记录没能更新（%w）。后台服务下次和门户对账时会自己清掉", e)
	}
	fmt.Printf("已移除服务 %s。\n", s.Name)
	return nil
}

func cmdServiceAddress(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("service address", flag.ContinueOnError)
	renew := f.Bool("renew", false, "换一个新地址，旧的立刻作废")
	yes := f.Bool("yes", false, "不询问")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 1 {
		return exit.Misuse("请写明是哪个服务，例如 whale service address web")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	s, e := mine(ctx, m, rest[0])
	if e != nil {
		return e
	}
	seen := *s
	if *renew {
		if s.Mode == "private" {
			return exit.Misuse("服务 %s 是私有的，没有地址：同账号的设备用 whale connect 访问", s.Name)
		}
		if !*yes {
			if !agent.Interactive() {
				return exit.Misuse("换地址会让旧地址立刻作废，用它连着的连接全部断开。确认要继续，请加 --yes")
			}
			if !confirm("给服务 " + s.Name + " 换一个新地址？旧地址立刻作废。") {
				return errors.New("已取消，什么都没有改动")
			}
		}
		if e = m.Call(ctx, "/api/v1/device/service/address", map[string]string{"service": s.ID}, &seen); e != nil {
			return e
		}
	}
	if *asJSON {
		return emit(map[string]any{"id": seen.ID, "name": seen.Name, "mode": seen.Mode, "address": seen.Address})
	}
	if seen.Address == "" {
		fmt.Printf("服务 %s 是私有的，没有地址。同账号的设备这样访问：\n  whale connect %s/%s\n", seen.Name, m.State.Device.Name, seen.Name)
		return nil
	}
	fmt.Println(platform.Plain(seen.Address))
	return nil
}

// --- devices -----------------------------------------------------------------------------------

func ago(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "从未"
	}
	switch d := time.Since(*t); {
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

func deviceLine(d agent.DeviceSeen) string {
	state := "离线，最后在线 " + ago(d.Seen)
	switch {
	case d.Vacant:
		state = "已退出登录，等待重新登录"
	case d.Online:
		state = "在线"
	}
	line := d.Name
	if d.Self {
		line += "（这一台）"
	}
	line += "  " + state
	if d.Version != "" {
		line += "  whale " + platform.Plain(d.Version)
	}
	if d.Platform != "" {
		line += " " + platform.Plain(d.Platform)
	}
	return line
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
	for _, d := range list {
		fmt.Printf("%s  %d 个服务\n", deviceLine(d), len(d.Services))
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
	fmt.Println(deviceLine(*d))
	fmt.Println("  ID    " + d.ID)
	if d.Created != nil {
		fmt.Println("  登记  " + d.Created.Local().Format("2006-01-02"))
	}
	if d.Expires != nil && !d.Vacant {
		fmt.Println("  证书  " + d.Expires.UTC().Format("2006-01-02") + " 到期，到期前自动续期")
	}
	if d.RTT != nil {
		fmt.Printf("  延迟  到中继往返 %.0f ms\n", *d.RTT)
	}
	for _, s := range d.Services {
		fmt.Printf("  服务  %s（%s，%s）%s\n", s.Name, s.Proto, modeWord(s.Mode), stateWord(s.State))
	}
	if len(d.Services) == 0 {
		fmt.Println("  服务  没有")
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
	fmt.Printf("这台设备现在叫 %s。\n", platform.Plain(seen.Name))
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
			fmt.Println(line)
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
	fmt.Printf("已吊销设备 %s 的密钥。它和它的服务留在账号里，在那台电脑上运行 whale login 即可重新接上。\n", platform.Plain(d.Name))
	return nil
}

// --- relays ------------------------------------------------------------------------------------

type relaySeen struct {
	ID      string  `json:"id"`
	Address string  `json:"address"`
	Region  *string `json:"region"`
	Version string  `json:"version"`
	Since   string  `json:"since"`
	Default bool    `json:"default"`
}

func cmdRelayList(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("relay list", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale relay list -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	var out struct {
		Relays []relaySeen `json:"relays"`
	}
	if e = m.Call(ctx, "/api/v1/device/relays", nil, &out); e != nil {
		return e
	}
	if *asJSON {
		return emit(out)
	}
	for _, r := range out.Relays {
		region := "未标注地区"
		if r.Region != nil && *r.Region != "" {
			region = platform.Plain(*r.Region)
		}
		mark := ""
		if r.Address == m.State.Relay {
			mark = "  ← 这台设备在用"
		}
		fmt.Printf("%s  %s  %s  whale %s%s\n", r.ID, r.Address, region, platform.Plain(r.Version), mark)
	}
	return nil
}

func cmdRelayStatus(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("relay status", flag.ContinueOnError)
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) != 0 {
		return exit.Misuse("多余参数，请查看 whale relay status -h")
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	r := measureRelay(ctx, m)
	if *asJSON {
		if e = emit(r); e != nil {
			return e
		}
	} else {
		r.print(os.Stdout)
	}
	if !r.OK {
		if *asJSON {
			return exit.ErrSaid
		}
		return &agent.OfflineError{Text: r.Error}
	}
	return nil
}
