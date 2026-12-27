package document

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

// The names of an OpenDocument file have prefixes like these.
const odfNames = ` xmlns:office="o" xmlns:text="t" xmlns:table="b" xmlns:draw="d" xmlns:style="s" xmlns:fo="f" xmlns:svg="v" xmlns:xlink="x" xmlns:presentation="p" xmlns:manifest="m" xmlns:dc="c" xmlns:math="h"`

// odfOf is an OpenDocument file whose body holds what is given, with more parts beside it
// or in the place of its own.
func odfOf(t testing.TB, styles, body string, more map[string]string) []byte {
	t.Helper()
	parts := map[string]string{
		"META-INF/manifest.xml": `<manifest:manifest` + odfNames + `><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`,
		"content.xml":           `<office:document-content` + odfNames + `><office:automatic-styles>` + styles + `</office:automatic-styles><office:body>` + body + `</office:body></office:document-content>`,
		"meta.xml":              `<office:document-meta` + odfNames + `><office:meta><dc:title>A &amp; B</dc:title></office:meta></office:document-meta>`,
	}
	for name, text := range more {
		parts[name] = text
	}
	return packedOf(t, parts)
}

func TestOpenDocumentText(t *testing.T) {
	title, got := readAll(t, odfOf(t, `
		<style:style style:name="P1" style:family="paragraph" style:parent-style-name="Own"/>
		<style:style style:name="Bare" style:family="paragraph" style:list-style-name=""/>
		<style:style style:name="B" style:family="text"><style:text-properties fo:font-weight="bold"/></style:style>
		<style:style style:name="I" style:family="text"><style:text-properties fo:font-style="italic" fo:font-weight="normal"/></style:style>
		<style:style style:name="S" style:family="text"><style:text-properties style:text-line-through-style="solid"/></style:style>
		<style:style style:name="H" style:family="text"><style:text-properties text:display="none"/></style:style>
		<text:list-style style:name="L"><text:list-level-style-number text:level="1" style:num-format="1"/><text:list-level-style-bullet text:level="2"/></text:list-style>`,
		`<office:text>
			<text:tracked-changes><text:p>deleted</text:p></text:tracked-changes>
			<text:h text:outline-level="1">First</text:h>
			<text:h text:outline-level="2">Second</text:h>
			<text:h text:outline-level="2" text:style-name="Bare">Alone</text:h>
			<text:h text:outline-level="2">Third</text:h>
			<text:p text:style-name="P1">Named</text:p>
			<text:p>Plain,<text:s text:c="2"/><text:span text:style-name="B">loud</text:span> <text:span text:style-name="I">lean</text:span> <text:span text:style-name="S">old</text:span>&lt;<text:span text:style-name="H">hidden</text:span><text:line-break/>next<office:annotation><text:p>comment</text:p></office:annotation></text:p>
			<text:p><text:a xlink:href="https://example.com/?a=1&amp;b=2">a </text:a><text:a xlink:href="https://example.com/?a=1&amp;b=2"><text:span text:style-name="B">link</text:span></text:a> <text:a xlink:href="#First">within</text:a> <text:a xlink:href="javascript:alert(1)">script</text:a></text:p>
			<text:p>Said<text:note text:note-class="footnote"><text:note-citation>*</text:note-citation><text:note-body><text:p>By her.</text:p></text:note-body></text:note> twice<text:note text:note-class="endnote"><text:note-citation>i</text:note-citation><text:note-body><text:p>In print.</text:p></text:note-body></text:note></text:p>
			<text:list text:style-name="L"><text:list-item><text:p>one</text:p><text:list><text:list-item><text:p>in it</text:p></text:list-item></text:list></text:list-item></text:list>
			<text:p>between</text:p>
			<text:list text:style-name="L" text:continue-numbering="true"><text:list-item><text:p>two</text:p><text:p>and more</text:p></text:list-item></text:list>
			<text:list><text:list-item><text:list><text:list-item><text:p>deep</text:p></text:list-item></text:list></text:list-item></text:list>
			<table:table><table:table-header-rows><table:table-row><table:table-cell table:number-columns-spanned="2"><text:p>Both</text:p></table:table-cell><table:covered-table-cell/></table:table-row></table:table-header-rows>
			<table:table-row><table:table-cell><text:p>a</text:p></table:table-cell><table:table-cell table:number-columns-repeated="1"><text:p>b</text:p></table:table-cell></table:table-row></table:table>
			<text:p>Beside <draw:frame><draw:text-box><text:p>a box</text:p></draw:text-box></draw:frame><draw:frame><draw:image xlink:href="Pictures/1.png"/></draw:frame>it, <draw:frame><draw:object xlink:href="./Object 1"/></draw:frame></text:p>
			<text:section text:display="none"><text:p>not shown</text:p></text:section>
			<text:table-of-content><text:index-body><text:index-title><text:p>Contents</text:p></text:index-title><text:p>First 1</text:p></text:index-body></text:table-of-content>
			</office:text>`,
		map[string]string{
			"styles.xml": `<office:document-styles` + odfNames + `><office:styles><style:style style:name="Own" style:family="paragraph" style:default-outline-level="3"/>
				<text:outline-style><text:outline-level-style text:level="1" style:num-format="I" style:num-suffix="."/><text:outline-level-style text:level="2" style:num-format="a" style:num-prefix="§" text:display-levels="2"/></text:outline-style></office:styles>
				<office:automatic-styles><style:style style:name="B" style:family="text"/></office:automatic-styles></office:document-styles>`,
			"META-INF/manifest.xml": `<manifest:manifest` + odfNames + `><manifest:file-entry manifest:full-path="Object 1/" manifest:media-type="application/vnd.oasis.opendocument.formula"/></manifest:manifest>`,
			"Object 1/content.xml":  `<math xmlns="h"><mi>x</mi></math>`,
		}), "application/octet-stream")
	same(t, title, "A &amp; B")
	same(t, got, `<h1>I. First</h1>
<h2>§I.a Second</h2>
<h2>Alone</h2>
<h2>§I.b Third</h2>
<h3>Named</h3>
<p>Plain, <strong>loud</strong> <em>lean</em> <del>old</del>&lt;<br>next</p>
<p><a href="https://example.com/?a=1&amp;b=2">a <strong>link</strong></a> within script</p>
<p>Said<sup>1</sup> twice<sup>2</sup></p>
<ol><li>one<ul><li>in it</li>
</ul>
</li>
</ol>
<p>between</p>
<ol start="2"><li>two<p>and more</p>
</li>
</ol>
<ul><li>deep</li>
</ul>
<table><tr><th colspan="2"><p>Both</p>
</th></tr>
<tr><td><p>a</p>
</td><td><p>b</p>
</td></tr>
</table>
<p>Beside it, <math><mi>x</mi></math></p>
<p>a box</p>
<nav><p>Contents</p>
<p>First 1</p>
</nav>
<hr>
<ol><li><p>By her.</p></li>
<li><p>In print.</p></li>
</ol>
`)
}

