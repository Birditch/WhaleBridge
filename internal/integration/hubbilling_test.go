package integration

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"whalebridge/internal/epay"
	"whalebridge/internal/hub"
	"whalebridge/internal/wire"
)

// shop is a hub that sells. The payment gateway is played by the test: it
// holds the key the gateway signs with, and the hub was given the other half.
// No real gateway is spoken to and no real merchant's key is used.
type shop struct {
	*hubRig
	platform *rsa.PrivateKey // what the gateway signs its reports with
	merchant *rsa.PublicKey  // what the hub's orders are signed for
}

const shopGateway = "http://127.0.0.1:9/"

func gib(n int64) *int64 { v := n << 30; return &v }

func count(n int) *int { return &n }

// shopStage starts a hub where every account may have one device and move
// one mebibyte a month, and can buy more.
func shopStage(t *testing.T, tune func(*hub.Config)) *shop {
	t.Helper()
	s := &shop{hubRig: hubStage(t, func(c *hub.Config) {
		c.Limits.Devices, c.Limits.Quota = 1, 1<<20
		if tune != nil {
			tune(c)
		}
	})}
	platform, e := rsa.GenerateKey(rand.Reader, 2048)
	must(t, e)
	merchant, e := rsa.GenerateKey(rand.Reader, 2048)
	must(t, e)
	s.platform, s.merchant = platform, &merchant.PublicKey
	dir := filepath.Join(s.root, "kit", "relay")
	public, e := x509.MarshalPKIXPublicKey(&platform.PublicKey)
	must(t, e)
	private, e := x509.MarshalPKCS8PrivateKey(merchant)
	must(t, e)
	// One as the bare base64 a gateway's pages show, one as a PEM file.
	must(t, os.WriteFile(filepath.Join(dir, "epay.pub"), []byte(base64.StdEncoding.EncodeToString(public)+"\n"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "epay.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600))
	s.reconfigure(func(c *hub.Config) {
		c.Billing.Epay.URL, c.Billing.Epay.PID = shopGateway, "1001"
		c.Billing.Plans = []hub.Plan{
			{ID: "plus", Name: "进阶版", Price: "9.90", Limits: hub.Grant{Devices: count(3), Quota: gib(50)}},
			{ID: "pro", Name: "专业版", Price: "19.80", Limits: hub.Grant{Devices: count(10), Quota: gib(0)}},
		}
		c.Billing.Devices = []hub.DeviceOffer{
			{ID: "dev2", Name: "+2 台设备（年付）", Price: "24.00", Count: 2, Days: 365},
		}
		c.Billing.Packs = []hub.Pack{{ID: "p2", Name: "2 MB 流量包", Price: "5.00", Bytes: 2 << 20, Days: 30}}
	})
	return s
}

// order has an account ask to buy something, and returns the order's number
// and the fields of the address it is sent to in order to pay.
func (s *shop) order(b *http.Client, product string, months int) (id string, fields url.Values) {
	s.t.Helper()
	var out struct {
		Order struct{ ID, Status, Amount string }
		Pay   string
	}
	if code := s.do(b, "POST", "/api/v1/billing/orders", map[string]any{"product": product, "months": months, "channel": "alipay"}, &out); code != 201 {
		s.t.Fatalf("下单 %s 返回 %d", product, code)
	}
	u, e := url.Parse(out.Pay)
	must(s.t, e)
	if u.Scheme+"://"+u.Host+u.Path != shopGateway+"api/pay/submit" || out.Order.Status != "pending" {
		s.t.Fatalf("付款地址或订单状态不对：%s %+v", out.Pay, out.Order)
	}
	return out.Order.ID, u.Query()
}

// reports sends the hub what a gateway would after a payment, signed with the
// given key, and returns the hub's answer.
func (s *shop) reports(key *rsa.PrivateKey, fields map[string]string) (int, string) {
	s.t.Helper()
	if fields["timestamp"] == "" {
		fields["timestamp"] = strconv.FormatInt(time.Now().Unix(), 10)
	}
	digest := sha256.Sum256([]byte(epay.Content(fields)))
	sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	must(s.t, e)
	q := url.Values{"sign": {base64.StdEncoding.EncodeToString(sig)}, "sign_type": {"RSA"}}
	for k, v := range fields {
		q.Set(k, v)
	}
	res, e := http.Get(s.base + "/api/v1/billing/epay/notify?" + q.Encode())
	must(s.t, e)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// paid is the gateway's report that the money for an order has arrived.
func paid(order, money string) map[string]string {
	return map[string]string{"pid": "1001", "trade_no": "T" + order, "out_trade_no": order, "type": "alipay", "name": "x", "money": money, "trade_status": "TRADE_SUCCESS"}
}

type billingSeen struct {
	Open   bool
	Plan   *struct{ ID, Name, Until string }
	Limits struct {
		Devices int
		Quota   int64
	}
	Packs  []struct{ Bytes, Used int64 }
	Orders []struct{ ID, Status, Amount, Product string }
	Plans  []struct {
		ID, Price string
		Limits    struct{ Devices int }
	}
	Offers []struct {
		ID    string
		Bytes int64
	}
}

func (s *shop) holding(b *http.Client) (v billingSeen) {
	s.t.Helper()
	if code := s.do(b, "GET", "/api/v1/billing", nil, &v); code != 200 {
		s.t.Fatalf("读取套餐返回 %d", code)
	}
	return v
}

// A plan is given when the gateway says the money for that order arrived,
// and for nothing less: not for a report somebody else signed, not for
// another amount, and once however often the report comes.
func TestPlanIsGivenForExactlyWhatWasPaid(t *testing.T) {
	s := shopStage(t, nil)
	alice := browser()
	s.signIn(alice, 2001, "alice", "")
	key := s.newKey(alice, "enroll")
	home, e := s.device(key, "home", false)
	must(t, e)
	_, e = s.device(key, "laptop", false)
	refused(t, e, 409, "quota")
	before := s.holding(alice)
	if !before.Open || before.Plan != nil || before.Limits.Devices != 1 || len(before.Plans) != 2 || before.Plans[0].Price != "9.90" ||
		before.Plans[0].Limits.Devices != 3 || len(before.Offers) != 1 || before.Offers[0].Bytes != 2<<20 {
		t.Fatalf("买之前看到的不对：%+v", before)
	}

	id, pay := s.order(alice, "plus", 2)
	fields := map[string]string{}
	for k := range pay {
		fields[k] = pay.Get(k)
	}
	sig, e := base64.StdEncoding.DecodeString(fields["sign"])
	digest := sha256.Sum256([]byte(epay.Content(fields)))
	if e != nil || rsa.VerifyPKCS1v15(s.merchant, crypto.SHA256, digest[:], sig) != nil {
		t.Fatal("付款地址不是用商户私钥签的")
	}
	if fields["out_trade_no"] != id || fields["money"] != "19.80" || fields["pid"] != "1001" || fields["type"] != "alipay" ||
		fields["notify_url"] != s.base+"/api/v1/billing/epay/notify" || fields["return_url"] != s.base+"/billing/return" || !strings.Contains(fields["name"], "进阶版") {
		t.Fatalf("付款地址上的内容不对：%v", fields)
	}
	if strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyz") != "" {
		t.Fatalf("订单号应当只有字母和数字：%s", id)
	}

	// Nothing of this gives the plan.
	stranger, e := rsa.GenerateKey(rand.Reader, 2048)
	must(t, e)
	unpaid := paid(id, "19.80")
	unpaid["trade_status"] = "WAIT_BUYER_PAY"
	stale := paid(id, "19.80")
	stale["timestamp"] = strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	elsewhere := paid(id, "19.80")
	elsewhere["pid"] = "1002"
	for name, try := range map[string]func() (int, string){
		"别人签的通知":  func() (int, string) { return s.reports(stranger, paid(id, "19.80")) },
		"金额少了的通知": func() (int, string) { return s.reports(s.platform, paid(id, "0.01")) },
		"没有的订单":   func() (int, string) { return s.reports(s.platform, paid("wb00000000000000deadbeef00", "19.80")) },
		"过了时效的通知": func() (int, string) { return s.reports(s.platform, stale) },
		"别的商户的通知": func() (int, string) { return s.reports(s.platform, elsewhere) },
	} {
		if code, body := try(); code == 200 || body == "success" {
			t.Fatalf("%s 不应当被接受：%d %s", name, code, body)
		}
	}
	// A trade that is not paid yet is heard, and changes nothing.
	if code, body := s.reports(s.platform, unpaid); code != 200 || body != "success" {
		t.Fatalf("还没付款的通知应当被收下：%d %s", code, body)
	}
	if now := s.holding(alice); now.Plan != nil || now.Limits.Devices != 1 || now.Orders[0].Status != "pending" {
		t.Fatalf("这些通知之后不应当有套餐：%+v", now)
	}
	_, e = s.device(key, "laptop", false)
	refused(t, e, 409, "quota")

	// The gateway's own report does.
	if code, body := s.reports(s.platform, paid(id, "19.80")); code != 200 || body != "success" {
		t.Fatalf("平台的付款通知应当被接受：%d %s", code, body)
	}
	now := s.holding(alice)
	if now.Plan == nil || now.Plan.ID != "plus" || now.Limits.Devices != 3 || now.Limits.Quota != 50<<30 || now.Orders[0].Status != "paid" {
		t.Fatalf("付款之后应当有进阶版：%+v", now)
	}
	until, e := time.Parse(time.RFC3339, now.Plan.Until)
	if want := time.Now().AddDate(0, 2, 0); e != nil || until.Sub(want).Abs() > time.Minute {
		t.Fatalf("买了两个月，到期时间应当在两个月之后：%s", now.Plan.Until)
	}
	if _, e := s.device(key, "laptop", false); e != nil {
		t.Fatalf("有了套餐应当能登记第二台设备：%v", e)
	}
	// The computer itself is told the same as the page: "whale status" shows
	// the plan and what this account may use, not what everybody may.
	if v := s.seen(home); v.Plan == nil || v.Plan.Name != "进阶版" || v.Plan.Until != now.Plan.Until || v.Limits.Devices != 3 || v.Limits.Quota != 50<<30 {
		t.Fatalf("设备问到的套餐和额度不对：%+v %+v", v.Plan, v.Limits)
	}
	// The same report again, as gateways send it: taken, and nothing more given.
	if code, body := s.reports(s.platform, paid(id, "19.80")); code != 200 || body != "success" {
		t.Fatalf("重复的通知应当照样回答成功：%d %s", code, body)
	}
	if again := s.holding(alice); again.Plan.Until != now.Plan.Until {
		t.Fatalf("重复的通知把套餐又延长了：%s → %s", now.Plan.Until, again.Plan.Until)
	}

	// More of the same plan is added to its end.
	more, _ := s.order(alice, "plus", 1)
	if code, _ := s.reports(s.platform, paid(more, "9.90")); code != 200 {
		t.Fatalf("续费的通知返回 %d", code)
	}
	longer, e := time.Parse(time.RFC3339, s.holding(alice).Plan.Until)
	if want := until.AddDate(0, 1, 0); e != nil || longer.Sub(want).Abs() > time.Minute {
		t.Fatalf("续一个月应当接在原来的到期时间后面：%s，原来 %s", longer, until)
	}
	// Another plan starts now. What was left of the old one counts for what
	// it cost: three months of a plan at half the price are a month and a half.
	other, _ := s.order(alice, "pro", 1)
	if code, _ := s.reports(s.platform, paid(other, "19.80")); code != 200 {
		t.Fatalf("换套餐的通知返回 %d", code)
	}
	switched := s.holding(alice)
	end, e := time.Parse(time.RFC3339, switched.Plan.Until)
	left := time.Until(longer) / 2
	if want := time.Now().Add(left).AddDate(0, 1, 0); e != nil || switched.Plan.ID != "pro" || switched.Limits.Devices != 10 || switched.Limits.Quota != 0 || end.Sub(want).Abs() > time.Minute {
		t.Fatalf("换成专业版之后不对：%+v，到期应当在 %s 前后", switched, want)
	}

	// What was bought is still there after a restart, and the person coming
	// back from the gateway is sent to the page of their plan.
	s.restart(nil)
	if kept := s.holding(alice); kept.Plan == nil || kept.Plan.ID != "pro" || kept.Plan.Until != switched.Plan.Until || len(kept.Orders) != 3 {
		t.Fatalf("重启之后套餐和订单应当都在：%+v", kept)
	}
	res, e := alice.Get(s.base + "/billing/return?out_trade_no=" + id)
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 303 || res.Header.Get("Location") != "/app#/billing" {
		t.Fatalf("没有签名的回跳应当只是回到套餐页：%d %s", res.StatusCode, res.Header.Get("Location"))
	}
	// Whoever runs the hub sees the orders, and nobody else does.
	captain := browser()
	s.signIn(captain, 1, "captain", "")
	var all struct {
		Orders []struct {
			ID, Status, Trade string
			User              int64
		}
	}
	if code := s.do(captain, "GET", "/api/v1/admin/orders", nil, &all); code != 200 || len(all.Orders) != 3 || all.Orders[2].ID != id || all.Orders[2].Trade != "T"+id || all.Orders[2].User != 2001 {
		t.Fatalf("管理员应当看到三张订单：%d %+v", code, all)
	}
	if code := s.do(alice, "GET", "/api/v1/admin/orders", nil, nil); code != 403 {
		t.Fatalf("别人不应当看到订单列表：%d", code)
	}
	var one struct{ Status string }
	if code := s.do(alice, "GET", "/api/v1/billing/orders/"+id, nil, &one); code != 200 || one.Status != "paid" {
		t.Fatalf("自己的订单应当查得到：%d %+v", code, one)
	}
	bob := browser()
	s.signIn(bob, 2002, "bob", "")
	if code := s.do(bob, "GET", "/api/v1/billing/orders/"+id, nil, nil); code != 404 {
		t.Fatalf("别人的订单不应当查得到：%d", code)
	}
}

// An account that has used up its month goes on with a pack of traffic, and
// is shut out again when that is gone too.
func TestTrafficPackCarriesAnAccountPastItsMonth(t *testing.T) {
	s := shopStage(t, nil)
	alice := browser()
	s.signIn(alice, 2001, "alice", "")
	key := s.newKey(alice, "enroll")
	home, e := s.device(key, "home", false)
	must(t, e)
	added, e := s.offer(home, "tcp", "echo", "")
	must(t, e)
	route := added.Seen.ID
	s.run(home)
	s.ready(home, "echo")
	s.used(2001, 1<<20)
	s.said(home, route, wire.WhyQuota)

	id, pay := s.order(alice, "p2", 1)
	if pay.Get("money") != "5.00" {
		t.Fatalf("流量包的价钱不对：%s", pay.Get("money"))
	}
	// What was ordered is what is given, whatever hub.yaml says by the time
	// the money arrives: here the pack is no longer on the list at all.
	s.reconfigure(func(c *hub.Config) { c.Billing.Packs = nil })
	if got := s.holding(alice); len(got.Offers) != 0 {
		t.Fatalf("下架的流量包不应当还在卖：%+v", got.Offers)
	}
	if code, body := s.reports(s.platform, paid(id, "5.00")); code != 200 || body != "success" {
		t.Fatalf("流量包的付款通知返回 %d %s", code, body)
	}
	if got := s.holding(alice); len(got.Packs) != 1 || got.Packs[0].Bytes != 2<<20 || got.Packs[0].Used != 0 {
		t.Fatalf("付款之后应当有一个流量包：%+v", got)
	}
	// The relay lets the account in again at once.
	if _, b := s.knocked(home, route, wire.RoleProbe); b == wire.WhyQuota {
		t.Fatal("有了流量包，这个账号应当马上又能用")
	}
	// What goes beyond the month's allowance comes out of the pack.
	s.hub.Mu.Lock()
	s.hub.Usage[2001] = 1 << 20
	s.hub.Mu.Unlock()
	s.spend(route, 1<<20)
	if got := s.holding(alice); len(got.Packs) != 1 || got.Packs[0].Used != 1<<20 {
		t.Fatalf("超出额度的一兆应当记在流量包上：%+v", got)
	}
	if v := s.seen(home); v.Plan != nil || v.Limits.Quota != 1<<20 || v.Usage.Spare != 1<<20 {
		t.Fatalf("设备问到的流量包余量不对：%+v %+v %+v", v.Plan, v.Limits, v.Usage)
	}
	// It is written down, and still there after a restart.
	s.restart(nil)
	if got := s.holding(alice); len(got.Packs) != 1 || got.Packs[0].Used != 1<<20 {
		t.Fatalf("重启之后流量包用掉的量应当还在：%+v", got)
	}
}

// spend has the hub count traffic on a route as if it had been carried.
func (s *shop) spend(route string, n int64) {
	s.t.Helper()
	for _, t := range s.relay.Engine().Tunnels() {
		if t.Name == route {
			t.Up.Add(n)
			s.hub.Settle(s.relay.Engine(), false)
			return
		}
	}
	s.t.Fatalf("没有 %s 这条线路", route)
}

// Whoever runs the hub sets what one account may hold and use, and nobody
// else can.
func TestAdministratorSetsWhatOneAccountMayUse(t *testing.T) {
	s := shopStage(t, nil)
	alice, bob, captain := browser(), browser(), browser()
	s.signIn(alice, 2001, "alice", "")
	s.signIn(bob, 2002, "bob", "")
	s.signIn(captain, 1, "captain", "")
	aliceKey, bobKey := s.newKey(alice, "enroll"), s.newKey(bob, "enroll")
	_, e := s.device(aliceKey, "home", false)
	must(t, e)
	_, e = s.device(aliceKey, "laptop", false)
	refused(t, e, 409, "quota")

	type userSeen struct {
		ID     int64
		Limits struct {
			Devices, Services, Keys, Streams int
			Quota, Rate                      int64
		}
		Own   map[string]int64
		Plan  *struct{ ID, Until string }
		Note  string
		Spare int64
		Packs []struct {
			ID, Source  string
			Bytes, Used int64
		}
	}
	var got userSeen
	edit := func(who *http.Client, uid int64, body map[string]any) int {
		got = userSeen{}
		return s.do(who, "PATCH", "/api/v1/admin/users/"+strconv.FormatInt(uid, 10), body, &got)
	}
	if code := edit(alice, 2001, map[string]any{"limits": map[string]any{"devices": 100}}); code != 403 {
		t.Fatalf("不是管理员不能改额度：%d", code)
	}
	for name, body := range map[string]map[string]any{
		"设备数为零":    {"limits": map[string]any{"devices": 0}},
		"设备数太多":    {"limits": map[string]any{"devices": 1001}},
		"流量为负":     {"limits": map[string]any{"quota": -1}},
		"限速太低":     {"limits": map[string]any{"rate": 100}},
		"没有的套餐":    {"plan": map[string]any{"id": "gold"}},
		"到期时间在过去":  {"plan": map[string]any{"id": "plus", "until": "2020-01-01T00:00:00Z"}},
		"到期时间不是时间": {"plan": map[string]any{"id": "plus", "until": "明天"}},
		"备注太长":     {"note": strings.Repeat("字", 201)},
		"什么都没给":    {},
	} {
		if code := edit(captain, 2001, body); code != 422 && code != 404 {
			t.Fatalf("%s 应当被拒绝：%d", name, code)
		}
	}
	// Two devices for alice alone.
	if code := edit(captain, 2001, map[string]any{"limits": map[string]any{"devices": 2, "rate": 8192}, "note": "朋友"}); code != 200 || got.Limits.Devices != 2 ||
		got.Limits.Rate != 8192 || got.Limits.Quota != 1<<20 || got.Own["devices"] != 2 || got.Note != "朋友" {
		t.Fatalf("给 alice 单独设的额度不对：%d %+v", code, got)
	}
	if _, e := s.device(aliceKey, "laptop", false); e != nil {
		t.Fatalf("alice 现在应当能有第二台设备：%v", e)
	}
	_, e = s.device(aliceKey, "third", false)
	refused(t, e, 409, "quota")
	_, e = s.device(bobKey, "one", false)
	must(t, e)
	_, e = s.device(bobKey, "two", false)
	refused(t, e, 409, "quota")
	var me struct{ Limits struct{ Devices int } }
	if code := s.do(alice, "GET", "/api/v1/me", nil, &me); code != 200 || me.Limits.Devices != 2 {
		t.Fatalf("alice 自己看到的额度应当是给她的：%d %+v", code, me)
	}
	// What is set for the account alone stands above a plan, and the plan
	// above what everybody has.
	if code := edit(captain, 2001, map[string]any{"plan": map[string]any{"id": "plus"}}); code != 200 || got.Plan == nil || got.Plan.ID != "plus" || got.Plan.Until != "" ||
		got.Limits.Devices != 2 || got.Limits.Quota != 50<<30 {
		t.Fatalf("长期的进阶版加上单独的设备数：%d %+v", code, got)
	}
	// A plan held for good is not sold again.
	if code := s.do(alice, "POST", "/api/v1/billing/orders", map[string]any{"product": "plus", "months": 1, "channel": "alipay"}, nil); code != 409 {
		t.Fatalf("已经长期拥有的套餐不应当再卖：%d", code)
	}
	// An empty set of limits takes away what was set, and leaves the plan.
	if code := edit(captain, 2001, map[string]any{"limits": map[string]any{}}); code != 200 || got.Own != nil || got.Limits.Devices != 3 || got.Note != "朋友" {
		t.Fatalf("清掉单独的额度之后应当回到套餐给的：%d %+v", code, got)
	}
	s.restart(nil)
	var list struct {
		Users []userSeen
		Plans []struct{ ID string }
		Base  struct{ Devices int }
	}
	if code := s.do(captain, "GET", "/api/v1/admin/users", nil, &list); code != 200 || len(list.Plans) != 2 || list.Base.Devices != 1 {
		t.Fatalf("用户列表返回 %d %+v", code, list)
	}
	for _, u := range list.Users {
		switch u.ID {
		case 2001:
			if u.Plan == nil || u.Plan.ID != "plus" || u.Limits.Devices != 3 || u.Note != "朋友" {
				t.Fatalf("重启之后 alice 的套餐和备注应当还在：%+v", u)
			}
		case 2002:
			if u.Plan != nil || u.Limits.Devices != 1 || u.Own != nil {
				t.Fatalf("bob 什么都没有被改过：%+v", u)
			}
		}
	}
	// Without the plan it is the limits of everybody again. Devices that are
	// there stay: the limit holds back new ones.
	if code := edit(captain, 2001, map[string]any{"plan": map[string]any{"id": ""}}); code != 200 || got.Plan != nil || got.Limits.Devices != 1 || got.Limits.Quota != 1<<20 {
		t.Fatalf("拿掉套餐之后不对：%d %+v", code, got)
	}
	if n := len(s.devicesOf(alice)); n != 2 {
		t.Fatalf("降回去之后已有的设备应当还在：%d", n)
	}
	// Traffic given by hand.
	if code := s.do(captain, "POST", "/api/v1/admin/users/2001/packs", map[string]any{"bytes": 5 << 20, "days": 7}, &got); code != 200 || got.Spare != 5<<20 {
		t.Fatalf("手工给的流量包：%d %+v", code, got)
	}
	if code := s.do(captain, "POST", "/api/v1/admin/users/2001/packs", map[string]any{"bytes": 10, "days": 7}, nil); code != 422 {
		t.Fatalf("太小的流量包应当被拒绝：%d", code)
	}
	if code := s.do(bob, "POST", "/api/v1/admin/users/2001/packs", map[string]any{"bytes": 5 << 20, "days": 7}, nil); code != 403 {
		t.Fatalf("不是管理员不能给流量包：%d", code)
	}
	// It can be taken back, by whoever runs the hub and nobody else, and is
	// then gone for good.
	if len(got.Packs) != 1 || got.Packs[0].Source != "admin" || got.Packs[0].Bytes != 5<<20 || got.Packs[0].ID == "" {
		t.Fatalf("管理员应当看到这个流量包和它的来历：%+v", got.Packs)
	}
	pack := "/api/v1/admin/users/2001/packs/" + got.Packs[0].ID
	if code := s.do(alice, "DELETE", pack, nil, nil); code != 403 {
		t.Fatalf("不是管理员不能收回流量包：%d", code)
	}
	if code := s.do(captain, "DELETE", "/api/v1/admin/users/2002/packs/"+got.Packs[0].ID, nil, nil); code != 404 {
		t.Fatalf("别的账号名下没有这个流量包：%d", code)
	}
	if code := s.do(captain, "DELETE", pack, nil, &got); code != 200 || got.Spare != 0 || len(got.Packs) != 0 {
		t.Fatalf("收回流量包之后不应当还有：%d %+v", code, got)
	}
	if code := s.do(captain, "DELETE", pack, nil, nil); code != 404 {
		t.Fatalf("收回过的流量包不能再收回一次：%d", code)
	}
	s.restart(nil)
	if got := s.holding(alice); len(got.Packs) != 0 {
		t.Fatalf("重启之后收回的流量包不应当回来：%+v", got)
	}
}

// A hub that sells nothing says so, and takes no orders and no reports.
func TestHubWithoutAGatewaySellsNothing(t *testing.T) {
	r := hubStage(t, nil)
	alice := browser()
	r.signIn(alice, 2001, "alice", "")
	var seen billingSeen
	if code := r.do(alice, "GET", "/api/v1/billing", nil, &seen); code != 200 || seen.Open || len(seen.Plans) != 0 || seen.Limits.Devices != 5 {
		t.Fatalf("没有开通购买的门户：%d %+v", code, seen)
	}
	if code := r.do(alice, "POST", "/api/v1/billing/orders", map[string]any{"product": "plus", "months": 1, "channel": "alipay"}, nil); code != 409 {
		t.Fatalf("没有开通购买时下单应当被拒绝：%d", code)
	}
	res, e := http.Get(r.base + "/api/v1/billing/epay/notify?out_trade_no=x")
	must(t, e)
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("没有开通购买时不收付款通知：%d", res.StatusCode)
	}
	if code := r.do(nil, "GET", "/api/v1/billing", nil, nil); code != 401 {
		t.Fatalf("没有登录不能看套餐：%d", code)
	}
}

func TestBillingConfig(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(dir, "hub.yaml"), []byte(text), 0600))
	}
	good := "url: https://bridge.example.com\nlisten: 127.0.0.1:19480\nrelay: relay.example.com:24443\n"
	plans := good + "billing:\n  plans:\n    - id: plus\n      name: 进阶版\n      price: 9.90\n      limits: {devices: 10, quota: 53687091200}\n" +
		"  packs:\n    - id: p50\n      name: 50 GB 流量包\n      price: \"5\"\n      bytes: 53687091200\n      days: 90\n"
	write(plans)
	// Plans and packs without a gateway: an administrator gives them out.
	s, e := hub.Load(dir)
	must(t, e)
	if len(s.Billing.Plans) != 1 || *s.Billing.Plans[0].Limits.Devices != 10 || s.Billing.Plans[0].Price != "9.90" || s.Billing.Packs[0].Days != 90 {
		t.Fatalf("套餐没有读对：%+v", s.Billing)
	}
	if open, plans, packs := s.Shop(); open || plans != 1 || packs != 1 {
		t.Fatalf("没有网关时不应当算作可以购买：%v %d %d", open, plans, packs)
	}
	for name, text := range map[string]string{
		"套餐 id 重复":   plans + "    - id: plus\n      name: 另一个\n      price: 1\n      bytes: 2097152\n      days: 1\n",
		"id 有大写":     strings.Replace(plans, "id: plus", "id: Plus", 1),
		"没有名字":       strings.Replace(plans, "name: 进阶版", "name: \"\"", 1),
		"价钱为零":       strings.Replace(plans, "price: 9.90", "price: 0", 1),
		"价钱有三位小数":    strings.Replace(plans, "price: 9.90", "price: 9.999", 1),
		"套餐什么都不改":    strings.Replace(plans, "limits: {devices: 10, quota: 53687091200}", "limits: {}", 1),
		"套餐的设备数越界":   strings.Replace(plans, "devices: 10", "devices: 5000", 1),
		"流量包太小":      strings.Replace(plans, "bytes: 53687091200\n      days: 90", "bytes: 100\n      days: 90", 1),
		"流量包没有天数":    strings.Replace(plans, "days: 90", "days: 0", 1),
		"有网关没有密钥":    plans + "  epay:\n    url: https://pay.example.com/\n    pid: \"1001\"\n",
		"网关不是 https": plans + "  epay:\n    url: http://pay.example.com/\n    pid: \"1001\"\n",
		"未知的字段":      plans + "  stripe: {}\n",
	} {
		write(text)
		if _, e := hub.Load(dir); e == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
	// With both keys beside it the gateway is taken, and neither key is ever
	// part of what an error says.
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	must(t, e)
	private, _ := x509.MarshalPKCS8PrivateKey(key)
	public, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	must(t, os.WriteFile(filepath.Join(dir, "epay.key"), []byte(base64.StdEncoding.EncodeToString(private)), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "epay.pub"), []byte(base64.StdEncoding.EncodeToString(public)), 0600))
	write(plans + "  epay:\n    url: https://pay.example.com/\n    pid: \"1001\"\n    channels: [alipay]\n")
	if s, e := hub.Load(dir); e != nil {
		t.Fatalf("密钥齐了应当可以用：%v", e)
	} else if open, _, _ := s.Shop(); !open {
		t.Fatal("密钥齐了应当算作可以购买")
	}
	must(t, os.WriteFile(filepath.Join(dir, "epay.key"), []byte("这不是密钥"), 0600))
	if _, e := hub.Load(dir); e == nil || strings.Contains(e.Error(), "这不是密钥") {
		t.Fatalf("坏的密钥应当被拒绝，并且报错里不带它的内容：%v", e)
	}
}

