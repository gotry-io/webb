package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

// What a workbook may hold of what the library reads or looks through in one piece. The
// first three are more than Excel itself allows: a cell has at most 32,767 characters.
const (
	maxAcross  = 16_384 // cells of a row
	maxCell    = 256 << 10
	maxFormat  = 255 // characters of a number format
	maxInserts = 32  // places in one that a cell's text may be put in
	maxFormats = 10_000
	maxSheets  = 10_000
	maxAlike   = 10 // relationships of one name
)

func excel(ctx context.Context, body []byte, p *page) error {
	if err := weigh(ctx, body); err != nil {
		return err
	}
	f, err := excelize.OpenReader(bytes.NewReader(body), excelize.Options{
		UnzipSizeLimit: maxUnpacked, UnzipXMLSizeLimit: maxUnpacked,
		// Excel shows a date without a format of its own as the reader's country does, and
		// 06-01-14 is another day in each.
		ShortDatePattern: "yyyy-mm-dd",
	})
	if err != nil {
		return err
	}
	defer f.Close()
	if err := formats(f); err != nil {
		return err
	}
	if properties, err := f.GetDocProps(); err == nil {
		p.title = properties.Title
	}
	var texts []string
	for _, name := range f.GetSheetList() {
		if !p.Goes() {
			break
		}
		if visible, err := f.GetSheetVisible(name); err == nil && !visible {
			continue
		}
		if f.SharedStrings == nil {
			if texts, err = shared(f, name, p); err != nil {
				return err
			}
		}
		rows, err := sheet(f, name, texts, p)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			p.element("h2", name)
			p.table(rows)
		}
	}
	return nil
}

// weigh goes through a workbook before the library does. The library takes most parts
// apart whole, and a sheet row by row, without an eye on the time or on how much it
// builds. So what it does in one piece is seen to be small first.
func weigh(ctx context.Context, body []byte) error {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return err
	}
	left := uint64(maxUnpacked)
	for _, f := range z.File {
		if f.UncompressedSize64 > left {
			return tooLarge("unpacks to more than %d MB", maxUnpacked>>20)
		}
		left -= f.UncompressedSize64
		r, err := f.Open()
		if err != nil {
			return err
		}
		err = weighPart(ctx, r)
		r.Close()
		if err != nil {
			return err
		}
	}
	if maxUnpacked-left > content.LargeBytes {
		return content.Turn(ctx)
	}
	return nil
}

// whole are the parts that the library takes apart whole, by their first element, which
// it insists on.
var whole = map[string]bool{"styleSheet": true, "sst": true, "workbook": true, "Relationships": true, "Types": true,
	"calcChain": true, "theme": true, "coreProperties": true}

func weighPart(ctx context.Context, r io.Reader) error {
	d := decoder(r)
	root, depth := "", 0
	// What was seen of a part, or of a sheet since its last row began, and of a cell.
	nodes, cells, said, cell := 0, 0, 0, 0
	rows, last, sheets, alike := 0, 0, 0, map[string]int{}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		token, err := d.Token()
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil && (rows > 0 || failure.Of(err) != nil):
			// The library takes the rows before the mistake for all there are.
			return err
		case err != nil:
			return nil // a picture, or a part that the library refuses for the same
		}
		switch t := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				root = t.Name.Local
			}
			if depth++; depth > maxDepth {
				return tooDeep()
			}
			nodes += 1 + len(t.Attr)
			for _, a := range t.Attr {
				if len(a.Value) > maxCell {
					return tooLarge("has an attribute of more than %d KB", maxCell>>10)
				}
			}
			switch {
			case t.Name.Local == "row" && !whole[root]:
				at := last + 1
				for _, a := range t.Attr {
					if n, err := strconv.Atoi(a.Value); a.Name.Local == "r" && err == nil && n != 0 {
						at = n
					}
				}
				if at < 0 {
					return errors.New("a row of it has a number below 1")
				}
				// The library reads rows that do not ascend as one.
				if rows++; at > last {
					last, nodes, cells, said, cell = at, 1+len(t.Attr), 0, 0, 0
				}
			case t.Name.Local == "c" && rows > 0:
				if cells++; cells > maxAcross {
					return tooLarge("has a row of more than %d cells", maxAcross)
				}
				cell = 0
			case t.Name.Local == "si":
				cell = 0
			case t.Name.Local == "sheet" && root == "workbook":
				if sheets++; sheets > maxSheets {
					return tooLarge("has more than %d sheets", maxSheets)
				}
			case t.Name.Local == "Relationship":
				for _, a := range t.Attr {
					if a.Name.Local == "Id" {
						if alike[a.Value]++; alike[a.Value] > maxAlike {
							return tooLarge("has more than %d relationships of one name", maxAlike)
						}
					}
				}
			}
		case xml.EndElement:
			if depth--; rows > 0 && t.Name.Local == "sheetData" {
				return nil // where the library stops too
			}
		case xml.CharData:
			nodes, said, cell = nodes+1, said+len(t), cell+len(t)
			switch {
			case cell > maxCell && (cells > 0 || root == "sst"):
				return tooLarge("has a cell of more than %d KB", maxCell>>10)
			case said > content.MaxHTML && cells > 0:
				return tooLarge("has a row of more than %d MB", content.MaxHTML>>20)
			}
		}
		if nodes > maxNodes && (whole[root] || rows > 0) {
			return tooManyNodes()
		}
	}
}

