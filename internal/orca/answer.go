package orca

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"

	"whalebridge/internal/platform"
)

// errNoLink is said when Orca made no link and did not say why.
var errNoLink = errors.New("Orca 没有生成链接。请确认 Orca 已经打开，并且是较新的版本") //nolint:staticcheck // ST1005: the sentence begins with the name of a product

// offer is what orca pair --json says about the link it made. Any of it may
// be missing. Orca also names a page to open in a browser, which is left out
// here: it lies below the address of this computer's service, and there the
// hub answers WebSocket connections and nothing else.
type offer struct {
	Available *bool  `json:"available"`
	Scope     string `json:"scope"`
	Link      string `json:"pairingUrl"`
	Endpoint  string `json:"endpoint"` // where the link leads
	QR        string `json:"qr"`
	Guidance  string `json:"guidance"` // why there is no link, and what to do about it
	Reason    string `json:"reason"`   // the same in one word
}

// read takes Orca's answer out of what it printed. It reports false when
// there is no answer in it, as with an Orca from before --json. A field of an
// unexpected kind counts as missing.
func read(printed []byte) (o offer, ok bool) {
	var a struct {
		OK     *bool  `json:"ok"`
		Result *offer `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		offer
	}
	start := bytes.IndexByte(printed, '{')
	if start < 0 {
		return o, false
	}
	var odd *json.UnmarshalTypeError
	if e := json.NewDecoder(bytes.NewReader(printed[start:])).Decode(&a); e != nil && !errors.As(e, &odd) {
		return o, false
	}
	if o = a.offer; a.Result != nil {
		o = *a.Result
	}
	known := a.OK != nil || a.Result != nil || a.Error != nil || o.Available != nil || o.Link != ""
	if a.Error != nil {
		o.Guidance, o.Reason = a.Error.Message, a.Error.Code
	}
	if a.Error != nil || a.OK != nil && !*a.OK || o.Available != nil && !*o.Available {
		o.Link = ""
	}
	return o, known
}

// tell puts what Orca printed into this program's own words. The link in it
// is a credential: it goes to the terminal and nowhere else. A link that does
// not lead to the address Orca was given is shown with a warning.
func tell(printed []byte, address string, mobile, failed bool) error {
	defer inColour(os.Stdout)()
	o, ok := read(printed)
	if !ok {
		return repeat(string(printed), failed)
	}
	link := single(o.Link)
	if link == "" {
		// Orca knows best what is wrong. Its words may run over several lines.
		for _, why := range []string{o.Guidance, o.Reason} {
			if why = platform.Plain(strings.Join(strings.Fields(why), " ")); why != "" {
				return fmt.Errorf("Orca 没有生成链接。它说的原因是：%s", why) //nolint:staticcheck // ST1005: the sentence begins with the name of a product
			}
		}
		return errNoLink
	}
	if mobile || o.Scope == "mobile" {
		if o.QR != "" {
			fmt.Printf("%s\n\n用手机上的 Orca Mobile 扫这个二维码（配对桌面端），或者在那里选“粘贴配对码”，粘贴下面这条链接：\n\n", strings.TrimRight(drawable(o.QR), "\n"))
		} else {
			fmt.Print("在手机上的 Orca Mobile 里选“粘贴配对码”，粘贴下面这条链接：\n\n")
		}
		fmt.Printf("%s\n\n手机不需要安装鲸桥。\n", link)
	} else {
		fmt.Printf("在另一台电脑的 Orca 里打开 Settings → Remote Orca Servers → Add Server，粘贴下面这条链接。\n要粘贴，不要点它：在电脑上点了不会有反应。\n\n%s\n\n另一台电脑不需要安装鲸桥。\n", link)
	}
	if o.Endpoint != "" && !sameAddress(o.Endpoint, address) {
		fmt.Printf("\n注意：这条链接指向别的地址，不是这台电脑的鲸桥地址，用它连接不会经过鲸桥。\n  链接指向  %s\n  鲸桥地址  %s\n", platform.Plain(o.Endpoint), platform.Plain(address))
	}
	if failed {
		return errors.New("Orca 给出了上面的链接，但结束时报告了错误。链接用不了的话，请再运行一次 whale pair") //nolint:staticcheck // ST1005: the sentence begins with the name of a product
	}
	return nil
}

// sameAddress compares two WebSocket addresses the way Orca writes them down:
// scheme and host in small letters, and no port where it is the usual one.
func sameAddress(a, b string) bool { return written(a) == written(b) }

func written(address string) string {
	u, e := url.Parse(address)
	if e != nil {
		return address
	}
	u.Host = strings.ToLower(u.Host)
	switch u.Scheme { // in small letters already
	case "wss":
		u.Host = strings.TrimSuffix(u.Host, ":443")
	case "ws":
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	return u.String()
}

// repeat passes on what an Orca without --json printed, except for the
// browser link. Orca is not asked again: with --rotate that would replace the
// link it has just made.
func repeat(printed string, failed bool) error {
	text := strings.TrimRight(browserLink.ReplaceAllString(drawable(printed), ""), "\n")
	if text != "" {
		fmt.Println(text)
	}
	if failed || text == "" {
		return errNoLink
	}
	if strings.Contains(text, "orca://") {
		fmt.Println("\nOrca 的浏览器链接（http 开头的）经过鲸桥打不开，请用 orca:// 开头的那一条。对方不需要安装鲸桥。")
	}
	return nil
}

// browserLink is the link to Orca's own page for browsers, and the line over
// it that says so.
var browserLink = regexp.MustCompile(`(?mi)^\s*(?:or open it in a browser:\s*)?https?://\S*/web-index\.html.*\n?`)

// control matches what a terminal acts on instead of showing it. Colour codes
// are matched whole, to be told from the rest.
var control = regexp.MustCompile(`\x1b\[[0-9;]*m|[^\P{Cc}\n]`)

// single makes one line of text from Orca safe to print. platform.Plain does
// that as well, and cuts what is long: a link that is cut short is no link.
func single(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// drawable makes text of several lines safe to print, and leaves its colours
// in: Orca draws the QR code with them, and without them no phone can read it.
func drawable(s string) string {
	return control.ReplaceAllStringFunc(s, func(found string) string {
		if len(found) > 2 { // a colour code; what else is matched is one character
			return found
		}
		return ""
	})
}

// asksForJSON reports whether the person wants Orca's answer as it is.
func asksForJSON(extra []string) bool {
	for _, a := range extra {
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}
