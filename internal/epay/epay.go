// Package epay speaks to a payment gateway of the kind known as 易支付, in
// the version that signs with RSA: it makes the address a person is sent to
// in order to pay, and checks what the gateway says came of it.
//
// Nothing here knows what is being sold. The hub decides that, and what a
// payment gives whoever made it.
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
	"sort"
	"strconv"
	"strings"
	"time"
)

// Skew is how far the time in a message may be from the clock here. The
// gateway holds its merchants to the same.
const Skew = 5 * time.Minute

// Paid is the state of a trade whose money has arrived.
const Paid = "TRADE_SUCCESS"

// Gateway is one merchant account at one gateway.
type Gateway struct {
	base     string // ends in a slash
	pid      string
	platform *rsa.PublicKey  // what the gateway signs with
	merchant *rsa.PrivateKey // what this merchant signs with
}

// New takes the gateway's address, the merchant's number there, the
// gateway's public key and the merchant's private key. A key may be a PEM
// file or the bare base64 a gateway's own pages show.
func New(address, pid string, platform, merchant []byte) (*Gateway, error) {
	u, e := url.Parse(address)
	if e != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("支付接口地址请填写完整的 https 地址，例如 https://pay.example.com/")
	}
	if pid == "" || strings.Trim(pid, "0123456789") != "" || len(pid) > 20 {
		return nil, errors.New("商户 ID 请填写支付平台给的数字")
	}
	g := &Gateway{base: strings.TrimRight(u.String(), "/") + "/", pid: pid}
	pub, e := x509.ParsePKIXPublicKey(der(platform))
	if g.platform, _ = pub.(*rsa.PublicKey); e != nil || g.platform == nil {
		return nil, errors.New("平台公钥无法识别：请原样填入支付平台给的 RSA 公钥")
	}
	raw := der(merchant)
	if key, e := x509.ParsePKCS8PrivateKey(raw); e == nil {
		g.merchant, _ = key.(*rsa.PrivateKey)
	} else if key, e := x509.ParsePKCS1PrivateKey(raw); e == nil {
		g.merchant = key
	}
	if g.merchant == nil {
		return nil, errors.New("商户私钥无法识别：请原样填入支付平台给的 RSA 私钥")
	}
	return g, nil
}

// der is the body of a key, from a PEM block or from bare base64.
func der(text []byte) []byte {
	if block, _ := pem.Decode(text); block != nil {
		return block.Bytes
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(text)), ""))
	return raw
}

// Content is what a signature is made over: the fields by name, each as
// name=value, joined with &. Empty ones, the signature and its kind are left
// out, as the gateway leaves them out.
func Content(fields map[string]string) string {
	names := make([]string, 0, len(fields))
	for k, v := range fields {
		if k != "sign" && k != "sign_type" && strings.TrimSpace(v) != "" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for i, k := range names {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k + "=" + fields[k])
	}
	return b.String()
}

// Order is what a person is asked to pay for.
type Order struct {
	ID      string // this merchant's own number for it
	Channel string // alipay, wxpay and so on
	Title   string
	Fen     int64  // the price in hundredths of a yuan
	Notify  string // where the gateway reports the payment, server to server
	Return  string // where it sends the person afterwards
}

// Yuan writes an amount the way the gateway does: 990 is 9.90.
func Yuan(fen int64) string {
	part := strconv.FormatInt(fen%100, 10)
	if len(part) < 2 {
		part = "0" + part
	}
	return strconv.FormatInt(fen/100, 10) + "." + part
}

// Fen reads an amount: 9.9, 9.90 and 9 are all understood, anything finer
// than a hundredth is not.
func Fen(yuan string) (int64, bool) {
	whole, part, dotted := strings.Cut(strings.TrimSpace(yuan), ".")
	if whole == "" || len(whole) > 9 || strings.Trim(whole, "0123456789") != "" || dotted && (part == "" || len(part) > 2 || strings.Trim(part, "0123456789") != "") {
		return 0, false
	}
	n, _ := strconv.ParseInt(whole, 10, 64)
	for len(part) < 2 {
		part += "0"
	}
	c, _ := strconv.ParseInt(part, 10, 64)
	return n*100 + c, true
}

// PayURL is the address to send a person to. Opening it shows the gateway's
// own page for the chosen way of paying.
func (g *Gateway) PayURL(o Order, now time.Time) (string, error) {
	fields := map[string]string{"pid": g.pid, "type": o.Channel, "out_trade_no": o.ID, "notify_url": o.Notify, "return_url": o.Return,
		"name": o.Title, "money": Yuan(o.Fen), "timestamp": strconv.FormatInt(now.Unix(), 10)}
	digest := sha256.Sum256([]byte(Content(fields)))
	sig, e := rsa.SignPKCS1v15(rand.Reader, g.merchant, crypto.SHA256, digest[:])
	if e != nil {
		return "", e
	}
	q := url.Values{}
	for k, v := range fields {
		q.Set(k, v)
	}
	q.Set("sign", base64.StdEncoding.EncodeToString(sig))
	q.Set("sign_type", "RSA")
	return g.base + "api/pay/submit?" + q.Encode(), nil
}

// Notice is what the gateway says about a trade, once that it is the
// gateway saying it has been checked.
type Notice struct {
	Order   string // the merchant's number, as given in PayURL
	Trade   string // the gateway's own number
	Channel string
	Fen     int64
	Paid    bool
}

var (
	ErrForged = errors.New("不是支付平台发来的，或者被改过")
	ErrStale  = errors.New("这条通知的时间和现在差得太多")
)

// Verify checks a report of the gateway, as it arrives in the query of a
// request: signed by the gateway, meant for this merchant, and recent.
func (g *Gateway) Verify(q url.Values, now time.Time) (Notice, error) {
	fields := map[string]string{}
	for k, v := range q {
		if len(v) != 1 {
			return Notice{}, ErrForged
		}
		fields[k] = v[0]
	}
	sig, e := base64.StdEncoding.DecodeString(fields["sign"])
	if e != nil || len(sig) == 0 || fields["sign_type"] != "RSA" {
		return Notice{}, ErrForged
	}
	digest := sha256.Sum256([]byte(Content(fields)))
	if rsa.VerifyPKCS1v15(g.platform, crypto.SHA256, digest[:], sig) != nil {
		return Notice{}, ErrForged
	}
	// A gateway serves many merchants with one key. What it signed for
	// another of them is not for this one.
	if fields["pid"] != g.pid {
		return Notice{}, ErrForged
	}
	at, e := strconv.ParseInt(fields["timestamp"], 10, 64)
	if d := now.Sub(time.Unix(at, 0)); e != nil || d > Skew || d < -Skew {
		return Notice{}, ErrStale
	}
	fen, ok := Fen(fields["money"])
	if !ok || fields["out_trade_no"] == "" {
		return Notice{}, ErrForged
	}
	return Notice{Order: fields["out_trade_no"], Trade: fields["trade_no"], Channel: fields["type"], Fen: fen, Paid: fields["trade_status"] == Paid}, nil
}
