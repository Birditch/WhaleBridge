package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"time"

	"whalebridge/internal/platform"
	"whalebridge/internal/power"
	"whalebridge/internal/term"
	"whalebridge/internal/tunnel"
	"whalebridge/internal/version"
)

// agentStanding is the background service of this computer.
type agentStanding struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	PID       int    `json:"pid,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"` // macOS: switched off in System Settings, so not started at login
	ByHand    bool   `json:"byHand,omitempty"`   // a whale daemon somebody runs by hand is at work, not the service the system keeps
	Scope     string `json:"scope"`              // user: the service of whoever signed in; system: the machine's, started with it
}

// Offered is one service of this device: what the hub says about it, and
// where it leads on this computer.
type Offered struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Proto    string   `json:"proto"`
	Mode     string   `json:"mode,omitempty"`
	State    string   `json:"state,omitempty"` // as the hub sees it: ready, paused, quota, not_served, device_offline, target_down, no_slots
	Paused   bool     `json:"paused"`
	Address  string   `json:"address,omitempty"`
	Allow    []string `json:"allow,omitempty"`
	Target   string   `json:"target,omitempty"`   // where it leads on this computer; known to this computer only
	AllowLAN bool     `json:"allowLan,omitempty"` // the target may lie in the private network
	Template string   `json:"template,omitempty"`
	Local    string   `json:"local,omitempty"` // does the target answer, asked from here just now: reachable or unreachable
	Up       int64    `json:"up"`
	Down     int64    `json:"down"`
	Streams  int64    `json:"streams"`
	Direct   int      `json:"direct,omitempty"`  // computers connected to it without the relay in between, whose traffic is not in the above
	Trouble  string   `json:"trouble,omitempty"` // the last thing that went wrong with it
}

// Standing is the state of this computer as status and login report it.
type Standing struct {
	Version     string        `json:"version"`
	Enrolled    bool          `json:"enrolled"`
	SignedOut   bool          `json:"signedOut,omitempty"`
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name,omitempty"`
	Account     string        `json:"account,omitempty"`
	Hub         string        `json:"hub,omitempty"`
	Relay       string        `json:"relay,omitempty"`
	Online      bool          `json:"online"` // the relay has this device
	Services    []Offered     `json:"services"`
	Agent       agentStanding `json:"agent"`
	Certificate string        `json:"certificate,omitempty"`        // expiry
	Expired     bool          `json:"certificateExpired,omitempty"` // it has run out: the relay turns this computer away until it is renewed
	Offered     string        `json:"offered,omitempty"`            // the version the hub hands out
	Skipped     string        `json:"skipped,omitempty"`            // a version that failed on this computer and is not taken by itself again
	AutoUpdate  bool          `json:"autoUpdate"`
	Managed     string        `json:"managed,omitempty"` // "homebrew" when a package manager owns the program
	Problem     string        `json:"problem,omitempty"`
	Reason      string        `json:"reason,omitempty"` // why the hub gave no status: unreachable, device_removed, device_revoked, account_disabled, unverified, clock, …
	Awake       string        `json:"awake,omitempty"`  // macOS: when the service keeps the computer from idle sleep: mains (and while someone is connected) or never
	Direct      string        `json:"direct,omitempty"` // "off": whale.yaml keeps this computer from connecting to others without the relay in between
	Tunnel      string        `json:"tunnel,omitempty"` // the domain the hub gives web services names under, when it has one
	Usage       *usageSeen    `json:"usage,omitempty"`
	Log         string        `json:"-" yaml:"-"` // where the log of the service is read, when one is installed
	Manual      bool          `json:"-" yaml:"-"` // signed in with --no-service: the person runs the daemon
	Stopped     bool          `json:"-" yaml:"-"` // the person stopped the service
}

type usageSeen struct {
	Period string `json:"period"`
	Bytes  int64  `json:"bytes"`
	Quota  int64  `json:"quota"`           // 0 for no limit
	Spare  int64  `json:"spare,omitempty"` // left in traffic packs, used once the month's quota is gone
	Plan   string `json:"plan,omitempty"`  // the plan the account holds
	Until  string `json:"planUntil,omitempty"`
}

