package site

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRobots(t *testing.T) {
	const text = `# The site's rules
User-agent: other
User-agent: Webb/2.0
Disallow: /private
Allow: /private/open
Disallow: /*.pdf$
Disallow: /search?*q=
Crawl-delay: 2.5

User-agent: *
Disallow: /
Sitemap: https://example.com/sitemap.xml
`
	own := ParseRobots(text, "webb")
	for path, want := range map[string]bool{
		"/": true, "/public": true, "/private": false, "/privately": false, "/private/a": false, "/private/open/a": true,
		"/a.pdf": false, "/a.pdf?x=1": true, "/search?a=1&q=2": false, "/search": true, "/%70rivate": false, "/robots.txt": true,
	} {
		u, _ := url.Parse("https://example.com" + path)
		if got := own.Allows(u); got != want {
			t.Errorf("%s: allowed %v, want %v", path, got, want)
		}
	}
	if own.delay != 2500*time.Millisecond || len(own.Sitemaps) != 1 {
		t.Errorf("%+v", own)
	}
	root, _ := url.Parse("https://example.com")
	if ParseRobots(text, "someone").Allows(root) {
		t.Error("the rules for every agent do not hold for one without its own")
	}
	if !ParseRobots("<html>Not found</html>", "webb").Allows(root) {
		t.Error("a page that is no robots.txt forbids something")
	}
	if !ParseRobots("User-agent: *\nDisallow:\n", "webb").Allows(root) {
		t.Error("an empty rule forbids something")
	}
	if n := len(ParseRobots(strings.Repeat("User-agent: *\n", 1000)+strings.Repeat("Disallow: /a\n", 1000), "webb").rules); n != 1000 {
		t.Errorf("1,000 rules for an agent that is named 1,000 times are kept as %d", n)
	}
	if d := ParseRobots("User-agent: *\nCrawl-delay: 9999999999999", "webb").delay; d != maxCrawlDelay {
		t.Errorf("a delay of years is kept as %v", d)
	}
}
