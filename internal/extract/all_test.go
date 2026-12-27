package extract

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestAFieldTakesAllThereAre(t *testing.T) {
	const posts = `<article><h2>One</h2><a class="tag" href="/news">News</a><a class="tag" href="/api"> The
		API </a><a class="tag"></a></article><article><h2>Two</h2></article>`
	gives(t, "of a page", `{"fields": {"tags": {"selector": ".tag", "all": true}, "to": {"selector": ".tag", "attribute": "href", "all": true}, "first": ".tag"}}`, posts, htmlDoc,
		`{"fields":{"first":"News","tags":["News","The API"],"to":["https://example.com/news","https://example.com/api"]}}`)
	gives(t, "of an entry, which may have none", `{"entries": {"selector": "article", "fields": {"title": "h2", "tags": {"selector": ".tag", "all": true}}}}`, posts, htmlDoc,
		`{"entries":[{"tags":["News","The API"],"title":"One"},{"tags":null,"title":"Two"}]}`)
	gives(t, "of a section", `{"entries": {"selector": "h2", "section": true, "fields": {"title": "h2", "items": {"selector": "li", "all": true}}}}`,
		`<h2>A</h2><ul><li>1</li><li>2</li></ul><ol><li>3</li></ol><h2>B</h2><p>none</p>`, htmlDoc,
		`{"entries":[{"items":["1","2","3"],"title":"A"},{"items":null,"title":"B"}]}`)
	gives(t, "a part of each, without those that do not have it", `{"fields": {"prices": {"selector": "td", "match": "/\\$(\\d+)/", "all": true}}}`,
		`<table><tr><td>$5</td><td>free</td><td>from $20 a month</td></tr></table>`, htmlDoc, `{"fields":{"prices":["5","20"]}}`)
	gives(t, "of JSON", `{"fields": {"names": {"path": "plans.*.name", "all": true}, "all": {"path": "plans", "all": true}}}`,
		`{"plans": [{"name": "Free"}, {"name": null}, {"name": "Pro"}]}`, jsonDoc,
		`{"fields":{"all":[[{"name":"Free"},{"name":null},{"name":"Pro"}]],"names":["Free","Pro"]}}`)
	gives(t, "of JSON within a page", `{"fields": {"prices": {"selector": "script", "path": "price", "all": true}}}`,
		`<script type="application/json">{"price": 5}</script><script>var a</script><script type="application/json">{"price": 6}</script>`, htmlDoc,
		`{"fields":{"prices":[5,6]}}`)

	refuses(t, "one that is required and has none", `{"entries": {"selector": "article", "fields": {"title": "h2", "tags": {"selector": ".tag", "all": true, "required": true}}}}`, posts, htmlDoc, failure.Empty, "tags is required")
	refuses(t, "a page that has none", `{"fields": {"prices": {"selector": "td", "match": "/\\$\\d+/", "all": true}}}`, `<table><tr><td>free</td></tr></table>`, htmlDoc, failure.Empty, "is not in “free”")
	// Each element's text is that of all within it.
	deep := strings.Repeat("<div>", 400) + strings.Repeat("a", 200_000) + strings.Repeat("</div>", 400)
	refuses(t, "more than a page may give", `{"fields": {"all": {"selector": "div", "all": true}}}`, deep, htmlDoc, failure.TooLarge, "32 MB")

	for rule, says := range map[string]string{
		`{"entries": {"selector": "li", "fields": {"a": {"attribute": "id", "all": true}}}}`:               "entries.fields.a: all",
		`{"entries": {"selector": "li", "fields": {"a": {"selector": "h2", "above": true, "all": true}}}}`: "entries.fields.a: above",
	} {
		r, err := read(t, rule)
		if err == nil {
			_, err = Compile(r)
		}
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: got %v, want one that says %q", rule, err, says)
		}
	}
}
