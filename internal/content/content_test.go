package content

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/gotry-io/webb/internal/failure"
)

const address = "https://example.com/docs/page"

func selection(t *testing.T, main bool, include, exclude []string) Selection {
	t.Helper()
	s, err := Select(main, include, exclude)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func of(t *testing.T, page string, s Selection) *Content {
	t.Helper()
	c, err := Of(t.Context(), []byte(page), "text/html; charset=utf-8", address, s, false)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMainContent(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"the main element": {
			`<header>Site</header><nav>Menu</nav><main><h1>Title</h1><nav>On this page</nav><p>Text</p></main><footer>Legal</footer>`,
			"# Title\n\nText"},
		"a main element without text gives way": {
			`<main><img></main><article><p>Text</p></article>`, "Text"},
		"a main element beside most of the content": {
			`<header>Site</header><main><h1>Camera</h1></main><div><h2>Overview</h2><p>What it sees, by day and by night.</p></div><footer>Legal</footer>`,
			"# Camera\n\n## Overview\n\nWhat it sees, by day and by night."},
		"a main element beside a long frame": {
			`<header>Site, with a menu longer than its page</header><main><h1>Camera</h1></main><footer>Legal, and all that is said there</footer>`, "# Camera"},
		"the one article": {
			`<div>Teaser</div><article><header>By Ann</header><p>Text</p></article><aside>More</aside>`, "By Ann\n\nText"},
		"several articles are a list, read with what is around them": {
			`<header>Site</header><h1>News</h1><article>One</article><article><footer>Two's date</footer></article><footer>Legal</footer>`,
			"# News\n\nOne\n\nTwo's date"},
		"the body without its frame": {
			`<div role="banner">Site</div><div><p>Text</p></div><div role="contentinfo">Legal</div>`, "Text"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestSelections(t *testing.T) {
	page := `<header><a href="/">Site</a></header><main><h1>Plans</h1><div class="plan">Free</div><div class="plan">Pro <span class="old">$20</span> $10</div></main>`
	for name, test := range map[string]struct {
		selection Selection
		want      string
	}{
		"the whole page":              {selection(t, false, nil, nil), "[Site](https://example.com/)\n\n# Plans\n\nFree\n\nPro $20 $10"},
		"included elements, in order": {selection(t, true, []string{".plan"}, nil), "Free\n\nPro $20 $10"},
		"an included frame":           {selection(t, true, []string{"header"}, nil), "[Site](https://example.com/)"},
		"without what is excluded":    {selection(t, true, []string{".plan"}, []string{".old"}), "Free\n\nPro $10"},
		"by an address as it stands":  {selection(t, false, nil, []string{`[href="/"]`, ".plan"}), "# Plans"},
		"by an address in full":       {selection(t, false, nil, []string{`[href="https://example.com/"]`, ".plan"}), "# Plans"},
	} {
		if got := of(t, page, test.selection).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
	if c := of(t, page, selection(t, true, []string{".missing"}, nil)); !c.Empty {
		t.Errorf("a selector that matches nothing gives %+v, want empty", c)
	}
	if _, err := Select(true, []string{"div["}, nil); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "include") {
		t.Errorf("a broken selector: %v", err)
	}
}

func TestMarkdown(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"links and images in full": {
			`<p><a href="../a?b=1">A</a> <img src="i.png" alt="Picture"></p>`,
			"[A](https://example.com/a?b=1) ![Picture](https://example.com/docs/i.png)"},
		"an image that loads late": {
			`<img src="data:image/gif;base64,R0lGOD" data-src="/late.png" alt="Late">`, "![Late](https://example.com/late.png)"},
		"an image held in the page": {
			`<p><img src="data:image/png;base64,iVBORw0KGgo" alt="A chart of prices"></p>`, "A chart of prices"},
		"a heading's link to itself": {
			`<h2>Install <a href="#install">#</a></h2><h2><a href="#use">Use</a></h2>`, "## Install\n\n## [Use](https://example.com/docs/page#use)"},
		"links to where they stand": {
			`<h2 id="use"><a href="#use">Use</a></h2><section id="a%20b"><p>First.<a href="#a%2520b">¶</a></p></section><p id="n">Note <a href="#ref">1</a> <a href="#use">↑</a></p><p>See <a href="#n">the note</a>, <a href="#later">*</a></p><p id="later">Later</p>`,
			"## Use\n\nFirst.\n\nNote [1](https://example.com/docs/page#ref)\n\nSee [the note](https://example.com/docs/page#n), [*](https://example.com/docs/page#later)\n\nLater"},
		"links that lead nowhere else": {
			`<h1><a href="/docs/page">Title</a></h1><p><a href="JavaScript:void(0)">Vote</a> <a href="#">▲</a> <a href="javascript:show()"><img src="/i.png" alt="Map"></a></p>`,
			"# Title\n\nVote ![Map](https://example.com/i.png)"},
		"links that hold nothing": {
			`<p>Text<a href="/x"></a><a href="/y"><svg><title>Icon</title></svg></a><a href="/z"><i></i></a></p>`, "Text"},
		"links behind an element with an empty id": {
			`<div id=""><p>See <a href="/a">A</a> <a name="" href="/b">→</a></p></div>`, "See [A](https://example.com/a) [→](https://example.com/b)"},
		"an anchor that leads nowhere": {
			`<p>Tags: <a class="tag">change</a> <a href="">thinking</a> <a name="top"></a></p>`, "Tags: change thinking"},
		"code": {
			`<pre><code class="language-go">a := 1
if a &lt; 2 {}</code></pre>`, "```go\na := 1\nif a < 2 {}\n```"},
		"a table of values": {
			`<table><tr><th>Plan</th><th>Price</th></tr><tr><td>Pro</td><td><p>$10</p><p>a month</p></td></tr></table>`,
			"| Plan | Price |\n|---|---|\n| Pro | $10<br />a month |"},
		"a table that lays out the page": {
			`<table><tr><td><h1>Title</h1></td></tr><tr><td><p>Text</p></td></tr></table>`, "# Title\n\nText"},
		"what nobody sees": {
			`<p>Text</p><script>var a</script><style>p{}</style><noscript>Enable JavaScript</noscript><template>T</template><!-- c -->`, "Text"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestLinks(t *testing.T) {
	c := of(t, `<nav><a href="/home">Home</a></nav><main><a href="/a"><img src="x.png"></a><a href="/a">Page A</a><a href="mailto:a@example.com">Mail</a>
		<a href="https://other.example/b#c">B</a><a href="javascript:void(0)">Open</a></main>`, selection(t, true, nil, nil))
	if want := []Link{{"https://example.com/a", "Page A"}, {"https://other.example/b#c", "B"}}; !slices.Equal(c.Links, want) {
		t.Errorf("the content's links: %+v, want %+v", c.Links, want)
	}
	if len(c.Anchors) != 3 || c.Anchors[0] != (Link{"https://example.com/home", "Home"}) || c.Anchors[1] != (Link{"https://example.com/a", "Page A"}) {
		t.Errorf("the page's links: %+v", c.Anchors)
	}
	for page, want := range map[string]string{
		`<a href="/a"><img src="a.png" alt=" A
 lamp"></a><a href="/a">Read more</a>`: "A lamp",
		`<a href="/a"><img src="a.png" alt="A lamp"> The lamp</a>`:                                     "The lamp",
		`<a href="/a"><img src="a.png" alt=""></a><a href="/a">Read more</a><a href="/a">The lamp</a>`: "Read more",
		`<img src="map.png" usemap="#m"><map name="m"><area href="/a" alt="North"></map>`:              "North",
		`<a href="/a"><img src="a.png"></a>`:                                                           "",
	} {
		if c := of(t, "<main><p>Text</p>"+page+"</main>", selection(t, true, nil, nil)); len(c.Links) != 1 || c.Links[0].Text != want {
			t.Errorf("%s: %+v, want one that says %q", page, c.Links, want)
		}
	}
	// One without a word is a link of the page as well. A text has nothing to put it on.
	c = of(t, `<main><h1>Title <a href="#t"><svg></svg></a></h1><p id="t">Text <a href="/a">A</a></p><ul><li><a href="/b" title="Not this" aria-label="Our
		code"><svg><path/></svg></a><li><a href="/c" title="Films"><i></i></a><li><a href="/d"></a><li><a href="/e" aria-label="Of B">B</a></ul>
		<a href="/a"></a><a href="#t"></a><a href="javascript:up()" aria-label="Up"></a><a href="" aria-label="Again"></a></main>`, selection(t, true, nil, nil))
	if want := []Link{{"https://example.com/a", "A"}, {"https://example.com/b", "Our code"}, {"https://example.com/c", "Films"}, {"https://example.com/d", ""}, {"https://example.com/e", "B"}}; !slices.Equal(c.Links, want) {
		t.Errorf("links without words: %+v, want %+v", c.Links, want)
	}
	if want := "# Title\n\nText [A](https://example.com/a)\n\n- [B](https://example.com/e)"; c.Markdown != want || strings.Contains(c.HTML, "Films") {
		t.Errorf("links without words are in the text: %q, %s", c.Markdown, c.HTML)
	}
	// Nor has what is in a drawing, whose words are not read.
	drawn := `<main><h1>Title</h1><p>Text <a href="/a">A</a></p><svg aria-label="Speed by model"><a aria-label="Model
		five" href="/five"><circle r="16"/></a><a xlink:href="four"><title>Model four</title><g><svg><a href="/three" xlink:title="Model three"/></svg></g></a>
		<text>0.5</text><a href="/two" aria-label="A point"><text>Model</text> <text>two</text></a><a href="javascript:up()" aria-label="Up"/><a id="one" aria-label="One"/></svg>
		<p><a href="/b"><svg><path/></svg> B</a> <svg><a href="/c"/></svg></p></main>`
	c = of(t, drawn, selection(t, true, nil, nil))
	want := []Link{{"https://example.com/a", "A"}, {"https://example.com/five", "Model five"}, {"https://example.com/docs/four", "Model four"},
		{"https://example.com/three", "Model three"}, {"https://example.com/two", "Model two"}, {"https://example.com/b", "B"}, {"https://example.com/c", ""}}
	if !slices.Equal(c.Links, want) || !slices.Equal(c.Anchors, want) {
		t.Errorf("links in drawings: %+v and %+v, want %+v", c.Links, c.Anchors, want)
	}
	if want := "# Title\n\nText [A](https://example.com/a)\n\nSpeed by model\n\n[B](https://example.com/b)"; c.Markdown != want || strings.Contains(c.HTML, "five") {
		t.Errorf("links in drawings are in the text: %q, %s", c.Markdown, c.HTML)
	}
	c = of(t, `<head><base href="https://cdn.example/root/"></head><a href="x">X</a>`, selection(t, true, nil, nil))
	if len(c.Links) != 1 || c.Links[0].URL != "https://cdn.example/root/x" {
		t.Errorf("a page with a base: %v", c.Links)
	}
}

func TestHTML(t *testing.T) {
	c := of(t, `<main><p class="a" style="color:red" onclick="x()" data-id="1">Text <a href="/b">B</a></p><script>1</script></main>`, selection(t, true, nil, nil))
	if want := `<main><p class="a">Text <a href="https://example.com/b">B</a></p></main>`; c.HTML != want {
		t.Errorf("%s, want %s", c.HTML, want)
	}
	c = of(t, `<main><video src="v.mp4" poster=" /still.png ">A film</video><blockquote cite="/b">Words</blockquote></main>`, selection(t, true, nil, nil))
	if want := `<main><video src="https://example.com/docs/v.mp4" poster="https://example.com/still.png">A film</video><blockquote cite="https://example.com/b">Words</blockquote></main>`; c.HTML != want {
		t.Errorf("addresses other than those of links and images: %s, want %s", c.HTML, want)
	}
}

// scriptIn is what a browser would run of a page's content, "" for nothing. That is seen in
// the HTML as it is read again: what is no element in one tree can be one in the other.
func scriptIn(t testing.TB, written string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(written))
	if err != nil {
		return ""
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "script") {
			return "<" + n.Data + ">"
		}
		for _, a := range n.Attr {
			leads := strings.TrimLeftFunc(strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(a.Val), func(r rune) bool { return r <= ' ' })
			leads = strings.ToLower(leads)
			if strings.HasPrefix(a.Key, "on") || strings.HasPrefix(leads, "javascript:") && slices.Contains([]string{"href", "src", "action", "formaction"}, a.Key) {
				return a.Key + "=" + a.Val
			}
		}
	}
	return ""
}

// withScripts are pages with one, by where it stands.
var withScripts = map[string]string{
	"on what holds the content":         `<main onclick="x()" onmouseover="x()"><p>Text</p></main>`,
	"behind a tab":                      `<p>Text <a href="java&#9;script:x()">link</a> <a href="java&#10;scr&#13;ipt:x()">link</a></p>`,
	"with space around it":              `<p>Text <a href=" &#10;JavaScript:x()//&#9;">link</a></p>`,
	"in an address that is none":        `<p>Text <a href="JavaScript://[/%0ax()">link</a></p>`,
	"where a form is sent":              `<p>Text</p><form action="javascript:x()"><button formaction="JavaScript:x()">Go</button></form>`,
	"on a part of an image":             `<p>Text</p><map><area href="java&#9;script:x()" alt="North"></map>`,
	"in a formula":                      `<p>Text <math href="javascript:x()"><mi xlink:href="java&#9;script:x()">x</mi></math></p>`,
	"in a frame":                        `<p>Text</p><iframe srcdoc="<main onclick='x()'><p>More<a href='java&amp;#9;script:x()'>link</a></main>"></iframe>`,
	"in the name of an element":         "<p>Text <scr\x01ipt>x()</scr\x01ipt><script\u202e>x()</script\u202e></p>",
	"behind the name of an element":     "<p>Text <b\vonclick=x()>more</b></p>",
	"behind the name of an attribute":   "<p title\vonclick=x()>Text <img src=/a.png alt=A\x01 a\u0085onerror=x()></p>",
	"in an attribute of an odd name":    "<p o\x01nclick=x()>Text <a \x01href=javascript:x()>link</a></p>",
	"in what is written as it is":       "<p>Text</p><xmp></x\x01mp><img src=x onerror=x()></xmp>",
	"in what is as it is until the end": "<p>Text</p><plaintext><img src=x onerror=x()>",
}

// What nobody asks for is not made, and nothing else is another for it.
func TestWhatNobodyAsksFor(t *testing.T) {
	const page = `<title>Lamps</title><main><h1>Lamps</h1><p>From <a href="/a">ten</a> to twenty.</p></main>`
	all, err := Of(t.Context(), []byte(page), "text/html", "https://example.com/", Selection{Main: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	none, err := Of(t.Context(), []byte(page), "text/html", "https://example.com/", Selection{Main: true, NoMarkdown: true, NoHTML: true, NoLinks: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if none.Markdown != "" || none.HTML != "" || none.Links != nil {
		t.Errorf("it was made: %+v", none)
	}
	if all.Markdown == "" || all.HTML == "" || all.Links == nil {
		t.Errorf("not all was made: %+v", all)
	}
	all.Markdown, all.HTML, all.Links = "", "", nil
	if !reflect.DeepEqual(all, none) {
		t.Errorf("got %+v, want %+v", none, all)
	}
}

func TestNoScripts(t *testing.T) {
	for name, page := range withScripts {
		for of, s := range map[string]Selection{"the main content": selection(t, true, nil, nil), "the page": selection(t, false, nil, nil),
			"an element": selection(t, true, []string{"p, main, form, map, a, xmp, plaintext, math"}, nil)} {
			c, err := Of(t.Context(), []byte(page), "text/html", address, s, false)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if found := scriptIn(t, c.HTML); found != "" {
				t.Errorf("%s, of %s: %q runs in %s", name, of, found, c.HTML)
			}
			if !strings.Contains(c.HTML, "Text") || strings.Contains(strings.ToLower(c.Markdown), "script:") {
				t.Errorf("%s, of %s: %q, and as Markdown %q", name, of, c.HTML, c.Markdown)
			}
		}
	}
}

func FuzzNoScripts(f *testing.F) {
	for _, page := range withScripts {
		f.Add(page)
	}
	for _, page := range append(written, pages...) {
		f.Add(page)
	}
	f.Fuzz(func(t *testing.T, page string) {
		if c, err := Of(t.Context(), []byte(page), "text/html; charset=utf-8", address, Selection{}, false); err == nil {
			if found := scriptIn(t, c.HTML); found != "" {
				t.Errorf("%q: %q runs in %q", page, found, c.HTML)
			}
		}
	})
}

func TestMetadata(t *testing.T) {
	c := of(t, `<html lang="en"><head><title> A
		page </title><meta name="Description" content="What it is"><meta property="og:image" content="/i.png"><meta property="og:site_name" content="Example">
		<link rel="canonical" href="/docs/page/"></head><body><svg><title>Icon</title></svg>Text</body></html>`, selection(t, true, nil, nil))
	want := Metadata{Title: "A page", Description: "What it is", Language: "en", SiteName: "Example", Image: "https://example.com/i.png", CanonicalURL: "https://example.com/docs/page/"}
	if c.Metadata != want {
		t.Errorf("%+v, want %+v", c.Metadata, want)
	}
}

func TestWhenAPageWasPublished(t *testing.T) {
	for name, test := range map[string]struct{ head, published, modified string }{
		"Open Graph": {`<meta property="article:published_time" content="2026-06-01T08:00:00Z"><meta property="article:modified_time" content="2026-06-02">`,
			"2026-06-01T08:00:00Z", "2026-06-02"},
		"the most specific counts": {`<meta name="date" content="2026-01-01"><meta itemprop="datePublished" content="2026-06-01">`, "2026-06-01", ""},
		"a library's words":        {`<meta name="citation_publication_date" content="2026/06/01">`, "2026/06/01", ""},
		"data for search engines": {`<script type="application/ld+json">{"@graph":[{"@type":"WebSite"},{"@type":"NewsArticle","datePublished":"2026-06-01","dateModified":"2026-06-03"}]}</script>`,
			"2026-06-01", "2026-06-03"},
		"a list of such data":     {`<script type="application/ld+json">[{"@type":"BlogPosting","datePublished":"2026-06-01"}]</script>`, "2026-06-01", ""},
		"a comment's date is not": {`<script type="application/ld+json">{"@type":"WebPage","comment":[{"datePublished":"2026-06-01"}]}</script>`, "", ""},
		"data that is broken":     {`<script type="application/ld+json">{"datePublished":</script><meta name="date" content="2026-06-01">`, "2026-06-01", ""},
	} {
		m := of(t, "<html><head>"+test.head+"</head><body>Text</body></html>", selection(t, true, nil, nil)).Metadata
		if m.Published != test.published || m.Modified != test.modified {
			t.Errorf("%s: published %q, modified %q", name, m.Published, m.Modified)
		}
	}
}

func TestShell(t *testing.T) {
	long := strings.Repeat("Words that say something. ", 20)
	for name, test := range map[string]struct {
		page string
		want bool
	}{
		"a page its scripts build":          {`<div id="root"></div><noscript>` + long + `</noscript><script src="/app.js"></script>`, true},
		"a page with text and scripts":      {`<p>` + long + `</p><script src="/app.js"></script>`, false},
		"a short page without scripts":      {`<h1>It works</h1>`, false},
		"a short page with data for search": {`<h1>It works</h1><script type="application/ld+json">{}</script>`, false},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Shell; got != test.want {
			t.Errorf("%s: shell is %v", name, got)
		}
	}
}

// The element is the one that DPUB-ARIA has for a page of a printed edition.
func TestWhereAPageBegins(t *testing.T) {
	c := of(t, `<p>One.</p><span role="doc-pagebreak" aria-label="2"></span><p>Two.</p><ol><li>a <span role="doc-pagebreak" aria-label="3"></span></li><li>b</li></ol>
		<span role="doc-pagebreak" aria-label="--><b>"></span><span role="doc-pagebreak" aria-label="4">4</span>`, selection(t, true, nil, nil))
	if want := "One.\n\n<!-- page 2 -->\n\nTwo.\n\n1. a <!-- page 3 -->\n2. b\n\n4"; c.Markdown != want {
		t.Errorf("got\n%s\nwant\n%s", c.Markdown, want)
	}
}

func TestOtherTypes(t *testing.T) {
	s := selection(t, true, nil, nil)
	for _, test := range []struct{ kind, body, want string }{
		{"text/markdown", "# Title  \r\n\r\nText\n", "# Title\n\nText"},
		{"text/plain; charset=iso-8859-1", "caf\xe9", "café"},
		{"application/json", `{"a": 1}`, "```json\n{\"a\": 1}\n```"},
		{"application/json", "\ufeff{}", "```json\n{}\n```"},
		{"text/css", "a{}\n```\nb{}", "````css\na{}\n```\nb{}\n````"},
		{"", "<!doctype html><p>Text", "Text"},
		{"", "\ufeff<!doctype html><p>Text", "Text"},
		{"application/octet-stream", "just text", "just text"},
		{"application/vnd.ms-excel", "<html><body><p>a table</p></body></html>", "a table"},
		{"application/vnd.ms-excel", "\ufeff<html><body><p>a table</p></body></html>", "a table"},
		{"application/xml", "<html ><body/></html>", "```xml\n<html ><body/></html>\n```"},
		{"application/yaml", "a: 1\nb: é\n", "```yaml\na: 1\nb: é\n```"},
		{"application/vnd.oai.openapi+yaml", "a: 1", "```yaml\na: 1\n```"},
		{"application/x-sh; charset=iso-8859-1", "echo caf\xe9", "```sh\necho café\n```"},
		{"text/x-python", "a = 1", "```python\na = 1\n```"},
		{"video/mp2t", "let a: number", "let a: number"},
	} {
		c, err := Of(t.Context(), []byte(test.body), test.kind, address, s, false)
		if err != nil || c.Markdown != test.want {
			t.Errorf("%q: %+v, %v; want %q", test.kind, c, err, test.want)
		}
	}
	for kind, body := range map[string]string{"image/png": "\x89PNG\x00\x01", "": "\x89PNG\x00\x01", "application/zip": strings.Repeat("a", 5000) + "\xe9"} {
		if _, err := Of(t.Context(), []byte(body), kind, address, s, false); !failure.Is(err, failure.UnsupportedType) {
			t.Errorf("%q: %v, want unsupported_type", kind, err)
		}
	}
	if _, err := Of(t.Context(), []byte("# T"), "text/markdown", address, selection(t, true, []string{"p"}, nil), false); !failure.Is(err, failure.UnsupportedType) {
		t.Errorf("elements of a Markdown file: %v", err)
	}
}

// For a comparison each value of JSON stands on a line.
func TestJSONInLines(t *testing.T) {
	s := Selection{Lines: true}
	deep := strings.Repeat("[", 5000) + strings.Repeat("]", 5000)
	long := "[" + strings.Repeat("1,", MaxHTML/4) + "1]"
	for _, test := range []struct{ kind, body, want string }{
		{"application/json", `{"price":1.10,"id":12345678901234567890,"a":[1E400,{"b":[],"a":{}}],"caf\u00e9":"\u00e9\n\/"}`,
			"{\n  \"a\": [\n    1E400,\n    {\n      \"a\": {},\n      \"b\": []\n    }\n  ],\n  \"café\": \"é\\n/\",\n  \"id\": 12345678901234567890,\n  \"price\": 1.10\n}"},
		{"application/vnd.api+json", "\ufeff [ 1 ,\r\n 2 ] ", "[\n  1,\n  2\n]"},
		{"application/json; charset=iso-8859-1", "[\"caf\xe9\"]", "[\n  \"café\"\n]"},
		{"application/json", `{"b": 1, "a": 2, "b": 0}`, "{\n  \"a\": 2,\n  \"b\": 0,\n  \"b\": 1\n}"},
		{"application/json", `["\u001b[2J\u202ea"]`, "[\n  \"\\u001b[2Ja\"\n]"},
		{"application/json", `"one"`, `"one"`},
		{"application/json", `{"a":1}{"b":2}`, `{"a":1}{"b":2}`},
		{"application/json", `{"a":[1,`, `{"a":[1,`},
		{"application/json", deep, deep},
		{"application/json", long, long},
		{"application/xml", "<a><b/></a>", "<a><b/></a>"},
		{"text/plain", `{"a":1}`, ""},
	} {
		c, err := Of(t.Context(), []byte(test.body), test.kind, address, s, false)
		if err != nil {
			t.Fatal(err)
		}
		_, got, fenced := strings.Cut(strings.TrimSuffix(c.Markdown, "\n```"), "\n")
		if fenced != (test.want != "") || got != test.want {
			t.Errorf("%.100s: %.200q, want %.200q", test.body, got, test.want)
		}
		if c, _ := Of(t.Context(), []byte(test.body), test.kind, address, Selection{}, false); test.kind == "application/json" && !strings.HasPrefix(c.Markdown, "```json\n"+test.body[:3]) {
			t.Errorf("%.100s is not as it was served: %.200q", test.body, c.Markdown)
		}
	}
}

// For a comparison a file is known by its size and its checksum.
func TestFiles(t *testing.T) {
	s := Selection{Files: true}
	for _, test := range []struct {
		kind, body, want string
		file             bool
	}{
		{"application/zip", "\x00bc", "Size: 3 bytes\n\nSHA-256: 4075b6a68556aaa03188190d906199743692269dd8556b034c418f194a70e188", true},
		{"application/yaml", "a: 1", "```yaml\na: 1\n```", false},
		{"", "\x89PNG\x00", "Size: 5 bytes\n\nSHA-256: ad91235e882292469812e16da0b8fc77075a7c6d6f8760c24be14a5c792508cf", true},
		{"application/zip", "", "", true},
		{"text/plain", "abc", "abc", false},
		{"text/html", "<p>abc", "abc", false},
	} {
		c, err := Of(t.Context(), []byte(test.body), test.kind, address, s, false)
		if err != nil || c.Markdown != test.want || c.File != test.file || c.Empty != (test.want == "") {
			t.Errorf("%s %q: %+v, %v", test.kind, test.body, c, err)
		}
	}
	s, _ = Select(true, []string{"p"}, nil)
	s.Files = true
	if _, err := Of(t.Context(), []byte("\x00bc"), "application/zip", address, s, false); !failure.Is(err, failure.UnsupportedType) {
		t.Errorf("elements of a file: %v", err)
	}
}

// A page is read in the encoding it names, wherever its head does, and one that names none in
// UTF-8 if it is that, and otherwise as browsers read old pages.
func TestEncodings(t *testing.T) {
	early, late := strings.Repeat(" ", 100), "<script>"+strings.Repeat("a('<meta charset=koi8-r>');", 100)+"</script>"
	for _, test := range []struct{ kind, body, want string }{
		{"text/html", "<meta charset=gbk><p>\xc4\xe3\xba\xc3", "你好"},
		{"text/html", late + "<meta charset=gbk><p>\xc4\xe3\xba\xc3", "你好"},
		{"text/html", late + "<META content='text/html; Charset = \"GBK\"' http-equiv=Content-Type><p>\xc4\xe3\xba\xc3", "你好"},
		{"text/html", late + "<title>a</title><meta charset=utf-8><p>caf\xe9 café", "caf\ufffd café"},
		{"text/html", late + "<meta name=description content='charset=gbk'><p>café", "café"},
		{"text/html", late + "<meta charset=made-up><p>café", "café"},
		{"text/html", late + "<meta charset=utf-16><p>café", "café"},
		{"text/html", late + "<p>café", "café"},
		{"text/html", late + "<p>caf\xe9", "café"},
		{"text/html", late + "<p>caf\xe9<meta charset=gbk>", "café"},
		{"text/html", early + "<p>caf\xe9<meta charset=koi8-r>", "cafИ"},
		{"text/html; charset=iso-8859-1", "<meta charset=gbk><p>caf\xe9", "café"},
		{"text/html; charset=made-up", "<meta charset=gbk><p>\xc4\xe3\xba\xc3", "你好"},
		{"text/html; charset=gbk", "\xef\xbb\xbf<p>café", "café"},
		{"text/html", "<p>" + strings.Repeat("字", 9) + "\xe5\xad", strings.Repeat("字", 9) + "\ufffd"},
		{"text/html", "<p>\xc4\xe3\xba\xc3\xc2\xa0", "ÄãºÃÂ"},
		{"text/plain", "caf\xe9 <meta charset=gbk>", "café <meta charset=gbk>"},
		{"text/plain", late + "café", late + "café"},
		{"text/html", "\xff\xfe<\x00p\x00>\x00`O}Y", "你好"},
	} {
		c, err := Of(t.Context(), []byte(test.body), test.kind, address, selection(t, true, nil, nil), false)
		if err != nil || c.Markdown != test.want {
			t.Errorf("%s, %q: %q, %v, want %q", test.kind, strings.ReplaceAll(test.body, late, "…"), c.Markdown, err, test.want)
		}
	}
}

// Characters that tell a terminal something, or turn letters around, reach no output. What
// marks the direction of a text and what joins its characters stays.
func TestCharacters(t *testing.T) {
	c := of(t, "<html lang=\"e\x1bn\"><head><title>A \x1b]0;b\x07&#27;[31mc\u009b</title><meta name=description content=\"d&#x202e;e\"></head>"+
		"<body title=\"f&#8;\"><main><p>g\x1b[2Jh&#13;&#10;i\tj</p><pre>k\tl\r\nm\x00\x7f</pre><p>\u202en\u200f\u2067o\u2069\u200dp\u00adq</p>"+
		"<a href=\"/r\x1bs\" title=\"t\x07\">u\x1b[0mv</a></main></body></html>", selection(t, true, nil, nil))
	if want := "g[2Jh i j\n\n```\nk\tl\nm\n```\n\nn\u200f\u2067o\u2069\u200dp\u00adq\n\n[u\\[0mv](https://example.com/r%1Bs \"t\")"; c.Markdown != want {
		t.Errorf("Markdown: %q, want %q", c.Markdown, want)
	}
	if want := (Metadata{Title: "A ]0;b[31mc", Description: "de", Language: "en"}); c.Metadata != want {
		t.Errorf("metadata: %+q, want %+q", c.Metadata, want)
	}
	if len(c.Anchors) != 1 || c.Anchors[0] != (Link{"https://example.com/r%1Bs", "u[0mv"}) || c.Links[0] != c.Anchors[0] {
		t.Errorf("links: %q, %q", c.Anchors, c.Links)
	}
	if strings.ContainsFunc(c.HTML, func(r rune) bool { return r < ' ' && r != '\n' && r != '\t' || r == 0x7f || r == 0x9b || r == 0x202e }) {
		t.Errorf("HTML: %q", c.HTML)
	}
	for kind, want := range map[string]string{"text/plain": "a[2Jb\nc", "text/markdown": "a[2Jb\nc", "application/json": "```json\na[2Jb\nc\n```"} {
		c, err := Of(t.Context(), []byte("a\x1b[2Jb\r\n\u202ec"), kind, address, selection(t, true, nil, nil), false)
		if err != nil || c.Markdown != want {
			t.Errorf("%s: %+v, %v, want %q", kind, c, err, want)
		}
	}
}
