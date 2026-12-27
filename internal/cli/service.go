package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"whalebridge/internal/agent"
	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
	"whalebridge/internal/templates"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
)

// The commands about services and devices. Each change is made at the hub
// first and written on this computer after: the hub decides what exists and
// who may reach it, this computer alone knows where a service leads.

// --- adding -------------------------------------------------------------------------------------

type AddOptions struct {
	Template, Target, Name, Mode string
	LAN                          bool
	pool                         int
	Yes                          bool   // --yes was given: a public service is meant
	Quiet                        bool   // nothing is asked on the way, as when the answer is for a program
	doubt                        string // what was found at the template's usual port, when that is not what belongs there
}

// Addition is a service that has just been added.
type Addition struct {
	Seen   agent.ServiceSeen
	State  string // how it is doing once the service at work here has taken it up, see Await
	target string
	lan    bool
	tmpl   templates.Template
	device string
	note   string // what was done differently from what was asked, and why
	doubt  string // what was found where the service leads, when that is not what belongs there
}

// ServeWait is how long a command that has just added a service waits for the
// service at work on this computer to take it up. That one looks at what was
// changed here every few seconds. Until it has, the new service leads nowhere,
// and whoever tries it straight away is told that nobody offers it. Tests
// shorten it.
var ServeWait = 8 * time.Second

// Await waits until the service at work on this computer has taken up the one
// that was just added, and notes how that one is doing then. It reports
// whether a service is at work here at all: where none is, nothing is waited
// for.
func (a *Addition) Await(ctx context.Context, m *agent.Machine) (working bool) {
	if _, running, _ := agentState(); !running && !agent.Working(m.Dir) {
		return false
	}
	for end := time.Now().Add(ServeWait); ; {
		if v, e := m.Status(ctx); e == nil {
			if i := slices.IndexFunc(v.Device.Services, func(s agent.ServiceSeen) bool { return s.ID == a.Seen.ID }); i >= 0 {
				a.State = v.Device.Services[i].State
			}
		}
		// Not taken up yet, or taken up a moment ago and not ready for anybody.
		if settling := a.State == "" || a.State == "not_served" || a.State == "no_slots"; !settling || !time.Now().Before(end) {
			return true
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(400 * time.Millisecond):
		}
	}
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
	say(term.Warn, "%s", publicWarning)
	if !confirm("确认公开吗？") {
		return errors.New("已取消，什么都没有改动")
	}
	return nil
}

// read takes what was written apart: the template, and what this computer
// would keep of the service. It asks nothing of the computer or of the hub,
// so a mistake in the command can be said before anything else is.
func (o AddOptions) read() (t templates.Template, v agent.LocalService, e error) {
	if why, ok := templates.Planned[o.Template]; ok {
		return t, v, exit.Misuse("%s", why)
	}
	if !templates.Known(o.Template) {
		return t, v, exit.Misuse("没有 %s 这个模板。可用的模板见 whale service templates", platform.Plain(o.Template))
	}
	t = templates.Of(o.Template)
	target, e := templates.TargetFrom(o.Target, t)
	if e != nil {
		return t, v, e
	}
	v = agent.LocalService{Target: target, Template: t.Name, Pool: o.pool, LAN: o.LAN, Proto: t.Proto}
	if e = tunnel.Permitted(target, v.Scope()); e != nil {
		return t, v, exit.Misuse("%s", e.Error())
	}
	if o.pool < 0 || o.pool > 64 {
		return t, v, exit.Misuse("pool 请填 1 到 64，或不填")
	}
	return t, v, nil
}

// TargetWait is how long a program is given to take a connection, and to say
// what programs of its kind say first. Tests shorten it.
var TargetWait = 2 * time.Second

// Ask tells the person at the terminal what was found and puts a question to
// them, and returns the line they type. Where the input is no terminal there
// is nobody to ask: nothing is printed and asked is false. Somebody who ends
// the input instead of answering has called it off, which is what "q" says.
// Tests put their own answers here.
var Ask = func(found, question string) (answer string, asked bool) {
	if !agent.Interactive() {
		return "", false
	}
	p := term.For(os.Stdout)
	fmt.Println(p.Lead(term.Warn, found))
	fmt.Print(p.Bold(question) + " ")
	line, e := bufio.NewReader(os.Stdin).ReadString('\n')
	if e != nil && line == "" {
		fmt.Println()
		return "q", true
	}
	return strings.TrimSpace(line), true
}

