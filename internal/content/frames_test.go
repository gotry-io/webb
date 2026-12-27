package content

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestFrames(t *testing.T) {
	const text = "<p>What the page is about, in more words than all that is around it, said once and to the end.</p>"
	const said = "What the page is about, in more words than all that is around it, said once and to the end."
	const video = "https://video.example/embed/1"
	for name, test := range map[string]struct{ page, want string }{
		"of another site": {
			`<main>` + text + `<p>See: <iframe src="` + video + `?a=1&amp;b=2" title=" How it
				works "></iframe></p><p>More</p></main>`,
			said + "\n\nSee:\n\n[How it works](" + video + "?a=1&b=2)\n\nMore"},
		"by the name that is for the ear, or else by its host": {
			`<main>` + text + `<iframe src="` + video + `" aria-label="A film"></iframe><iframe src="//www.maps.example/x"></iframe></main>`,
			said + "\n\n[A film](" + video + ")\n\n[maps.example](https://www.maps.example/x)"},
		"that loads late": {
			`<main>` + text + `<iframe data-src="` + video + `" src="about:blank" title="Film"></iframe></main>`,
			said + "\n\n[Film](" + video + ")"},
		"of the page's own that is not filled": {
			`<main>` + text + `<iframe src="/table"></iframe></main>`,
			said + "\n\n[example.com](https://example.com/table)"},
		"that is written out in the page": {
			`<main>` + text + `<iframe srcdoc="<head><title>No</title><style>p{}</style><base href='/in/'></head><h2>Table</h2><p><a href='a'>A</a>">No frames here</iframe><p>More</p></main>`,
			said + "\n\n## Table\n\n[A](https://example.com/in/a)\n\nMore"},
		"in one another": {
			`<main>` + text + `<iframe srcdoc="<p>Outer</p><iframe srcdoc='<p>Inner</p>'></iframe>"></iframe></main>`,
			said + "\n\nOuter\n\nInner"},
		"that hold a page with its own main content and title": {
			`<title>Plans</title><h1>Plans</h1><div>` + text + `<iframe srcdoc="<header>By Ann</header><main><h1>Table</h1></main>"></iframe></div>`,
			"# Plans\n\n" + said + "\n\nBy Ann\n\n# Table"},
		"that show another page of the site": {
			`<nav><a href="/">Home</a><a href="/html">HTML</a><a href="/css">CSS</a></nav><main>` + text +
				`<iframe src="/css" title="Our CSS course" srcdoc="<nav><a href='/'>Home</a><a href='/html'>HTML</a><a href='/js'>JS</a></nav><main><p>CSS</p></main>"></iframe></main>`,
			said + "\n\n[Our CSS course](https://example.com/css)"},
		"that have another navigation, or one link of the same": {
			`<nav><a href="/">Home</a><a href="/html">HTML</a><a href="/css">CSS</a></nav><main>` + text +
				`<iframe src="/a" srcdoc="<nav><a href='/a?page=1'>1</a><a href='/a?page=2'>2</a><a href='/'>Home</a></nav><p>Jobs</p>"></iframe>` +
				`<iframe src="/b" srcdoc="<nav><a href='/'>Home</a><a href='javascript:0'>Up</a></nav><p>Prices</p>"></iframe></main>`,
			said + "\n\nJobs\n\nPrices"},
		"that nobody sees": {
			`<main>` + text + strings.Join([]string{
				`<iframe src="` + video + `" hidden title="A"></iframe>`,
				`<iframe src="` + video + `" style="border:0; DISPLAY : none!important" title="A"></iframe>`,
				`<iframe src="` + video + `" style="visibility:hidden"></iframe>`,
				`<iframe src="` + video + `" style="opacity:0"></iframe>`,
				`<iframe src="` + video + `" width="0" height="0"></iframe>`,
				`<iframe src="` + video + `" height="1px"></iframe>`,
				`<iframe src="` + video + `" style="width:1px;height:1px"></iframe>`,
				`<iframe srcdoc="<p>No</p>" hidden></iframe>`,
				`<noscript><iframe src="` + video + `"></iframe></noscript>`,
			}, "") + `</main>`, said},
		"that are none of the content": {
			`<main>` + text + strings.Join([]string{
				`<iframe src="` + video + `" title="Check" role="presentation"></iframe>`,
				`<iframe src="` + video + `" title="A" aria-hidden="true"></iframe>`,
				`<iframe src="` + video + `" title="3rd party ad content" width="300" height="250"></iframe>`,
				`<iframe title="blank" src="about:blank"></iframe>`,
				`<iframe title="blank"></iframe>`,
				`<iframe title="mail" src="mailto:a@example.com"></iframe>`,
				`<iframe srcdoc="" title="blank"></iframe>`,
				`<form>Your card: <iframe src="` + video + `" title="Number"></iframe></form>`,
			}, "") + `</main>`, said + "\n\nYour card:"},
		"in the form that holds the page": {
			`<form>` + text + `<iframe src="` + video + `" title="Film"></iframe></form>`,
			said + "\n\n[Film](" + video + ")"},
		"that make up the page": {
			`<frameset cols="20%,*"><frame src="menu.html" name="menu" srcdoc="<p>Menu</p>"><frameset><frame srcdoc="` + strings.ReplaceAll(text, `"`, "'") + `"></frameset></frameset><noframes>No frames here</noframes>`,
			"Menu\n\n" + said},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestFramesAsElements(t *testing.T) {
	const page = `<main><p>Text</p><iframe id="a" srcdoc="<p class=price>$5</p>"></iframe><iframe id="b" src="https://video.example/1" title="Film"></iframe></main>`
	for name, test := range map[string]struct {
		include, exclude []string
		want             string
	}{
		"all of them left out":        {nil, []string{"iframe"}, "Text"},
		"one taken":                   {[]string{"#a"}, nil, "$5"},
		"one of another site taken":   {[]string{"iframe[title]", "p"}, nil, "Text\n\n$5\n\n[Film](https://video.example/1)"},
		"what stands in one left out": {nil, []string{".price", "#b"}, "Text"},
	} {
		if got := of(t, page, selection(t, true, test.include, test.exclude)).Markdown; got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
	const site = `<nav><a href="/">Home</a><a href="/a">A</a></nav><iframe src="/a" srcdoc="<nav><a href='/'>Home</a><a href='/a'>A</a></nav><p>All of A</p>"></iframe>`
	if got := of(t, site, selection(t, false, nil, nil)).Markdown; !strings.HasSuffix(got, "All of A") {
		t.Errorf("another page of the site, with content all: %q", got)
	}
	if got := of(t, site, selection(t, true, []string{"iframe p"}, nil)).Markdown; got != "All of A" {
		t.Errorf("what is named within another page of the site: %q", got)
	}
	if c := of(t, site, selection(t, true, nil, nil)); !c.Empty || c.Elsewhere != "https://example.com/a" || c.Unfinished {
		t.Errorf("a page that shows nothing but another of the site: %+v", c)
	}
	c := of(t, page, selection(t, true, nil, nil))
	if want := `<main><p>Text</p><div><p class="price">$5</p></div><div><a href="https://video.example/1">Film</a></div></main>`; c.HTML != want {
		t.Errorf("the HTML is %s, want %s", c.HTML, want)
	}
	if !slices.Equal(c.Links, []string{"https://video.example/1"}) || len(c.Anchors) != 1 {
		t.Errorf("the links are %q and %v", c.Links, c.Anchors)
	}
}

// A page is not whole without what only a browser puts into its own frames.
func TestFramesThatABrowserFills(t *testing.T) {
	for page, want := range map[string]bool{
		`<p>Text</p><iframe src="/table"></iframe>`:                                true,
		`<frameset><frame src="menu.html"></frameset>`:                             true,
		`<script src="a.js"></script><frameset><frame src="menu.html"></frameset>`: true,
		`<p>Text</p><iframe srcdoc="<script>write()</script>"></iframe>`:           true,
		`<p>Text</p><iframe src="/table" hidden></iframe>`:                         false,
		`<p>Text</p><iframe src="/table" srcdoc="<p>Table</p>"></iframe>`:          false,
		`<p>Text</p><iframe src="/table" sandbox="allow-scripts"></iframe>`:        false,
		`<p>Text</p><iframe src="/a" sandbox="Allow-Same-Origin"></iframe>`:        true,
		`<p>Text</p><iframe src="http://example.com/table"></iframe>`:              false,
		`<p>Text</p><iframe src="https://www.example.com/table"></iframe>`:         false,
		`<form>Name <iframe src="/a"></iframe></form><p>And much more text.</p>`:   true,
	} {
		if c := of(t, page, selection(t, true, nil, nil)); (c.Unfinished || c.Scripts) != want {
			t.Errorf("%s: unfinished %t, scripts %t, want either %t", page, c.Unfinished, c.Scripts, want)
		}
	}
}

// What is elsewhere is no content of the page.
func TestAPageThatIsAFrame(t *testing.T) {
	c := of(t, `<title>Jobs</title><header><h1>We are hiring</h1></header><main><iframe src="https://jobs.example/board?for=us"></iframe></main>`, selection(t, true, []string{"main"}, nil))
	if !c.Empty || c.Elsewhere != "https://jobs.example/board?for=us" {
		t.Errorf("empty %t, elsewhere %q", c.Empty, c.Elsewhere)
	}
}

func TestFramesWithinLimits(t *testing.T) {
	nested := `<p>In</p>`
	for range 200 {
		nested = `<iframe srcdoc="` + strings.NewReplacer("&", "&amp;", `"`, "&quot;").Replace(nested) + `"></iframe>`
	}
	var repeated strings.Builder
	repeated.WriteString("<p>")
	for i := range 200 {
		fmt.Fprintf(&repeated, "<i a=%d>", i)
	}
	repeated.WriteString(strings.Repeat("<p>x", 200))
	for name, page := range map[string]string{
		"frames in one another":       nested,
		"many that each repeat a lot": strings.Repeat(`<iframe srcdoc="`+repeated.String()+`"></iframe>`, 40),
	} {
		if _, err := Of(t.Context(), []byte(page), "text/html", address, selection(t, true, nil, nil), false); !failure.Is(err, failure.TooLarge) {
			t.Errorf("%s: %v, want too_large", name, err)
		}
	}
}
