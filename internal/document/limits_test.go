//go:build !race

package document

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/gotry-io/webb/internal/failure"
)

// A document of some KB can ask for gigabytes and for hours. It is refused soon, by what
// it asks for.
func TestDocumentsThatAskForMuch(t *testing.T) {
	r := strings.Repeat
	word := func(text string) map[string]string {
		return map[string]string{"word/document.xml": "<w:document><w:body>" + text + "</w:body></w:document>"}
	}
	linked := word("<w:p>" + r(`<w:hyperlink r:id="a"><w:r><w:t>x</w:t></w:r></w:hyperlink>`, 5000) + "</w:p>")
	linked["word/_rels/document.xml.rels"] = `<Relationships><Relationship Id="a" TargetMode="External" Target="` + r("a", 20_000) + `"/></Relationships>`
	slides := map[string]string{
		"ppt/presentation.xml":            `<p><sldIdLst xmlns:r="r">` + r(`<sldId r:id="a"/>`, 5000) + `</sldIdLst></p>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="a" Target="s"/></Relationships>`,
		"ppt/s":                           `<sld><cSld><spTree><sp><txBody><p><r><t>` + r("a", 10_000) + `</t></r></p></txBody></sp></spTree></cSld></sld>`,
	}
	noted := word("<w:p>" + r(`<w:r><w:footnoteReference w:id="1"/></w:r>`, 5000) + "</w:p>")
	noted["word/footnotes.xml"] = `<w:footnotes><w:footnote w:id="1"><w:p><w:r><w:t>` + r("a", 10_000) + `</w:t></w:r></w:p></w:footnote></w:footnotes>`
	three := word(r("<w:p/>", maxNodes/2))
	three["word/footnotes.xml"] = "<a>" + r("<b/>", maxNodes/2) + "</a>"
	text := func(body string) []byte { return odfOf(t, "", "<office:text>"+body+"</office:text>", nil) }
	formula := map[string]string{
		"META-INF/manifest.xml": `<manifest:manifest` + odfNames + `><manifest:file-entry manifest:full-path="O" manifest:media-type="application/vnd.oasis.opendocument.formula"/></manifest:manifest>`,
		"O/content.xml":         "<math>" + r("<style/>", 130_000) + "</math>",
	}
	pages := func(page string) []byte {
		var items, spine strings.Builder
		for i := range 1000 {
			fmt.Fprintf(&items, `<item id="%d" href="a"/>`, i)
			fmt.Fprintf(&spine, `<itemref idref="%d"/>`, i)
		}
		return packedOf(t, map[string]string{epubContainer: `<c><rootfiles><rootfile full-path="b"/></rootfiles></c>`, "a": "<html><body>" + page + "</body></html>",
			"b": "<package><manifest>" + items.String() + "</manifest><spine>" + spine.String() + "</spine></package>"})
	}
	many := map[string]string{}
	for i := range maxParts + 1 {
		many[fmt.Sprint(i)] = ""
	}
	var small strings.Builder
	for i := range 200 {
		small.WriteString(say("R", 0.2, 10, float64(20+2*i), r("ab ", 1000)))
	}
	const row, jsonFeed = `<row><c t="s"><v>0</v></c></row>`, `{"version":"https://jsonfeed.org/version/1","items":`
	for _, c := range []struct {
		name string
		body []byte
		says string
	}{
		{"an element of many attributes", packedOf(t, word("<w:p "+r("a ", maxNodes+1)+"/>")), "2000000 elements"},
		{"parts that are large together", packedOf(t, three), "2000000 elements"},
		{"a part that unpacks to much", packedOf(t, word(r(" ", maxUnpacked+1))), "unpacks to more than 128 MB"},
		{"a file of many parts", packedOf(t, many), "more than 50000 parts"},
		{"a note that is referred to again and again", packedOf(t, noted), "10 MB"},
		{"signs that are written as names", packedOf(t, word("<w:p><w:r><w:t>"+r("'", 3_000_000))), "10 MB"},
		{"an address that each link repeats", packedOf(t, linked), "10 MB"},
		{"a slide that is shown again and again", packedOf(t, slides), "10 MB"},
		{"a formula that is shown again and again", odfOf(t, "", "<office:text>"+r(`<text:p><draw:frame><draw:object xlink:href="O"/></draw:frame></text:p>`, 200)+"</office:text>", formula), "128 MB"},
		{"a row that repeats", text(`<table:table><table:table-row table:number-rows-repeated="1000000000"><table:table-cell/></table:table-row></table:table>`), "10 MB"},
		{"a cell that repeats", text(`<table:table><table:table-row><table:table-cell table:number-columns-repeated="1000000000"/></table:table-row></table:table>`), "10 MB"},
		{"a sheet that repeats a value", odfOf(t, "", `<office:spreadsheet><table:table><table:table-row table:number-rows-repeated="1048576"><table:table-cell table:number-columns-repeated="16384" office:value="1"/></table:table-row></table:table></office:spreadsheet>`, nil), "a sheet of more than"},
		{"values far apart", odfOf(t, "", `<office:spreadsheet><table:table>`+r(`<table:table-row><table:table-cell office:value="1"/><table:table-cell table:number-columns-repeated="16382"/><table:table-cell office:value="1"/></table:table-row>`, 100)+`</table:table></office:spreadsheet>`, nil), "a sheet of more than"},
		{"texts in one another", text(r("<text:section>", maxDepth+1)), "nested too deep"},
		{"a chapter under many names", pages(r("a", 20_000)), "10 MB"},
		{"a chapter of nothing under many names", pages(r("<svg/>", 100_000)), "128 MB"},
		{"groups in one another", []byte(`{\rtf1` + r("{", maxDepth+1)), "nested too deep"},
		{"a table of empty cells", []byte(`{\rtf1` + r(`\cell`, 2_000_000) + "}"), "10 MB"},
		{"an address that each paragraph repeats", []byte(`{\rtf1{\field{\*\fldinst HYPERLINK https://example.com/` + r("a", 20_000) + `}{\fldrslt ` + r(`x\par `, 5000) + "}}}"), "10 MB"},
		{"a text that many cells share", book(t, r(row, 300), sharing("<t>"+r("a", 200_000)+"</t>")), "a sheet of more than 10 MB"},
		{"a text in pieces that many cells share", book(t, r(row, 300), sharing(r("<r><t>"+r("a", 100)+"</t></r>", 2000))), "a sheet of more than 10 MB"},
		{"a cell that is too long", book(t, row, sharing("<t>"+r("_x0041_", 40_000)+"</t>")), "a cell of more than 256 KB"},
		{"a row of too many cells", book(t, "<row>"+r("<c/>", maxAcross+1)+"</row>", nil), "more than 16384 cells"},
		{"rows of one number", book(t, r(`<row r="1"><c><v>1</v></c></row>`, maxAcross+1), nil), "more than 16384 cells"},
		{"a number format that repeats a text", book(t, `<row><c t="s" s="1"><v>0</v></c></row>`, map[string]string{"xl/styles.xml": styled(r("@", maxInserts+1))}), "a number format that is too long"},
		{"a number format that is too long", book(t, `<row><c s="1"><v>1</v></c></row>`, map[string]string{"xl/styles.xml": styled(r("a", maxFormat+1))}), "a number format that is too long"},
		{"too many sheets", book(t, "", map[string]string{"xl/workbook.xml": sheets(r(`<sheet name="S" sheetId="1" r:id="rId1"/>`, maxSheets+1))}), "more than 10000 sheets"},
		{"too many parts of one name", book(t, "", map[string]string{"xl/_rels/workbook.xml.rels": "<Relationships>" + r(`<Relationship Id="rId1"/>`, maxAlike+1) + "</Relationships>"}), "relationships of one name"},
		{"an attribute that is too long", book(t, `<row><c r="`+r("A", maxCell+1)+`"/></row>`, nil), "an attribute of more than 256 KB"},
		{"a feed of too many entries", []byte("<rss><channel>" + r("<item/>", maxPlaces+1) + "</channel></rss>"), "more than 100000 entries"},
		{"a JSON feed of too many entries", []byte(jsonFeed + "[" + r("{},", maxPlaces) + "{}]}"), "more than 100000"},
		{"a JSON feed of too many authors", []byte(jsonFeed + `[{"authors":[` + r("{},", maxPlaces) + "{}]}]}"), "more than 100000"},
		{"a PDF that says it has a million pages", bytes.Replace(pdfOf("", "", say("R", 11, 72, 700, "a")), []byte("/Count 1/"), []byte("/Count 1000000/"), 1), "has 1000000 pages"},
		{"a page of too many letters", pdfOf("", "", small.String()), "500000 letters"},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			fails(t, c.body, "", failure.TooLarge, c.says)
			if took := time.Since(start); took > 30*time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
	fails(t, []byte(r(",", maxFields+1)), "text/csv", failure.TooLarge, "more than 5000000 fields")
	fails(t, []byte(`"a`+r("\n", 3_000_000)+`b"`), "text/csv", failure.TooLarge, "10 MB")
	fails(t, book(t, `<row r="-1"><c><v>1</v></c></row>`, nil), "", failure.UnsupportedType, "a number below 1")
	for _, sitemap := range []string{"<urlset>" + r("<a>", maxDepth+1), "<urlset><url " + r("a ", maxNodes+1)} {
		if _, err := SitemapOf([]byte(sitemap)); !failure.Is(err, failure.TooLarge) {
			t.Errorf("a sitemap of %.20s...: %v", sitemap, err)
		}
	}
}

// What takes long without asking for much ends with its time.
func TestDocumentsEndWithTheirTime(t *testing.T) {
	r := strings.Repeat
	for name, body := range map[string][]byte{
		"Word":       packedOf(t, map[string]string{"word/document.xml": "<a>" + r("<b/>", 1_000_000)}),
		"PowerPoint": packedOf(t, map[string]string{"ppt/presentation.xml": "<a>" + r("<b/>", 1_000_000)}),
		"Excel":      book(t, r("<row><c><v>1</v></c></row>", 200_000), nil),
		"feed":       []byte("<rss><channel>" + r("<a/>", 1_000_000)),
		"ODF":        odfOf(t, "", "<office:text>"+r("<text:p/>", 1_000_000), nil),
		"RTF":        []byte(`{\rtf1` + r(`{\b }`, 5_000_000)),
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := reader.Read(ctx, body, KindOf(body, ""), Options{})
			if took := time.Since(start); !failure.Is(err, failure.Timeout) || took > 10*time.Second {
				t.Errorf("got %v after %v, want a timeout", err, took)
			}
		})
	}
}

