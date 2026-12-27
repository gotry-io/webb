package document

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/gotry-io/webb/internal/failure"
)

// reader is one for all tests, since loading PDFium takes a second, and many more with
// the race detector.
var reader Reader

// readAll reads a document as Read does and returns what is in its body and its title.
func readAll(t *testing.T, body []byte, contentType string) (title, inside string) {
	t.Helper()
	p, err := reader.Read(t.Context(), body, KindOf(body, contentType), Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(p.HTML), "<title>")
	title, rest, _ = strings.Cut(rest, "</title>")
	_, rest, _ = strings.Cut(rest, "</head><body>\n")
	return title, strings.TrimSuffix(rest, "</body></html>\n")
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func fails(t *testing.T, body []byte, contentType string, code failure.Code, says string) {
	t.Helper()
	_, err := reader.Read(t.Context(), body, KindOf(body, contentType), Options{})
	if f := failure.Of(err); f == nil || f.Code != code || !strings.Contains(err.Error(), says) {
		t.Errorf("got %v, want %s that says %q", err, code, says)
	}
}

// packedOf is a ZIP file of the parts named.
func packedOf(t testing.TB, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const (
	namespaces    = ` xmlns:w="w" xmlns:r="r" xmlns:p="p" xmlns:a="a" xmlns:dc="dc" xmlns:mc="mc"`
	relationships = `<Relationships xmlns="r">`
	core          = `<cp:coreProperties xmlns:cp="cp"` + namespaces + `><dc:title>A &amp; B</dc:title></cp:coreProperties>`
)

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		name, body, contentType string
		want                    Kind
	}{
		{"a PDF under a wrong type", "%PDF-1.7\n", "text/html", PDF},
		{"a page that names PDF as its type", "<html>", "application/pdf", ""},
		{"RSS as a page's type", `<?xml version="1.0"?><!-- c --><rss version="2.0">`, "text/html", Feed},
		{"Atom", `<feed xmlns="http://www.w3.org/2005/Atom">`, "application/xml", Feed},
		{"another feed element", `<feed xmlns="x">`, "application/xml", ""},
		{"RDF", `<rdf:RDF xmlns:rdf="r">`, "application/xml", Feed},
		{"a sitemap", `<urlset>`, "application/xml", ""},
		{"JSON Feed", `{"version":"https://jsonfeed.org/version/1.1","items":[]}`, "application/json", JSONFeed},
		{"JSON that names the version elsewhere", `{"see":"https://jsonfeed.org/version/1.1"}`, "application/json", ""},
		{"CSV", "a,b\n", "text/csv; charset=utf-8", CSV},
		{"text with commas", "a,b\n", "text/plain", ""},
		{"OpenDocument", string(odfOf(t, "", "", nil)), "application/zip", ODF},
		{"an e-book", string(bookOf(t, nil, nil)), "application/octet-stream", EPUB},
		{"RTF as a Word document", `{\rtf1`, "application/msword", RTF},
		{"another ZIP file", string(packedOf(t, map[string]string{"a.txt": "a"})), "application/zip", ""},
	} {
		if got := KindOf([]byte(c.body), c.contentType); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWord(t *testing.T) {
	title, got := readAll(t, packedOf(t, map[string]string{
		"docProps/core.xml": core,
		"word/styles.xml": `<w:styles` + namespaces + `>
			<w:style w:styleId="1"><w:name w:val="heading 1"/></w:style>
			<w:style w:styleId="Own"><w:name w:val="Own"/><w:basedOn w:val="1"/></w:style>
			<w:style w:styleId="Deep"><w:name w:val="Deep"/><w:pPr><w:outlineLvl w:val="2"/></w:pPr></w:style></w:styles>`,
		"word/numbering.xml": `<w:numbering` + namespaces + `>
			<w:abstractNum w:abstractNumId="7"><w:lvl w:ilvl="0"><w:numFmt w:val="decimal"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum>
			<w:num w:numId="3"><w:abstractNumId w:val="7"/></w:num></w:numbering>`,
		"word/_rels/document.xml.rels": relationships + `<Relationship Id="r1" Target="https://example.com/?a=1&amp;b=2" TargetMode="External"/></Relationships>`,
		"word/document.xml": `<w:document` + namespaces + `><w:body>
			<w:p><w:pPr><w:pStyle w:val="Own"/></w:pPr><w:r><w:t>First</w:t></w:r></w:p>
			<w:p><w:pPr><w:pStyle w:val="Deep"/></w:pPr><w:r><w:t>Third</w:t></w:r></w:p>
			<w:p><w:r><w:t xml:space="preserve">Plain, </w:t></w:r><w:r><w:rPr><w:b/><w:i/></w:rPr><w:t>loud</w:t></w:r><w:r><w:rPr><w:b w:val="0"/></w:rPr><w:t xml:space="preserve"> &lt;tag&gt;</w:t><w:br/><w:t>next</w:t></w:r></w:p>
			<w:p><w:del><w:r><w:delText>gone</w:delText></w:r></w:del><w:ins><w:r><w:t>new</w:t></w:r></w:ins><w:r><w:rPr><w:vanish/></w:rPr><w:t>hidden</w:t></w:r></w:p>
			<w:p><w:hyperlink r:id="r1"><w:r><w:t>link</w:t></w:r></w:hyperlink></w:p>
			<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="3"/></w:numPr></w:pPr><w:r><w:t>one</w:t></w:r></w:p>
			<w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="3"/></w:numPr></w:pPr><w:r><w:t>within</w:t></w:r></w:p>
			<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="3"/></w:numPr></w:pPr><w:r><w:t>two</w:t></w:r></w:p>
			<w:tbl><w:tr><w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p><w:r><w:t>Both</w:t></w:r></w:p></w:tc></w:tr>
			<w:tr><w:tc><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc><w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc></w:tr></w:tbl>
			</w:body></w:document>`,
	}), "application/octet-stream")
	same(t, title, "A &amp; B")
	same(t, got, `<h1>First</h1>
<h3>Third</h3>
<p>Plain, <strong><em>loud</em></strong> &lt;tag&gt;<br>next</p>
<p>new</p>
<p><a href="https://example.com/?a=1&amp;b=2">link</a></p>
<ol><li>one<ul><li>within</li></ul>
</li>
<li>two</li></ol>
<table><tr><th colspan="2"><p>Both</p>
</th></tr>
<tr><td><p>a</p>
</td><td></td></tr>
</table>
`)
}

func TestWordNotesAndNumbers(t *testing.T) {
	para := func(properties, text string) string {
		return `<w:p><w:pPr>` + properties + `</w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	item := func(list, level, text string) string {
		return para(`<w:numPr><w:ilvl w:val="`+level+`"/><w:numId w:val="`+list+`"/></w:numPr>`, text)
	}
	const note = `<w:r><w:footnoteReference w:id="2"/></w:r>`
	_, got := readAll(t, packedOf(t, map[string]string{
		"word/styles.xml": `<w:styles` + namespaces + `>
			<w:style w:styleId="1"><w:name w:val="heading 1"/><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr></w:style>
			<w:style w:styleId="2"><w:name w:val="heading 2"/><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr></w:style>
			<w:style w:styleId="Item"><w:name w:val="List Bullet"/><w:pPr><w:numPr><w:numId w:val="2"/></w:numPr></w:pPr></w:style>
			<w:style w:styleId="Own"><w:name w:val="Own"/><w:basedOn w:val="Item"/></w:style>
			<w:style w:styleId="Contents"><w:name w:val="toc 1"/></w:style></w:styles>`,
		"word/numbering.xml": `<w:numbering` + namespaces + `>
			<w:abstractNum w:abstractNumId="7"><w:lvl w:ilvl="0"><w:start w:val="2"/><w:numFmt w:val="upperRoman"/><w:lvlText w:val="Part %1"/></w:lvl>
				<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="lowerLetter"/><w:lvlText w:val="%1.%2)"/></w:lvl></w:abstractNum>
			<w:abstractNum w:abstractNumId="8"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum>
			<w:abstractNum w:abstractNumId="9"><w:lvl w:ilvl="0"><w:numFmt w:val="decimal"/></w:lvl><w:lvl w:ilvl="2"><w:numFmt w:val="decimal"/></w:lvl></w:abstractNum>
			<w:num w:numId="1"><w:abstractNumId w:val="7"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="8"/></w:num><w:num w:numId="3"><w:abstractNumId w:val="9"/></w:num>
			<w:num w:numId="4"><w:abstractNumId w:val="9"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="5"/></w:lvlOverride></w:num></w:numbering>`,
		"word/footnotes.xml":            `<w:footnotes` + namespaces + `><w:footnote w:id="2"><w:p><w:r><w:footnoteRef/></w:r><w:hyperlink r:id="r1"><w:r><w:t>By her</w:t></w:r></w:hyperlink>` + note + `</w:p></w:footnote></w:footnotes>`,
		"word/endnotes.xml":             `<w:endnotes` + namespaces + `><w:endnote w:id="2">` + para("", "In print") + `</w:endnote></w:endnotes>`,
		"word/_rels/footnotes.xml.rels": relationships + `<Relationship Id="r1" Target="https://example.com/" TargetMode="External"/></Relationships>`,
		"word/document.xml": `<w:document` + namespaces + `><w:body>` +
			para(`<w:pStyle w:val="Contents"/>`, "Goods 1") + para(`<w:pStyle w:val="1"/>`, "Goods") + para(`<w:pStyle w:val="2"/>`, "Small") + para(`<w:pStyle w:val="2"/>`, "Large") + para(`<w:pStyle w:val="1"/>`, "Services") +
			`<w:p><w:r><w:t>Said</w:t>` + `</w:r>` + note + `<w:r><w:t xml:space="preserve"> twice</w:t><w:endnoteReference w:id="2"/></w:r></w:p>` +
			para(`<w:pStyle w:val="Item"/>`, "by its style") + para(`<w:pStyle w:val="Own"/>`, "by what that is based on") +
			item("3", "0", "one") + item("3", "2", "deep") + para("", "between") + item("3", "0", "two") + item("4", "0", "five") + item("4", "0", "six") +
			`</w:body></w:document>`,
	}), "")
	same(t, got, `<nav><p>Goods 1</p></nav>
<h1>Part II Goods</h1>
<h2>II.a) Small</h2>
<h2>II.b) Large</h2>
<h1>Part III Services</h1>
<p>Said<sup>1</sup> twice<sup>2</sup></p>
<ul><li>by its style</li>
<li>by what that is based on</li></ul>
<ol><li>one<ol><li>deep</li></ol>
</li></ol>
<p>between</p>
<ol start="2"><li>two</li></ol>
<ol start="5"><li>five</li>
<li>six</li></ol>
<hr>
<ol><li><p><a href="https://example.com/">By her</a></p></li>
<li><p>In print</p></li>
</ol>
`)
}

func TestNumerals(t *testing.T) {
	for _, c := range []struct {
		format string
		number int
		want   string
	}{{"1", 12, "12"}, {"a", 1, "a"}, {"A", 26, "Z"}, {"a", 28, "bb"}, {"i", 1994, "1994"}, {"I", 944, "CMXLIV"}, {"a", 0, "0"}, {"", 3, ""}} {
		if got := numeral(c.format, c.number); got != c.want {
			t.Errorf("%d as %q: got %q, want %q", c.number, c.format, got, c.want)
		}
	}
}

func TestPowerPoint(t *testing.T) {
	slide := func(attributes, title, body string) string {
		return `<p:sld` + namespaces + attributes + `><p:cSld><p:spTree>
			<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>` + title + `</a:t></a:r></a:p></p:txBody></p:sp>
			<p:sp><p:nvSpPr><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>7</a:t></a:r></a:p></p:txBody></p:sp>` + body + `</p:spTree></p:cSld></p:sld>`
	}
	title, got := readAll(t, packedOf(t, map[string]string{
		"docProps/core.xml":    core,
		"ppt/presentation.xml": `<p:presentation` + namespaces + `><p:sldIdLst><p:sldId id="256" r:id="r2"/><p:sldId id="257" r:id="r1"/><p:sldId id="258" r:id="r3"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": relationships + `<Relationship Id="r1" Target="slides/slide1.xml"/><Relationship Id="r2" Target="/ppt/slides/slide2.xml"/>
			<Relationship Id="r3" Target="slides/slide3.xml"/></Relationships>`,
		"ppt/slides/_rels/slide1.xml.rels": relationships + `<Relationship Id="r9" Target="https://example.com" TargetMode="External"/></Relationships>`,
		"ppt/slides/slide1.xml": slide("", "Sec</a:t></a:r></a:p><a:p><a:r><a:t>ond", `<p:sp><p:nvSpPr><p:nvPr><p:ph idx="1"/></p:nvPr></p:nvSpPr><p:txBody>
			<a:p><a:r><a:t>a &amp; </a:t></a:r><a:r><a:rPr><a:hlinkClick r:id="r9"/></a:rPr><a:t>b</a:t></a:r></a:p><a:p><a:r><a:t>c</a:t></a:r></a:p></p:txBody></p:sp>`),
		"ppt/slides/slide2.xml": slide("", "First", `<p:grpSp><p:sp><p:txBody><a:p><a:r><a:t>beside</a:t></a:r></a:p></p:txBody></p:sp></p:grpSp>
			<p:graphicFrame><a:graphic><a:tbl><a:tr><a:tc><a:txBody><a:p><a:r><a:t>x</a:t></a:r></a:p><a:p><a:r><a:t>y</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl></a:graphic></p:graphicFrame>`),
		"ppt/slides/slide3.xml": slide(` show="0"`, "Hidden", ""),
	}), "")
	same(t, title, "A &amp; B")
	same(t, got, `<h2>First</h2>
<p>beside</p>
<table><tr><th>x<br>y</th></tr>
</table>
<h2>Sec ond</h2>
<ul><li>a &amp; <a href="https://example.com">b</a></li>
<li>c</li></ul>
`)
}

// workbook is an Excel file that set fills.
func workbook(t *testing.T, o excelize.Options, set func(*excelize.File) error) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := set(f); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := f.Write(&b, o); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestExcel(t *testing.T) {
	_, got := readAll(t, workbook(t, excelize.Options{}, func(f *excelize.File) error {
		date, err := f.NewStyle(&excelize.Style{CustomNumFmt: new("yyyy-mm-dd")})
		if err != nil {
			return err
		}
		local, err := f.NewStyle(&excelize.Style{NumFmt: 14})
		if err != nil {
			return err
		}
		percent, err := f.NewStyle(&excelize.Style{NumFmt: 10})
		if err != nil {
			return err
		}
		if _, err := f.NewSheet("Hidden"); err != nil {
			return err
		}
		if _, err := f.NewSheet("Empty"); err != nil {
			return err
		}
		return errorsOf(
			f.SetSheetRow("Sheet1", "B3", &[]any{"Day", "Share"}),
			f.SetSheetRow("Sheet1", "B5", &[]any{time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), 0.125, nil, "note"}),
			f.SetCellStyle("Sheet1", "B5", "B5", date),
			f.SetCellStyle("Sheet1", "C5", "C5", percent),
			f.SetSheetRow("Sheet1", "B6", &[]any{time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), 1}),
			f.SetCellStyle("Sheet1", "B6", "B6", local),
			f.SetCellValue("Hidden", "A1", "secret"),
			f.SetSheetVisible("Hidden", false))
	}), "")
	same(t, got, `<h2>Sheet1</h2>
<table><tr><th>Day</th><th>Share</th><th></th><th></th></tr>
<tr><td>2026-03-04</td><td>12.50%</td><td></td><td>note</td></tr>
<tr><td>2026-06-01</td><td>1</td><td></td><td></td></tr>
</table>
`)
}

func errorsOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestCSV(t *testing.T) {
	for _, c := range []struct{ name, body, contentType, want string }{
		{"quoted", "\ufeffa,b\r\n\"1,5\",\"two\nlines\"\r\n", "text/csv", "<table><tr><th>a</th><th>b</th></tr>\n<tr><td>1,5</td><td>two<br>lines</td></tr>\n</table>\n"},
		{"semicolons", "a;b\n1,5;2\n", "text/csv", "<table><tr><th>a</th><th>b</th></tr>\n<tr><td>1,5</td><td>2</td></tr>\n</table>\n"},
		{"tabs, uneven", "a\tb\n1\n", "text/tab-separated-values", "<table><tr><th>a</th><th>b</th></tr>\n<tr><td>1</td></tr>\n</table>\n"},
		{"nothing", "", "text/csv", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, got := readAll(t, []byte(c.body), c.contentType)
			same(t, got, c.want)
		})
	}
}

func TestFeeds(t *testing.T) {
	const atom = "http://www.w3.org/2005/Atom"
	for _, c := range []struct{ name, body, want string }{
		{"RSS", `<rss version="2.0" xmlns:atom="` + atom + `" xmlns:dc="d" xmlns:content="c"><channel><title>News &amp;amp; more</title>
			<atom:link href="https://example.com/feed"/><link>https://example.com/</link><description>About</description>
			<item><title>One</title><link>https://example.com/1</link><pubDate>Wed, 04 Mar 2026 10:00:00 GMT</pubDate><dc:creator>Ann</dc:creator>
			<description>Short</description><content:encoded><![CDATA[<p>In <b>full</b></p>]]></content:encoded></item>
			<item><guid>https://example.com/2</guid><description>&lt;p&gt;Untitled&lt;/p&gt;</description></item></channel></rss>`,
			`<h1><a href="https://example.com/">News &amp; more</a></h1>
<p>About</p>
<section><h2><a href="https://example.com/1">One</a></h2>
<p>2026-03-04 10:00 GMT · Ann</p>
<div><p>In <b>full</b></p></div></section>
<section><h2><a href="https://example.com/2">https://example.com/2</a></h2>
<div><p>Untitled</p></div></section>
`},
		{"Atom", `<feed xmlns="` + atom + `"><title type="html">A &amp;lt;b&gt;</title><link rel="self" href="/feed"/><link href="https://example.com/"/>
			<entry><title>1 &lt; 2</title><link rel="alternate" href="https://example.com/1"/><updated>2026-03-04</updated><author><name>Ann</name></author>
			<content type="xhtml"><div xmlns="http://www.w3.org/1999/xhtml"><p>Text<br/>with <a href="/x" onclick="y">a link</a></p></div></content></entry>
			<entry><title>Two</title><summary>a &lt; b</summary></entry></feed>`,
			`<h1><a href="https://example.com/">A &lt;b&gt;</a></h1>
<section><h2><a href="https://example.com/1">1 &lt; 2</a></h2>
<p>2026-03-04 · Ann</p>
<div><div><p>Text<br>with <a href="/x">a link</a></p></div></div></section>
<section><h2>Two</h2>
<div>a &lt; b</div></section>
`},
		{"RDF", `<rdf:RDF xmlns:rdf="r" xmlns:dc="d"><channel><title>Old</title></channel><item><title>One</title><link>https://example.com/1</link><dc:date>someday</dc:date></item></rdf:RDF>`,
			`<h1>Old</h1>
<section><h2><a href="https://example.com/1">One</a></h2>
<p>someday</p>
<div></div></section>
`},
		{"JSON Feed", `{"version":"https://jsonfeed.org/version/1.1","title":"J","home_page_url":"https://example.com/","items":[
			{"url":"https://example.com/1","title":"<One>","content_text":"a < b\n\nc","date_published":"2026-03-04T10:00:00Z","authors":[{"name":"Ann"},{"name":"Bo"}]},
			{"content_html":"<p>Two</p>"}]}`,
			`<h1><a href="https://example.com/">J</a></h1>
<section><h2><a href="https://example.com/1">&lt;One&gt;</a></h2>
<p>2026-03-04 10:00 UTC · Ann, Bo</p>
<div><p>a &lt; b</p><p>c</p></div></section>
<section><div><p>Two</p></div></section>
`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, got := readAll(t, []byte(c.body), "application/xml")
			same(t, got, c.want)
		})
	}
}

