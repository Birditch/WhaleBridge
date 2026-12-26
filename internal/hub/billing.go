package hub

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"whalebridge/internal/epay"
	"whalebridge/internal/tunnel"
)

// An order is written down before anybody is sent to pay, and becomes a plan
// or a pack only when the payment gateway says, with its signature, that the
// money for exactly this order has arrived. That report can come more than
// once and from two directions, the gateway's own call and the person's
// browser coming back: whichever is first gives what was bought, once.

const (
	orderPending = "pending"
	orderPaid    = "paid"

	mostMonths = 36
)

func limitsView(l Limits) map[string]any {
	return map[string]any{"devices": l.Devices, "services": l.Services, "keys": l.Keys, "streams": l.Streams, "quota": l.Quota, "rate": l.Rate}
}

// planView is the plan an account holds now, nil without one.
func planView(cfg *hubSettings, u *hubUser, now time.Time) any {
	p := cfg.planOf(u, now)
	if p == nil {
		return nil
	}
	view := map[string]any{"id": p.ID, "name": p.Name}
	if !u.PlanUntil.IsZero() {
		view["until"] = tunnel.Stamp(u.PlanUntil)
	}
	return view
}

// An order holds what was bought as it stood when the order was made: the
// price, and for a pack how much traffic and for how long. What hub.yaml
// says later does not change what somebody has already been sent to pay for.
type order struct {
	ID, Kind, Product, Title, Channel, Status, Trade string
	User, Months, Bytes, Days, Amount                int64
	Created, Paid                                    time.Time
}

func (o *order) view() map[string]any {
	v := map[string]any{"id": o.ID, "kind": o.Kind, "product": o.Product, "title": o.Title, "months": o.Months, "amount": epay.Yuan(o.Amount),
		"channel": o.Channel, "status": o.Status, "created": tunnel.Stamp(o.Created)}
	if !o.Paid.IsZero() {
		v["paid"] = tunnel.Stamp(o.Paid)
	}
	if o.Kind == "pack" {
		v["bytes"], v["days"] = o.Bytes, o.Days
	}
	return v
}

const orderColumns = "id, uid, kind, product, title, months, bytes, days, amount, channel, status, trade, created, paid"

func scanOrder(scan func(...any) error) (*order, error) {
	o := &order{}
	var created, paid int64
	if e := scan(&o.ID, &o.User, &o.Kind, &o.Product, &o.Title, &o.Months, &o.Bytes, &o.Days, &o.Amount, &o.Channel, &o.Status, &o.Trade, &created, &paid); e != nil {
		return nil, e
	}
	o.Created = time.Unix(created, 0).UTC()
	if paid != 0 {
		o.Paid = time.Unix(paid, 0).UTC()
	}
	return o, nil
}

func (h *Hub) selectOrders(which string, args ...any) ([]*order, error) {
	list := []*order{}
	e := h.Store.rows(func(r *sql.Rows) error {
		o, e := scanOrder(r.Scan)
		list = append(list, o)
		return e
	}, "SELECT "+orderColumns+" FROM wb_orders WHERE "+which, args...)
	return list, e
}

func (h *Hub) orders(query string, args ...any) ([]any, error) {
	list := []any{}
	e := h.Store.rows(func(r *sql.Rows) error {
		o, e := scanOrder(r.Scan)
		if e == nil {
			list = append(list, o.view())
		}
		return e
	}, query, args...)
	return list, e
}

