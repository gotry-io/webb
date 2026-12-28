package monitors

import (
	"context"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/scrape"
)

// A clearer is a browser that leaves a consent banner out of what it shows, which the pages
// of a test then lack.
type clearer struct {
	*scrape.Fake
	banner string
}

func (c *clearer) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	out, err := c.Fake.Show(ctx, v)
	if err == nil {
		out.Banner = c.banner
	}
	return out, err
}

// An update of webb that knows more consent banners is no change of the pages that have them
// (docs/design/consent.md, In a monitor).
func TestAnUpdateThatKnowsABanner(t *testing.T) {
	const asks = `<div class="ask"><p>We use cookies.</div>`
	for name, test := range map[string]struct {
		page, same, changed string // and what the first check after the update finds, of the same page and of one that changed
	}{
		"text":     {`{"browser": "always"}`, "", "changed /a"},
		"pictures": {`{"formats": ["screenshot"], "full_page": true}`, "initial /a", "initial /a"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, also := range []bool{false, true} {
				b := newBench(t, map[string]string{"/a": "<p>one<p>two" + asks})
				browser := &clearer{Fake: &scrape.Fake{Client: b.crawler.Client}}
				b.crawler.Reader = scrape.NewReader(b.crawler.Client, browser)
				b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": `+test.page+`}`)
				b.want("the first check", b.comes("m"), "initial /a")
				update := func() {
					t.Helper()
					p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a")
					if err != nil {
						t.Fatal(err)
					}
					p.Made = "by a webb before this one"
					if err := b.store.Watch(t.Context(), "m", p); err != nil {
						t.Fatal(err)
					}
				}

				update()
				browser.banner = "div.ask"
				if !also {
					b.show(map[string]string{"/a": "<p>one<p>two"})
					b.want("the banner is left out from now on", b.comes("m"), test.same)
				} else {
					b.show(map[string]string{"/a": "<p>one<p>2"})
					b.want("the page changed too", b.comes("m"), test.changed)
					if c := b.change(); strings.Contains(string(c.Difference), "cookies") {
						t.Errorf("the difference speaks of the banner: %s", c.Difference)
					}
				}
				update()
				b.show(map[string]string{"/a": "<p>one<p>three"})
				b.want("a webb that knows the same one", b.comes("m"), "changed /a")
				browser.banner = ""
				b.want("the banner did not come", b.comes("m"), "")
				browser.banner = "div.ask"
				b.want("it came again", b.comes("m"), "")
			}
		})
	}
}
