package content

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// nodesOf counts what is in a tree as MaxNodes does.
func nodesOf(doc *html.Node) (n int) {
	for d := range doc.Descendants() {
		n += 1 + len(d.Attr)
	}
	return n
}

// asLibrary parses a page as the library alone does, and compares.
func asLibrary(t *testing.T, page []byte) {
	t.Helper()
	want, wrong := html.Parse(bytes.NewReader(page))
	got, _, err := parse(t.Context(), page, 0)
	if (err != nil) != (wrong != nil) {
		t.Fatalf("%q: got %v, the library %v", page, err, wrong)
	}
	if err != nil {
		return
	}
	var a, b strings.Builder
	if html.Render(&a, got) != nil || html.Render(&b, want) != nil {
		return // what cannot be written, such as a comment in a script
	}
	if a.String() != b.String() {
		t.Fatalf("%q: got\n%s\nthe library has\n%s", page, a.String(), b.String())
	}
	if n, m := nodesOf(got), nodesOf(want); n != m {
		t.Fatalf("%q: %d nodes, the library has %d", page, n, m)
	}
}

// pages hold what the pieces of a page may end in, or be taken for.
var pages = []string{
	``, `<!><!>a<!`, `<`, `</`, `<!`, `<?`, `text`, `a < b </ c <! d`, `<p`, `<p a`, `<p a=`, `<p a="`, `<p a="b>c" d='e>f' g=h/ i / j=>k`,
	`<a =b==c = d "e" f="g"h>x</a =">y">`, `</>x</1>y<1>z<?php echo ">" ?>`, `<!-->a<!--->b<!-- c > -- d --!>e<!-- f --!- g -->h<!---->i<!-- j`,
	`<!DOCTYPE html PUBLIC "a>b">c`, `<svg><![CDATA[ <p> > ]] > ]]]></svg><![CDATA[ <p> ]]>x`, `<svg><title><p>a</title><script><b></script></svg>`,
	`<title>a</b></TITLE >b`, `<textarea><p></textareas></textarea/x="</p>">b<plaintext><p>c</plaintext>`, `<style><p></style`,
	`<script>if (a</b && c</script>/)</script>d`, `<script><!--<script>a</script>b</script>c<p>d`, `<noscript><p>a</noscript><iframe><b></iframe><xmp></p></xmp>`,
	`<p><b a=1><i>x<p>y</b>z</i>`, `<b><div><div><div>a</b>c</div>d`, `<a href=1><div>b<a href=2>c</div>d`, `<nobr>a<nobr>b<div><nobr>c</nobr>d</div>`,
	`<b><table><tr>a<td><i>b</b>c</i></table>d</p></br>`, `<p><b><object></object></p><marquee>a</marquee>`, `<body a=1><body b=2 a=3><html c=4>d`,
	"<pre>\n\n a\x00b</pre>\r\n<select><option>a<option>b</select><math><mi>c<p>d", `<table><caption><b>a<tr><td>b</table>c`,
}

func TestParseIsTheLibrarys(t *testing.T) {
	for _, page := range pages {
		asLibrary(t, []byte(page))
	}
}

func FuzzParse(f *testing.F) {
	for _, page := range pages {
		f.Add([]byte(page))
	}
	f.Fuzz(func(t *testing.T, page []byte) {
		if len(page) > 1<<16 {
			return
		}
		asLibrary(t, page)
		fed := &feeder{ctx: t.Context(), text: page}
		doc, err := html.ParseWithOptions(fed, watched(html.ParseOptionEnableScripting(true), fed.watch))
		// A tag may bring a few elements that it needs around it.
		if err == nil && nodesOf(doc) > 3*fed.nodes+3 {
			t.Fatalf("%q: %d nodes, of which %d were counted", page, nodesOf(doc), fed.nodes)
		}
	})
}