// What is found where a service is to lead.
const (
	nobodyThere  = iota // nothing takes a connection
	anotherThere        // something does, and does not begin as a program of this kind does
	rightThere
)

// tried connects to where a service is to lead, and listens for how a program
// of the template's kind begins where the template knows that. A line or two
// before that beginning is allowed for: an SSH server may say something of
// its own ahead of its version.
func tried(target string, t templates.Template) int {
	c, e := net.DialTimeout("tcp", target, TargetWait)
	if e != nil {
		return nobodyThere
	}
	defer c.Close()
	if t.Says == "" {
		return rightThere
	}
	_ = c.SetReadDeadline(time.Now().Add(TargetWait))
	said, more := make([]byte, 0, 1024), make([]byte, 256)
	for len(said) < cap(said)-len(more) {
		n, e := c.Read(more)
		if said = append(said, more[:n]...); bytes.HasPrefix(said, []byte(t.Says)) || bytes.Contains(said, []byte("\n"+t.Says)) {
			return rightThere
		}
		if e != nil {
			break
		}
	}
	return anotherThere
}

// Aim makes sure of where a service leads that was asked for without saying
// so: the template's usual port is tried before anything is made. A program
// of the kind that answers there settles it. Otherwise the person is told what
// was found and asked for the port, and the port they give is tried the same
// way. Where there is nobody to ask, the usual port stays, as it would have
// without the look, and what was found is said with the outcome, together
// with how to change it.
//
// A port that was written out is the writer's word and is not looked at here:
// the program behind it may well be started later.
func (o *AddOptions) Aim() error {
	t, v, e := o.read()
	if e != nil || o.Target != "" || t.Port == 0 || t.Proto == "udp" {
		return e
	}
	for target := v.Target; ; {
		found := tried(target, t)
		if found == rightThere {
			if target != v.Target {
				o.Target = target
			}
			return nil
		}
		_, port, _ := net.SplitHostPort(target)
		what := "这台电脑的 " + port + " 端口上现在没有程序在等连接：" + t.Name + " 服务没有打开，或者不在这个端口上。"
		switch {
		case found == anotherThere:
			what = "这台电脑的 " + port + " 端口上有程序，但不像是 " + t.Name + " 服务：" + t.Name + " 服务一连上就会先发来 “" + strings.TrimSpace(t.Says) + "” 开头的内容，它没有。"
		case target == v.Target && t.Start[runtime.GOOS] != "":
			what += "\n" + t.Start[runtime.GOOS]
		}
		answer, asked := "", false
		if !o.Quiet {
			answer, asked = Ask(what, "它在别的端口上吗？输入端口后回车；直接回车就按 "+port+" 接出；输入 q 取消：")
		}
		switch {
		case !asked, answer == "":
			if target != v.Target {
				o.Target = target
			}
			if !asked {
				o.doubt = what
			}
			return nil
		case strings.EqualFold(answer, "q"):
			return errors.New("已取消，没有接出服务")
		}
		next, e := templates.TargetFrom(answer, t)
		if e == nil {
			e = tunnel.Permitted(next, agent.LocalService{Target: next, LAN: o.LAN, Proto: t.Proto}.Scope())
		}
		if e != nil {
			say(term.Warn, "%s", e.Error())
			continue
		}
		target = next
	}
}

