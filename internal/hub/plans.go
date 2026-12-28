package hub

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"whalebridge/internal/epay"
	"whalebridge/internal/tunnel"
)

// What an account may hold and use is settled in three steps: hub.yaml gives
// everybody the same, a plan the account holds changes some of it while the
// plan lasts, and an administrator can set any of it for one account alone.
// Traffic packs and annual device slot packs stand apart from the three:
// traffic packs are used once the month's allowance is gone (and carry over
// until they expire), while device packs stack extra device slots on top of
// the account's limit until their annual term expires.

// Grant names the limits that differ from what everybody has. One it does
// not name stays as it is.
type Grant struct {
	Devices  *int   `json:"devices,omitempty" yaml:",omitempty"`
	Services *int   `json:"services,omitempty" yaml:",omitempty"`
	Keys     *int   `json:"keys,omitempty" yaml:",omitempty"`
	Streams  *int   `json:"streams,omitempty" yaml:",omitempty"`
	Quota    *int64 `json:"quota,omitempty" yaml:",omitempty"` // 0 lifts the limit
	Rate     *int64 `json:"rate,omitempty" yaml:",omitempty"`  // 0 leaves it to the relay
}

func (g *Grant) empty() bool {
	return g == nil || g.Devices == nil && g.Services == nil && g.Keys == nil && g.Streams == nil && g.Quota == nil && g.Rate == nil
}

// valid holds a grant to the bounds hub.yaml holds its own limits to.
func (g *Grant) valid() bool {
	within := func(v *int, most int) bool { return v == nil || *v >= 1 && *v <= most }
	return g == nil || within(g.Devices, 1000) && within(g.Services, 64) && within(g.Keys, 100) && within(g.Streams, 4096) &&
		(g.Quota == nil || *g.Quota >= 0) && (g.Rate == nil || *g.Rate == 0 || *g.Rate >= 4096)
}

// onto returns the limits with what the grant names put in their place.
func (g *Grant) onto(l Limits) Limits {
	if g == nil {
		return l
	}
	if g.Devices != nil {
		l.Devices = *g.Devices
	}
	if g.Services != nil {
		l.Services = *g.Services
	}
	if g.Keys != nil {
		l.Keys = *g.Keys
	}
	if g.Streams != nil {
		l.Streams = *g.Streams
	}
	if g.Quota != nil {
		l.Quota = *g.Quota
	}
	if g.Rate != nil {
		l.Rate = *g.Rate
	}
	return l
}

// BillingConfig is what a hub offers beyond what every account gets, and how
// it is paid for. Plans, annual device packs, and traffic packs can be listed
// without a payment gateway: an administrator then gives them out by hand.
type BillingConfig struct {
	Epay    EpayConfig    `yaml:",omitempty"`
	Plans   []Plan        `yaml:",omitempty"`
	Devices []DeviceOffer `yaml:",omitempty"`
	Packs   []Pack        `yaml:",omitempty"`
}

// EpayConfig names the payment gateway. Its two keys are in files beside
// hub.yaml: epay.key, this merchant's private key, and epay.pub, the
// gateway's public key.
type EpayConfig struct {
	URL      string   `yaml:",omitempty"`
	PID      string   `yaml:"pid,omitempty"`
	Channels []string `yaml:",omitempty"` // ways of paying to offer, alipay and wxpay when none is named
}

// Plan changes an account's limits for as long as it is paid for, by the month.
type Plan struct {
	ID     string
	Name   string
	Note   string `yaml:",omitempty"`
	Price  string // yuan for one month
	Limits Grant
	fen    int64
}

// DeviceOffer is extra device slots bought by the year: stacked on top of the
// account's device limit while valid.
type DeviceOffer struct {
	ID    string
	Name  string
	Note  string `yaml:",omitempty"`
	Price string // yuan for one year
	Count int    // extra device slots per unit (1..500)
	Days  int    `yaml:",omitempty"` // validity days per year, default 365
	fen   int64
}

// Pack is traffic bought once: used after the month's allowance, until it is
// gone or its days are over.
type Pack struct {
	ID    string
	Name  string
	Note  string `yaml:",omitempty"`
	Price string
	Bytes int64
	Days  int
	fen   int64
}

var (
	validProduct = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)
	validChannel = regexp.MustCompile(`^[a-z][a-z0-9]{1,15}$`)
)

// label reports whether a text can stand as a short name on a page.
func label(text string, most int) bool {
	return text == strings.TrimSpace(text) && utf8.RuneCountInString(text) <= most && !strings.ContainsFunc(text, unicode.IsControl)
}

