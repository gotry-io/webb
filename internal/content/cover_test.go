package content

import (
	"strings"
	"testing"
)

func TestALinkOverACardIsOnItsWords(t *testing.T) {
	const at = "https://example.com/"
	inMarkdown{
		"on the title": {
			`<div><a href="/a" aria-label="Rain in the north"></a><h3><span>Weather</span> <span>Rain in
			the north</span></h3><p>More is to come.</p></div>`, "### Weather [Rain in the north](" + at + "a)\n\nMore is to come."},
		"named by its title":        {`<li><p>A lamp<br></p><a href="/a" title="A lamp"><i></i></a></li>`, "[A lamp](" + at + "a)"},
		"on a text beside it":       {`<div>A lamp <a href="/a" aria-label="A lamp"></a><b>$10</b></div>`, "[A lamp](" + at + "a) **$10**"},
		"beside a link":             {`<div><a href="/a" aria-label="A lamp"></a><h3><a href="/a">A lamp</a></h3></div>`, "### [A lamp](" + at + "a)"},
		"beside other words":        {`<div><a href="/a" aria-label="A chair"></a><h3>A lamp</h3></div>`, "### A lamp"},
		"a link to the place it is": {`<h2 id="a">A lamp<a href="#a" aria-label="A lamp"></a></h2>`, "## A lamp"},
	}.try(t)
	c := of(t, `<div><a href="/a" aria-label="A lamp"></a><h3>A lamp</h3></div>`, selection(t, true, nil, nil))
	if len(c.Links) != 1 || c.Links[0] != (Link{URL: at + "a", Text: "A lamp"}) {
		t.Errorf("the links are %v", c.Links)
	}
	if want := `<h3><a aria-label="A lamp" href="` + at + `a">A lamp</a></h3>`; !strings.Contains(c.HTML, want) {
		t.Errorf("the HTML is %s, want %s", c.HTML, want)
	}
}
