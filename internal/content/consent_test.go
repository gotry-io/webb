package content

import (
	"strings"
	"testing"
)

func TestConsentBanners(t *testing.T) {
	const text = `<p>What the page is about, said once and to the end.</p>`
	const said = "What the page is about, said once and to the end."
	const asks = `<p>We use cookies.</p><button>Accept all</button><a href="/privacy">Policy</a>`
	for name, test := range map[string]struct {
		page, want string
		s          Selection
	}{
		"of a platform": {
			page: `<body>` + text + `<div id="onetrust-consent-sdk"><div class="otFlat">` + asks + `</div></div></body>`,
			want: said},
		"of a platform that numbers its elements, with the frame that it is in": {
			page: `<body>` + text + `<div id="sp_message_container_1234"><iframe title="SP Consent Message" src="https://cmp.example/"></iframe></div></body>`,
			want: said},
		"that a browser found": {
			page: `<body>` + text + `<section data-webb-consent="">` + asks + `</section></body>`,
			want: said},
		"that belongs to the page": {
			page: `<body>` + text + `<div id="didomi-host"><p>We use cookies.</p></div></body>`,
			want: said + "\n\nWe use cookies.",
			s:    Selection{Banners: true}},
		"that another reading found": {
			page: `<body>` + text + `<div class="ask bottom">` + asks + `</div></body>`,
			want: said,
			s:    Selection{Banner: mustSelector("div.ask.bottom")}},
		"that another reading found, by a selector that is of other things here": {
			page: `<body><div class="box">` + text + `</div><div class="box"><p>We use cookies.</p></div></body>`,
			want: said + "\n\nWe use cookies.",
			s:    Selection{Banner: mustSelector("div.box")}},
		"that include asks for": {
			page: `<body>` + text + `<div id="didomi-host"><p>We use cookies.</p></div></body>`,
			want: "We use cookies.",
			s:    Selection{Include: []*Selector{mustSelector("#didomi-host p")}}},
		"beside what include asks for": {
			page: `<body>` + text + `<div id="didomi-host"><p>We use cookies.</p></div></body>`,
			want: said,
			s:    Selection{Include: []*Selector{mustSelector("p")}}},
		"in the text of an article": {
			page: `<body>` + text + `<div id="cookie-policy" class="consent"><p>We use cookies.</p></div></body>`,
			want: said + "\n\nWe use cookies."},
		"and the list of cookies that a platform puts on a page about them": {
			page: `<body>` + text + `<div id="ot-sdk-cookie-policy"><p>We use cookies.</p></div></body>`,
			want: said + "\n\nWe use cookies."},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Of(t.Context(), []byte("<!doctype html>"+test.page), "text/html", "https://example.com/", test.s, false)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(c.Markdown); got != test.want {
				t.Errorf("the Markdown is\n%s\nand should be\n%s", got, test.want)
			}
			if gone := !strings.Contains(test.want, "cookies"); gone && (strings.Contains(c.HTML, "cookies") || len(c.Links) > 0 || len(c.Anchors) > 0) {
				t.Errorf("of the banner is left: %s, links %q, %v", c.HTML, c.Links, c.Anchors)
			}
		})
	}
}

// A page that holds nothing but its banner has nothing to read, and may be one that its
// scripts are still to build.
func TestNothingButABanner(t *testing.T) {
	c, err := Of(t.Context(), []byte(`<!doctype html><body><script src="/app.js"></script><div id="onetrust-consent-sdk"><p>`+strings.Repeat("We use cookies. ", 100)+`</p></div></body>`),
		"text/html", "https://example.com/", Selection{Main: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Empty || !c.Shell {
		t.Errorf("the page is empty: %t, a shell: %t", c.Empty, c.Shell)
	}
}