// billing tells an account what it holds and what it could buy.
func (c *hubCall) billing() {
	h, cfg, now := c.h, c.cfg, time.Now()
	h.Mu.RLock()
	u := *c.user
	if live := h.Users[u.ID]; live != nil {
		u = *live
	}
	packs := []any{}
	for _, p := range h.packs[u.ID] {
		if p.left(now) > 0 {
			packs = append(packs, map[string]any{"bytes": p.Bytes, "used": p.Used, "expires": tunnel.Stamp(p.Expires)})
		}
	}
	h.Mu.RUnlock()
	plans, offers := []any{}, []any{}
	for _, p := range cfg.Billing.Plans {
		plans = append(plans, map[string]any{"id": p.ID, "name": p.Name, "note": p.Note, "price": epay.Yuan(p.fen), "limits": limitsView(p.Limits.onto(cfg.Limits))})
	}
	for _, p := range cfg.Billing.Packs {
		offers = append(offers, map[string]any{"id": p.ID, "name": p.Name, "note": p.Note, "price": epay.Yuan(p.fen), "bytes": p.Bytes, "days": p.Days})
	}
	recent, e := h.orders("SELECT "+orderColumns+" FROM wb_orders WHERE uid = ? ORDER BY created DESC, id DESC LIMIT 20", u.ID)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	channels := []string{}
	if cfg.pay != nil {
		channels = cfg.Billing.Epay.Channels
	}
	c.json(200, map[string]any{"open": cfg.pay != nil, "channels": channels, "plans": plans, "offers": offers,
		"plan": planView(cfg, &u, now), "limits": limitsView(cfg.allowance(&u, now)), "base": limitsView(cfg.Limits),
		"packs": packs, "orders": recent, "mostMonths": mostMonths})
}

// buy writes an order down and answers with where to pay for it.
func (c *hubCall) buy() {
	var in struct {
		Product string `json:"product"`
		Months  int64  `json:"months"`
		Channel string `json:"channel"`
	}
	if !c.body(&in) {
		return
	}
	h, cfg, now := c.h, c.cfg, time.Now().UTC()
	if cfg.pay == nil {
		c.fail(refusal(409, "closed", "这个门户没有开通购买。"))
		return
	}
	o := &order{User: c.user.ID, Product: in.Product, Channel: in.Channel, Status: orderPending, Created: now.Truncate(time.Second), Months: 1}
	plan, pack := cfg.plan(in.Product), cfg.pack(in.Product)
	switch {
	case !validChannel.MatchString(in.Channel) || !contains(cfg.Billing.Epay.Channels, in.Channel):
		c.fail(refusal(422, "invalid", "请选择一种支付方式。"))
		return
	case plan != nil:
		if in.Months < 1 || in.Months > mostMonths {
			c.fail(refusal(422, "invalid", fmt.Sprintf("一次可以买 1 到 %d 个月。", mostMonths)))
			return
		}
		h.Mu.RLock()
		live := h.Users[c.user.ID]
		forever := live != nil && live.Plan == plan.ID && live.PlanUntil.IsZero()
		h.Mu.RUnlock()
		if forever {
			c.fail(refusal(409, "conflict", "你已经长期拥有“"+plan.Name+"”，不需要再买。"))
			return
		}
		o.Kind, o.Months, o.Amount, o.Title = "plan", in.Months, plan.fen*in.Months, fmt.Sprintf("%s %d 个月", plan.Name, in.Months)
	case pack != nil:
		o.Kind, o.Amount, o.Title, o.Bytes, o.Days = "pack", pack.fen, pack.Name, pack.Bytes, int64(pack.Days)
	default:
		c.fail(refusal(404, "not_found", "没有这个套餐或流量包，可能已经下架。请刷新页面。"))
		return
	}
	if !h.Meter.Allow("order/"+strconv.FormatInt(c.user.ID, 10), 12, time.Hour) {
		c.fail(refusal(429, "rate_limited", "下单过于频繁，请稍后再试。"))
		return
	}
	// The time to the millisecond comes first, so that orders sort by their
	// number in the order they were made, also those of the same second.
	o.ID = "wb" + now.Format("20060102150405") + fmt.Sprintf("%03d", now.Nanosecond()/1e6) + serial(3)
	link, e := cfg.pay.PayURL(epay.Order{ID: o.ID, Channel: o.Channel, Title: o.Title, Fen: o.Amount,
		Notify: cfg.Origin + "/api/v1/billing/epay/notify", Return: cfg.Origin + "/billing/return"}, now)
	if e != nil {
		c.fail(errUnavailable)
		return
	}
	if h.Store.Exec("INSERT INTO wb_orders ("+orderColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 0)",
		o.ID, o.User, o.Kind, o.Product, o.Title, o.Months, o.Bytes, o.Days, o.Amount, o.Channel, o.Status, o.Created.Unix()) != nil {
		c.fail(errUnavailable)
		return
	}
	h.Audit(c.user.ID, "order.create", o.ID+" "+o.Product, o.Title, c.from)
	c.json(201, map[string]any{"order": o.view(), "pay": link})
}

