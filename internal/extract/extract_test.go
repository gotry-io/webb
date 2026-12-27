package extract

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

const (
	address = "https://example.com/docs/page"
	htmlDoc = "text/html; charset=utf-8"
	jsonDoc = "application/json"
)

func rules(t *testing.T, text string) *Extraction {
	t.Helper()
	r, err := read(t, text)
	if err != nil {
		t.Fatal(err)
	}
	x, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// take applies rules to a response that is no document, and writes what they gave.
func take(t *testing.T, x *Extraction, body, contentType string) (*Result, string, error) {
	t.Helper()
	response := Response{Body: []byte(body), Type: contentType}
	got, err := x.Of(t.Context(), response, response, address)
	if err != nil {
		return nil, "", err
	}
	text, err := json.Marshal(got, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return got, string(text), nil
}

func gives(t *testing.T, name, rule, body, contentType, want string) {
	t.Helper()
	if _, got, err := take(t, rules(t, rule), body, contentType); err != nil || got != want {
		t.Errorf("%s: got\n%s, %v, want\n%s", name, got, err, want)
	}
}

func refuses(t *testing.T, name, rule, body, contentType string, code failure.Code, says string) {
	t.Helper()
	if _, got, err := take(t, rules(t, rule), body, contentType); !failure.Is(err, code) || !strings.Contains(err.Error(), says) {
		t.Errorf("%s: got %.200s, %v, want %s that says %q", name, got, err, code, says)
	}
}

func TestFields(t *testing.T) {
	const page = `<!doctype html><html><head><title>Plans</title><meta itemprop="price" content="20"><base href="/shop/"></head><body>
		<template><p class="price">{{price}}</p></template>
		<div class="plan"><b class="price"> $20
			<small>a month</small><script>var a</script></b><a href="buy">Buy</a><a>None</a></div>
		<div class="plan"><b class="price">$50</b></div>
		<img class="late" src="data:image/gif;base64,AA" data-src="late.png"><video poster="still.png"></video>
		<time datetime="2026-12-01">today</time>
		<select><option>S</option><option selected value="m">Medium</option></select><input name="q" value="typed"><textarea>Text
			area</textarea>
		<table><tr><th>Weight</th><td>2 kg</td></tr><tr><th>Price in all</th><td>$22</td></tr></table>
		<p id="empty"> <span></span></p><div id="mixed">One<p>Two</p>Three<b>4</b></div><p id="broken">open <b>bold<p>next</body></html>`
	for rule, want := range map[string]string{
		`".price"`: `"$20 a month"`,
		`".gone"`:  `null`,
		`"#empty"`: `null`,
		`"#mixed"`: `"One Two Three4"`,
		`"title"`:  `"Plans"`,
		`"meta"`:   `null`,
		`{"selector": "meta[itemprop=price]", "attribute": "content"}`: `"20"`,
		`{"selector": ".plan a", "attribute": "HREF"}`:                 `"https://example.com/shop/buy"`,
		`{"selector": ".late", "attribute": "src"}`:                    `"https://example.com/shop/late.png"`,
		`{"selector": "video", "attribute": "poster"}`:                 `"https://example.com/shop/still.png"`,
		`{"selector": ".late", "attribute": "data-src"}`:               `"late.png"`,
		`{"selector": "time", "attribute": "datetime"}`:                `"2026-12-01"`,
		`{"selector": "time", "attribute": "title"}`:                   `null`,
		`"select option[selected]"`:                                    `"Medium"`,
		`{"selector": "input", "attribute": "value"}`:                  `"typed"`,
		`"textarea"`:                          `"Text area"`,
		`"tr:has(th:contains(\"price\")) td"`: `"$22"`,
		`"th:contains(\"Price\") + td"`:       `"$22"`,
		`".gone, time"`:                       `"today"`,
		`"#broken"`:                           `"open bold"`,
	} {
		gives(t, rule, `{"fields": {"sure": "title", "a": `+rule+`}}`, page, htmlDoc, `{"fields":{"a":`+want+`,"sure":"Plans"}}`)
	}
}

// The link of a heading to itself often has a space of no width for its text.
func TestAValueEndsWhereWhatIsSeenOfItEnds(t *testing.T) {
	const page = "<h2>Version 2<a href='#v2'>\u200b</a></h2><p>\ufeffa \u200b b\u200bc co\u00adop\u00ad\u2060</p><i>\u200b</i><b>\u200c👩\u200d💻\u200e</b>"
	gives(t, "the end of a text", `{"fields": {"a": "h2", "b": "h2 /\\d$/"}}`, page, htmlDoc, `{"fields":{"a":"Version 2","b":"2"}}`)
	gives(t, "the ends of its words", `{"fields": {"a": "p"}}`, page, htmlDoc, `{"fields":{"a":"a b`+"\u200bc co\u00adop"+`"}}`)
	gives(t, "characters that change what is seen", `{"fields": {"a": "b"}}`, page, htmlDoc, `{"fields":{"a":"`+"\u200c👩\u200d💻\u200e"+`"}}`)
	refuses(t, "a text of nothing else", `{"fields": {"a": "h2", "b": {"selector": "i", "required": true}}}`, page, htmlDoc, failure.Empty, "b is required and matched nothing")
}

func TestAnAddressIsFoundAsThePageWritesItAndInFull(t *testing.T) {
	const page = `<base href="/shop/"><a href="/blog/one">One</a><a href="two">Two</a><a href="https://example.com/blog/three">Three</a>
		<iframe srcdoc="<base href='/framed/'><img alt=x src='four.png'>"></iframe>`
	for selector, want := range map[string]string{
		`a[href^='/blog/']`:                       `["https://example.com/blog/one"]`,
		`a[href^='https://example.com/blog/']`:    `["https://example.com/blog/one","https://example.com/blog/three"]`,
		`a[href='two']`:                           `["https://example.com/shop/two"]`,
		`a[href='https://example.com/shop/two']`:  `["https://example.com/shop/two"]`,
		`a:not([href^='/blog/'])`:                 `["https://example.com/shop/two","https://example.com/blog/three"]`,
		`a[href!='https://example.com/shop/two']`: `["https://example.com/blog/one","https://example.com/blog/three"]`,
	} {
		gives(t, selector, `{"fields": {"to": {"selector": "`+selector+`", "attribute": "href", "all": true}}}`, page, htmlDoc, `{"fields":{"to":`+want+`}}`)
	}
	gives(t, "in a frame", `{"fields": {"to": "img[src='four.png']@src"}}`, page, htmlDoc, `{"fields":{"to":"https://example.com/framed/four.png"}}`)
}

func TestAPartOfAValue(t *testing.T) {
	const page = `<h1>Release  v2.4.1
		(stable)</h1><p class="stock">128 in stock at 3 shops</p><p class="price">Sold out</p><p class="price">12 €</p><a href="/item?id=4711">Thread</a>
		<script type="application/json">{"tag": "v1.5", "size": 1200, "of": {"a": "b1"}, "none": null}</script>
		<ul><li title="No. 7">9 points</li><li title="No. 8">10 points</li></ul>`
	for rule, want := range map[string]string{
		`"h1 /v([\\d.]+)/"`:               `"2.4.1"`,
		`"h1 /v[\\d.]+ \\(\\w+\\)$/"`:     `"v2.4.1 (stable)"`,
		`".stock /(\\d+) in stock/"`:      `"128"`,
		`".stock /at (?:about )?(\\d+)/"`: `"3"`,
		`".stock /IN STOCK/"`:             `null`,
		`".stock /IN STOCK/i"`:            `"in stock"`,
		`".stock /stock( of old)?/"`:      `null`, // the part is not there
		`".price /(\\d+) €/"`:             `null`, // and is not looked for in another element
		`"a@href /id=(\\d+)/"`:            `"4711"`,
		`"a@href /^https:\\/\\/([^/]+)/"`: `"example.com"`,
		`"a@title /./"`:                   `null`,
		`".gone /x/"`:                     `null`,
		`{"selector": "script", "path": "tag", "match": "/v(.+)/"}`: `"1.5"`,
		`{"selector": "script", "path": "size", "match": "/^12/"}`:  `"12"`,
		`{"selector": "script", "path": "of", "match": "/b\\d/"}`:   `"b1"`,
		`{"selector": "script", "path": "none", "match": "/./"}`:    `null`,
	} {
		gives(t, rule, `{"fields": {"sure": ".price", "a": `+rule+`}}`, page, htmlDoc, `{"fields":{"a":`+want+`,"sure":"Sold out"}}`)
	}
	gives(t, "of an entry", `{"entries": {"selector": "li", "fields": {"id": "@title /\\d+/", "points": "/^\\d+/"}}}`, page, htmlDoc,
		`{"entries":[{"id":"7","points":"9"},{"id":"8","points":"10"}]}`)
	gives(t, "of JSON", `{"fields": {"a": {"path": "tag", "match": "/[0-9.]+/"}}}`, `{"tag": "v1.5"}`, jsonDoc, `{"fields":{"a":"1.5"}}`)
	refuses(t, "all of them", `{"fields": {"a": ".gone", "b": "h1 /V(.+)/"}}`, page, htmlDoc, failure.Empty, "or the rules are wrong; /V(.+)/ is not in “Release v2.4.1 (stable)”")
	refuses(t, "a required one", `{"fields": {"a": {"selector": ".price", "match": "/€/", "required": true}}}`, page, htmlDoc, failure.Empty, "a is required, and /€/ is not in “Sold out”")
	refuses(t, "of a key", `{"entries": {"selector": "li", "key": "id", "fields": {"id": "@title /7/"}}}`, page, htmlDoc, failure.Empty, "entry 2 of the list has no id")
	_, _, err := take(t, rules(t, `{"fields": {"a": "h1 /x/"}}`), page, htmlDoc)
	if f := failure.Of(err); f == nil || strings.Contains(f.Own(), "stable") {
		t.Errorf("%v: the page's words are among webb's own", err)
	}
}

func TestFieldsThatHoldNothing(t *testing.T) {
	const page = `<h1>Title</h1><p></p>`
	refuses(t, "all of them", `{"fields": {"a": ".gone", "b": "p"}}`, page, htmlDoc, failure.Empty, "none of the fields matched anything")
	refuses(t, "a required one", `{"fields": {"a": "h1", "b": {"selector": "p", "required": true}}}`, page, htmlDoc, failure.Empty, "b is required and matched nothing")
	refuses(t, "an empty response", `{"fields": {"a": "h1"}}`, "", htmlDoc, failure.Empty, "none of the fields matched anything")
	refuses(t, "a response without elements", `{"fields": {"a": "h1"}}`, `{"a": 1}`, jsonDoc, failure.UnsupportedType, "no elements to select")
	refuses(t, "a response that is no JSON", `{"fields": {"a": {"path": "a"}}}`, page, htmlDoc, failure.UnsupportedType, "is not JSON")
	refuses(t, "JSON that is cut short", `{"fields": {"a": {"path": "a"}}}`, `{"a": 1, "b": [`, jsonDoc, failure.UnsupportedType, "is not JSON")
}

func TestEncodings(t *testing.T) {
	gives(t, "a page", `{"fields": {"a": "p"}}`, "<p>caf\xe9</p>", "text/html; charset=iso-8859-1", `{"fields":{"a":"café"}}`)
	gives(t, "JSON", `{"fields": {"a": {"path": "a"}}}`, "{\"a\": \"caf\xe9\"}", "application/json; charset=iso-8859-1", `{"fields":{"a":"café"}}`)
	gives(t, "JSON without a type", `{"fields": {"a": {"path": "a"}}}`, "\ufeff"+`{"b": "`+strings.Repeat("-", 2000)+`", "a": "café"}`, "", `{"fields":{"a":"café"}}`)
	gives(t, "a page that is not in its encoding", `{"fields": {"a": "p"}}`, "<p>caf\xff</p>", htmlDoc, `{"fields":{"a":"caf�"}}`)
}

func TestEntries(t *testing.T) {
	const page = `<ul>
		<li class="post"><h2>One</h2><a href="/1">Read</a><time>1 Dec</time></li>
		<li class="post"><h2>Two</h2><a href="/2">Read</a></li>
		<li class="ad">Buy</li></ul>`
	const fields = `"fields": {"title": "h2", "url": {"selector": "a", "attribute": "href"}, "date": "time"}`
	const want = `{"entries":[{"date":"1 Dec","title":"One","url":"https://example.com/1"},{"date":null,"title":"Two","url":"https://example.com/2"}]}`
	for name, c := range map[string]struct{ key, keys string }{
		"one field":       {`"key": "url",`, "https://example.com/1\nhttps://example.com/2"},
		"several fields":  {`"key": ["title", "url"],`, `["One","https://example.com/1"]` + "\n" + `["Two","https://example.com/2"]`},
		"without any key": {``, `["1 Dec","One","https://example.com/1"]` + "\n" + `[null,"Two","https://example.com/2"]`},
	} {
		got, text, err := take(t, rules(t, `{"entries": {"selector": ".post", `+c.key+fields+`}}`), page, htmlDoc)
		if err != nil || text != want || strings.Join(got.Keys, "\n") != c.keys || got.Warnings.String() != "" {
			t.Errorf("%s: got %s, %+v, %v", name, text, got, err)
		}
	}
	gives(t, "the element itself", `{"entries": {"selector": "a", "fields": {"text": {}, "url": {"attribute": "href"}}}}`, page, htmlDoc,
		`{"entries":[{"text":"Read","url":"https://example.com/1"},{"text":"Read","url":"https://example.com/2"}]}`)
	gives(t, "beside fields", `{"fields": {"ad": ".ad"}, "entries": {"selector": "h2", "fields": {"a": {}}}}`, page, htmlDoc,
		`{"fields":{"ad":"Buy"},"entries":[{"a":"One"},{"a":"Two"}]}`)
	gives(t, "none, which may be", `{"entries": {"selector": ".gone", "fields": {"a": {}}, "allow_empty": true}}`, page, htmlDoc, `{"entries":[]}`)

	refuses(t, "none", `{"entries": {"selector": ".gone", "fields": {"a": {}}}}`, page, htmlDoc, failure.Empty, "the list has no entries")
	refuses(t, "one without its key", `{"entries": {"selector": "li", "key": "title", "fields": {"title": "h2", "text": {}}}}`, page, htmlDoc, failure.Empty, "entry 3 of the list has no title")
	refuses(t, "one without a required field", `{"entries": {"selector": "li", "fields": {"title": {"selector": "h2", "required": true}, "text": {}}}}`, page, htmlDoc, failure.Empty, "entry 3 of the list: title is required")
	refuses(t, "one without any field", `{"entries": {"selector": "li", "fields": {"title": "h2", "date": "time"}}}`, page, htmlDoc, failure.Empty, "entry 3 of the list has none of date, title")

	got, _, err := take(t, rules(t, `{"entries": {"selector": "li", "key": "a", "fields": {"a": {"attribute": "class"}}}}`), page, htmlDoc)
	if err != nil || len(got.Entries) != 3 || got.Warnings.String() != "1 of the 3 entries has the key of another" {
		t.Errorf("entries that share a key: got %+v, %v", got, err)
	}
}

func TestJSON(t *testing.T) {
	const doc = `{"data": {"items": [
		{"id": 9007199254740993, "name": "One", "price": 1.50, "tags": ["a", "b"], "sizes": {"S": 1}, "gone": null, "text": ""},
		{"id": 2, "name": "T\u0077o", "sale": true}]},
		"v1.5": {"*": "star", "2026": "year"}, "none": null, "empty": [], "twice": 1, "twice": 2, "one": {"id": 7}}`
	for path, want := range map[string]string{
		"data.items.0.name":        `"One"`,
		"data.items.0.id":          `9007199254740993`,
		"data.items.0.price":       `1.50`,
		"data.items.0.tags":        `["a","b"]`,
		"data.items.0.sizes":       `{"S":1}`,
		"data.items.1.name":        `"Two"`,
		"data.items.1.sale":        `true`,
		"data.items.*.sale":        `true`,
		"data.*.*.sale":            `true`,
		"data.items.*.gone":        `null`,
		"data.items.0.text":        `null`,
		"data.items.2.name":        `null`,
		"data.items.-1.name":       `null`,
		"data.items.name":          `null`,
		"data.items.0.name.0":      `null`,
		"Data":                     `null`,
		`v1\\.5.\\*`:               `"star"`,
		`v1\\.5.2026`:              `"year"`,
		"twice":                    `2`,
		"none":                     `null`,
		"99999999999999999999.one": `null`,
	} {
		gives(t, path, `{"fields": {"sure": {"path": "one.id"}, "a": {"path": "`+path+`"}}}`, doc, "text/plain", `{"fields":{"a":`+want+`,"sure":7}}`)
	}
	gives(t, "the whole document", `{"fields": {"a": {"path": ""}}}`, " 12 ", jsonDoc, `{"fields":{"a":12}}`)
	gives(t, "a document that is a text", `{"fields": {"a": {"path": ""}}}`, "\n \"a\" \n", jsonDoc, `{"fields":{"a":"a"}}`)
	gives(t, "a value with names given twice", `{"fields": {"a": {"path": "a"}}}`, "{\"a\": {\"c\": 9007199254740993, \"b\": 1, \"b\": \"<\xff\"}}", jsonDoc, `{"fields":{"a":{"b":"<�","c":9007199254740993}}}`)

	const fields = `"fields": {"id": {"path": "id"}}`
	gives(t, "entries", `{"entries": {"path": "data.items", "key": "id", "fields": {"id": {"path": "id"}, "sale": {"path": "sale"}}}}`, doc, jsonDoc,
		`{"entries":[{"id":9007199254740993,"sale":null},{"id":2,"sale":true}]}`)
	gives(t, "entries of a document that is a list", `{"entries": {"path": "", `+fields+`}}`, `[{"id": 1}, {"id": 2}]`, jsonDoc, `{"entries":[{"id":1},{"id":2}]}`)
	gives(t, "entries that are texts", `{"entries": {"path": "", "fields": {"a": {"path": ""}}}}`, `["a", "b"]`, jsonDoc, `{"entries":[{"a":"a"},{"a":"b"}]}`)
	gives(t, "entries of several lists", `{"entries": {"path": "*.list", `+fields+`}}`, `[{"list": [{"id": 1}]}, {}, {"list": [{"id": 2}]}]`, jsonDoc, `{"entries":[{"id":1},{"id":2}]}`)
	gives(t, "one entry that is not in a list", `{"entries": {"path": "one", `+fields+`}}`, doc, jsonDoc, `{"entries":[{"id":7}]}`)
	gives(t, "an empty list, which may be", `{"entries": {"path": "empty", "allow_empty": true, `+fields+`}}`, doc, jsonDoc, `{"entries":[]}`)
	gives(t, "null for an empty list", `{"entries": {"path": "none", "allow_empty": true, `+fields+`}}`, doc, jsonDoc, `{"entries":[]}`)
	refuses(t, "an empty list", `{"entries": {"path": "empty", `+fields+`}}`, doc, jsonDoc, failure.Empty, "the list has no entries")
	refuses(t, "a path that leads nowhere", `{"entries": {"path": "gone", "allow_empty": true, `+fields+`}}`, doc, jsonDoc, failure.Empty, "leads nowhere")

	got, _, err := take(t, rules(t, `{"entries": {"path": "data.items", "key": "id", `+fields+`}}`), doc, jsonDoc)
	if err != nil || strings.Join(got.Keys, " ") != "9007199254740993 2" {
		t.Errorf("keys that are numbers: got %+v, %v", got, err)
	}
}

func TestAFieldStandsAroundItsEntryInJSON(t *testing.T) {
	const doc = `{"id": "list", "date": "2026-12", "north": {"id": "n", "name": "North", "models": {"a": {"id": "a1"}, "b": {"id": "b1", "name": "B"}}},
		"south": {"id": "s", "name": null, "models": {"c": {"id": "c1"}}, "groups": [{"title": "G", "items": [{"id": "x"}, {"id": "y"}]}]}}`
	gives(t, "of the nearest that has it", `{"entries": {"path": "*.models.*", "key": ["of", "id"], "fields": {"id": {"path": "id"}, "of": {"path": "id", "above": true}, "name": {"path": "name", "above": true}, "month": {"path": "date", "above": true, "match": "/\\d+$/"}}}}`, doc, jsonDoc,
		`{"entries":[{"id":"a1","month":"12","name":"North","of":"n"},{"id":"b1","month":"12","name":"North","of":"n"},{"id":"c1","month":"12","name":null,"of":"s"}]}`)
	gives(t, "of a list's items", `{"entries": {"path": "*.groups.*.items", "fields": {"id": {"path": "id"}, "group": {"path": "title", "above": true}, "of": {"path": "id", "above": true}}}}`, doc, jsonDoc,
		`{"entries":[{"group":"G","id":"x","of":"s"},{"group":"G","id":"y","of":"s"}]}`)
	gives(t, "within a page", `{"entries": {"selector": "script", "path": "*.items", "fields": {"id": {"path": "id"}, "group": {"path": "title", "above": true}}}}`,
		`<script type="application/json">[{"title": "G", "items": [{"id": 1}]}]</script><script type="application/json">[{"items": [{"id": 2}]}]</script>`, htmlDoc,
		`{"entries":[{"group":"G","id":1},{"group":null,"id":2}]}`)
	refuses(t, "one that is required", `{"entries": {"path": "north.models.*", "fields": {"id": {"path": "id"}, "by": {"path": "by", "above": true, "required": true}}}}`, doc, jsonDoc, failure.Empty, "entry 1 of the list: by is required")

	// What stands around many entries is looked at once.
	var many strings.Builder
	many.WriteString(`{"items": [{"id": 0}`)
	for i := range 90_000 {
		fmt.Fprintf(&many, `, {"id": %d}`, i+1)
	}
	many.WriteString(`], "name": "All"}`)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	response := Response{Body: []byte(many.String()), Type: jsonDoc}
	got, err := rules(t, `{"entries": {"path": "items", "fields": {"id": {"path": "id"}, "of": {"path": "name", "above": true}, "by": {"path": "by", "above": true}}}}`).Of(ctx, response, response, address)
	if err != nil || len(got.Entries) != 90_001 || string(got.Entries[90_000]["of"]) != `"All"` {
		t.Errorf("many entries in one list: %v", err)
	}
}

func TestMarkdownIsLookedAtAsAPage(t *testing.T) {
	const text = "---\ntitle: Models\n---\n# Models\n\n## 2 March\n\n| Model | Price |\n|---|---|\n| [a](/a) | $1 |\n| b | $2 |\n\n<Update label=\"v2\">\n\nFaster.\n\n</Update>\n"
	const rule = `{"fields": {"title": "h1", "update": "update@label"}, "entries": {"selector": "tr:has(td)", "key": "model", "fields": {"day": {"selector": "h2", "above": true}, "model": "td:nth-child(1)", "price": "td:nth-child(2)", "url": "a@href"}}}`
	const want = `{"fields":{"title":"Models","update":"v2"},"entries":[{"day":"2 March","model":"a","price":"$1","url":"https://example.com/a"},{"day":"2 March","model":"b","price":"$2","url":null}]}`
	for _, kind := range []string{"text/markdown; charset=utf-8", "text/x-markdown", "text/plain"} {
		gives(t, kind, rule, text, kind, want)
	}
	refuses(t, "one that is too large", rule, strings.Repeat("a\n", 3<<20), "text/markdown", failure.TooLarge, "larger than 4 MB")
}

func TestJSONWithinAPage(t *testing.T) {
	const page = `<html><head>
		<script type="application/ld+json">{"@type": "Organization", "name": "Shop"}</script>
		<script type="application/ld+json">{"@type": "Product", broken</script>
		<script type="application/ld+json">{"@graph": [{"@type": "WebSite"}, {"@type": "Product", "offers": {"price": "20.00"}}]}</script>
		<script id="state" type="application/json">{"posts": [{"title": "a < b  c"}, {"title": "Two"}]}</script>
		<script>window.state = {"price": 1}</script></head>
		<body><div id="app" data-page='{"props": {"price": 20}}'></div>
		<p class="product" data-product='{"name": "One"}'>1</p><p class="product" data-product='{"name": "Two"}'>2</p></body></html>`
	for rule, want := range map[string]string{
		`{"selector": "script[type='application/ld+json']", "path": "@graph.*.offers.price"}`: `"20.00"`,
		`{"selector": "script[type='application/ld+json']", "path": "@type"}`:                 `"Organization"`,
		`{"selector": "script[type='application/ld+json']", "path": "offers.price"}`:          `null`,
		`{"selector": "script", "path": "price"}`:                                             `null`,
		`{"selector": "#app", "attribute": "data-page", "path": "props.price"}`:               `20`,
		`{"selector": "#app", "attribute": "data-gone", "path": ""}`:                          `null`,
		`{"selector": "#state", "path": "posts.0.title"}`:                                     `"a < b  c"`,
	} {
		gives(t, rule, `{"fields": {"sure": "p", "a": `+rule+`}}`, page, htmlDoc, `{"fields":{"a":`+want+`,"sure":"1"}}`)
	}
	gives(t, "entries", `{"entries": {"selector": "#state", "path": "posts", "fields": {"title": {"path": "title"}}}}`, page, htmlDoc,
		`{"entries":[{"title":"a < b  c"},{"title":"Two"}]}`)
	gives(t, "entries of several elements", `{"entries": {"selector": "script[type$=json]", "path": "@type", "fields": {"type": {"path": ""}}}}`, page, htmlDoc,
		`{"entries":[{"type":"Organization"}]}`)
	gives(t, "JSON of each entry", `{"entries": {"selector": ".product", "fields": {"name": {"attribute": "data-product", "path": "name"}, "at": {}}}}`, page, htmlDoc,
		`{"entries":[{"at":"1","name":"One"},{"at":"2","name":"Two"}]}`)
	refuses(t, "an element that is gone", `{"entries": {"selector": "#gone", "path": "posts", "fields": {"title": {"path": "title"}}, "allow_empty": true}}`, page, htmlDoc, failure.Empty, "leads nowhere")
}

func TestDocumentsAreLookedAtAsPages(t *testing.T) {
	sent := Response{Body: []byte(`{"version": "https://jsonfeed.org/version/1.1", "items": [{"id": "1", "title": "One"}]}`), Type: jsonDoc}
	page := Response{Body: []byte(`<h1>Feed</h1><h2>One</h2>`), Type: htmlDoc}
	for rule, want := range map[string]string{
		`{"fields": {"a": "h2"}, "entries": {}}`:    `{"fields":{"a":"One"},"entries":[{"id":"1","title":"One"}]}`,
		`{"fields": {"a": {"path": "items.0.id"}}}`: `{"fields":{"a":"1"}}`,
	} {
		got, err := rules(t, rule).Of(t.Context(), sent, page, address)
		if err != nil {
			t.Errorf("%s: %v", rule, err)
			continue
		}
		if text, _ := json.Marshal(got, json.Deterministic(true)); string(text) != want {
			t.Errorf("%s: got %s, want %s", rule, text, want)
		}
	}
}

func TestHostilePages(t *testing.T) {
	var open strings.Builder
	for i := range 450 {
		fmt.Fprintf(&open, "<i a=%d>", i)
	}
	repeating := "<p>" + open.String() + "</p>" + strings.Repeat("<p>x", 10_000)
	refuses(t, "elements nested too deep", `{"fields": {"a": "b"}}`, strings.Repeat("<div>", 5000)+"<b>1</b>", htmlDoc, failure.TooLarge, "nested too deep")
	refuses(t, "a page that is too large", `{"fields": {"a": "b"}}`, strings.Repeat("<b>1</b>", 2<<20), htmlDoc, failure.TooLarge, "10 MB")
	refuses(t, "JSON nested too deep", `{"fields": {"a": {"path": "0"}}}`, strings.Repeat("[", 100_000)+strings.Repeat("]", 100_000), jsonDoc, failure.UnsupportedType, "is not JSON")
	refuses(t, "a huge list", `{"entries": {"selector": "b", "fields": {"a": {}}}}`, strings.Repeat("<b>1</b>", maxEntries+1), htmlDoc, failure.TooLarge, "more than 100000 entries")
	refuses(t, "a huge list in JSON", `{"entries": {"path": "", "fields": {"a": {"path": ""}}}}`, "["+strings.Repeat("1,", maxEntries)+"1]", jsonDoc, failure.TooLarge, "more than 100000 entries")
	refuses(t, "entries that repeat one text", `{"entries": {"selector": "div", "fields": {"a": {}}}}`, strings.Repeat("<div>", 400)+strings.Repeat("text ", 100_000), htmlDoc, failure.TooLarge, "32 MB together")
	refuses(t, "elements that are repeated in each paragraph", `{"fields": {"a": "b"}}`, repeating, htmlDoc, failure.TooLarge, "2000000 elements")
	refuses(t, "a base that each link repeats", `{"fields": {"a": "b"}}`, `<base href="https://example.com/`+strings.Repeat("a", 20_000)+`/">`+strings.Repeat("<a href=b>", 5000), htmlDoc, failure.TooLarge, "64 MB")
	refuses(t, "JSON that names a member twice, and holds much", `{"fields": {"a": {"path": ""}}}`, `{"a": 1, "a": [`+strings.Repeat("1,", maxMembers)+`1]}`, jsonDoc, failure.TooLarge, "names a member twice")
	refuses(t, "a base that each link of an llms.txt repeats", `{"entries": {}}`, "# Site\nBase URL: https://example.com/"+strings.Repeat("a", 20_000)+"/\n"+strings.Repeat("- [A](b)\n", 5000), "text/plain", failure.TooLarge, "32 MB together")
	refuses(t, "a feed whose texts repeat elements", `{"entries": {}}`, "<rss><channel><item><title>a</title><description><![CDATA["+repeating+"]]></description></item></channel></rss>", "text/xml", failure.TooLarge, "2000000 elements")
	refuses(t, "a selector whose every step but the first is found everywhere", `{"fields": {"a": "z`+strings.Repeat(" div", 8)+` b"}}`, strings.Repeat("<div>", 500)+strings.Repeat("<b></b>", 1000), htmlDoc, failure.Empty, "none of the fields")
	gives(t, "a path as deep as they may be", `{"fields": {"a": {"path": "0`+strings.Repeat(".0", maxParts-1)+`"}}}`, strings.Repeat("[", maxParts)+"1"+strings.Repeat("]", maxParts), jsonDoc, `{"fields":{"a":1}}`)
}

// Characters that tell a terminal something, or turn letters around, are in no value,
// however deep it is and however it is written.
func TestCharacters(t *testing.T) {
	const page = "<b title=\"a\x1b[2Jb\">c\x1b]0;d\x07</b><script>{\"e\": [\"f\\u001b[2Jg\\u202eh\\ri\\tj\"]}</script>"
	gives(t, "an element's text", `{"fields": {"a": "b"}}`, page, htmlDoc, `{"fields":{"a":"c]0;d"}}`)
	gives(t, "an attribute", `{"fields": {"a": {"selector": "b", "attribute": "title"}}}`, page, htmlDoc, `{"fields":{"a":"a[2Jb"}}`)
	gives(t, "JSON within a page", `{"fields": {"a": {"selector": "script", "path": ""}}}`, page, htmlDoc, `{"fields":{"a":{"e":["f[2Jgh\ni\tj"]}}}`)
	gives(t, "JSON", `{"fields": {"a": {"path": ""}, "b": {"path": "a.0"}}}`, `{"a": ["\u001bb", 1, "c\u200f"], "\u0007d": "e"}`, jsonDoc, `{"fields":{"a":{"a":["b",1,"c`+"\u200f"+`"],"d":"e"},"b":"b"}}`)
	gives(t, "names that become the same", `{"fields": {"a": {"path": ""}}}`, `{"a": 1, "\u001ba": 2}`, jsonDoc, `{"fields":{"a":{"a":2}}}`)
	gives(t, "an llms.txt", `{"entries": {}}`, "# Site\n- [A\x07B](/a): c\x9bd", "text/plain; charset=iso-8859-1", `{"entries":[{"description":"c`+"›"+`d","title":"AB","url":"https://example.com/a"}]}`)
	gives(t, "a feed", `{"entries": {}}`, "<rss><channel><item><title>a\u009bb\u202ec</title><guid>d\u009b</guid><description>&lt;p&gt;e\u009bf</description></item></channel></rss>", "text/xml", `{"entries":[{"description":"ef","id":"d","title":"abc"}]}`)
}

func TestTheTimeIsKept(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct{ rule, body, contentType string }{
		{`{"fields": {"a": "b"}}`, "<b>1</b>", htmlDoc},
		{`{"fields": {"a": {"path": "a"}}}`, `{"a": 1}`, jsonDoc},
		{`{"entries": {}}`, "# Site\n- [A](/a)", "text/plain"},
	} {
		response := Response{Body: []byte(c.body), Type: c.contentType}
		if _, err := rules(t, c.rule).Of(ctx, response, response, address); !failure.Is(err, failure.Timeout) {
			t.Errorf("%s: got %v, want timeout", c.rule, err)
		}
	}
}

// FuzzRules checks that no rule and no page breaks the extraction, and that what it
// gives is JSON.
func FuzzRules(f *testing.F) {
	for _, seed := range []struct{ selector, attribute, path, body string }{
		{"p:has(b) > b, a:nth-child(2n+1)", "", "", "<p><b>1</b><a href=/x>"},
		{"script", "", "a.*.b", `<script>{"a": [{"b": 1}]}</script>`},
		{"a", "data-a", `a\.b.0`, `<a data-a='{"a.b": ["\ud800"]}'>`},
		{"", "", "*", `{"a": {"a": 1, "a": 2}}`},
		{":not(:contains('x'))", "", "", "# A\n- [b](c): d"},
		{"item", "", "", "<rss><channel><item><title>a</title></item></channel></rss>"},
		{"loc", "", "", "<urlset><url><loc>a</loc></url></urlset>"},
	} {
		f.Add(seed.selector, seed.attribute, seed.path, seed.body)
	}
	f.Fuzz(func(t *testing.T, selector, attribute, path, body string) {
		in := map[string]Field{"a": {Path: &path}, "b": {Path: &path}}
		onPage := map[string]Field{"a": {Selector: selector}, "b": {Selector: selector, Attribute: attribute}, "c": {Selector: selector, Path: &path}}
		for _, r := range []Rules{
			{Entries: &Entries{}},
			{Fields: in, Entries: &Entries{Path: &path, Fields: in}},
			{Fields: onPage, Entries: &Entries{Selector: selector, Fields: map[string]Field{"a": {}, "b": {Attribute: attribute}, "c": {Selector: selector}}}},
			{Entries: &Entries{Selector: selector, Path: &path, Fields: in, AllowEmpty: true}},
		} {
			x, err := Compile(r)
			if err != nil {
				if !failure.Is(err, failure.InvalidRequest) {
					t.Fatalf("%v, want invalid_request", err)
				}
				continue
			}
			for _, contentType := range []string{htmlDoc, ""} {
				response := Response{Body: []byte(body), Type: contentType}
				got, err := x.Of(t.Context(), response, response, address)
				if err != nil {
					if failure.Of(err) == nil {
						t.Fatalf("%v is not a failure with a name", err)
					}
					continue
				}
				if _, err := json.Marshal(got); err != nil {
					t.Fatal(err)
				}
				if len(got.Entries) != len(got.Keys) {
					t.Fatalf("%d entries and %d keys", len(got.Entries), len(got.Keys))
				}
			}
		}
	})
}

func BenchmarkSitemap(b *testing.B) {
	var body strings.Builder
	body.WriteString("<urlset>")
	for i := range 50_000 {
		fmt.Fprintf(&body, "<url><loc>https://example.com/articles/%d</loc><lastmod>2026-12-01</lastmod></url>", i)
	}
	body.WriteString("</urlset>")
	x, err := Compile(Rules{Entries: &Entries{}})
	if err != nil {
		b.Fatal(err)
	}
	response := Response{Body: []byte(body.String()), Type: "application/xml"}
	for b.Loop() {
		if _, err := x.Of(b.Context(), response, response, address); err != nil {
			b.Fatal(err)
		}
	}
}
