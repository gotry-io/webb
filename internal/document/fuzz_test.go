package document

import (
	"archive/zip"
	"bytes"
	"testing"

	"golang.org/x/net/html"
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
		for _, name := range []string{"word/document.xml", "word/styles.xml", "word/numbering.xml", "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels", "docProps/core.xml"} {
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