// check validates the catalogue and fills in the prices.
func (b *BillingConfig) check() error {
	seen := map[string]bool{}
	product := func(id, name, note, price string) (int64, error) {
		fen, ok := epay.Fen(price)
		switch {
		case !validProduct.MatchString(id) || seen[id]:
			return 0, errors.New("hub.yaml billing 里每个套餐、设备扩容包和流量包要有一个不重复的 id：小写字母、数字和连字符，最多 24 个")
		case name == "" || !label(name, 40) || !label(note, 120):
			return 0, errors.New("hub.yaml billing 的 " + id + " 请填写 name（最多 40 个字），note 最多 120 个字")
		case !ok || fen < 1 || fen > 9_999_999:
			return 0, errors.New("hub.yaml billing 的 " + id + " 请填写 price：以元为单位，最多两位小数，例如 9.90")
		}
		seen[id] = true
		return fen, nil
	}
	for i := range b.Plans {
		p := &b.Plans[i]
		var e error
		if p.fen, e = product(p.ID, p.Name, p.Note, p.Price); e != nil {
			return e
		}
		if p.Limits.empty() || !p.Limits.valid() {
			return errors.New("hub.yaml billing 的套餐 " + p.ID + " 请在 limits 里写它改变的额度：devices 1..1000、services 1..64、keys 1..100、streams 1..4096、quota 和 rate 同上面的 limits")
		}
	}
	for i := range b.Devices {
		d := &b.Devices[i]
		var e error
		if d.fen, e = product(d.ID, d.Name, d.Note, d.Price); e != nil {
			return e
		}
		if d.Days == 0 {
			d.Days = 365
		}
		if d.Count < 1 || d.Count > 500 || d.Days < 1 || d.Days > 3650 {
			return errors.New("hub.yaml billing 的设备扩容包 " + d.ID + " 请填写 count（增加设备数，1..500）和 days（每年有效天数，默认 365，1..3650）")
		}
	}
	for i := range b.Packs {
		p := &b.Packs[i]
		var e error
		if p.fen, e = product(p.ID, p.Name, p.Note, p.Price); e != nil {
			return e
		}
		if p.Bytes < 1<<20 || p.Days < 1 || p.Days > 3650 {
			return errors.New("hub.yaml billing 的流量包 " + p.ID + " 请填写 bytes（字节数，至少 1 MiB）和 days（有效天数，1..3650）")
		}
	}
	if len(b.Epay.Channels) == 0 {
		b.Epay.Channels = []string{"alipay", "wxpay"}
	}
	for i, c := range b.Epay.Channels {
		if !validChannel.MatchString(c) || slices.Contains(b.Epay.Channels[:i], c) {
			return errors.New("hub.yaml billing.epay.channels 请填写支付平台开通的支付方式，例如 alipay、wxpay")
		}
	}
	return nil
}

// Shop says what this hub has on offer: how many plans and add-on packs
// hub.yaml lists, and whether they can be paid for here.
func (s *hubSettings) Shop() (open bool, plans, packs int) {
	return s.pay != nil, len(s.Billing.Plans), len(s.Billing.Packs) + len(s.Billing.Devices)
}

func (s *hubSettings) plan(id string) *Plan {
	for i := range s.Billing.Plans {
		if s.Billing.Plans[i].ID == id {
			return &s.Billing.Plans[i]
		}
	}
	return nil
}

func (s *hubSettings) deviceOffer(id string) *DeviceOffer {
	for i := range s.Billing.Devices {
		if s.Billing.Devices[i].ID == id {
			return &s.Billing.Devices[i]
		}
	}
	return nil
}

func (s *hubSettings) pack(id string) *Pack {
	for i := range s.Billing.Packs {
		if s.Billing.Packs[i].ID == id {
			return &s.Billing.Packs[i]
		}
	}
	return nil
}

// planOf is the plan an account holds at a moment, nil without one. A plan
// with no end was given by an administrator. One that hub.yaml no longer
// lists gives nothing.
func (s *hubSettings) planOf(u *hubUser, now time.Time) *Plan {
	if u.Plan == "" || !u.PlanUntil.IsZero() && !now.Before(u.PlanUntil) {
		return nil
	}
	return s.plan(u.Plan)
}