// AddService offers one more service of this computer. The hub is asked
// first; what it made is taken back when it cannot be written down here.
func AddService(ctx context.Context, m *agent.Machine, o AddOptions) (*Addition, error) {
	t, v, e := o.read()
	if e != nil {
		return nil, e
	}
	target := v.Target
	name, mode := o.Name, o.Mode
	if name == "" {
		name = t.Name
	}
	if mode == "" {
		mode = t.Mode
	}
	if mode == "public" {
		if e = consent(o.Yes); e != nil {
			return nil, e
		}
	}
	out := &Addition{target: target, lan: o.LAN, tmpl: t, device: m.State.Device.Name, doubt: o.doubt}
	ask := map[string]string{"name": name, "proto": t.Proto, "mode": mode}
	e = m.Call(ctx, "/api/v1/device/service/add", ask, &out.Seen)
	if fail := (*agent.APIError)(nil); errors.As(e, &fail) && fail.Code == "unsupported" && o.Mode == "" && mode != "private" {
		// The template would have given it an address, and this relay has
		// none to give. The service is still worth having, privately.
		out.note = "这台中继没有给网页服务配置域名，所以先按私有方式接出：同账号的设备用 whale connect 访问。"
		ask["mode"] = "private"
		e = m.Call(ctx, "/api/v1/device/service/add", ask, &out.Seen)
	}
	if e != nil {
		return nil, e
	}
	v.ID, v.Name = out.Seen.ID, out.Seen.Name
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
	p := term.For(w)
	if s.Address != "" {
		_, _ = fmt.Fprintf(w, "  %s  %s\n", p.Dim("地址"), p.Accent(platform.Plain(s.Address)))
	}
	switch s.Mode {
	case "private":
		if t.Next != "" && t.Mode == "private" {
			_, _ = fmt.Fprintln(w, p.Prose(t.Hint(s.Name, device)))
			return
		}
		_, _ = fmt.Fprintln(w, p.Prose(fmt.Sprintf("在另一台登录了同一账号的设备上：\n  whale connect %s/%s --listen 127.0.0.1:<端口>", device, s.Name)))
	case "login":
		_, _ = fmt.Fprintln(w, "只有你自己能打开：在别的电脑或手机的浏览器里打开这个地址，用你的 GitHub 账号登录。别人用自己的账号登录会被拒绝。")
	case "link":
		_, _ = fmt.Fprintln(w, p.Lead(term.Warn, "地址等同于密码：拿到它的人就能连上这个服务，请只交给你自己的设备。泄露了就换一个：whale service address "+s.Name+" --renew"))
		if t.Next != "" && t.Mode == "link" {
			_, _ = fmt.Fprintln(w, p.Prose(t.Hint(s.Name, device)))
		}
	case "public":
		_, _ = fmt.Fprintln(w, p.Lead(term.Warn, "任何人都能打开这个地址。随时可以收回：whale service update "+s.Name+" --mode private"))
	}
}

func (a *Addition) print(w io.Writer) {
	to := a.target
	if a.lan {
		to += "（局域网目标）"
	}
	p := term.For(w)
	_, _ = fmt.Fprintf(w, "%s（%s，%s）→ %s\n", p.OK("已接出服务 "+a.Seen.Name), a.Seen.Proto, agent.ModeText(a.Seen.Mode), to)
	if a.note != "" {
		_, _ = fmt.Fprintln(w, p.Lead(term.Warn, a.note))
	}
	reaching(w, a.Seen, a.tmpl, a.device)
	elsewhere := "它在别的端口上的话，改过去：" + agent.Invocation() + " service update " + platform.Plain(a.Seen.Name) + " --target <端口>"
	switch {
	case a.doubt != "":
		// Found before the service was made, and nobody was there to be asked.
		_, _ = fmt.Fprintln(w, "\n"+p.Lead(term.Warn, "注意："+a.doubt+"\n这个服务仍然按 "+a.target+" 接出了。"+elsewhere))
	case a.State == "not_served":
		_, _ = fmt.Fprintln(w, "\n"+p.Lead(term.Warn, "注意：后台服务还没有把它接上。稍后用 whale service list 查看；一直没有接上的话，运行 whale doctor"))
	case a.State == "target_down":
		_, _ = fmt.Fprintln(w, "\n"+p.Lead(term.Warn, "注意：目标 "+a.target+" 现在连不上。启动那个程序之后这个服务才通。"+elsewhere))
	}
}