// A long text that cells share is written in each of them as their format says.
func TestLongTextsThatCellsShare(t *testing.T) {
	long, rich := strings.Repeat("words ", 20), "<r><t>"+strings.Repeat("a", 40)+"</t></r><r><t>b</t></r>"
	cell := func(style, text string) string { return `<c t="s" s="` + style + `"><v>` + text + `</v></c>` }
	more := sharing("<t>"+long+"</t>", rich, "<t>short</t>")
	more["xl/styles.xml"] = styled(`&quot;x: &quot;@`)
	_, got := readAll(t, book(t, "<row>"+cell("0", "0")+cell("1", "0")+cell("0", "1")+cell("1", "1")+cell("1", "2")+"</row><row>"+cell("0", "0")+"</row>", more), "")
	words, letters := strings.TrimSpace(long), strings.Repeat("a", 40)+"b"
	same(t, got, "<h2>S</h2>\n<table><tr><th>"+words+"</th><th>x: "+words+"</th><th>"+letters+"</th><th>x: "+letters+"</th><th>x: short</th></tr>\n"+
		"<tr><td>"+words+"</td><td></td><td></td><td></td><td></td></tr>\n</table>\n")
}

// Characters that tell a terminal something, or turn letters around, reach no page.
func TestCharacters(t *testing.T) {
	title, got := readAll(t, []byte("<rss><channel><title>a\u009b\u202eb</title><link>https://example.com/\u009b</link><item><title>c\u0085d\te</title></item></channel></rss>"), "")
	same(t, title, "ab")
	same(t, got, "<h1><a href=\"https://example.com/%C2%9B\">ab</a></h1>\n<section><h2>c d e</h2>\n<div></div></section>\n")
	_, got = readAll(t, []byte("a\x1b[2J,b\x07\n1,\"2\r\n\u202e3\"\n"), "text/csv")
	same(t, got, "<table><tr><th>a[2J</th><th>b</th></tr>\n<tr><td>1</td><td>2<br>3</td></tr>\n</table>\n")
	_, got = readAll(t, workbook(t, excelize.Options{}, func(f *excelize.File) error { return f.SetCellValue("Sheet1", "A1", "a\u009bb") }), "")
	same(t, got, "<h2>Sheet1</h2>\n<table><tr><th>ab</th></tr>\n</table>\n")
}

