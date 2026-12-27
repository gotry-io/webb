package extract

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

const logOfChanges = `<!doctype html><html><head><title>Changes</title></head><body><nav><h3>Menu</h3></nav><main>
	<h1>Changes</h1><p>What is new.</p>
	<h2>December 2026</h2><p>A quiet month.</p>
	<h3 id="v21">Version 2.1</h3><p>Exports are <b>faster</b>.</p><ul><li>CSV</li><li><a href="/json">JSON</a></li></ul>
	<h3 id="v20">Version 2.0</h3><p>A new editor.</p>
	<h2>November 2026</h2>
	<h3 id="v19">Version 1.9</h3><h4>Fixes</h4><p>None.</p>
	</main><footer><p>© Example</p></footer></body></html>`

func TestAnEntryIsAHeadingAndWhatFollowsIt(t *testing.T) {
	gives(t, "up to the next one, or to a higher heading",
		`{"entries": {"selector": "main h3", "section": true, "key": "id", "fields": {"id": "@id", "version": "h3 /[\\d.]+/", "text": "", "link": "a@href", "last": "li:last-child"}}}`, logOfChanges, htmlDoc,
		`{"entries":[`+
			`{"id":"v21","last":"JSON","link":"https://example.com/json","text":"Version 2.1 Exports are faster. CSV JSON","version":"2.1"},`+
			`{"id":"v20","last":null,"link":null,"text":"Version 2.0 A new editor.","version":"2.0"},`+
			`{"id":"v19","last":null,"link":null,"text":"Version 1.9 Fixes None.","version":"1.9"}]}`)

	const wrapped = `<body><header><h2>Shop</h2></header><div class="log">
		<div class="head"><h2><a href="#b">2 December</a></h2></div><div><p>One</p><p>Two</p></div>
		<div class="head"><h2><a href="#a">1 December</a></h2></div><p>Three</p>
		</div><aside>Related</aside></body>`
	gives(t, "with its heading in an element of its own", `{"entries": {"selector": ".head", "section": true, "fields": {"day": "h2", "text": ""}}}`, wrapped, htmlDoc,
		`{"entries":[{"day":"2 December","text":"2 December One Two"},{"day":"1 December","text":"1 December Three"}]}`)
	gives(t, "found by the heading within that element", `{"entries": {"selector": ".log h2", "section": true, "fields": {"text": ""}}}`, wrapped, htmlDoc,
		`{"entries":[{"text":"2 December One Two"},{"text":"1 December Three"}]}`)

	gives(t, "when there is only one", `{"entries": {"selector": ".head", "section": true, "fields": {"text": ""}}}`,
		`<main><div class="log"><div class="head"><h2>Now</h2></div><p>One</p></div><p>After</p></main>`, htmlDoc,
		`{"entries":[{"text":"Now One"}]}`)
	gives(t, "when each is in a part of the page", `{"entries": {"selector": "h3", "section": true, "fields": {"text": ""}}}`,
		`<main><section><h2>A</h2><h3>One</h3><p>1</p></section><section><h2>B</h2><h3>Two</h3><p>2</p></section></main>`, htmlDoc,
		`{"entries":[{"text":"One 1"},{"text":"Two 2"}]}`)
	gives(t, "of terms, which are no headings", `{"entries": {"selector": "dt", "section": true, "fields": {"term": "dt", "means": "dd"}}}`,
		`<dl><dt>a</dt><dd>1</dd><dt>b</dt><dd>2</dd></dl>`, htmlDoc,
		`{"entries":[{"means":"1","term":"a"},{"means":"2","term":"b"}]}`)
	gives(t, "with one that matches inside of another", `{"entries": {"selector": "div, b", "section": true, "fields": {"text": ""}}}`,
		`<main><div>One <b>bold</b></div><p>1</p><div>Two</div></main>`, htmlDoc,
		`{"entries":[{"text":"One bold 1"},{"text":"bold 1"},{"text":"Two"}]}`)
}

