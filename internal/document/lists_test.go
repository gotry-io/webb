package document

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestEntriesOfFeeds(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       Entry
	}{
		{"RSS", `<rss xmlns:dc="d" xmlns:content="c"><channel><item><title>A &amp;amp;
			B</title><link> https://example.com/1 </link><guid isPermaLink="false"> 17 </guid>
			<pubDate>Wed, 04 Mar 2026 10:00:00 GMT</pubDate><dc:creator>Ann</dc:creator><category> New
			models </category><category domain="d">AI &amp;amp; You</category><category/><category>new models</category><dc:subject>API</dc:subject><description>Short</description><content:encoded>&lt;p&gt;Long&lt;/p&gt;</content:encoded></item></channel></rss>`,
			Entry{ID: "17", Link: "https://example.com/1", Title: "A & B", Author: "Ann", Tags: []string{"New models", "AI & You", "API"}, Published: "Wed, 04 Mar 2026 10:00:00 GMT", Summary: "Short", Content: "<p>Long</p>"}},
		{"Atom", `<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>tag:1</id><title>1 &lt; 2</title><link rel="self" href="/x"/><link href="/1"/>
			<published>2026-03-04</published><updated>2026-03-05</updated><author><name>Ann</name></author><category term="new-models" label="New models"/><category term="API"/><summary>a &lt; b</summary><content type="html">&lt;p&gt;Long&lt;/p&gt;</content></entry></feed>`,
			Entry{ID: "tag:1", Link: "/1", Title: "1 < 2", Author: "Ann", Tags: []string{"New models", "API"}, Published: "2026-03-04", Modified: "2026-03-05", Summary: "a &lt; b", Content: "<p>Long</p>"}},
		{"RDF", `<rdf:RDF xmlns:rdf="r" xmlns:dc="d"><channel/><item rdf:about="https://example.com/1"><title>One</title><dc:date>2026</dc:date></item></rdf:RDF>`,
			Entry{ID: "https://example.com/1", Title: "One", Published: "2026"}},
		{"JSON Feed", `{"version":"https://jsonfeed.org/version/1.1","items":[{"id":"a","url":"https://example.com/1","title":"<One>","summary":"a < b","content_text":"c","date_modified":"2026-03-05","authors":[{"name":"Ann"},{"name":"Bo"}],"tags":["API",""," b "]}]}`,
			Entry{ID: "a", Link: "https://example.com/1", Title: "<One>", Author: "Ann, Bo", Tags: []string{"API", "b"}, Modified: "2026-03-05", Summary: "<p>a &lt; b</p>", Content: "<p>c</p>"}},
		{"JSON Feed with a number for an identifier", `{"version":"https://jsonfeed.org/version/1","items":[{"id":12345678901234567890}]}`,
			Entry{ID: "12345678901234567890"}},
	} {
		got, err := EntriesOf(t.Context(), []byte(c.body), KindOf([]byte(c.body), ""))
		if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], c.want) {
			t.Errorf("%s: got %+v, %v, want %+v", c.name, got, err, c.want)
		}
	}
	if got, err := EntriesOf(t.Context(), []byte("<rss><channel><item><title>One</title></item>"), Feed); !failure.Is(err, failure.UnsupportedType) {
		t.Errorf("a feed that is cut short: got %v, %v", got, err)
	}
}

func TestSitemapOf(t *testing.T) {
	const pages = `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:video="http://www.google.com/schemas/sitemap-video/1.1">
		<url><loc>https://example.com/a?x=1&amp;y=2</loc><video:video><video:loc>https://example.com/v</video:loc></video:video><lastmod> 2026-03-04 </lastmod></url>
		<url><lastmod>2026-03-05</lastmod></url><url><loc>https://example.com/b</loc></url></urlset>`
	want := []Place{{URL: "https://example.com/a?x=1&y=2", Modified: "2026-03-04"}, {URL: "https://example.com/b"}}
	for name, body := range map[string][]byte{"plain": []byte(pages), "packed": gzipped(t, pages)} {
		if got, err := SitemapOf(body); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %+v, %v, want %+v", name, got, err, want)
		}
	}
	index := `<sitemapindex><sitemap><loc>https://example.com/1.xml</loc><lastmod>2026</lastmod></sitemap></sitemapindex>`
	if got, err := SitemapOf([]byte(index)); err != nil || !slices.Equal(got, []Place{{URL: "https://example.com/1.xml", Modified: "2026", Sitemap: true}}) {
		t.Errorf("an index: got %+v, %v", got, err)
	}
	if got, err := SitemapOf([]byte("https://example.com/a\r\nhttps://example.com/b\n")); err != nil || len(got) != 2 {
		t.Errorf("plain addresses: got %+v, %v", got, err)
	}
	if got, err := SitemapOf([]byte("<urlset></urlset>")); err != nil || len(got) != 0 {
		t.Errorf("one that lists nothing: got %+v, %v", got, err)
	}
}

func TestSitemapsThatCannotBeRead(t *testing.T) {
	const one = `<urlset><url><loc>https://example.com/a</loc></url>`
	for name, body := range map[string][]byte{"cut short": []byte(one), "cut short while packed": gzipped(t, one+"</urlset>")[:60]} {
		got, err := SitemapOf(body)
		if !failure.Is(err, failure.UnsupportedType) || len(got) > 1 {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
	if got, _ := SitemapOf([]byte(one)); len(got) != 1 {
		t.Errorf("one that is cut short is given as far as it goes: got %+v", got)
	}
	for _, body := range []string{"", "text", "<html><body>Not found", "https://example.com/ is down", "<rss><channel/></rss>"} {
		if got, err := SitemapOf([]byte(body)); !errors.Is(err, ErrNoSitemap) {
			t.Errorf("%q: got %+v, %v, want that it is no sitemap", body, got, err)
		}
	}
	var many bytes.Buffer
	for i := range maxPlaces + 1 {
		fmt.Fprintf(&many, "https://example.com/%d\n", i)
	}
	if got, err := SitemapOf(many.Bytes()); !failure.Is(err, failure.TooLarge) || len(got) != maxPlaces {
		t.Errorf("more addresses than are taken: got %d, %v", len(got), err)
	}
	if _, err := SitemapOf(bytes.Repeat(gzipped(t, strings.Repeat(" ", 1<<20)), maxSitemap>>20+1)); !failure.Is(err, failure.TooLarge) {
		t.Errorf("one that unpacks to more than is allowed: got %v", err)
	}
	const only = "https://example.com/a"
	most := gzipped(t, only+strings.Repeat("\n", maxSitemap-len(only)))
	if got, err := SitemapOf(most); err != nil || len(got) != 1 || got[0].URL != only {
		t.Errorf("one that unpacks to as much as is allowed: got %+v, %v", got, err)
	}
}

func gzipped(t *testing.T, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