func cmdServiceAdd(ctx context.Context, args []string) error {
	var o AddOptions
	f := flag.NewFlagSet("service add", flag.ContinueOnError)
	f.StringVar(&o.Name, "name", "", "服务的名字，默认用模板名；小写字母、数字和连字符")
	f.StringVar(&o.Mode, "mode", "", "访问方式：private、login、link 或 public，默认由模板决定")
	f.BoolVar(&o.LAN, "allow-lan", false, "允许目标是局域网里另一台设备，而不是这台电脑自己")
	f.IntVar(&o.pool, "pool", 0, "在中继上预先保持的连接数，默认由模板决定")
	f.BoolVar(&o.Yes, "yes", false, "确认公开访问（--mode public）")
	asJSON := f.Bool("json", false, "以 JSON 输出")
	rest, e := scan(f, args)
	if e != nil {
		return e
	}
	if len(rest) < 1 || len(rest) > 2 {
		return exit.Misuse("请写明模板，例如 whale service add ssh。模板见 whale service templates")
	}
	if o.Template = rest[0]; len(rest) == 2 {
		o.Target = rest[1]
	}
	// What was written is read before this computer is asked whether it is
	// signed in: a mistake in the command is the same mistake either way.
	if _, _, e = o.read(); e != nil {
		return e
	}
	m, e := signedIn()
	if e != nil {
		return e
	}
	defer m.Hub.Client.CloseIdleConnections()
	// Where it leads is made sure of before the hub is asked for anything.
	o.Quiet = *asJSON
	if e = o.Aim(); e != nil {
		return e
	}
	added, e := AddService(ctx, m, o)
	if e != nil {
		return e
	}
	working := added.Await(ctx, m)
	if *asJSON {
		return emit(map[string]any{"id": added.Seen.ID, "name": added.Seen.Name, "proto": added.Seen.Proto, "mode": added.Seen.Mode, "state": added.State,
			"address": added.Seen.Address, "target": added.target, "allowLan": added.lan, "template": added.tmpl.Name, "note": strings.TrimSpace(added.note + "\n" + added.doubt)})
	}
	added.print(os.Stdout)
	if !working {
		fmt.Println()
		say(term.Warn, "注意：后台服务没有在运行，这个服务现在还接不上。运行 whale start")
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
			fmt.Fprintln(os.Stderr, term.For(os.Stderr).Lead(term.Warn, "门户没有回答（"+now.Problem+"），下面只有本机记着的部分。"))
		}
		if len(now.Services) == 0 {
			say(term.Plain, "这台设备还没有提供服务。添加一个：whale service add <模板> [端口]")
			return nil
		}
		// Asked only when there is a list to read out. Without an answer the
		// list is shown the way the hub keeps it.
		var known []agent.DeviceSeen
		if slices.ContainsFunc(now.Services, func(v agent.Offered) bool { return len(v.Allow) > 0 }) {
			known, _ = devicesOf(ctx, m)
		}
		for _, v := range now.Services {
			printOffered(os.Stdout, v, known)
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
	p := term.For(os.Stdout)
	for _, d := range list {
		fmt.Println(deviceLine(p, d))
		if len(d.Services) == 0 {
			fmt.Println("    " + p.Dim("（没有服务）"))
		}
		for _, s := range d.Services {
			line := "    " + p.Bold(fmt.Sprintf("%-14s", s.Name)) + fmt.Sprintf(" %-5s %s，", s.Proto, modeWord(s.Mode)) + stateSeen(p, s.State)
			if s.Address != "" {
				line += "\n      " + p.Accent(platform.Plain(s.Address))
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

// stateSeen is stateWord with the style of the state.
func stateSeen(p term.Paint, state string) string {
	return p.In(agent.StateStyle(agent.Offered{State: state}), stateWord(state))
}

// allowed names the devices that may reach a service of this computer the
// way the person named them, in the order of the names. The hub keeps them by
// id, and an id it says nothing more about stays as it is. This computer
// itself is on the list only when nobody else is.
func allowed(ids []string, known []agent.DeviceSeen) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		if i := slices.IndexFunc(known, func(d agent.DeviceSeen) bool { return d.ID == id }); i >= 0 {
			if id = known[i].Name; known[i].Self && len(ids) == 1 {
				return "只有这台设备自己，别的设备都不能访问"
			}
		}
		names = append(names, id)
	}
	slices.Sort(names)
	return platform.Plain(strings.Join(names, "、"))
}

func printOffered(w io.Writer, v agent.Offered, known []agent.DeviceSeen) {
	p := term.For(w)
	line := func(k, v string) { _, _ = fmt.Fprintf(w, "  %s  %s\n", p.Dim(k), v) }
	_, _ = fmt.Fprintf(w, "%s（%s，%s）\n", p.Bold(v.Name), v.Proto, agent.ModeText(v.Mode))
	line("状态", p.Lead(agent.StateStyle(v), agent.StateText(v)))
	if v.Target != "" {
		to := v.Target
		if v.AllowLAN {
			to += "（局域网目标）"
		}
		line("目标", to)
	}
	if v.Address != "" {
		line("地址", p.Accent(platform.Plain(v.Address)))
	}
	if len(v.Allow) > 0 {
		line("允许", allowed(v.Allow, known))
	}
	if v.Trouble != "" {
		line("最近", v.Trouble)
	}
	if v.Streams > 0 || v.Up+v.Down > 0 {
		line("流量", fmt.Sprintf("收 %s，发 %s，共 %d 次连接", agent.Size(v.Up), agent.Size(v.Down), v.Streams))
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
				printOffered(os.Stdout, v, list)
				return nil
			}
		}
	}
	if *asJSON {
		return emit(s)
	}
	p := term.For(os.Stdout)
	fmt.Printf("%s（%s，%s）\n  %s  %s\n", p.Bold(d.Name+"/"+s.Name), s.Proto, agent.ModeText(s.Mode), p.Dim("状态"), stateSeen(p, s.State))
	fmt.Println("  它由另一台设备提供：接到哪里、地址是什么，只有那台设备知道。")
	if s.Mode == "private" {
		fmt.Printf("  从这台电脑访问：%s\n", p.Accent("whale connect "+d.Name+"/"+s.Name))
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
	p := term.For(os.Stdout)
	fmt.Println(p.Prose("模板只是一组默认值：协议、常用端口、默认的访问方式。用法：whale service add <模板> [端口|主机:端口]"))
	fmt.Println()
	for _, t := range templates.All {
		port := "需要写明端口"
		if t.Port != 0 {
			port = fmt.Sprintf("默认 127.0.0.1:%d", t.Port)
		}
		fmt.Printf("  %s %s\n         %s\n", p.Bold(fmt.Sprintf("%-6s", t.Name)), t.About, p.Dim(t.Proto+"，"+modeWord(t.Mode)+"，"+port))
	}
	return nil
}

// --- changing ----------------------------------------------------------------------------------

// mine finds a service this device offers, for a command that changes it.
func mine(ctx context.Context, m *agent.Machine, ref string) (*agent.ServiceSeen, error) {
	s, _, e := mineAmong(ctx, m, ref)
	return s, e
}

// mineAmong is mine, with the devices of the account it was found among.
func mineAmong(ctx context.Context, m *agent.Machine, ref string) (*agent.ServiceSeen, []agent.DeviceSeen, error) {
	list, e := devicesOf(ctx, m)
	if e != nil {
		return nil, nil, e
	}
	s, d, e := lookup(list, ref)
	if e != nil {
		return nil, nil, e
	}
	if !d.Self {
		return nil, nil, &agent.APIError{Status: 403, Code: "forbidden", Message: "服务 " + d.Name + "/" + s.Name + " 是另一台设备提供的，只有那台设备自己能改动它。暂停、改名和移除也可以在控制台里做"}
	}
	return s, list, nil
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
	s, known, e := mineAmong(ctx, m, rest[0])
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
	p := term.For(os.Stdout)
	fmt.Printf("%s（%s，%s）", p.OK("已更新服务 "+seen.Name), seen.Proto, agent.ModeText(seen.Mode))
	if next.Target != "" {
		fmt.Printf(" → %s", next.Target)
	}
	fmt.Println()
	if given["allow"] {
		who := "账号里的全部设备"
		if len(seen.Allow) > 0 {
			who = allowed(seen.Allow, known)
		}
		fmt.Printf("  %s  %s\n", p.Dim("允许"), who)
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
		say(term.OK, "已暂停服务 %s：进行中的连接已经断开，地址保留。恢复：whale service enable %s", seen.Name, seen.Name)
	} else {
		say(term.OK, "已恢复服务 %s，后台服务一分钟内把它重新接上。", seen.Name)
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
	say(term.OK, "已移除服务 %s。", s.Name)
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
		say(term.Plain, "服务 %s 是私有的，没有地址。同账号的设备这样访问：\n  whale connect %s/%s", seen.Name, m.State.Device.Name, seen.Name)
		return nil
	}
	// The address and nothing else, which is how scripts take it: it has no
	// style, whatever was asked for.
	fmt.Println(platform.Plain(seen.Address))
	return nil
}