// serial is a random number in hexadecimal: only letters and digits, which
// is all a gateway is sure to accept in an order number.
func serial(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// orderState answers the page a person comes back to after paying.
func (c *hubCall) orderState() {
	o, e := scanOrder(func(dest ...any) error {
		return c.h.Store.Row(dest, "SELECT "+orderColumns+" FROM wb_orders WHERE id = ? AND uid = ?", c.r.PathValue("id"), c.user.ID)
	})
	switch {
	case errors.Is(e, sql.ErrNoRows):
		c.fail(refusal(404, "not_found", "没有这个订单。"))
	case e != nil:
		c.fail(errUnavailable)
	default:
		c.json(200, o.view())
	}
}

var (
	errNoOrder  = errors.New("没有这个订单")
	errMismatch = errors.New("金额和订单不符")
)

// settle gives what a paid order bought, once: the order changes from
// waiting to paid in the same change that hands out the plan or the pack.
func (h *Hub) settle(n epay.Notice, origin string) error {
	h.Wmu.Lock()
	defer h.Wmu.Unlock()
	o, e := scanOrder(func(dest ...any) error {
		return h.Store.Row(dest, "SELECT "+orderColumns+" FROM wb_orders WHERE id = ?", n.Order)
	})
	switch {
	case errors.Is(e, sql.ErrNoRows):
		return errNoOrder
	case e != nil:
		return e
	case o.Amount != n.Fen:
		return errMismatch
	case o.Status == orderPaid:
		return nil
	}
	cfg, now := h.Cfg.Load(), time.Now().UTC().Truncate(time.Second)
	h.Mu.RLock()
	u := h.Users[o.User]
	var was hubUser
	if u != nil {
		was = *u
	}
	h.Mu.RUnlock()
	if u == nil {
		return errNoOrder
	}
	var until time.Time
	var pack *trafficPack
	switch o.Kind {
	case "plan":
		until = extended(cfg, &was, o.Product, int(o.Months), now)
	case "pack":
		// What the order says, not what hub.yaml says now: the pack may have
		// been changed or taken off the list since, and the money has arrived
		// for the one that was shown.
		pack = &trafficPack{ID: "pk" + serial(8), User: o.User, Bytes: o.Bytes, Created: now, Expires: now.AddDate(0, 0, int(o.Days)), Source: o.ID}
	default:
		return errNoOrder
	}
	if e := h.Store.tx(func(run func(string, ...any) error) error {
		if e := run("UPDATE wb_orders SET status = ?, trade = ?, paid = ? WHERE id = ?", orderPaid, n.Trade, now.Unix(), o.ID); e != nil {
			return e
		}
		if pack != nil {
			return run("INSERT INTO wb_packs (id, uid, bytes, used, created, expires, source) VALUES (?, ?, ?, 0, ?, ?, ?)",
				pack.ID, pack.User, pack.Bytes, pack.Created.Unix(), pack.Expires.Unix(), pack.Source)
		}
		return h.saveAccount(run, o.User, o.Product, until, was.Own, was.Note)
	}); e != nil {
		return e
	}
	h.Mu.Lock()
	if pack != nil {
		h.keep(pack)
	} else {
		u.Plan, u.PlanUntil = o.Product, until
	}
	delete(h.capped, o.User)
	h.Mu.Unlock()
	h.Audit(o.User, "order.paid", o.ID+" "+o.Product+" "+epay.Yuan(o.Amount), o.Title, origin)
	if h.svc != nil {
		h.svc.Journal.Add("info", "", "", "order_paid", "订单 "+o.ID+" 已付款："+o.Title)
		// The plan is written on the account all the same. It gives nothing
		// until hub.yaml lists it again, and somebody has paid for it.
		if pack == nil && cfg.plan(o.Product) == nil {
			h.svc.Journal.Add("warn", "", "", "plan_missing", "订单 "+o.ID+" 买的套餐 "+o.Product+" 已经不在 hub.yaml 里：钱已收到，套餐记在了账号上，但要等 hub.yaml 里重新有它才起作用")
		}
	}
	return nil
}

// saveAccount writes what an account holds beyond the limits of everybody.
func (h *Hub) saveAccount(run func(string, ...any) error, uid int64, plan string, until time.Time, own *Grant, note string) error {
	stamp, text := int64(0), ""
	if !until.IsZero() {
		stamp = until.Unix()
	}
	if !own.empty() {
		raw, e := json.Marshal(own)
		if e != nil {
			return e
		}
		text = string(raw)
	}
	return run(`INSERT INTO wb_accounts (uid, plan, plan_until, own, note) VALUES (?, ?, ?, ?, ?)
 ON CONFLICT (uid) DO UPDATE SET plan = excluded.plan, plan_until = excluded.plan_until, own = excluded.own, note = excluded.note`, uid, plan, stamp, text, note)
}

// extended is when a plan ends after so many more months of it were bought.
// More of the plan an account holds is added to its end. Another plan starts
// now, and what was left of the old one is carried over at its worth: ten
// days of a plan that costs half as much count as five of the new one.
func extended(cfg *hubSettings, u *hubUser, plan string, months int, now time.Time) time.Time {
	from := now
	if held := cfg.planOf(u, now); held != nil && !u.PlanUntil.IsZero() {
		left := u.PlanUntil.Sub(now)
		if held.ID == plan {
			from = u.PlanUntil
		} else if next := cfg.plan(plan); next != nil && next.fen > 0 {
			from = now.Add(time.Duration(int64(left/time.Second)*held.fen/next.fen) * time.Second)
		}
	}
	return from.AddDate(0, months, 0)
}

// reported takes what the gateway says about a trade, from its own call or
// from the browser it sends back, and reports whether it is to be believed
// and whether the order is settled.
func (c *hubCall) reported(q url.Values) (n epay.Notice, believed, settled bool) {
	n, e := c.cfg.pay.Verify(q, time.Now())
	if e != nil {
		return n, false, false
	}
	if !n.Paid {
		return n, true, false
	}
	if e := c.h.settle(n, c.from); e != nil {
		if c.h.svc != nil {
			c.h.svc.Journal.Add("warn", "", "", "order_unsettled", "支付平台通知订单 "+n.Order+" 已付款，但没能入账："+e.Error())
		}
		return n, true, false
	}
	return n, true, true
}

// epayNotify is where the gateway reports a payment, server to server. It
// reads the answer as plain text: success, or anything else to try again.
func (c *hubCall) epayNotify() {
	say := func(status int, text string) {
		c.w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.w.WriteHeader(status)
		_, _ = c.w.Write([]byte(text))
	}
	if c.cfg.pay == nil {
		say(404, "fail")
		return
	}
	if !c.h.Meter.Allow("notify/"+c.bucket, 120, time.Minute) {
		say(429, "fail")
		return
	}
	q := c.r.URL.Query()
	if c.r.Method == http.MethodPost {
		c.r.Body = http.MaxBytesReader(c.w, c.r.Body, 64<<10)
		if c.r.ParseForm() != nil {
			say(400, "fail")
			return
		}
		q = c.r.Form
	}
	n, believed, settled := c.reported(q)
	switch {
	case !believed:
		say(400, "fail")
	case n.Paid && !settled:
		say(500, "fail")
	default:
		say(200, "success")
	}
}

// epayReturn is where the gateway sends a person after they paid. Whatever
// the address carries, they end up on the page of their plan, which shows
// what the order came to.
func (c *hubCall) epayReturn() {
	at := "/app#/billing"
	if c.cfg.pay != nil {
		if n, believed, _ := c.reported(c.r.URL.Query()); believed {
			at += "?order=" + url.QueryEscape(n.Order)
		}
	}
	http.Redirect(c.w, c.r, at, http.StatusSeeOther)
}