func TestOpenDocumentSpreadsheet(t *testing.T) {
	_, got := readAll(t, odfOf(t, `<style:style style:name="H" style:family="table"><style:table-properties table:display="false"/></style:style>`,
		`<office:spreadsheet>
			<table:table table:name="Prices"><table:table-row table:number-rows-repeated="1000"><table:table-cell table:number-columns-repeated="1024"/></table:table-row>
			<table:table-row><table:table-cell/><table:table-cell><text:p>Name</text:p></table:table-cell><table:table-cell/><table:table-cell><text:p>Price</text:p></table:table-cell><table:table-cell table:number-columns-repeated="16000"/></table:table-row>
			<table:table-row table:number-rows-repeated="2"><table:table-cell/><table:table-cell table:number-columns-repeated="2"><text:p>a</text:p><text:p>b</text:p></table:table-cell><table:table-cell office:value="1.5"><text:p>1.50 €</text:p></table:table-cell></table:table-row>
			<table:table-row table:number-rows-repeated="1048570"><table:table-cell table:number-columns-repeated="16384"/></table:table-row></table:table>
			<table:table table:name="Off" table:style-name="H"><table:table-row><table:table-cell><text:p>secret</text:p></table:table-cell></table:table-row></table:table>
			<table:table table:name="Bare"/></office:spreadsheet>`, nil), "")
	same(t, got, `<h2>Prices</h2>
<table><tr><th>Name</th><th></th><th>Price</th></tr>
<tr><td>a<br>b</td><td>a<br>b</td><td>1.50 €</td></tr>
<tr><td>a<br>b</td><td>a<br>b</td><td>1.50 €</td></tr>
</table>
`)
}

func TestOpenDocumentPresentation(t *testing.T) {
	_, got := readAll(t, odfOf(t, `
		<style:style style:name="H" style:family="drawing-page"><style:drawing-page-properties presentation:visibility="hidden"/></style:style>
		<style:style style:name="B" style:family="text"><style:text-properties fo:font-weight="bold"/></style:style>`,
		`<office:presentation>
			<draw:page><draw:frame presentation:class="title"><draw:text-box><text:p>In two</text:p><text:p>lines</text:p></draw:text-box></draw:frame>
			<draw:frame presentation:class="outline"><draw:text-box><text:list><text:list-item><text:p>one <text:span text:style-name="B">point</text:span></text:p></text:list-item></text:list></draw:text-box></draw:frame>
			<draw:g><draw:custom-shape><text:p>drawn</text:p></draw:custom-shape></draw:g>
			<draw:frame presentation:class="page-number"><draw:text-box><text:p>7</text:p></draw:text-box></draw:frame>
			<presentation:notes><draw:frame><draw:text-box><text:p>to say</text:p></draw:text-box></draw:frame></presentation:notes></draw:page>
			<draw:page draw:style-name="H"><draw:frame><draw:text-box><text:p>later</text:p></draw:text-box></draw:frame></draw:page></office:presentation>`, nil), "")
	same(t, got, `<h2>In two lines</h2>
<ul><li>one point</li>
</ul>
<p>drawn</p>
`)
}

func TestOpenDocumentsThatCannotBeRead(t *testing.T) {
	locked := strings.Replace(`<manifest:manifest`+odfNames+`><manifest:file-entry manifest:full-path="NAME"><manifest:encryption-data/></manifest:file-entry></manifest:manifest>`, "NAME", "content.xml", 1)
	const says = "protected by a password"
	fails(t, odfOf(t, "", "", map[string]string{"META-INF/manifest.xml": locked, "content.xml": "\x01\x02"}), "", failure.Refused, says)
	fails(t, packedOf(t, map[string]string{"META-INF/manifest.xml": strings.Replace(locked, "content.xml", "encrypted-package", 1), "encrypted-package": "\x01"}), "", failure.Refused, says)
	fails(t, odfOf(t, "", "<office:drawing/>", nil), "", failure.UnsupportedType, "no text, spreadsheet or presentation")
	fails(t, odfOf(t, "", "", map[string]string{"content.xml": "<office:document-content><office:body>"}), "", failure.UnsupportedType, "the ODF document cannot be read: content.xml")
}
