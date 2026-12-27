package content

import "testing"

func TestAddressesInTheMarkdown(t *testing.T) {
	for name, test := range map[string]struct{ page, links, none string }{
		"in a text": {
			`<p>See <a href="/a" title="The first">A</a>, <b><a href="/b">B</a></b> and <a href="https://example.com/c">https://example.com/c</a>.</p>`,
			`See [A](https://example.com/a "The first"), [**B**](https://example.com/b) and [https://example.com/c](https://example.com/c).`,
			`See A, **B** and https://example.com/c.`},
		"an image": {
			`<p>Before<img src="/a.png" alt="A chart">after</p><p><img src="/b.png"></p>`,
			"Before A chart after", "Before A chart after"},
		"a figure": {
			`<figure><img src="/a.png" alt="A dog"><figcaption>Rex, in 2026</figcaption></figure>`,
			"A dog\n\nRex, in 2026", "A dog\n\nRex, in 2026"},
		"an image that is a link": {
			`<p><a href="/a"><img src="/a.png" alt="Lamp"></a> <a href="/b"><img src="/b.png"></a></p>`,
			"[Lamp](https://example.com/a)", "Lamp"},
		"a table": {
			`<table><tr><th>Plan</th><th></th></tr><tr><td><a href="/pro">Pro</a></td><td><img src="/yes.png" alt="yes"></td></tr></table>`,
			"| Plan |  |\n|---|---|\n| [Pro](https://example.com/pro) | yes |", "| Plan |  |\n|---|---|\n| Pro | yes |"},
		"a list of links": {
			`<ul><li><a href="/a">A</a></li><li><a href="/b">B</a></li></ul>`,
			"- [A](https://example.com/a)\n- [B](https://example.com/b)", "- A\n- B"},
		"a card": {
			`<a href="/lamp"><img src="/lamp.png" alt="A lamp"><h2>Lamp</h2><p>$20</p></a>`,
			"A lamp\n\n## [Lamp](https://example.com/lamp)\n\n$20", "A lamp\n\n## Lamp\n\n$20"},
		"signs of Markdown": {
			`<p><a href="/a">[1]</a> <img src="/a.png" alt="*new*"></p>`,
			`[\[1\]](https://example.com/a) \*new*`, `\[1] \*new*`},
	} {
		all := of(t, test.page, Selection{})
		for want, s := range map[string]Selection{test.links: {Unpictured: true}, test.none: {Unpictured: true, Unlinked: true}} {
			c := of(t, test.page, s)
			if c.Markdown != want && (test.links != test.none || c.Markdown != test.none) {
				t.Errorf("%s, %+v:\n%s\nwant\n%s", name, s, c.Markdown, want)
			}
			if c.HTML != all.HTML || len(c.Links) != len(all.Links) {
				t.Errorf("%s: the HTML and the links are others: %s, %v", name, c.HTML, c.Links)
			}
		}
	}
}
