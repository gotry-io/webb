package content

import (
	"strings"
	"testing"
)

const (
	isArticle = `<meta property="og:type" content="article"><meta property="article:published_time" content="2026-12-27">`
	others    = `<h3>Most read</h3><ul><li><a href="/1">A headline that wants to be read more than all of this</a></li>` +
		`<li><a href="https://news.example.com/2">Another one, about something else</a></li><li><a href="/3.html">And a third one, to end with</a></li></ul>`
	listed = "### Most read\n\n- [A headline that wants to be read more than all of this](https://example.com/1)\n" +
		"- [Another one, about something else](https://news.example.com/2)\n- [And a third one, to end with](https://example.com/3.html)"
)

func TestListsAroundAnArticle(t *testing.T) {
	for name, test := range map[string]struct{ head, page, want string }{
		"after the text and before the title": {isArticle,
			`<main><div>` + others + `</div><h1>T</h1><div>` + story + `</div><div>` + others + `</div><p>Two comments</p></main>`,
			"# T\n\n" + told + "\n\nTwo comments"},
		"around it on a page without a main": {isArticle,
			`<div><div>` + others + `</div><div><h1>T</h1><div>` + story + `</div></div></div><div><div>` + others + `</div></div>`,
			"# T\n\n" + told},
		"beside a title with the text": {isArticle,
			`<main><div><h1>T</h1>` + story + `</div><div>` + others + `</div></main>`, "# T\n\n" + told},
		"after the text, below a title of its own": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><div><div><h1>More</h1>` + others + `</div></div><h1>Even more</h1><div>` + others + `</div></main>`,
			"# T\n\n" + told + "\n\n# Even more"},
		"one that is said to be an article in JSON-LD": {
			`<script type="application/ld+json">{"@graph":[{"@type":"WebPage"},{"@type":["Thing","NewsArticle"],"datePublished":"2026-12-27"}]}</script>`,
			`<main><h1>T</h1><div>` + story + `</div><div>` + others + `</div></main>`, "# T\n\n" + told},
		"one that is a post": {
			`<script type="application/ld+json">[{"@type":"BlogPosting","datePublished":"2026-12-27"}]</script>`,
			`<main><h1>T</h1><div>` + story + `</div><div>` + others + `</div></main>`, "# T\n\n" + told},

		"a page that is no article keeps them": {`<meta property="article:published_time" content="2026-12-27">`,
			`<main><h1>T</h1><div>` + story + `</div><div>` + others + `</div></main>`, "# T\n\n" + told + "\n\n" + listed},
		"and so does one that was never published, such as a category": {`<meta property="og:type" content="article">`,
			`<main><h1>T</h1><div>` + story + `</div><div>` + others + `</div></main>`, "# T\n\n" + told + "\n\n" + listed},
		"what stands between the title and the text stays": {isArticle,
			`<main><h1>T</h1><div>` + others + `</div><div>` + story + `</div></main>`, "# T\n\n" + listed + "\n\n" + told},
		"and what stands before the text when nothing is the title": {isArticle,
			`<main><div>` + others + `</div><div>` + story + `</div></main>`, listed + "\n\n" + told},
		"a list in the text stays": {isArticle,
			`<main><h1>T</h1><div>` + story + `<div>` + others + `</div></div></main>`, "# T\n\n" + told + "\n\n" + listed},
		"a list that is longer than the text stays": {isArticle,
			`<main><h1>T</h1><div><p>All of our stories.</p></div><div>` + others + `</div></main>`, "# T\n\nAll of our stories.\n\n" + listed},
		"tags stay": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><p><a href="/t/a">Weather</a> <a href="/t/b">Rivers</a> <a href="/t/c">Bridges</a></p></main>`,
			"# T\n\n" + told + "\n\n[Weather](https://example.com/t/a) [Rivers](https://example.com/t/b) [Bridges](https://example.com/t/c)"},
		"files stay": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><div>` + strings.NewReplacer(`/1"`, `/1.pdf"`, `/2"`, `/2.csv"`).Replace(others) + `</div></main>`,
			"# T\n\n" + told + "\n\n" + strings.NewReplacer("/1)", "/1.pdf)", "/2)", "/2.csv)").Replace(listed)},
		"links to other sites stay": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><div>` + strings.ReplaceAll(others, `"/`, `"https://source.example.org/`) + `</div></main>`,
			"# T\n\n" + told + "\n\n" + strings.ReplaceAll(listed, "https://example.com/", "https://source.example.org/")},
		"places on the page stay": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><div>` + strings.NewReplacer(`"/1"`, `"#a"`, `"/3.html"`, `"/docs/page#c"`).Replace(others) + `</div></main>`,
			"# T\n\n" + told + "\n\n" + strings.NewReplacer("example.com/1)", "example.com/docs/page#a)", "example.com/3.html)", "example.com/docs/page#c)").Replace(listed)},
		"entries are not taken apart": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><div>` + strings.Repeat(`<div><div>`+others+`</div><p>`+sentence[:len(sentence)/2]+`</p></div>`, 3) + `</div></main>`,
			"# T\n\n" + told + strings.Repeat("\n\n"+listed+"\n\n"+strings.TrimSpace(sentence[:len(sentence)/2]), 3)},
		"comments stay": {isArticle,
			`<main><h1>T</h1><div>` + story + `</div><ol><li><a href="/u/1">Ann</a> <a href="/c/1">1 h</a> I was there, and saw it. <a href="/r/1">Reply</a></li></ol></main>`,
			"# T\n\n" + told + "\n\n1. [Ann](https://example.com/u/1) [1 h](https://example.com/c/1) I was there, and saw it. [Reply](https://example.com/r/1)"},
	} {
		t.Run(name, func(t *testing.T) {
			c := of(t, "<html><head>"+test.head+"</head><body>"+test.page+"</body></html>", selection(t, true, nil, nil))
			if c.Markdown != test.want {
				t.Errorf("got\n%s\nwant\n%s", c.Markdown, test.want)
			}
		})
	}

	// Before the title of a page that is no article.
	const menu = `<div><ul><li><a href="/">Overview of the service, its parts and its limits</a></li><li>Billing <ul><li><a href="/b">How a month is billed</a></li>` +
		`<li><a href="/c">How to pay, and in which currencies that is</a></li></ul></li></ul></div>`
	const menued = "- [Overview of the service, its parts and its limits](https://example.com/)\n- Billing\n\n  - [How a month is billed](https://example.com/b)\n" +
		"  - [How to pay, and in which currencies that is](https://example.com/c)\n\n"
	const text = "<p>A month costs 5 euros.</p>"
	for name, test := range map[string]struct{ address, page, want string }{
		"a menu, longer than the page": {"/docs/prices", `<title>Prices - Example Cloud</title><main>` + menu + `<div><h1>Prices ¶</h1>` + text + `</div></main>`,
			"# Prices ¶\n\nA month costs 5 euros."},
		"behind the names of the parts it is in": {"/docs/prices", `<title>Example Cloud: Manual - The prices</title>` + menu + `<h1>The Prices</h1>` + text,
			"# The Prices\n\nA month costs 5 euros."},
		"beside a name of the site that is a heading too": {"/docs/prices", `<title>Prices - Example Cloud</title><h1>Example</h1>` + menu + `<h1>Prices</h1>` + text + menu,
			"# Example\n\n# Prices\n\nA month costs 5 euros.\n\n" + strings.TrimSpace(menued)},
		"a heading that is not in the title": {"/docs/prices", `<title>Price list - Example Cloud</title>` + menu + `<h1>Prices</h1>` + text,
			menued + "# Prices\n\nA month costs 5 euros."},
		"a part of a word in the title": {"/docs/prices", `<title>Pricesless - Example Cloud</title>` + menu + `<h1>Prices</h1>` + text,
			menued + "# Prices\n\nA month costs 5 euros."},
		"what else stands before it stays": {"/docs/prices", `<title>Prices - Example Cloud</title><p>Prices change on Monday.</p>` + menu + `<p><a href="/new">New</a></p><h1>Prices</h1>` + text,
			"Prices change on Monday.\n\n[New](https://example.com/new)\n\n# Prices\n\nA month costs 5 euros."},
		"the first page of a site": {"/", `<title>Example</title>` + menu + `<h1>Example</h1>`, strings.NewReplacer("[Over", "Over", "](https://example.com/)", "").Replace(menued) + "# Example"},
	} {
		c, err := Of(t.Context(), []byte(test.page), "text/html", "https://example.com"+test.address, selection(t, true, nil, nil), false)
		if err != nil {
			t.Fatal(err)
		}
		if c.Markdown != test.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, c.Markdown, test.want)
		}
	}

	page := "<html><head>" + isArticle + "</head><body><main><h1>T</h1><div>" + story + "</div><div>" + others + "</div></main></body></html>"
	if c := of(t, page, selection(t, false, nil, nil)); !strings.Contains(c.Markdown, listed) {
		t.Errorf("all of a page: %s", c.Markdown)
	}
	if c := of(t, page, selection(t, true, []string{"main"}, nil)); !strings.Contains(c.Markdown, listed) {
		t.Errorf("an element that was asked for: %s", c.Markdown)
	}
	if c := of(t, page, selection(t, true, nil, nil)); len(c.Links) != 0 || len(c.Anchors) != 3 {
		t.Errorf("links: %q of %q", c.Links, c.Anchors)
	}
}
