package document

import (
	"context"
	"fmt"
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

// Whatever a text repeats, it is a page or a failure soon after its time is up. So long is
// one part of it that is not interrupted, on a machine that does something else as well.
func TestMarkdownMadeToTakeLong(t *testing.T) {
	repeat := strings.Repeat
	const size = maxMarkdown - 1000
	numbered := func(of string) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, of, i)
		}
		return b.String()
	}
	for name, text := range map[string]string{
		"brackets":                 repeat("[", size),
		"brackets in brackets":     repeat("[", size/2) + repeat("]", size/2),
		"images that do not end":   repeat("![[]()", size/6),
		"images in images":         repeat("![", size/7) + repeat("](b)", size/7),
		"links":                    repeat("[a](b)", size/6),
		"links that do not end":    repeat("[a](<b", size/6),
		"names of links":           numbered("[a%d]: /b\n"),
		"one name for many links":  "[a]: /" + repeat("x", size/2) + "\n\n" + repeat("[a] ", size/8),
		"quotations in quotations": repeat("> ", size/2) + "a",
		"lists in lists":           repeat("- ", size/2) + "a",
		"many lists in lists":      repeat(repeat("- ", 900)+"a\n\n", size/1802),
		"emphasis in emphasis":     repeat("*a ", size/6) + repeat("a* ", size/6),
		"emphasis that opens":      repeat("*a _b ", size/6),
		"code that does not end":   numbered("e%[1]d`" + repeat("`", 50)),
		"a table of many columns":  repeat("|a", size/8) + "|\n" + repeat("|-", size/8) + "|\n" + repeat("|a\n", size/6),
		"tables":                   repeat("|a|\n|-|\n\n", size/10),
		"paragraphs":               repeat("a\n\n", size/3),
		"tasks":                    repeat("- [ ] a\n", size/8),
		"comments":                 repeat("a <!-- ", size/7),
		"elements":                 repeat("<a b='", size/6),
		"backslashes":              repeat("\\", size),
		"signs of a character":     repeat("&", size),
		"addresses":                repeat("www.a.b/c ", size/10),
		"more than is read":        repeat("a", maxMarkdown+1),
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			started := time.Now()
			page, err := OfMarkdown(ctx, []byte(text))
			if err != nil && !failure.Is(err, failure.TooLarge) && !failure.Is(err, failure.Timeout) {
				t.Errorf("%d bytes, %v", len(page), err)
			}
			if took := time.Since(started); took > 12*time.Second {
				t.Errorf("it took %s", took)
			}
			t.Logf("%s, %d bytes, %v", time.Since(started).Round(time.Millisecond), len(page), err)
		})
	}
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
