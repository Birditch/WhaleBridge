package integration

import (
	"crypto/sha256"
	"encoding/base64"
	"testing/fstest"

	"whalebridge/internal/hub"
	"whalebridge/internal/webui"
)

// stageScript is the one inline script of the pages these tests serve.
const stageScript = `document.documentElement.dataset.stage="1"`

// stageChunk is a script of theirs, long enough to be worth compressing.
var stageChunk = func() []byte {
	b := make([]byte, 0, 4096)
	for len(b) < 4000 {
		b = append(b, "console.log('whale stage');\n"...)
	}
	return b
}()

// stagePages is the site the hubs of these tests serve, in the shape the
// build of web/ leaves it. The real pages are not in git, and a test must not
// come out differently on a computer where somebody built them.
func stagePages() fstest.MapFS {
	page := func(title string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(`<!DOCTYPE html><html lang="zh-CN"><head><script>` + stageScript + `</script>` +
			`<script src="/_next/static/chunks/stage.js" async=""></script><title>` + title + `</title></head><body><main>` + title + `</main></body></html>`)}
	}
	return fstest.MapFS{
		"index.html":                   page("首页"),
		"guide.html":                   page("使用方法"),
		"app.html":                     page("控制台"),
		"link.html":                    page("批准设备登录"),
		"admin.html":                   page("中继管理"),
		"404.html":                     page("找不到这个页面"),
		"app.txt":                      {Data: []byte("1:\"$Sreact.fragment\"\n")},
		"admin.txt":                    {Data: []byte("1:\"$Sreact.fragment\"\n")},
		"_next/static/chunks/stage.js": {Data: stageChunk},
	}
}

// stagePolicy is what a page of stagePages has to be sent with.
func stagePolicy() string {
	sum := sha256.Sum256([]byte(stageScript))
	return "default-src 'none'; script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) +
		"'; style-src 'self'; img-src 'self' data: https://avatars.githubusercontent.com; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
}

func init() {
	hub.Pages = func() (*webui.Site, error) { return webui.Open(stagePages()) }
}
