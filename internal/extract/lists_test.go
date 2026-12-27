package extract

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestListsThatNeedNoRule(t *testing.T) {
	for _, c := range []struct{ name, body, contentType, want, keys string }{
		{"RSS", `<rss><channel><title>News</title>
			<item><guid isPermaLink="false">17</guid><link>/1</link><title>One</title><pubDate>Wed, 04 Mar 2026 10:00:00 GMT</pubDate><description>&lt;p&gt;In&lt;/p&gt;&lt;p&gt;short&lt;/p&gt;</description></item>
			<item><link>https://example.com/2</link><category>API</category><category>A &amp;amp; B</category></item>
			<item><title>Down</title><pubDate>today</pubDate></item><item><title>Down</title></item></channel></rss>`, "application/rss+xml",
			`[{"description":"In short","id":"17","published":"Wed, 04 Mar 2026 10:00:00 GMT","title":"One","url":"https://example.com/1"},{"tags":["API","A & B"],"url":"https://example.com/2"},{"published":"today","title":"Down"},{"title":"Down"}]`,
			"17\nhttps://example.com/2\n" + `["Down","today"]` + "\n" + `["Down",null]`},
		{"Atom", `<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>tag:1</id><title>v1.0</title><link href="/v1"/><updated>2026-03-04</updated><author><name>Ann</name></author><content type="html">&lt;b&gt;New&lt;/b&gt;</content></entry></feed>`, "text/xml",
			`[{"author":"Ann","description":"New","id":"tag:1","modified":"2026-03-04","title":"v1.0","url":"https://example.com/v1"}]`, "tag:1"},
		{"sitemap", `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://example.com/a</loc><lastmod>2026-03-04</lastmod></url><url><loc>https://example.com/b</loc></url></urlset>`, "application/xml",
			`[{"modified":"2026-03-04","url":"https://example.com/a"},{"url":"https://example.com/b"}]`, "https://example.com/a\nhttps://example.com/b"},
		{"index of sitemaps", `<sitemapindex><sitemap><loc>https://example.com/1.xml</loc></sitemap></sitemapindex>`, "text/html",
			`[{"url":"https://example.com/1.xml"}]`, "https://example.com/1.xml"},
		{"sitemap of plain addresses", "https://example.com/a\nhttps://example.com/b\n", "text/plain",
			`[{"url":"https://example.com/a"},{"url":"https://example.com/b"}]`, "https://example.com/a\nhttps://example.com/b"},
		{"llms.txt", "\ufeff# Site\n\n> What it is\n\n- Not a link\n\n## Docs ##\n\nSome [links](/no).\n\n- [Start](start.md): How to [begin](/no)\n* **[A [b]](<https://example.org/a b>)** - Notes\r\n" +
			"1. [Set](/wiki/Set_(maths) \"Sets\")\n- [Mail](mailto:a@example.com)\n```\n- [Code](/no)\n```\n## More\n  - [Last](https://example.com/last)", "text/plain; charset=utf-8",
			`[{"description":"How to [begin](/no)","section":"Docs","title":"Start","url":"https://example.com/docs/start.md"},` +
				`{"description":"Notes","section":"Docs","title":"A [b]","url":"https://example.org/a%20b"},` +
				`{"section":"Docs","title":"Set","url":"https://example.com/wiki/Set_(maths)"},` +
				`{"section":"More","title":"Last","url":"https://example.com/last"}]`,
			"https://example.com/docs/start.md\nhttps://example.org/a%20b\nhttps://example.com/wiki/Set_(maths)\nhttps://example.com/last"},
		{"llms.txt with a base of its own", "# Site\n\nBase URL: https://example.org/docs\n\n## C#\n- [A](a.md)", "text/markdown",
			`[{"section":"C#","title":"A","url":"https://example.org/docs/a.md"}]`, "https://example.org/docs/a.md"},
	} {
		got, text, err := take(t, rules(t, `{"entries": {}}`), c.body, c.contentType)
		if want := `{"entries":` + c.want + `}`; err != nil || text != want || strings.Join(got.Keys, "\n") != c.keys {
			t.Errorf("%s: got\n%s, %v, want\n%s", c.name, text, err, want)
			if got != nil {
				t.Errorf("%s: keys %q", c.name, got.Keys)
			}
		}
	}
}

func TestListsThatNeedNoRuleTakeAKey(t *testing.T) {
	const feed = `<rss><channel><item><guid>a</guid><link>https://example.com/1</link></item></channel></rss>`
	if got, _, err := take(t, rules(t, `{"entries": {"key": "url"}}`), feed, "text/xml"); err != nil || got.Keys[0] != "https://example.com/1" {
		t.Errorf("got %+v, %v", got, err)
	}
	refuses(t, "one that an entry does not have", `{"entries": {"key": "title"}}`, feed, "text/xml", failure.Empty, "entry 1 of the list has no title")
}

func TestListsThatCannotBeTaken(t *testing.T) {
	const rule = `{"entries": {"allow_empty": true}}`
	for _, c := range []struct {
		name, body, contentType string
		code                    failure.Code
		says                    string
	}{
		{"a page", "<h1>Not found</h1>", htmlDoc, failure.UnsupportedType, "is not a feed, a sitemap or an llms.txt"},
		{"a page that begins as llms.txt does", "# Site", htmlDoc, failure.UnsupportedType, "is not a feed"},
		{"a text", "Server error", "text/plain", failure.UnsupportedType, "is not a feed"},
		{"JSON", `{"items": []}`, jsonDoc, failure.UnsupportedType, "is not a feed"},
		{"nothing", "", "text/plain", failure.UnsupportedType, "is not a feed"},
		{"a feed that is cut short", "<rss><channel><item><guid>a</guid></item>", "text/xml", failure.UnsupportedType, "cannot be read"},
		{"a sitemap that is cut short", "<urlset><url><loc>https://example.com/a</loc></url>", "text/xml", failure.UnsupportedType, "cannot be read"},
		{"an entry that nothing tells from others", "<rss><channel><item><description>a</description></item></channel></rss>", "text/xml", failure.Empty, "entry 1 of the list has none of title, published"},
	} {
		refuses(t, c.name, rule, c.body, c.contentType, c.code, c.says)
	}
	refuses(t, "a feed without entries", `{"entries": {}}`, "<rss><channel/></rss>", "text/xml", failure.Empty, "the list has no entries")
	gives(t, "a feed without entries, which may be", rule, "<rss><channel/></rss>", "text/xml", `{"entries":[]}`)
	gives(t, "an llms.txt without links, which may be", rule, "# Site", "text/plain", `{"entries":[]}`)
}