var insert = regexp.MustCompile(`@|0+`)

// formats refuses number formats that make much of little: the library writes a cell's
// text wherever a format has a place for it, and looks through all formats for each cell.
func formats(f *excelize.File) error {
	if f.Styles == nil || f.Styles.NumFmts == nil {
		return nil
	}
	if len(f.Styles.NumFmts.NumFmt) > maxFormats {
		return tooLarge("has more than %d number formats", maxFormats)
	}
	for _, n := range f.Styles.NumFmts.NumFmt {
		for _, code := range []string{n.FormatCode, n.FormatCode16} {
			if len([]rune(code)) > maxFormat || len(insert.FindAllString(code, maxInserts+1)) > maxInserts {
				return tooLarge("has a number format that is too long")
			}
		}
	}
	return nil
}

// marked is what stands in the library for a text that cells share, by its number.
var marked = regexp.MustCompile("\x00([0-9]+)\x00")

// shared takes the longer texts that cells share out of the library, which copies one for
// each cell that names it: a row of 16,000 cells and a text of 200 KB make 3 GB. A mark
// stays, which sheet puts the text in place of. A text means nothing to the library's
// formats, but for where it goes.
func shared(f *excelize.File, name string, p *page) ([]string, error) {
	r, err := f.Rows(name)
	if err != nil {
		return nil, nil // a chart
	}
	defer r.Close()
	// This reads the texts, and of the sheet what comes before its first row.
	if _, err := r.Columns(); err != nil || f.SharedStrings == nil {
		return nil, err
	}
	var texts []string
	for i := range f.SharedStrings.SI {
		if !p.Goes() {
			break
		}
		from := &f.SharedStrings.SI[i]
		text := from.String()
		if len(text) <= 32 {
			continue
		}
		mark := "\x00" + strconv.Itoa(len(texts)) + "\x00"
		texts = append(texts, text)
		if from.T != nil {
			from.T.Val, mark = mark, ""
		}
		for _, run := range from.R {
			if run.T != nil {
				run.T.Val, mark = mark, ""
			}
		}
	}
	return texts, nil
}

// unmark is a cell's text with those in it that cells share.
func unmark(text string, texts []string) string {
	if !strings.Contains(text, "\x00") {
		return text
	}
	at := func(mark string) string {
		if n, err := strconv.Atoi(strings.Trim(mark, "\x00")); err == nil && n < len(texts) {
			return texts[n]
		}
		return ""
	}
	if marked.FindString(text) == text {
		return at(text) // the text itself, and no copy
	}
	return marked.ReplaceAllStringFunc(text, at)
}

// sheet are a sheet's rows as they are shown, without the empty ones and the empty
// columns around them, all of one width.
func sheet(f *excelize.File, name string, texts []string, p *page) ([][]string, error) {
	r, err := f.Rows(name)
	if err != nil {
		// A sheet that is a chart has no rows.
		return nil, nil
	}
	defer r.Close()
	type line struct {
		first int // the column of its first cell
		cells []string
	}
	var lines []line
	left, right, size := 1<<30, 0, 0
	for p.Goes() && r.Next() {
		row, err := r.Columns()
		if err != nil {
			return nil, err
		}
		first, end := slices.IndexFunc(row, func(s string) bool { return s != "" }), 0
		if first < 0 {
			continue
		}
		for i := first; i < len(row); i++ {
			if row[i] == "" {
				continue
			}
			row[i], end = unmark(row[i], texts), i+1
			if size += len(row[i]); size > content.MaxHTML {
				return nil, tooLarge("has a sheet of more than %d MB", content.MaxHTML>>20)
			}
		}
		lines = append(lines, line{first, slices.Clone(row[first:end])})
		if left, right = min(left, first), max(right, end); len(lines)*(right-left) > maxCells {
			return nil, tooLarge("has a sheet of more than %d cells", maxCells)
		}
	}
	rows := make([][]string, len(lines))
	for i, l := range lines {
		rows[i] = make([]string, right-left)
		copy(rows[i][l.first-left:], l.cells)
	}
	return rows, r.Error()
}
