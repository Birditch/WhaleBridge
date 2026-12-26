package epay

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pair makes a key pair the way a gateway hands them out: the private key as
// PKCS#8, the public one as PKIX.
func pair(t *testing.T) (*rsa.PrivateKey, []byte, []byte) {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	private, _ := x509.MarshalPKCS8PrivateKey(key)
	public, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	return key, private, public
}

// stage is a merchant and the gateway it is at.
func stage(t *testing.T) (g *Gateway, platform, merchant *rsa.PrivateKey) {
	t.Helper()
	platform, _, platformPub := pair(t)
	merchant, merchantKey, _ := pair(t)
	// One key as the bare base64 a gateway's pages show, the other as PEM.
	g, e := New("https://pay.example.com", "1001", []byte(base64.StdEncoding.EncodeToString(platformPub)),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: merchantKey}))
	if e != nil {
		t.Fatal(e)
	}
	return g, platform, merchant
}

// report signs a set of fields as the gateway would.
func report(t *testing.T, key *rsa.PrivateKey, fields map[string]string) url.Values {
	t.Helper()
	digest := sha256.Sum256([]byte(Content(fields)))
	sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if e != nil {
		t.Fatal(e)
	}
	q := url.Values{"sign": {base64.StdEncoding.EncodeToString(sig)}, "sign_type": {"RSA"}}
	for k, v := range fields {
		q.Set(k, v)
	}
	return q
}

// What is signed is the fields by name, without the empty ones and without
// the signature itself: the same string the gateway builds.
func TestContentIsWhatTheGatewaySigns(t *testing.T) {
	got := Content(map[string]string{"pid": "1001", "type": "alipay", "name": "进阶版 1 个月", "money": "9.90", "param": "", "blank": "  ",
		"out_trade_no": "wb1", "sign": "x", "sign_type": "RSA", "timestamp": "1700000000"})
	if want := "money=9.90&name=进阶版 1 个月&out_trade_no=wb1&pid=1001&timestamp=1700000000&type=alipay"; got != want {
		t.Fatalf("待签名的内容不对：\n%s\n%s", got, want)
	}
}

func TestAmountsAreReadAndWrittenInHundredths(t *testing.T) {
	for text, fen := range map[string]int64{"9.90": 990, "9.9": 990, "9": 900, "0.01": 1, "100.00": 10000, " 12.34 ": 1234} {
		if got, ok := Fen(text); !ok || got != fen {
			t.Fatalf("%q 应当是 %d 分：%d %v", text, fen, got, ok)
		}
	}
	for _, text := range []string{"", ".5", "9.", "9.999", "-1", "1e3", "9,90", "abc", "1.2.3"} {
		if _, ok := Fen(text); ok {
			t.Fatalf("%q 不是一个金额", text)
		}
	}
	for fen, text := range map[int64]string{990: "9.90", 900: "9.00", 1: "0.01", 1234: "12.34", 5: "0.05"} {
		if got := Yuan(fen); got != text {
			t.Fatalf("%d 分应当写成 %s：%s", fen, text, got)
		}
	}
}

// The address a person is sent to carries the order, signed by the merchant
// so that the gateway knows who asks and that nothing was changed on the way.
func TestPayURLIsSignedByTheMerchant(t *testing.T) {
	g, _, merchant := stage(t)
	now := time.Unix(1_800_000_000, 0)
	link, e := g.PayURL(Order{ID: "wb20261226abc", Channel: "alipay", Title: "进阶版 1 个月", Fen: 990,
		Notify: "https://bridge.example.com/api/v1/billing/epay/notify", Return: "https://bridge.example.com/billing/return"}, now)
	if e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(link)
	if e != nil || u.Scheme+"://"+u.Host+u.Path != "https://pay.example.com/api/pay/submit" {
		t.Fatalf("付款地址不对：%s", link)
	}
	q := u.Query()
	fields := map[string]string{}
	for k := range q {
		fields[k] = q.Get(k)
	}
	for k, want := range map[string]string{"pid": "1001", "type": "alipay", "out_trade_no": "wb20261226abc", "money": "9.90", "name": "进阶版 1 个月",
		"timestamp": "1800000000", "sign_type": "RSA"} {
		if fields[k] != want {
			t.Fatalf("%s 应当是 %q：%q", k, want, fields[k])
		}
	}
	sig, e := base64.StdEncoding.DecodeString(fields["sign"])
	digest := sha256.Sum256([]byte(Content(fields)))
	if e != nil || rsa.VerifyPKCS1v15(&merchant.PublicKey, crypto.SHA256, digest[:], sig) != nil {
		t.Fatal("付款地址上的签名不是商户私钥签的")
	}
}

