package content

import (
	"strings"
	"testing"
)

func TestWhatStandsWithinTheMainContent(t *testing.T) {
	const text = "<p>What the page is about, in more words than all that is around it, said once and to the end.</p>"
	const said = "What the page is about, in more words than all that is around it, said once and to the end."
	for name, test := range map[string]struct{ page, want string }{
		"navigation and its name": {
			`<main><h1>T</h1>` + text + `<h2 id="more">More</h2><nav aria-labelledby="more"><a href="/b">B</a></nav></main>`,
			"# T\n\n" + said},
		"navigation and the name before it that is only heard": {
			`<main><h2 class="Styles-VisuallyHidden-x">Main menu</h2><nav><a href="/b">B</a></nav><h1>T</h1>` + text + `<h2 class="sr-only">Notes</h2><p>One</p></main>`,
			"# T\n\n" + said + "\n\n## Notes\n\nOne"},
		"a heading before a menu stays": {
			`<main><h2>Pricing</h2><nav><a href="/b">B</a></nav>` + text + `</main>`, "## Pricing\n\n" + said},
		"a dialog": {
			`<main>` + text + `<div role="dialog"><h2>Share</h2></div><dialog>Sign in</dialog><div popover>Cite</div></main>`, said},
		"a menu that opens over the page": {
			`<main>` + text + `<button>File</button><ul role="menu"><li role="menuitem">Copy</li></ul></main>`, said + "\n\nFile"},
		"the name of a button, in a tooltip": {
			`<main>` + text + `<button aria-labelledby="n">Keep</button><span role="tooltip" id="n">Add it to a list</span></main>`, said + "\n\nKeep"},
		"an explanation in a tooltip stays": {
			`<main>` + text + `<p>HTTP <span role="tooltip">a protocol</span></p></main>`, said + "\n\nHTTP a protocol"},
		"a hidden message": {
			`<main>` + text + `<p hidden>Thank you for signing up.</p></main>`, said},
		"a hidden answer below its question": {
			`<main>` + text + `<h3><button aria-expanded="false">Why?</button></h3><div hidden>Because.</div></main>`,
			said + "\n\n### Why?\n\nBecause."},
		"a hidden part that a control names": {
			`<main>` + text + `<button aria-controls="a">Why?</button><p>Or not</p><div id="a" hidden>Because.</div></main>`,
			said + "\n\nWhy?\n\nOr not\n\nBecause."},
		"a hidden part that a link leads to": {
			`<main>` + text + `<a href="#a b">Why?</a><p>Or not</p><div id="a b" hidden>Because.</div></main>`,
			said + "\n\n[Why?](https://example.com/docs/page#a%20b)\n\nOr not\n\nBecause."},
		"a hidden tab, and a part that is found by searching": {
			`<main>` + text + `<div role="tabpanel" hidden>For Linux</div><div hidden="until-found">For others</div></main>`,
			said + "\n\nFor Linux\n\nFor others"},
		"a page that is hidden until its scripts have run": {
			`<main><h1>T</h1><div hidden>` + text + `</div></main>`, "# T\n\n" + said},
		"hidden menus with more words than the page": {
			`<main><h1>T</h1>` + text + strings.Repeat(`<ul role="menu"><li>`+said+`</li></ul>`, 4) + `</main>`, "# T\n\n" + said},
		"the page in other languages": {
			`<main><h1>T</h1><div><label>2 languages</label><ul><li><a href="/de" hreflang="de">Deutsch</a></li><li><a href="/fr" hreflang="fr">Français</a></li></ul><div><a href="/langs">Edit links</a></div></div>` + text + `</main>`,
			"# T\n\n" + said},
		"a text with links into other languages stays": {
			`<main>` + text + `<p>There is <a href="/de" hreflang="de">a German</a> and <a href="/fr" hreflang="fr">a French</a> one.</p></main>`,
			said + "\n\nThere is [a German](https://example.com/de) and [a French](https://example.com/fr) one."},
		"a list of works in one language stays": {
			`<main>` + text + `<ul><li><a href="/1" hreflang="de">Eins</a></li><li><a href="/2" hreflang="de">Zwei</a></li></ul></main>`,
			said + "\n\n- [Eins](https://example.com/1)\n- [Zwei](https://example.com/2)"},
		"an index of translations stays": {
			`<main><h1>T</h1><ul><li><a href="/de" hreflang="de">Deutsch</a></li><li><a href="/fr" hreflang="fr">Français</a></li></ul></main>`,
			"# T\n\n- [Deutsch](https://example.com/de)\n- [Français](https://example.com/fr)"},
		"links for the page's authors": {
			`<main><h2>Use<span> [<a href="/w?title=page&amp;action=edit&amp;section=1">edit</a> | <a href="/w?title=page&amp;veaction=edit">edit source</a>]</span></h2>` + text + `<p><a href="https://code.example/r/edit/main/docs/page.md">Change this page</a></p></main>`,
			"## Use\n\n" + said},
		"a link to edit a page in a sentence stays": {
			`<main>` + text + `<p>You can <a href="?action=edit">improve it</a>.</p></main>`,
			said + "\n\nYou can [improve it](https://example.com/docs/page?action=edit)."},
		"a link to a page that is still to be written stays": {
			`<main>` + text + `<ul><li><a href="/w?title=Scraping&amp;action=edit&amp;redlink=1">Scraping</a></li></ul></main>`,
			said + "\n\n- [Scraping](https://example.com/w?title=Scraping&action=edit&redlink=1)"},
		"what leads further down, before a page without a main": {
			`<body><a href="#content">Skip to the content</a><div id="content">` + text + `<a href="#note">Note</a></div>`,
			said + "\n\n[Note](https://example.com/docs/page#note)"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestTheTitle(t *testing.T) {
	for name, test := range map[string]struct{ page, want string }{
		"above the main element": {
			`<title>Plans and prices | Site</title><header><h1>Site</h1></header><div><h1>Plans and prices</h1></div><main><p>Text</p></main>`,
			"# Plans and prices\n\nText"},
		"in the header of a page without a main element": {
			`<title>Plans</title><header><a href="/">Site</a><h1>Plans</h1></header><div><p>Text</p></div>`,
			"# Plans\n\nText"},
		"a part of a longer word": {
			`<title>Planset | Site</title><h1>Plan</h1><main><p>Text</p></main>`, "Text"},
		"the site's name": {
			`<title>Plans | Site</title><h1>Site</h1><main><p>Text</p></main>`, "Text"},
		"beside one of the content's own": {
			`<title>Plans</title><h1>Plans</h1><main><h1>Our plans</h1><p>Text</p></main>`, "# Our plans\n\nText"},
		"beside the same of another level": {
			`<title>Plans</title><h1>Plans</h1><main><h2>Plans</h2><p>Text</p></main>`, "## Plans\n\nText"},
	} {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}