// allowance is what an account may hold and use at a moment from base limits,
// its monthly plan, and per-account overrides. The caller holds mu, or has a
// copy of the user.
func (s *hubSettings) allowance(u *hubUser, now time.Time) Limits {
	l := s.Limits
	if p := s.planOf(u, now); p != nil {
		l = p.Limits.onto(l)
	}
	return u.Own.onto(l)
}

// effectiveLimits is allowance plus any active annual device slot packs.
// The caller holds mu.
func (h *Hub) effectiveLimits(cfg *hubSettings, u *hubUser, now time.Time) Limits {
	l := cfg.allowance(u, now)
	l.Devices += h.extraDevices(u.ID, now)
	return l
}

// allowed is the allowance of the account a route belongs to: a service's,
// or the one a device says it is there on.
func (h *Hub) allowed(route string) Limits {
	cfg := h.Cfg.Load()
	h.Mu.RLock()
	defer h.Mu.RUnlock()
	var uid int64
	if s := h.Services[route]; s != nil {
		uid = s.User
	} else if d := h.Devices[route]; d != nil {
		uid = d.User
	}
	if u := h.Users[uid]; u != nil {
		return h.effectiveLimits(cfg, u, time.Now())
	}
	return cfg.Limits
}

// trafficPack is traffic an account holds beyond its month's allowance.
type trafficPack struct {
	ID      string
	User    int64
	Bytes   int64
	Used    int64
	Created time.Time
	Expires time.Time
	Source  string // the order that paid for it, or admin
}

func (p *trafficPack) left(now time.Time) int64 {
	if !now.Before(p.Expires) || p.Used >= p.Bytes {
		return 0
	}
	return p.Bytes - p.Used
}

// spare is what an account's packs still hold. The caller holds mu.
func (h *Hub) spare(uid int64, now time.Time) (n int64) {
	for _, p := range h.packs[uid] {
		n += p.left(now)
	}
	return n
}

// packViews lists the packs of an account that have not run out of time, as
// whoever runs the hub sees them. The caller holds mu.
func (h *Hub) packViews(uid int64, now time.Time) []any {
	list := []any{}
	for _, p := range h.packs[uid] {
		if now.Before(p.Expires) {
			list = append(list, map[string]any{"id": p.ID, "bytes": p.Bytes, "used": p.Used, "expires": tunnel.Stamp(p.Expires), "source": p.Source})
		}
	}
	return list
}

// draw takes traffic out of an account's packs, from the one that ends
// soonest first, and returns the packs it changed. What the packs do not
// hold is not taken from anywhere. The caller holds mu for writing.
func (h *Hub) draw(uid, n int64, now time.Time) (changed []*trafficPack) {
	for _, p := range h.packs[uid] {
		take := min(n, p.left(now))
		if take <= 0 {
			continue
		}
		p.Used += take
		n -= take
		changed = append(changed, p)
	}
	return changed
}

// keep puts a pack among its account's, soonest to end first. The caller
// holds mu for writing.
func (h *Hub) keep(p *trafficPack) {
	list := append(h.packs[p.User], p)
	slices.SortStableFunc(list, func(a, b *trafficPack) int { return a.Expires.Compare(b.Expires) })
	h.packs[p.User] = list
}

// devicePack is extra device slots an account holds beyond its base/plan limit,
// billed by the year.
type devicePack struct {
	ID      string
	User    int64
	Count   int
	Created time.Time
	Expires time.Time
	Source  string // the order that paid for it, or admin
}

func (p *devicePack) active(now time.Time) bool {
	return now.Before(p.Expires) && p.Count > 0
}

// extraDevices returns the total active extra device slots for an account.
// The caller holds mu.
func (h *Hub) extraDevices(uid int64, now time.Time) (n int) {
	for _, p := range h.devicePacks[uid] {
		if p.active(now) {
			n += p.Count
		}
	}
	return n
}

// devicePackViews lists the active annual device slot packs of an account.
// The caller holds mu.
func (h *Hub) devicePackViews(uid int64, now time.Time) []any {
	list := []any{}
	for _, p := range h.devicePacks[uid] {
		if p.active(now) {
			list = append(list, map[string]any{"id": p.ID, "count": p.Count, "expires": tunnel.Stamp(p.Expires), "source": p.Source})
		}
	}
	return list
}

// keepDevicePack puts a device slot pack among its account's, soonest to end first.
// The caller holds mu for writing.
func (h *Hub) keepDevicePack(p *devicePack) {
	list := append(h.devicePacks[p.User], p)
	slices.SortStableFunc(list, func(a, b *devicePack) int { return a.Expires.Compare(b.Expires) })
	h.devicePacks[p.User] = list
}
