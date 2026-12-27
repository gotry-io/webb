package content

import (
	"strings"
	"testing"
)

const (
	story = "<p>" + sentence + "</p><p>" + sentence + "</p><p>" + sentence + "</p>"
	told  = sentence + "\n\n" + sentence + "\n\n" + sentence

	sentence = "What happened is told here at some length, in more words than the headlines around it have, so that it is the text of the page."
)

func TestButtonsToShareAPage(t *testing.T) {
	const x, mail = `<a href="https://x.example/post?url=https%3A%2F%2Fexample.com%2Fdocs%2Fpage&text=T">Post</a>`, `<a href="mailto:?subject=T&body=Read%20https://example.com/docs/page">Mail</a>`
	for name, test := range map[string]struct{ page, want string }{
		"a row of them":                 {`<ul><li>` + x + `</li><li>` + mail + `</li><li><button>Copy the link</button></li></ul>`, ""},
		"by the address the page gives": {`<div>` + strings.ReplaceAll(x, "docs%2Fpage", "story") + mail + `</div>`, ""},
		"by a question to the page":     {`<div><a href="?share=x">X</a><a href="/docs/page?share=mail&nb=1">Mail</a></div>`, ""},
		"encoded twice":                 {`<div>` + mail + strings.ReplaceAll(x, "%", "%25") + `</div>`, ""},
		"with a place on the page and an author": {`<ul><li>` + x + `</li><li><a href="#print">Print</a></li><li>` + mail + `</li><li>RSS</li><li><a href="/ann">Ann</a></li></ul>`,
			"- [Print](https://example.com/docs/page#print)\n- RSS\n- [Ann](https://example.com/ann)"},
		"with a picture": {`<p>` + mail + `</p><p>` + strings.ReplaceAll(x, "&text", "&media=https%3A%2F%2Fcdn.example.net%2Fa.jpg&text") + `</p>`, ""},
		"links to a shop, which learns where its readers come from": {
			strings.Repeat(`<p><a href="https://go.example.net/?to=https%3A%2F%2Fshop.example.org%2F1&from=https%3A%2F%2Fexample.com%2Fdocs%2Fpage">$20</a></p>`, 2),
			strings.TrimSpace(strings.Repeat("[$20](https://go.example.net/?to=https%3A%2F%2Fshop.example.org%2F1&from=https%3A%2F%2Fexample.com%2Fdocs%2Fpage)\n\n", 2))},
		"a sentence to be passed on": {strings.Repeat(`<p>`+strings.ReplaceAll(x, "Post", sentence)+`</p>`, 2),
			strings.TrimSpace(strings.Repeat("["+sentence+"](https://x.example/post?url=https%3A%2F%2Fexample.com%2Fdocs%2Fpage&text=T)\n\n", 2))},
		"one alone stays":                {`<p>` + x + `</p>`, "[Post](https://x.example/post?url=https%3A%2F%2Fexample.com%2Fdocs%2Fpage&text=T)"},
		"beside the author's name":       {`<p><a href="/ann">Ann</a> ` + mail + mail + `</p>`, "[Ann](https://example.com/ann) [Mail](mailto:?subject=T&body=Read%20https%3A%2F%2Fexample.com%2Fdocs%2Fpage) [Mail](mailto:?subject=T&body=Read%20https%3A%2F%2Fexample.com%2Fdocs%2Fpage)"},
		"in a sentence":                  {`<p>Tell us by ` + mail + ` or ` + mail + `.</p>`, "Tell us by [Mail](mailto:?subject=T&body=Read%20https%3A%2F%2Fexample.com%2Fdocs%2Fpage) or [Mail](mailto:?subject=T&body=Read%20https%3A%2F%2Fexample.com%2Fdocs%2Fpage)."},
		"links with other pages in them": {`<p><a href="https://x.example/?u=https://example.com/other">A</a> <a href="https://x.example/?u=https://example.com/">B</a> <a href="https://x.example/?u=https://example.com/docs/page/2">C</a> <a href="https://x.example/?u=https://example.com/docs/pages">D</a></p>`, "[A](https://x.example/?u=https%3A%2F%2Fexample.com%2Fother) [B](https://x.example/?u=https%3A%2F%2Fexample.com%2F) [C](https://x.example/?u=https%3A%2F%2Fexample.com%2Fdocs%2Fpage%2F2) [D](https://x.example/?u=https%3A%2F%2Fexample.com%2Fdocs%2Fpages)"},
	} {
		t.Run(name, func(t *testing.T) {
			c := of(t, `<html><head><link rel="canonical" href="https://www.example.com/story"></head><body><main>`+story+test.page+`</main></body></html>`, selection(t, true, nil, nil))
			if want := strings.TrimSpace(told + "\n\n" + test.want); c.Markdown != want {
				t.Errorf("got\n%s\nwant\n%s", c.Markdown, want)
			}
		})
	}
}