// What a page holds may be made to be hard to lay out.
func TestPagesOfManyPieces(t *testing.T) {
	scattered, crossed := strings.Builder{}, strings.Builder{}
	for i := range 10_000 {
		scattered.WriteString(say("R", 1, float64(i*7919%6000)/10, float64(i*104729%7900)/10, "a b"))
		crossed.WriteString(say("R", 1, float64(i%200)*3, 780-float64(i/200)*3, "x"))
	}
	for name, content := range map[string]string{"scattered": scattered.String(), "in rows": crossed.String(), "in one line": say("R", 1, 0, 700, strings.Repeat("ab ", 10_000))} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			if _, err := reader.Read(ctx, pdfOf("", "", content), PDF, Options{}); err != nil {
				t.Error(err)
			}
		})
	}
}

// hungryPDF is a PDF of a few kilobytes, whose text PDFium puts together from 8 MB of
// spaces as often as it is said.
func hungryPDF(times int) []byte {
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	z.Write(bytes.Repeat([]byte(" "), 8<<20))
	z.Write([]byte(say("R", 11, 72, 700, "much")))
	z.Close()
	body := pdfOf("", "", "packed")
	body = bytes.Replace(body, []byte("/Contents 5 0 R"), []byte("/Contents["+strings.Repeat("5 0 R ", times)+"]"), 1)
	return bytes.Replace(body, []byte("<</Length 6>>stream\npacked"), fmt.Appendf(nil, "<</Filter/FlateDecode/Length %d>>stream\n%s", packed.Len(), &packed), 1)
}

func TestTheMemoryOfAPDF(t *testing.T) {
	readAll(t, pdfOf("", "", say("R", 11, 72, 700, "loads PDFium")), "")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, got := readAll(t, hungryPDF(10), "") // which takes 170 MB
	runtime.ReadMemStats(&after)
	same(t, got, "<p>much</p>\n")
	// Memory that is copied to grow leaves a multiple of it behind.
	if left := after.TotalAlloc - before.TotalAlloc; left > 64<<20 {
		t.Errorf("reading it left %d MB to the garbage collector", left>>20)
	}
	// PDFium goes on without a text it has no room for, and ends without one for a part of it.
	for _, times := range []int{16, 40} {
		fails(t, hungryPDF(times), "", failure.TooLarge, "the PDF document needs more than 256 MB of memory")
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
