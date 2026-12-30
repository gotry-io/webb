package content

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
)

// asWritten converts a page as webb does and as the library alone does, and compares.
func asWritten(t *testing.T, page string) {
	t.Helper()
	read := func() *html.Node {
		doc, _, err := parse(t.Context(), []byte(page), 0)
		if err != nil {
			t.Skip()
		}
		return doc
	}
	want, wrong := converter.NewConverter(converter.WithPlugins(plugins(false)...), converter.WithEscapeMode(converter.EscapeModeDisabled)).ConvertNode(read())
	got, err := convert(NewBudget(context.Background(), math.MaxInt), read())
	if fmt.Sprint(err) != fmt.Sprint(wrong) || !bytes.Equal(got, want) {
		t.Fatalf("%q: got %v\n%s\nthe library has %v\n%s", page, err, got, wrong, want)
	}
}

// written hold what the library treats in ways of its own.
var written = []string{
	`<h1>a<br>b</h1><p>c <b>d<i> e </i></b><b>f</b> [g] [h\ i]</p><hr>`, `[a [b] c] ]d[ [`, "[a\n]<br>[b]<pre>[c]\n[</pre>",
	`<ul><li>a<ul><li>b<ol start=9><li>c<li>d</ol></ul><li><pre><code class=language-go>e
f</code></pre><li><p>g</p><p>h</p></ul><ul><li>i</ul>`,
	`<blockquote>a<blockquote>b<br>c<ul><li>d</ul></blockquote><pre>e
f</pre></blockquote>`, `<a href="/x y(z)">a<br><br>b</a><a href="">c</a><a href=/d></a><a href=/e title="f &quot;">g[h]</a>`,
	`<table><tr><th>a|b<th>c<tr><td colspan=2>d<tr><td rowspan=2>e<br>f<td>g<tr><td>h</table>`, `<img src=/a alt="b[c]" title=d><img alt=e>`,
	`<p>a<span> </span>b <code>c` + "`" + `d</code><code> </code><kbd>e</kbd></p><del>f</del><s> g</s>`, `1. a<br>______<br>* * *<br># b<br>- c<br>+ d<br>* e _f_ <g> &amp;h; ~~i~~ | j`,
	`<b><b>a</b></b><strong><span>b</span></strong><em></em><i>c<p>d</p></i>`, `<div>a<!-- b --><script>c</script>d<svg>e</svg></div>`,
}

func TestMarkdownIsTheLibrarys(t *testing.T) {
	for _, page := range append(written, pages...) {
		t.Run("", func(t *testing.T) { asWritten(t, page) })
	}
}

func FuzzMarkdown(f *testing.F) {
	for _, page := range append(written, pages...) {
		f.Add(page)
	}
	f.Fuzz(func(t *testing.T, page string) {
		if len(page) < 1000 { // the library may take minutes for more
			asWritten(t, page)
		}
	})
}