func TestDocumentsThatCannotBeRead(t *testing.T) {
	word := func(text string) []byte { return packedOf(t, map[string]string{"word/document.xml": text}) }
	locked := workbook(t, excelize.Options{Password: "x"}, func(*excelize.File) error { return nil })
	if KindOf(locked, "") != Locked {
		t.Error("a workbook protected by a password is not known as one")
	}
	fails(t, locked, "", failure.Refused, "protected by a password")
	fails(t, word("<a><b"), "", failure.UnsupportedType, "the Word document cannot be read")
	fails(t, word(strings.Repeat("<a>", maxDepth+1)), "", failure.TooLarge, "nested too deep")
	fails(t, []byte("%PDF-1.7\nnothing"), "", failure.UnsupportedType, "the PDF document cannot be read")
	fails(t, []byte("<rss><channel>&"), "", failure.UnsupportedType, "the feed document cannot be read")
}

func TestLimits(t *testing.T) {
	t.Run("parts that unpack to more than is allowed", func(t *testing.T) {
		a, err := unpack(t.Context(), packedOf(t, map[string]string{"a": "<a>12345</a>", "b": "<b>12345</b>"}))
		if err != nil {
			t.Fatal(err)
		}
		a.left = 20
		if _, err := a.part("a"); err != nil {
			t.Error(err)
		}
		if _, err := a.part("b"); !failure.Is(err, failure.TooLarge) || !strings.Contains(err.Error(), "unpacks to more than 128 MB") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a part of more elements than are allowed", func(t *testing.T) {
		t.Parallel()
		fails(t, packedOf(t, map[string]string{"word/document.xml": "<a>" + strings.Repeat("<b/>", maxNodes+1)}), "", failure.TooLarge, "more than 2000000 elements")
	})
	t.Run("a sheet with cells far apart", func(t *testing.T) {
		t.Parallel()
		sheet := workbook(t, excelize.Options{}, func(f *excelize.File) error {
			for row := range 200 {
				at, _ := excelize.CoordinatesToCellName(1, row+1)
				if err := f.SetCellValue("Sheet1", at, 1); err != nil {
					return err
				}
			}
			return f.SetCellValue("Sheet1", "XFD1", 1)
		})
		fails(t, sheet, "", failure.TooLarge, "cells")
	})
	t.Run("CSV of empty fields", func(t *testing.T) {
		t.Parallel()
		fails(t, []byte(strings.Repeat(strings.Repeat(",", 100)+"\n", maxCells/100+100)), "text/csv", failure.TooLarge, "10 MB")
	})
}