// words says how much of the month's traffic is used and what is left
// beyond it. Nothing when there is no limit and no pack: there is then
// nothing to run out of.
func (u *usageSeen) words() string {
	var text string
	switch {
	case u.Quota > 0:
		text = fmt.Sprintf("%s 已用 %s，共 %s", u.Period, Size(u.Bytes), Size(u.Quota))
	case u.Spare > 0:
		text = fmt.Sprintf("%s 已用 %s，每月不限", u.Period, Size(u.Bytes))
	default:
		return ""
	}
	if u.Spare > 0 {
		text += "；流量包还剩 " + Size(u.Spare) + "，本月的用完后接着用"
	}
	return text
}

// Answers reports whether something listens at a target of this computer.
// The address it may be asked at is held to the same scope as the service.
func Answers(v LocalService) string {
	if v.Target == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	c, e := tunnel.Route{Target: v.Target, Scope: v.Scope()}.Reach(ctx, 1500*time.Millisecond)
	if e != nil {
		return "unreachable"
	}
	_ = c.Close()
	return "reachable"
}

// Survey gathers what is known about this computer right now.
func Survey(ctx context.Context, dir string) *Standing {
	o := &Standing{Version: version.Current, Services: []Offered{}}
	_, brewed, _ := platform.Program()
	o.Managed = platform.Packaging()
	if b, e := platform.NewBackground(); e == nil {
		o.Agent.Installed, o.Agent.Running, o.Agent.PID = b.State()
		if o.Agent.Scope = "user"; b.Machine() {
			o.Agent.Scope = "system"
		}
		o.Agent.Disabled = o.Agent.Installed && b.Disabled()
		o.Log = b.Logs()
	}
	m, e := OpenMachine(dir)
	var s *LocalState
	switch {
	case errors.Is(e, ErrNotEnrolled):
		return o
	case errors.Is(e, ErrLoggedOut):
		if s, e = ReadState(dir); e != nil {
			o.Problem = e.Error()
			return o
		}
		o.SignedOut = true
	case e != nil:
		o.Enrolled, o.Problem, o.Reason = true, e.Error(), "state"
		return o
	default:
		s = m.State
	}
	o.Enrolled = true
	o.ID, o.Name, o.Account, o.Hub, o.Relay = s.Device.ID, s.Device.Name, s.Account, s.Hub, s.Relay
	o.Agent.ByHand = !o.Agent.Running && Working(dir)
	switch Parked(dir) {
	case ParkedManual:
		o.Manual = true
	case ParkedStopped:
		o.Stopped = true
	}
	o.AutoUpdate, o.Skipped = s.Update != "off" && !brewed && platform.Supervised(), ReadUpdate(dir).Skip
	if s.Direct == "off" {
		o.Direct = "off"
	}
	if runtime.GOOS == "darwin" {
		if o.Awake = "mains"; s.AllowSleep {
			o.Awake = "never"
		}
	}
	local := func(v LocalService) Offered {
		return Offered{ID: v.ID, Name: v.Name, Proto: v.Proto, Target: v.Target, AllowLAN: v.LAN, Template: v.Template, Local: Answers(v)}
	}
	if m == nil {
		for _, v := range s.Services {
			o.Services = append(o.Services, local(v))
		}
		return o
	}
	o.Certificate, o.Expired = m.Leaf.NotAfter.UTC().Format("2006-01-02"), !time.Now().Before(m.Leaf.NotAfter)
	v, e := m.Status(ctx)
	if e != nil {
		o.Problem, o.Reason = e.Error(), ReasonOf(e)
		for _, v := range s.Services {
			o.Services = append(o.Services, local(v))
		}
		return o
	}
	// The hub has moved, and the service of this computer has not gone after
	// it yet. What the hub says where it is now is what holds from here on,
	// the addresses of the services among it, once the computer is found
	// there. Writing the new address down is left to the service and to
	// whale login: a command that only asks changes nothing.
	if v.Hub != "" && v.Hub != s.Hub {
		if there := m.There(ctx, v.Hub); there != nil {
			v, o.Hub = there, v.Hub
		}
	}
	o.Name, o.Account, o.Online, o.Offered, o.Tunnel = v.Device.Name, v.Account, v.Device.Online, v.Offered, v.Tunnel
	if tunnel.Addr(v.Relay, false) {
		o.Relay = v.Relay
	}
	o.Usage = &usageSeen{Period: v.Usage.Period, Bytes: v.Usage.Bytes, Quota: v.Limits.Quota, Spare: v.Usage.Spare}
	if v.Plan != nil {
		o.Usage.Plan, o.Usage.Until = v.Plan.Name, v.Plan.Until
	}
	for _, r := range v.Device.Services {
		item := Offered{ID: r.ID, Name: r.Name, Proto: r.Proto}
		if l := s.Find(r.ID); l != nil {
			item = local(*l)
			item.Name, item.Proto = r.Name, r.Proto
		}
		item.Mode, item.State, item.Paused, item.Address, item.Allow = r.Mode, r.State, r.Paused, r.Address, r.Allow
		item.Up, item.Down, item.Streams, item.Direct = r.Traffic.Up, r.Traffic.Down, r.Traffic.Streams, r.Direct
		if r.LastError != nil && r.State != "ready" {
			item.Trouble = platform.Plain(r.LastError.Text)
		}
		o.Services = append(o.Services, item)
	}
	return o
}

