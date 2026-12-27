package document

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"

	"golang.org/x/net/html"

	"github.com/gotry-io/webb/internal/failure"
)

// FuzzXML checks that no part of an Office document or feed breaks its reader, and that
// what is made of it is a page.
func FuzzXML(f *testing.F) {
	for _, seed := range []string{
		`<w:document xmlns:w="w"><w:body><w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t>a</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`,
		`<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>a</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`,
		`<rss><channel><title>a</title><item><description>&lt;p</description></item></channel></rss>`,
		`<feed xmlns="http://www.w3.org/2005/Atom"><entry><content type="xhtml"><div>a<br/></div></content></entry></feed>`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, part string) {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, name := range []string{"word/document.xml", "word/styles.xml", "word/numbering.xml", "word/footnotes.xml", "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels", "docProps/core.xml"} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(part)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		for kind, body := range map[Kind][]byte{Word: b.Bytes(), PowerPoint: b.Bytes(), Feed: []byte(part)} {
			p, err := reader.Read(t.Context(), body, kind, 0)
			if err != nil {
				continue
			}
			if _, err := html.Parse(bytes.NewReader(p.HTML)); err != nil {
				t.Errorf("%s: %v", kind, err)
			}
		}
	})
}

// FuzzWorkbook checks that no workbook and no file of values breaks its reader, and that
// what is made of it is a page.
func FuzzWorkbook(f *testing.F) {
	f.Add(`<row r="2"><c r="B2" t="s" s="1"><v>0</v></c><c><v>1.5</v></c></row><row><c t="inlineStr"><is><t>a</t></is></c><c t="b"><v>1</v></c></row>`,
		`<t>a text of more than thirty-two bytes</t>`, `&quot;x&quot;@`)
	f.Add(`<row r="-1"/><row r="1"/><row r="1"><c r="XFD1" s="1"><v>43000</v></c></row>`, `<r><t>_x0000_0_x0000_</t></r>`, `yyyy-mm-dd;@`)
	f.Add("a,\"b\nc\"\n;", "", "0.00%")
	f.Fuzz(func(t *testing.T, rows, text, format string) {
		more := sharing(text)
		more["xl/styles.xml"] = styled(format)
		for kind, body := range map[Kind][]byte{Excel: book(t, rows, more), CSV: []byte(rows)} {
			p, err := reader.Read(t.Context(), body, kind, 0)
			if err != nil {
				continue
			}
			if _, err := html.Parse(bytes.NewReader(p.HTML)); err != nil {
				t.Errorf("%s: %v", kind, err)
			}
		}
	})
}

// FuzzLists checks that no feed and no sitemap breaks the reading of its entries.
func FuzzLists(f *testing.F) {
	for _, seed := range []string{
		`<rss><channel><item><guid>a</guid><link>b</link><description>&lt;p&gt;c</description></item></channel></rss>`,
		`{"version":"https://jsonfeed.org/version/1","items":[{"id":1,"authors":[{"name":"a"}],"content_html":"<p>b"}]}`,
		`<urlset><url><loc>https://example.com/</loc><lastmod>2026-03-04</lastmod></url></urlset>`,
		"https://example.com/a\nhttps://example.com/b",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		for _, kind := range []Kind{Feed, JSONFeed} {
			if _, err := EntriesOf(t.Context(), body, kind); err != nil && failure.Of(err) == nil {
				t.Errorf("%s: %v", kind, err)
			}
		}
		places, err := SitemapOf(body)
		if err != nil && failure.Of(err) == nil && !errors.Is(err, ErrNoSitemap) {
			t.Error(err)
		}
		for _, p := range places {
			if p.URL == "" {
				t.Errorf("a place without an address: %+v", places)
			}
		}
	})
}
