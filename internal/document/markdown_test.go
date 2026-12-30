package document

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

func TestMarkdownAsAPage(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"headings, paragraphs and lists", "# Changes\n\n2 March\n-------\n- **New:** [API](/api)\n- `v2`\n  1. one\n", `<h1>Changes</h1>
<h2>2 March</h2>
<ul>
<li><strong>New:</strong> <a href="/api">API</a></li>
<li><code>v2</code>
<ol>
<li>one</li>
</ol>
</li>
</ul>
`},
		{"a table", "|Model|Price|\n|-|-:|\n|a|~~$2~~ $1|\n|b|\n", `<table>
<thead>
<tr>
<th>Model</th>
<th style="text-align:right">Price</th>
</tr>
</thead>
<tbody>
<tr>
<td>a</td>
<td style="text-align:right"><del>$2</del> $1</td>
</tr>
<tr>
<td>b</td>
<td style="text-align:right"></td>
</tr>
</tbody>
</table>
`},
		{"elements in it", "<Update label=\"2 March\">\n\n## v2\n\n</Update>\n\nA <b class=\"x\">b</b>\n", "<Update label=\"2 March\">\n<h2>v2</h2>\n</Update>\n<p>A <b class=\"x\">b</b></p>\n"},
		{"what stands before it", "\ufeff---\ntitle: Changes\ntags:\n  - a\n---\n\nText\n", "<p>Text</p>\n"},
		{"a line that begins it", "---\n\nText\n\n---\n", "<hr>\n<p>Text</p>\n<hr>\n"},
		{"links that are named", "[One] and [two][1]\n\n[one]: /1\n[1]: <https://example.com/2> \"Two\"\n", "<p><a href=\"/1\">One</a> and <a href=\"https://example.com/2\" title=\"Two\">two</a></p>\n"},
		{"a line of many hyphens", strings.Repeat("-", 1000) + "\n", "<hr>\n"},
		{"nothing", "", ""},
	} {
		if got, err := OfMarkdown(t.Context(), []byte(c.text)); err != nil || string(got) != c.want {
			t.Errorf("%s: got\n%s, %v, want\n%s", c.name, got, err, c.want)
		}
	}
}

type mistaken struct{ context.Context }

func (mistaken) Err() error { panic("a mistake") }

func TestAMistakeIsNoEmptyMarkdown(t *testing.T) {
	defer func() {
		if got := recover(); got != "a mistake" {
			t.Errorf("got %v, want the panic to go on", got)
		}
	}()
	page, err := OfMarkdown(mistaken{t.Context()}, []byte("a [link](https://example.com)\n"))
	t.Errorf("got the page %q, %v", page, err)
}

func FuzzMarkdown(f *testing.F) {
	for _, text := range []string{"# a\n\nb\n-\n", "- a\n  > 1. b\n\n\tc", "|a|b|\n|-|:-:|\n|`c`\n", "[a]: b 'c'\n[a][] ![d](<e> \"f\")", "**a _b_** ~~c~~ <b>d</b> www.e.f g@h.i", "```a\nb\n~~~\n", "---\na: b\n---\n<!-- c", "- [x] a\\\nb  \nc&amp;"} {
		f.Add([]byte(text))
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		done := make(chan error, 1)
		go func() {
			_, err := OfMarkdown(t.Context(), text)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil && !failure.Is(err, failure.TooLarge) {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("it does not end")
		}
	})
}
