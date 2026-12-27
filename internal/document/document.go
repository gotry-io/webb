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
	"net/url"
	"strconv"
	"strings"

	"github.com/gotry-io/webb/internal/chars"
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
	ODF        Kind = "ODF" // an OpenDocument text, spreadsheet or presentation
	RTF        Kind = "RTF"
	EPUB       Kind = "EPUB"
	CSV        Kind = "CSV"
	Feed       Kind = "feed"
	JSONFeed   Kind = "JSON feed"
	Locked     Kind = "Office" // one that a password protects
	Crowded    Kind = "ZIP"    // a file of too many parts to see what it is
)

// Text reports whether a document is text as it was sent.
func (k Kind) Text() bool { return k == CSV || k == Feed || k == JSONFeed }

const (
	// maxUnpacked is how large the parts of a ZIP file may be together.
	maxUnpacked = 128 << 20
	// maxParts is how many there may be. What a ZIP file says of each is read before any
	// of them, and takes about a KB.
	maxParts = 50_000
)

const (
	// maxCells is how many cells the largest page has room for, all of them empty.
	maxCells = content.MaxHTML / len("<td></td>")
	// maxFields is how many separators a file of values may have, those among them that
	// stand in a text.
	maxFields = 5_000_000
)

// KindOf is the kind of document a response holds, by what it holds rather than by the
// type the server names.
func KindOf(body []byte, contentType string) Kind {
	head := bytes.TrimLeft(bytes.TrimPrefix(body[:min(len(body), 1024)], []byte("\ufeff")), " \t\r\n")
	named, _, _ := mime.ParseMediaType(contentType)
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return PDF
	case bytes.HasPrefix(head, []byte(`{\rtf`)):
		return RTF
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
	if bytes.Count(body, []byte("PK\x01\x02")) > maxParts {
		return Crowded
	}
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return ""
	}
	manifest, main := false, false
	for _, f := range z.File {
		switch f.Name {
		case "word/document.xml":
			return Word
		case "xl/workbook.xml":
			return Excel
		case "ppt/presentation.xml":
			return PowerPoint
		case epubContainer:
			return EPUB
		case odfManifest:
			manifest = true
		case odfMain, odfPackage:
			main = true
		}
	}
	if manifest && main {
		return ODF
	}
	return ""
}

// A Page is a document as an HTML page.
type Page struct {
	HTML  []byte
	Pages int // that a PDF has
	// Pictures are the pages that were read of a PDF, counted from 1, that show something
	// but hold no text.
	Pictures []int
}

// Options say what is read of a PDF.
type Options struct {
	Pages Pages
	Marks bool // it is said where each page begins
}

// A Reader turns documents into pages. It is safe for concurrent use.
type Reader struct {
	pdf engine
}

// Close lets go of what reading PDFs holds.
func (r *Reader) Close() { r.pdf.close() }

// Read turns a document into a page. What cannot be turned is a failure.
func (r *Reader) Read(ctx context.Context, body []byte, kind Kind, o Options) (*Page, error) {
	p := &page{Budget: content.NewBudget(ctx, content.MaxHTML), notes: &[]string{}}
	var err error
	if kind.Text() && len(body) > content.LargeBytes {
		if err := content.Turn(ctx); err != nil {
			return nil, err
		}
	}
	switch kind {
	case PDF:
		err = r.pdf.read(ctx, body, o, p)
	case Word:
		err = word(ctx, body, p)
	case Excel:
		err = excel(ctx, body, p)
	case PowerPoint:
		err = powerPoint(ctx, body, p)
	case ODF:
		err = openDocument(ctx, body, p)
	case RTF:
		err = rtf(body, p)
	case EPUB:
		err = epub(ctx, body, p)
	case CSV:
		err = separated(body, p)
	case Feed, JSONFeed:
		var f *feed
		if f, err = feedOf(ctx, body, kind); err == nil {
			p.feed(f)
		}
	case Locked:
		err = protected(kind)
	case Crowded:
		err = tooLarge("has more than %d parts", maxParts)
	}
	if err == nil {
		out := p.close()
		if err = p.Err(); err == nil {
			return &Page{HTML: out, Pages: p.pages, Pictures: p.pictures}, nil
		}
	}
	return nil, failed(ctx, kind, err)
}

// failed is why a document could not be read.
func failed(ctx context.Context, kind Kind, err error) error {
	if f := failure.Of(err); f != nil {
		return f
	}
	if ctx.Err() != nil {
		return failure.New(failure.Timeout, "reading the %s document took longer than allowed", kind)
	}
	return failure.New(failure.UnsupportedType, "the %s document cannot be read: %w", kind, err)
}

