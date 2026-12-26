// Package document turns documents and feeds into HTML pages (docs/design/documents.md),
// which are then read as any page is, and reads the lists that feeds and sitemaps are.
package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"strings"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

// A Kind is a kind of document.
type Kind string

// The kinds. A response that is none has the empty kind.
const (
	PDF        Kind = "PDF"
	Word       Kind = "Word"
	Excel      Kind = "Excel"
	PowerPoint Kind = "PowerPoint"
	CSV        Kind = "CSV"
	Feed       Kind = "feed"
	JSONFeed   Kind = "JSON feed"
	Locked     Kind = "Office" // one that a password protects
)

// Text reports whether a document is text as it was sent.
func (k Kind) Text() bool { return k == CSV || k == Feed || k == JSONFeed }

// maxUnpacked is how large the parts of a ZIP file may be together.
const maxUnpacked = 128 << 20

// maxCells is how many cells the largest page has room for, all of them empty.
const maxCells = content.MaxHTML / len("<td></td>")

// KindOf is the kind of document a response holds, by what it holds rather than by the
// type the server names.
func KindOf(body []byte, contentType string) Kind {
	head := bytes.TrimLeft(bytes.TrimPrefix(body[:min(len(body), 1024)], []byte("\ufeff")), " \t\r\n")
	named, _, _ := mime.ParseMediaType(contentType)
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return PDF
	case bytes.HasPrefix(body, []byte("PK\x03\x04")):
		return packed(body)
	case bytes.HasPrefix(body, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")) && bytes.Contains(body, encrypted):
		return Locked
	case named == "text/csv" || named == "text/tab-separated-values":
		return CSV
	case bytes.HasPrefix(head, []byte("<")) && isFeed(body):
		return Feed
	case bytes.HasPrefix(head, []byte("{")) && bytes.Contains(body[:min(len(body), 4096)], []byte("jsonfeed.org/version/")):
		var f struct{ Version string }
		if json.Unmarshal(body, &f) == nil && strings.Contains(f.Version, "jsonfeed.org/version/") {
			return JSONFeed
		}
	}
	return ""
}

// encrypted names the part of a file that holds an encrypted Office document, in UTF-16.
var encrypted = []byte("E\x00n\x00c\x00r\x00y\x00p\x00t\x00e\x00d\x00P\x00a\x00c\x00k\x00a\x00g\x00e\x00")

// packed is the kind of document a ZIP file is.
func packed(body []byte) Kind {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return ""
	}
	for _, f := range z.File {
		switch f.Name {
		case "word/document.xml":
			return Word
		case "xl/workbook.xml":
			return Excel
		case "ppt/presentation.xml":
			return PowerPoint
		}
	}
	return ""
}

// A Page is a document as an HTML page.
type Page struct {
	HTML  []byte
	Pages int // that were read of a PDF
	// Pictures are the pages of a PDF, counted from 1, that show something but hold no
	// text.
	Pictures []int
}

// A Reader turns documents into pages. It is safe for concurrent use.
type Reader struct {
	pdf engine
}

// Close lets go of what reading PDFs holds.
func (r *Reader) Close() { r.pdf.close() }

// Read turns a document into a page, a PDF up to as many pages as it may have unless
// that is 0. What cannot be turned is a failure.
func (r *Reader) Read(ctx context.Context, body []byte, kind Kind, pdfPages int) (*Page, error) {
	var p page
	var err error
	switch kind {
	case PDF:
		err = r.pdf.read(ctx, body, pdfPages, &p)
	case Word:
		err = word(body, &p)
	case Excel:
		err = excel(body, &p)
	case PowerPoint:
		err = powerPoint(body, &p)
	case CSV:
		err = separated(body, &p)
	case Feed, JSONFeed:
		var f *feed
		if f, err = feedOf(body, kind); err == nil {
			p.feed(f)
		}
	case Locked:
		err = protected(kind)
	}
	if failure.Of(err) != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, failure.New(failure.Timeout, "reading the %s document took longer than allowed", kind)
	}
	if err != nil {
		return nil, unreadable(kind, err)
	}
	return &Page{HTML: p.close(), Pages: p.pages, Pictures: p.pictures}, nil
}

func unreadable(kind Kind, err error) error {
	return failure.New(failure.UnsupportedType, "the %s document cannot be read: %w", kind, err)
}

func protected(kind Kind) error {
	return failure.New(failure.Refused, "the %s document is protected by a password", kind)
}

// A page is an HTML page being written.
type page struct {
	body  bytes.Buffer
	title string // what the document calls itself
	// As Page has them.
	pages    int
	pictures []int
}

func (p *page) tag(parts ...string) {
	for _, s := range parts {
		p.body.WriteString(s)
	}
}

func (p *page) text(s string) { p.body.WriteString(html.EscapeString(s)) }

// element writes text in an element, unless it is empty.
func (p *page) element(name, text string) {
	if text = strings.TrimSpace(text); text != "" {
		p.tag("<", name, ">")
		p.text(text)
		p.tag("</", name, ">\n")
	}
}

// full reports whether the page is larger than any is taken apart. What writes it stops
// there, for its reader refuses it.
func (p *page) full() bool { return p.body.Len() > content.MaxHTML }

// table writes rows, the first of which names the columns.
func (p *page) table(rows [][]string) {
	p.tag("<table>")
	for i, row := range rows {
		if p.full() {
			break
		}
		cell := "td"
		if i == 0 {
			cell = "th"
		}
		p.tag("<tr>")
		for _, text := range row {
			p.tag("<", cell, ">")
			for j, line := range strings.Split(strings.TrimSpace(text), "\n") {
				if j > 0 {
					p.tag("<br>")
				}
				p.text(line)
			}
			p.tag("</", cell, ">")
		}
		p.tag("</tr>\n")
	}
	p.tag("</table>\n")
}

func (p *page) close() []byte {
	var out bytes.Buffer
	out.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>")
	out.WriteString(html.EscapeString(strings.TrimSpace(p.title)))
	out.WriteString("</title></head><body>\n")
	out.Write(p.body.Bytes())
	out.WriteString("</body></html>\n")
	return out.Bytes()
}

// separated reads a file of values separated by commas, semicolons or tabs.
func separated(body []byte, p *page) error {
	body = bytes.TrimPrefix(body, []byte("\ufeff"))
	first, _, _ := bytes.Cut(body, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	for _, comma := range ",;\t" {
		if bytes.Count(first, []byte(string(comma))) > bytes.Count(first, []byte(string(r.Comma))) {
			r.Comma = comma
		}
	}
	var rows [][]string
	cells, width := 0, 0
	for cells <= maxCells {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		cells += len(row)
		width = max(width, len(row))
		rows = append(rows, row)
	}
	if len(rows) > 0 && width > 0 {
		p.table(rows)
	}
	return nil
}
