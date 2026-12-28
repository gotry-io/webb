package browser

import (
	"context"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"

	"github.com/chromedp/cdproto/emulation"
	devfetch "github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
)

// A name is what the browser calls itself to a site.
type name struct {
	agent string // its User-Agent
	// hints are what it says beside that, of a browser that goes by its own name. Without
	// them it says nothing more, and a site that knows Chromium misses them.
	hints *emulation.UserAgentMetadata
}

// headless is the mark of a browser without a window, which Chromium has in place of its brand
// or beside it.
const headless = "HeadlessChrome"

var chromes = regexp.MustCompile(`Chrome/(\d+)[.\d]*`)

// named is the browser's own User-Agent, with webb's name behind it unless the browser goes by
// its own, also when it was started with that.
func (b *Browser) named(agent string) string {
	product := b.o.Client.Product()
	webb, _, _ := strings.Cut(product, "/")
	agent, _, _ = strings.Cut(agent, " "+webb+"/")
	agent = strings.Replace(agent, headless+"/", "Chrome/", 1)
	if b.own == nil {
		return chromes.ReplaceAllString(agent, "Chrome/$1.0.0.0") // as one with a window says it
	}
	return agent + " " + product
}

// unmarked start a browser that does not tell a page's scripts that a program holds it.
var unmarked = []chromedp.ExecAllocatorOption{
	chromedp.Flag("enable-automation", false),
	chromedp.Flag("disable-blink-features", "AutomationControlled"),
}

// asked has a page say what its browser tells a site that asks for all of it.
const asked = `navigator.userAgentData.getHighEntropyValues(["architecture", "bitness", "formFactors", "fullVersionList", "model", "platformVersion", "wow64"]).then(JSON.stringify)`

// hintsOf asks a browser that was started without a name what it says of itself beside the
// User-Agent. Only a page with a secure address is told, so it opens one that is empty, for
// which nobody is asked.
func hintsOf(browser context.Context) (*emulation.UserAgentMetadata, error) {
	tab, end := chromedp.NewContext(browser)
	defer end()
	if err := chromedp.Listen(tab, func(ev any) {
		if e, ok := ev.(*devfetch.EventRequestPaused); ok {
			go chromedp.Call(tab, devfetch.FulfillRequest, devfetch.FulfillRequestParams{RequestID: e.RequestID, ResponseCode: 200})
		}
	}); err != nil {
		return nil, err
	}
	if _, err := chromedp.Call(tab, devfetch.Enable, devfetch.EnableParams{Patterns: []*devfetch.RequestPattern{{URLPattern: "*"}}}); err != nil {
		return nil, err
	}
	if err := chromedp.Do(tab, chromedp.Navigate("https://webb.invalid/")); err != nil {
		return nil, err
	}
	text, err := chromedp.Run(tab, chromedp.Evaluate[string](asked, chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, err
	}
	var hints emulation.UserAgentMetadata
	if err := json.Unmarshal([]byte(text), &hints); err != nil {
		return nil, err
	}
	marked := func(b *emulation.UserAgentBrandVersion) bool { return b.Brand == headless }
	hints.Brands = slices.DeleteFunc(hints.Brands, marked)
	hints.FullVersionList = slices.DeleteFunc(hints.FullVersionList, marked)
	return &hints, nil
}

// phoneAgent replaces the machine's name in the User-Agent of a phone's page.
const phoneAgent = "Linux; Android 10; K"

// ofPhone is the name on a phone, which is the same on all of them.
func (n name) ofPhone() name {
	if open, end := strings.IndexByte(n.agent, '('), strings.IndexByte(n.agent, ')'); open >= 0 && end > open {
		n.agent = strings.Replace(n.agent[:open+1]+phoneAgent+n.agent[end:], " Safari/", " Mobile Safari/", 1)
	}
	if n.hints != nil {
		n.hints = &emulation.UserAgentMetadata{Brands: n.hints.Brands, FullVersionList: n.hints.FullVersionList, Platform: "Android", PlatformVersion: "10", Model: "K", Mobile: true, FormFactors: []string{"Mobile"}}
	}
	return n
}
