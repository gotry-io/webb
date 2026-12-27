package document

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

// bookOf is an e-book of the chapters named, in their order, with more parts beside them
// or in their place.
func bookOf(t testing.TB, chapters [][2]string, more map[string]string) []byte {
	t.Helper()
	var items, spine strings.Builder
	parts := map[string]string{"META-INF/container.xml": `<container xmlns="c"><rootfiles><rootfile full-path="OPS/book.opf"/><rootfile full-path="other.opf"/></rootfiles></container>`}
	for i, c := range chapters {
		id := string(rune('a' + i))
		items.WriteString(`<item id="` + id + `" href="text/` + c[0] + `" media-type="application/xhtml+xml"/>`)
		spine.WriteString(`<itemref idref="` + id + `"/>`)
		parts["OPS/text/"+strings.ReplaceAll(c[0], "%20", " ")] = `<!DOCTYPE html><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>x</title></head>` + c[1] + `</html>`
	}
	parts["OPS/book.opf"] = `<package xmlns:dc="d" xmlns:opf="o"><metadata><dc:title>A
		&amp; B</dc:title><dc:creator>Ann</dc:creator><dc:creator>Bo</dc:creator><dc:language>de</dc:language><dc:description>&lt;p&gt;Of it&lt;/p&gt;</dc:description>
		<dc:date opf:event="creation">1999</dc:date><dc:date opf:event="publication">2001-02-03</dc:date><meta property="dcterms:modified">2026-03-04T05:06:07Z</meta></metadata>
		<manifest>` + items.String() + `</manifest><spine>` + spine.String() + `</spine></package>`
	for name, text := range more {
		parts[name] = text
	}
	return packedOf(t, parts)
}

func TestEPUB(t *testing.T) {
	body := bookOf(t, [][2]string{
		{"cover.xhtml", `<body epub:type="cover"><img src="cover.png" alt="The cover"/></body>`},
		{"nav.xhtml", `<body><h1>Contents</h1><nav epub:type="toc"><ol><li><a href="one%20.xhtml">One</a></li></ol></nav></body>`},
		{"one%20.xhtml", `<body class="c" style="x" onload="y"><header><h1>One</h1></header><p>Text<a epub:type="noteref" href="#n1">1</a> and <a href="two.xhtml#s">the next</a>, <a href="https://example.com/">outside</a>,
			<a href="javascript:alert(1)">none</a>.<br/>A line<span epub:type="pagebreak" title="7">7</span> &amp; more&#160;of it &lt;b&gt;.</p>
			<script>alert(1)</script><p/><p><i/>After</p><aside epub:type="footnote" id="n1"><p>A note. <a href="#r1">↩</a></p></aside><svg><text>drawn</text></svg>
			<math xmlns="http://www.w3.org/1998/Math/MathML" altimg="m.png"><mi>x</mi></math></body>`},
		{"two.xhtml", `<body><nav><ol><li><a href="#s">Within</a></li></ol></nav><h2 id="s">Two</h2><table><tr><td colspan="2">a</td></tr></table></body>`},
	}, nil)
	p, err := reader.Read(t.Context(), body, KindOf(body, ""), Options{})
	if err != nil {
		t.Fatal(err)
	}
	same(t, string(p.HTML), `<!doctype html><html lang="de"><head><meta charset="utf-8"><title>A &amp; B</title><meta name="author" content="Ann, Bo"><meta name="description" content="Of it"><meta name="dcterms.issued" content="2001-02-03"><meta name="dcterms.modified" content="2026-03-04T05:06:07Z"></head><body>
<main>
<section>The cover</section>
<nav><h1>Contents</h1><nav><ol><li>One</li></ol></nav></nav>
<section class="c"><header><h1>One</h1></header><p>Text<sup>1</sup> and the next, <a href="https://example.com/">outside</a>,
			none.<br>A line &amp; more`+"\u00a0"+`of it &lt;b&gt;.</p>
			<p></p><p><i></i>After</p><aside id="n1"><p>A note. </p></aside>
			<math><mi>x</mi></math></section>
<section><nav><ol><li>Within</li></ol></nav><h2 id="s">Two</h2><table><tr><td colspan="2">a</td></tr></table></section>
</main></body></html>
`)
}

func TestBooksThatCannotBeRead(t *testing.T) {
	one := [][2]string{{"one.xhtml", "<body><p>One</p></body>"}, {"two.xhtml", "<body><p>Two</p></body>"}}
	encrypted := func(algorithm, part string) map[string]string {
		return map[string]string{"META-INF/encryption.xml": `<encryption><EncryptedData><EncryptionMethod Algorithm="` + algorithm + `"/><CipherData><CipherReference URI="` + part + `"/></CipherData></EncryptedData></encryption>`}
	}
	for _, c := range []struct {
		name string
		more map[string]string
		code failure.Code
		says string
	}{
		{"a chapter that is encrypted", encrypted("http://www.w3.org/2001/04/xmlenc#aes128-cbc", "OPS/text/two.xhtml"), failure.Refused, "protected against being copied"},
		{"a chapter that is damaged", map[string]string{"OPS/text/two.xhtml": "<html><body><p>Two"}, failure.UnsupportedType, "OPS/text/two.xhtml"},
		{"a list of its parts that is missing", map[string]string{"META-INF/container.xml": `<container><rootfiles><rootfile full-path="else.opf"/></rootfiles></container>`}, failure.UnsupportedType, "does not say what is in it"},
		{"a chapter that is missing", map[string]string{"OPS/book.opf": `<package><manifest><item id="a" href="../../../etc/passwd"/></manifest><spine><itemref idref="a"/></spine></package>`}, failure.UnsupportedType, `it has no "../../etc/passwd"`},
	} {
		t.Run(c.name, func(t *testing.T) { fails(t, bookOf(t, one, c.more), "application/epub+zip", c.code, c.says) })
	}
	// What is no protection keeps nobody from reading a book.
	for _, more := range []map[string]string{
		encrypted("http://www.idpf.org/2008/embedding", "OPS/font.otf"), encrypted("http://ns.adobe.com/pdf/enc#RC", "OPS/font.otf"),
		encrypted("http://www.w3.org/2001/04/xmlenc#aes128-cbc", "OPS/font.otf"),
	} {
		_, got := readAll(t, bookOf(t, one, more), "")
		same(t, got, "<main>\n<section><p>One</p></section>\n<section><p>Two</p></section>\n</main>")
	}
}