func TestAFieldStandsAboveItsEntry(t *testing.T) {
	gives(t, "the heading of a day", `{"entries": {"selector": "main li", "fields": {"text": "", "version": {"selector": "h3", "above": true}, "month": {"selector": "h2", "above": true, "match": "/^\\w+/"}}}}`, logOfChanges, htmlDoc,
		`{"entries":[{"month":"December","text":"CSV","version":"Version 2.1"},{"month":"December","text":"JSON","version":"Version 2.1"}]}`)
	gives(t, "of sections", `{"entries": {"selector": "main h3", "section": true, "fields": {"id": "@id", "month": {"selector": "main h2", "above": true}}}}`, logOfChanges, htmlDoc,
		`{"entries":[{"id":"v21","month":"December 2026"},{"id":"v20","month":"December 2026"},{"id":"v19","month":"November 2026"}]}`)
	gives(t, "none above the first", `{"entries": {"selector": "li", "fields": {"text": "", "group": {"selector": "h2", "above": true}}}}`,
		`<ul><li>a</li></ul><h2>G</h2><ul><li>b</li></ul>`, htmlDoc,
		`{"entries":[{"group":null,"text":"a"},{"group":"G","text":"b"}]}`)
	gives(t, "an element around the entry", `{"entries": {"selector": "li", "fields": {"text": "", "day": {"selector": "ul", "attribute": "data-day", "above": true}}}}`,
		`<ul data-day="2"><li>a</li></ul><ul data-day="1"><li>b</li></ul>`, htmlDoc,
		`{"entries":[{"day":"2","text":"a"},{"day":"1","text":"b"}]}`)
	gives(t, "never the entry's own element", `{"entries": {"selector": "tr:has(td)", "fields": {"name": "td", "group": {"selector": "tr:has(th)", "above": true}, "before": {"selector": "td", "above": true}}}}`,
		`<table><tr><th>Fruit</th></tr><tr><td>Fig</td></tr><tr><td>Pear</td></tr></table>`, htmlDoc,
		`{"entries":[{"before":null,"group":"Fruit","name":"Fig"},{"before":"Fig","group":"Fruit","name":"Pear"}]}`)
	refuses(t, "one that is required", `{"entries": {"selector": "li", "fields": {"text": "", "group": {"selector": "h2", "above": true, "required": true}}}}`,
		`<ul><li>a</li></ul>`, htmlDoc, failure.Empty, "entry 1 of the list: group is required")
}

func TestRulesOfHeadingsAreForElements(t *testing.T) {
	for rule, says := range map[string]string{
		`{"fields": {"a": {"selector": "h2", "above": true}}}`:                                          "fields.a: above",
		`{"entries": {"selector": "li", "fields": {"a": {"above": true}}}}`:                             "entries.fields.a: above",
		`{"entries": {"path": "a", "fields": {"a": {"path": "", "above": true}}}}`:                      "entries.fields.a: above",
		`{"fields": {"a": {"path": "b", "above": true}}}`:                                               "fields.a: above",
		`{"entries": {"path": "a", "section": true, "fields": {"a": {"path": "b"}}}}`:                   "entries.section",
		`{"entries": {"selector": "#a", "path": "a", "section": true, "fields": {"a": {"path": "b"}}}}`: "entries.section",
		`{"entries": {"section": true}}`:                                                                "entries.section",
	} {
		r, err := read(t, rule)
		if err == nil {
			_, err = Compile(r)
		}
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: got %v, want a refusal that says %q", rule, err, says)
		}
	}
}

// A page can be nested deep and have an entry at each step. Its time ends that too.
func TestHeadingsOfADeepPageTakeTheTimeThePageHas(t *testing.T) {
	var page strings.Builder
	for i := range 20_000 {
		fmt.Fprintf(&page, "<h2>%d</h2><p>a</p>", i)
	}
	x := rules(t, `{"entries": {"selector": "h2", "section": true, "fields": {"text": "", "before": {"selector": "p", "above": true}}}}`)
	response := Response{Body: []byte(page.String()), Type: htmlDoc}
	start := time.Now()
	got, err := x.Of(t.Context(), response, response, address)
	if err != nil || len(got.Entries) != 20_000 {
		t.Fatalf("got %v, want 20000 entries", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("a long list took %v", took)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := x.Of(ctx, response, response, address); !failure.Is(err, failure.Timeout) {
		t.Errorf("got %v, want a timeout", err)
	}
}