// Annual device slot packs stack on top of base/plan limits, survive restarts,
// and pending orders can be resumed or cancelled cleanly.
func TestAnnualDeviceSlotsAndOrderLifecycle(t *testing.T) {
	s := shopStage(t, nil)
	alice := browser()
	s.signIn(alice, 2001, "alice", "")
	captain := browser()
	s.signIn(captain, 1, "captain", "")
	key := s.newKey(alice, "enroll")
	_, e := s.device(key, "one", false)
	must(t, e)
	_, e = s.device(key, "two", false)
	refused(t, e, 409, "quota")

	// Buy +2 annual device slots for 2 years × quantity 1 = 48.00 yuan.
	var created struct {
		Order struct {
			ID, Kind, Status, Amount string
			Devices, Years, Days     int64
		}
		Pay string
	}
	if code := s.do(alice, "POST", "/api/v1/billing/orders", map[string]any{
		"product": "dev2", "years": 2, "quantity": 1, "channel": "alipay",
	}, &created); code != 201 {
		t.Fatalf("下单设备扩容包返回 %d", code)
	}
	if created.Order.Kind != "devices" || created.Order.Amount != "48.00" || created.Order.Devices != 2 || created.Order.Years != 2 || created.Order.Days != 730 {
		t.Fatalf("设备扩容订单内容不对：%+v", created.Order)
	}

	// Resume payment with a different channel before paying.
	var resumed struct {
		Order struct{ ID, Channel, Status string }
		Pay   string
	}
	if code := s.do(alice, "POST", "/api/v1/billing/orders/"+created.Order.ID+"/pay", map[string]any{"channel": "wxpay"}, &resumed); code != 200 || resumed.Order.Channel != "wxpay" || !strings.Contains(resumed.Pay, "type=wxpay") {
		t.Fatalf("继续支付并切换渠道失败：%d %+v", code, resumed)
	}

	// Settle via signed gateway notification.
	if code, body := s.reports(s.platform, paid(created.Order.ID, "48.00")); code != 200 || body != "success" {
		t.Fatalf("设备扩容包付款通知返回 %d %s", code, body)
	}

	var seen struct {
		Limits       struct{ Devices int }
		ExtraDevices int
		DevicePacks  []struct {
			Count   int
			Expires string
		}
		DeviceOffers []struct {
			ID, Price   string
			Count, Days int
		}
	}
	if code := s.do(alice, "GET", "/api/v1/billing", nil, &seen); code != 200 || seen.Limits.Devices != 3 || seen.ExtraDevices != 2 || len(seen.DevicePacks) != 1 || len(seen.DeviceOffers) != 1 {
		t.Fatalf("购买设备扩容后额度不对：%d %+v", code, seen)
	}
	if _, e := s.device(key, "two", false); e != nil {
		t.Fatalf("购买设备扩容后应当能登记第二台设备：%v", e)
	}
	if _, e := s.device(key, "three", false); e != nil {
		t.Fatalf("购买设备扩容后应当能登记第三台设备：%v", e)
	}
	_, e = s.device(key, "four", false)
	refused(t, e, 409, "quota")

	// Restart preserves annual device packs.
	s.restart(nil)
	seen = struct {
		Limits       struct{ Devices int }
		ExtraDevices int
		DevicePacks  []struct {
			Count   int
			Expires string
		}
		DeviceOffers []struct {
			ID, Price   string
			Count, Days int
		}
	}{}
	if code := s.do(alice, "GET", "/api/v1/billing", nil, &seen); code != 200 || seen.Limits.Devices != 3 || seen.ExtraDevices != 2 || len(seen.DevicePacks) != 1 {
		t.Fatalf("重启后设备扩容应当保留：%d %+v", code, seen)
	}

	// Create and cancel a pending pack order with quantity=3.
	var packOrder struct {
		Order struct {
			ID, Status, Amount    string
			Bytes, Days, Quantity int64
		}
	}
	if code := s.do(alice, "POST", "/api/v1/billing/orders", map[string]any{
		"product": "p2", "quantity": 3, "channel": "alipay",
	}, &packOrder); code != 201 || packOrder.Order.Amount != "15.00" || packOrder.Order.Bytes != 6<<20 {
		t.Fatalf("多份流量包下单不对：%d %+v", code, packOrder)
	}
	var cancelled struct{ Status string }
	if code := s.do(alice, "POST", "/api/v1/billing/orders/"+packOrder.Order.ID+"/cancel", map[string]any{}, &cancelled); code != 200 || cancelled.Status != "cancelled" {
		t.Fatalf("取消待付款订单失败：%d %+v", code, cancelled)
	}
	if code := s.do(alice, "POST", "/api/v1/billing/orders/"+packOrder.Order.ID+"/pay", map[string]any{}, nil); code != 409 {
		t.Fatalf("已取消订单不应继续发起付款：%d", code)
	}

	// Admin grants and revokes annual device pack.
	var adminUser struct {
		Limits       struct{ Devices int }
		ExtraDevices int
		DevicePacks  []struct {
			ID, Source string
			Count      int
		}
	}
	if code := s.do(captain, "POST", "/api/v1/admin/users/2001/devices", map[string]any{"count": 5, "days": 365}, &adminUser); code != 200 || adminUser.ExtraDevices != 7 || adminUser.Limits.Devices != 8 {
		t.Fatalf("管理员发放设备扩容失败：%d %+v", code, adminUser)
	}
	var adminPackID string
	for _, dp := range adminUser.DevicePacks {
		if dp.Source == "admin" {
			adminPackID = dp.ID
		}
	}
	if adminPackID == "" {
		t.Fatalf("未找到管理员发放的设备扩容包：%+v", adminUser.DevicePacks)
	}
	if code := s.do(captain, "DELETE", "/api/v1/admin/users/2001/devices/"+adminPackID, nil, &adminUser); code != 200 || adminUser.ExtraDevices != 2 || adminUser.Limits.Devices != 3 {
		t.Fatalf("管理员收回设备扩容失败：%d %+v", code, adminUser)
	}
}