func Size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return strconv.FormatInt(n, 10) + " B"
}

// ModeText says in a few words how a service is reached.
func ModeText(mode string) string {
	switch mode {
	case "private":
		return "私有（同账号设备用 whale connect）"
	case "login":
		return "登录后访问（只有你自己能打开）"
	case "link":
		return "凭地址访问（地址等同于密码）"
	case "public":
		return "公开（任何人都能打开）"
	}
	return mode
}

// StateText says how a service is doing, in a line somebody can act on.
func StateText(v Offered) string {
	switch v.State {
	case "ready":
		return "可以访问"
	case "paused":
		return "已暂停（whale service enable " + v.Name + " 恢复）"
	case "quota":
		return "账号本月的流量额度已经用完，下个月恢复"
	case "not_served":
		if v.Target == "" {
			return "这台电脑还没有说它接到哪里：whale service update " + v.Name + " --target 主机:端口"
		}
		return "这台电脑还没有把它接上，后台服务正在处理"
	case "device_offline", "new":
		return "这台设备没有连上中继"
	case "target_down":
		return "目标没有在运行（" + v.Target + " 连不上）。启动那个程序就会接上"
	case "no_slots":
		return "已连上，暂时没有空闲的连接"
	case "":
		if v.Local == "unreachable" {
			return "目标没有在运行（" + v.Target + " 连不上）"
		}
		return "状态未知（门户没有回答）"
	}
	return v.State
}

// StateStyle says how StateText looks to somebody who only glances at it: in
// order, waiting for something or switched off, or broken.
func StateStyle(v Offered) term.Style {
	switch v.State {
	case "ready":
		return term.OK
	case "paused", "not_served", "device_offline", "new", "no_slots":
		return term.Warn
	case "quota", "target_down":
		return term.Bad
	case "":
		if v.Local == "unreachable" {
			return term.Bad
		}
	}
	return term.Plain
}

