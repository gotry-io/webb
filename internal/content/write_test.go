package content

import "testing"

// inMarkdown are pages and what is written of them.
type inMarkdown map[string]struct{ page, want string }

func (tests inMarkdown) try(t *testing.T) {
	t.Helper()
	for name, test := range tests {
		if got := of(t, test.page, selection(t, true, nil, nil)).Markdown; got != test.want {
			t.Errorf("%s:\n%q, want\n%q", name, got, test.want)
		}
	}
}

func TestAnAddressIsWrittenAsItIs(t *testing.T) {
	const at = "https://example.com/"
	inMarkdown{
		"what it asks for": {
			`<p><a href="/a?to=https://b.example/c,d&q=a+b%2B1&e=&f">A</a> <img src="/i?src=/b.png&crop=9,6" alt="B"></p>`,
			"[A](" + at + "a?to=https://b.example/c,d&q=a+b%2B1&e=&f) ![B](" + at + "i?src=/b.png&crop=9,6)"},
		"what Markdown cannot hold in one": {
			`<p><a href="/a_(b)?c=[d]&e=f g|h\i">A</a> <a href="/?a=1&amp;amp;b=2&c=3">B</a></p>`,
			"[A](" + at + "a_%28b%29?c=%5Bd%5D&e=f%20g%7Ch%5Ci) [B](" + at + "?a=1&amp;amp;b=2&c=3)"},
		"titles": {
			`<p><a href="/a" title="A &quot;b&quot;
			c\d">a</a> <a href="/b" title="It's &quot;b&quot;">b</a> <img src="/c.png" alt="c [d]
			e" title="C"></p>`,
			"[a](" + at + `a 'A "b" c\\d') [b](` + at + `b "It's \"b\"") ![c \[d\] e](` + at + `c.png "C")`},
	}.try(t)
	const page = `<p><a href="/a?to=https://b.example/c,d&q=a+b">A</a></p>`
	c := of(t, page, selection(t, true, nil, nil))
	if want := "[A](" + c.Links[0].URL + ")"; c.Markdown != want {
		t.Errorf("the Markdown is %s, and the links have %s", c.Markdown, want)
	}
}