func protected(kind Kind) error {
	return failure.New(failure.Refused, "the %s document is protected by a password", kind)
}

// A page is an HTML page being written, as long as there is a budget for it: no larger
// one is taken apart.
type page struct {
	*content.Budget
	body     bytes.Buffer
	title    string // what the document calls itself
	language string
	about    [][2]string // what else it says about itself, by the names pages have for that
	notes    *[]string   // what its notes say, which stand at its end
	// As Page has them.
	pages    int
	pictures []int
}

// another is a page for a part of this one, which is then moved into it.
func (p *page) another() *page { return &page{Budget: p.Budget, notes: p.notes} }

// say notes what a document says about itself.
func (p *page) say(name, text string) {
	if text = oneLine(text); text != "" {
		p.about = append(p.about, [2]string{name, text})
	}
}

// note writes the number of a note, and has what it says stand at the end of the page.
// Footnotes and endnotes are counted as one, since that is where both are.
func (p *page) note(says func(*page)) {
	if p.notes == nil {
		return // one is not in another
	}
	note := &page{Budget: p.Budget}
	says(note)
	*p.notes = append(*p.notes, strings.TrimSpace(note.body.String()))
	p.tag("<sup>", strconv.Itoa(len(*p.notes)), "</sup>")
}

// outside reports whether an address leads to a place outside of the document it is in.
func outside(address string) bool {
	u, err := url.Parse(strings.TrimSpace(address))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "mailto")
}

func (p *page) tag(parts ...string) {
	for _, s := range parts {
		if p.Take(len(s)) {
			p.body.WriteString(s)
		}
	}
}

// move writes what was written before, on a page with the same budget.
func (p *page) move(s string) { p.body.WriteString(s) }

func (p *page) text(s string) {
	if !p.Take(len(s)) {
		return
	}
	written := html.EscapeString(chars.Clean(s))
	if p.Take(len(written) - len(s)) {
		p.body.WriteString(written)
	}
}

// lines writes a text with its line breaks.
func (p *page) lines(text string) {
	first := true
	for line := range strings.SplitSeq(text, "\n") {
		if !first {
			p.tag("<br>")
		}
		if first = false; p.Err() != nil {
			return
		}
		p.text(line)
	}
}

// link opens a link to an address.
func (p *page) link(to string) {
	if !p.Goes() {
		return // it may be long, and one of many
	}
	p.tag(`<a href="`)
	p.text(chars.CleanAddress(to))
	p.tag(`">`)
}

// element writes text in an element, unless it is empty.
func (p *page) element(name, text string) {
	if text = strings.TrimSpace(text); text != "" {
		p.tag("<", name, ">")
		p.text(text)
		p.tag("</", name, ">\n")
	}
}

// table writes rows, the first of which names the columns.
func (p *page) table(rows [][]string) {
	p.tag("<table>")
	for i, row := range rows {
		if !p.Goes() {
			break
		}
		cell := "td"
		if i == 0 {
			cell = "th"
		}
		p.tag("<tr>")
		for _, text := range row {
			p.tag("<", cell, ">")
			p.lines(strings.TrimSpace(text))
			p.tag("</", cell, ">")
		}
		p.tag("</tr>\n")
	}
	p.tag("</table>\n")
}

func (p *page) close() []byte {
	out := p.another()
	out.tag(`<!doctype html><html`)
	if p.language != "" {
		out.tag(` lang="`)
		out.text(p.language)
		out.tag(`"`)
	}
	out.tag(`><head><meta charset="utf-8"><title>`)
	out.text(strings.TrimSpace(p.title))
	out.tag("</title>")
	for _, a := range p.about {
		out.tag(`<meta name="`, a[0], `" content="`)
		out.text(a[1])
		out.tag(`">`)
	}
	out.tag("</head><body>\n")
	out.body.Write(p.body.Bytes())
	if len(*p.notes) > 0 {
		out.tag("<hr>\n<ol>")
		for _, note := range *p.notes {
			out.tag("<li>")
			out.move(note)
			out.tag("</li>\n")
		}
		out.tag("</ol>\n")
	}
	out.tag("</body></html>\n")
	return out.body.Bytes()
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
	// A record is read in one piece, however many fields it has.
	if fields := bytes.Count(body, []byte(string(r.Comma))); fields > maxFields {
		return tooLarge("has more than %d fields", maxFields)
	}
	var rows [][]string
	cells, width := 0, 0
	for cells <= maxCells && p.Goes() {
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