func (o *Standing) Print(w io.Writer) {
	p := term.For(w)
	// A label is padded already. What is said is either put down as it is or
	// has a style, which goes to what it says first.
	line := func(k, v string) { _, _ = fmt.Fprintf(w, "  %s  %s\n", p.Dim(k), v) }
	styled := func(s term.Style, k, v string) { line(k, p.Lead(s, v)) }
	_, _ = fmt.Fprintln(w, p.Bold("鲸桥 "+o.Version))
	if !o.Enrolled {
		styled(term.Warn, "状态    ", "这台电脑还没有登录。运行 "+platform.Administrator("whale login")+" 开始")
		// Somebody without administrator rights looks at their own service by
		// default, and may not know the machine has one of its own.
		if note := platform.MachineNote(); note != "" {
			styled(term.Plain, "提示    ", note)
		}
		return
	}
	name := p.Bold(o.Name)
	if o.Account != "" {
		name += "（账号 " + o.Account + "）"
	}
	line("这台设备", name)
	switch {
	case o.SignedOut:
		styled(term.Warn, "状态    ", "已经退出登录。运行 whale login 重新登录，下面这些服务的设置都还在")
	case o.Reason == "state":
		styled(term.Bad, "状态    ", o.Problem)
	case o.Reason == "device_removed":
		styled(term.Bad, "状态    ", "这台设备已经从账号里移除。运行 whale login 重新登录")
	case o.Reason == "device_revoked":
		styled(term.Bad, "状态    ", "这台电脑的密钥已经被吊销：在控制台里被退出登录，或被另一台电脑接替。设备和服务都还在，运行 whale login 重新登录")
	case o.Reason == "account_disabled":
		styled(term.Bad, "状态    ", "账号已被停用，这台设备暂时不能使用。登记保留，恢复后自动接上")
	case o.Reason == "unverified":
		styled(term.Bad, "状态    ", "门户没有认可这台电脑的请求。请确认系统时间正确、whale 是最新版本（whale update）。登记没有改动")
	case o.Reason == "clock":
		styled(term.Bad, "状态    ", "这台电脑的时钟和服务器相差太多，请校准系统时间。登记没有改动")
	case o.Reason == "upgrade_required":
		styled(term.Bad, "状态    ", "这个版本的 whale 太旧，门户已经不再和它通信。请运行 whale update")
	case o.Reason == "unreachable":
		styled(term.Bad, "状态    ", "连不上门户 "+o.Hub+"，请检查网络。后台服务会自己重试")
	case o.Problem != "":
		styled(term.Bad, "状态    ", "暂时无法从门户取得状态："+o.Problem)
	case !o.Online && o.Manual && !o.Agent.ByHand:
		styled(term.Warn, "状态    ", "已登录，还没有连接：等你运行 whale daemon")
	case !o.Online && o.Stopped && !o.Agent.Running && !o.Agent.ByHand:
		styled(term.Warn, "状态    ", "没有连接：后台服务已经停掉。运行 whale start 恢复")
	case !o.Online && !o.Agent.Running && !o.Agent.ByHand:
		styled(term.Bad, "状态    ", "没有连接：后台服务没有在运行。运行 whale start 启动")
	case !o.Online && o.Expired:
		styled(term.Warn, "状态    ", "没有连接：这台电脑的证书已经过期，后台服务正在向门户续期，续上就会接上")
	case !o.Online:
		styled(term.Warn, "状态    ", "没有连上中继 "+o.Relay+"，正在重试。whale doctor 可以看卡在哪一步")
	default:
		styled(term.OK, "状态    ", "已连上中继 "+o.Relay)
	}
	if !o.SignedOut {
		switch {
		case o.Agent.Running && o.Agent.Disabled:
			styled(term.Warn, "后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），但已在“系统设置 → 通用 → 登录项与扩展”里被关闭，下次登录不会自动启动。在那里重新打开，或运行 whale start")
		case o.Agent.Running && o.Agent.Scope == "system":
			styled(term.OK, "后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），系统级服务，开机自动启动")
		case o.Agent.Running:
			styled(term.OK, "后台服务", "运行中（进程 "+strconv.Itoa(o.Agent.PID)+"），登录后自动启动")
		case o.Agent.ByHand:
			styled(term.OK, "后台服务", "手动运行中：有一个 whale daemon 在运行，它不是 whale 自己装的后台服务（是你自己运行的，或者由 brew services 这样的服务管理器启动的），结束后这台设备就离线。要改用 whale 自己的后台服务，先结束它，再运行 whale start")
		case o.Agent.Disabled:
			styled(term.Warn, "后台服务", "已在“系统设置 → 通用 → 登录项与扩展”里被关闭，所以没有运行。在那里重新打开，或运行 whale start")
		case o.Agent.Installed:
			styled(term.Bad, "后台服务", "已安装，但没有在运行。原因见日志：whale logs")
		case o.Manual:
			styled(term.Plain, "后台服务", "没有安装（按你的要求）")
		// The machine's service comes with the package and stays where it is:
		// what "whale start" does to it is switch it on, not install it.
		case o.Stopped && o.Agent.Scope == "system":
			styled(term.Warn, "后台服务", "已经停掉，开机不会自动启动。whale start 会重新启用并启动")
		case o.Stopped:
			styled(term.Warn, "后台服务", "已经停掉，不会自动启动。whale start 会重新安装并启动")
		case o.Agent.Scope == "system":
			styled(term.Warn, "后台服务", "没有启用（whale start 会启用并启动）")
		default:
			styled(term.Warn, "后台服务", "没有安装（whale start 会安装并启动）")
		}
		// Wherever a service is installed, however it is doing: when something
		// is wrong, this is where to look.
		if o.Agent.Installed && o.Log != "" {
			line("日志    ", o.Log)
		}
	}
	if len(o.Services) == 0 {
		styled(term.Plain, "服务    ", "还没有。添加一个：whale service add <模板> [端口]，例如 whale service add ssh。模板见 whale service templates")
	}
	inner := func(k, v string) { line("        ", p.Dim(k)+"  "+v) }
	for _, v := range o.Services {
		how := "（" + v.Proto
		if v.Mode != "" {
			how += "，" + ModeText(v.Mode)
		}
		line("服务    ", p.Bold(v.Name)+how+"）")
		if !o.SignedOut {
			inner("状态", p.Lead(StateStyle(v), StateText(v)))
		}
		if v.Target != "" {
			to := v.Target
			if v.AllowLAN {
				to += "（局域网目标）"
			}
			inner("目标", to)
		}
		if v.Address != "" {
			inner("地址", p.Accent(platform.Plain(v.Address)))
		}
		if v.Trouble != "" {
			inner("最近", v.Trouble)
		}
		if v.Streams > 0 || v.Up+v.Down > 0 {
			inner("流量", fmt.Sprintf("收 %s，发 %s，共 %d 次连接", Size(v.Up), Size(v.Down), v.Streams))
		}
		if v.Direct > 0 {
			inner("直连", fmt.Sprintf("有 %d 台电脑正和它直连，它们之间的数据不经过中继，也不计入上面的流量和额度", v.Direct))
		}
	}
	if o.Direct == "off" && !o.SignedOut {
		styled(term.Plain, "直连    ", "已关闭：whale.yaml 里写了 direct: off，这台电脑和别的电脑之间的数据都经中继")
	}
	if u := o.Usage; u != nil {
		if u.Plan != "" {
			lasts := "长期有效"
			if t, e := time.Parse(time.RFC3339, u.Until); e == nil {
				lasts = "到 " + t.Local().Format("2006-01-02") + " 为止"
			}
			line("套餐    ", platform.Plain(u.Plan)+"，"+lasts)
		}
		if text := u.words(); text != "" {
			line("额度    ", text)
		}
	}
	if o.SignedOut {
		if o.Agent.Scope == "system" && platform.Administrator("") != "" {
			styled(term.Plain, "提示    ", "这是系统级的后台服务：上面提到的 whale 命令要在前面加 sudo")
		}
		return
	}
	switch o.Awake {
	case "mains":
		styled(term.Plain, "睡眠    ", "接着电源时不闲置睡眠；用电池时只在开着盖子、有人连接的时候保持唤醒。用电池并且合上盖子，或者电量不到 "+strconv.Itoa(power.LowBattery)+"% 时，这个程序不拦着电脑睡眠。接着电源时也允许睡眠：whale login --allow-sleep")
	case "never":
		styled(term.Plain, "睡眠    ", "允许闲置睡眠（睡着后连不上，唤醒后自动接上）。要保持唤醒：whale login --allow-sleep=false")
	}
	if o.Certificate != "" {
		if o.Expired {
			styled(term.Bad, "证书    ", o.Certificate+" 已经过期。后台服务会自动向门户续期；一直没有恢复的话，运行 whale login")
		} else {
			styled(term.Plain, "证书    ", o.Certificate+" 到期，到期前自动续期")
		}
	}
	switch {
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.Managed != "":
		styled(term.Accent, "更新    ", "有新版本 "+o.Offered+"。"+platform.UpgradeWith(o.Managed))
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.Skipped == o.Offered:
		styled(term.Warn, "更新    ", "有新版本 "+o.Offered+"，但它在这台电脑上没有通过检查，已跳过，不再自动安装。可以运行 whale update 再试一次")
	case o.Offered != "" && version.Newer(o.Offered, o.Version) && o.AutoUpdate:
		styled(term.Accent, "更新    ", "有新版本 "+o.Offered+"，空闲时自动安装（或运行 whale update）")
	case o.Offered != "" && version.Newer(o.Offered, o.Version):
		styled(term.Accent, "更新    ", "有新版本 "+o.Offered+"：whale update")
	}
	// One remark for all the commands named above, where they take a word in
	// front that the lines themselves do not carry.
	if o.Agent.Scope == "system" && platform.Administrator("") != "" {
		styled(term.Plain, "提示    ", "这是系统级的后台服务：上面提到的 whale 命令要在前面加 sudo")
	}
}