// A report counts only when the gateway signed it, for this merchant, now.
func TestOnlyTheGatewaysOwnReportsCount(t *testing.T) {
	g, platform, merchant := stage(t)
	now := time.Unix(1_800_000_000, 0)
	fields := func() map[string]string {
		return map[string]string{"pid": "1001", "trade_no": "2026122612345", "out_trade_no": "wb1", "type": "wxpay", "name": "进阶版 1 个月",
			"money": "9.9", "trade_status": "TRADE_SUCCESS", "timestamp": strconv.FormatInt(now.Unix()-20, 10)}
	}
	got, e := g.Verify(report(t, platform, fields()), now)
	if e != nil || got != (Notice{Order: "wb1", Trade: "2026122612345", Channel: "wxpay", Fen: 990, Paid: true}) {
		t.Fatalf("平台签过的通知应当被认可：%+v %v", got, e)
	}
	// A trade that is not paid is reported as such, not refused.
	waiting := fields()
	waiting["trade_status"] = "WAIT_BUYER_PAY"
	if got, e := g.Verify(report(t, platform, waiting), now); e != nil || got.Paid {
		t.Fatalf("没有付款的通知不应当算作已付：%+v %v", got, e)
	}
	forged := map[string]func(url.Values){
		"改了金额":     func(q url.Values) { q.Set("money", "0.01") },
		"改了订单号":    func(q url.Values) { q.Set("out_trade_no", "wb2") },
		"多了一个字段":   func(q url.Values) { q.Set("param", "x") },
		"没有签名":     func(q url.Values) { q.Del("sign") },
		"签名不是 RSA": func(q url.Values) { q.Set("sign_type", "MD5") },
		"字段给了两次":   func(q url.Values) { q.Add("money", "9.9") },
		"签名被截短":    func(q url.Values) { q.Set("sign", q.Get("sign")[:40]) },
	}
	for name, change := range forged {
		q := report(t, platform, fields())
		change(q)
		if _, e := g.Verify(q, now); !errors.Is(e, ErrForged) {
			t.Fatalf("%s 的通知应当被拒绝：%v", name, e)
		}
	}
	// Signed, but not by the gateway: by the merchant itself, whose key is on
	// this server.
	if _, e := g.Verify(report(t, merchant, fields()), now); !errors.Is(e, ErrForged) {
		t.Fatalf("商户自己签的通知不能算数：%v", e)
	}
	// Signed by the gateway, for another of its merchants.
	other := fields()
	other["pid"] = "1002"
	if _, e := g.Verify(report(t, platform, other), now); !errors.Is(e, ErrForged) {
		t.Fatalf("给别的商户的通知不能算数：%v", e)
	}
	// A true report that somebody kept and sends again later.
	for _, at := range []int64{now.Unix() - 301, now.Unix() + 301} {
		old := fields()
		old["timestamp"] = strconv.FormatInt(at, 10)
		if _, e := g.Verify(report(t, platform, old), now); !errors.Is(e, ErrStale) {
			t.Fatalf("时间差了五分钟以上的通知应当被拒绝：%v", e)
		}
	}
}

func TestSettingsThatCannotWorkAreRefused(t *testing.T) {
	_, private, public := pair(t)
	for name, try := range map[string]func() error{
		"地址不是网址":  func() error { _, e := New("pay.example.com", "1001", public, private); return e },
		"地址带着参数":  func() error { _, e := New("https://pay.example.com/?a=1", "1001", public, private); return e },
		"商户号不是数字": func() error { _, e := New("https://pay.example.com/", "abc", public, private); return e },
		"公钥是私钥":   func() error { _, e := New("https://pay.example.com/", "1001", private, private); return e },
		"私钥是公钥":   func() error { _, e := New("https://pay.example.com/", "1001", public, public); return e },
		"私钥是乱码": func() error {
			_, e := New("https://pay.example.com/", "1001", public, []byte("不是密钥"))
			return e
		},
	} {
		if e := try(); e == nil {
			t.Fatalf("%s 时应当报错", name)
		} else if strings.Contains(e.Error(), string(private[:8])) {
			t.Fatal("报错里不应当带着密钥")
		}
	}
	// A key in the older PKCS#1 form is read as well.
	key, _, _ := pair(t)
	if _, e := New("https://pay.example.com/sub/", "1001", public, x509.MarshalPKCS1PrivateKey(key)); e == nil {
		t.Fatal("裸的二进制不是 PEM 也不是 base64，应当报错")
	}
	old := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	g, e := New("https://pay.example.com/sub/", "1001", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}), old)
	if e != nil || g.base != "https://pay.example.com/sub/" {
		t.Fatalf("PKCS#1 的私钥和带路径的地址应当可以用：%v", e)
	}
}
