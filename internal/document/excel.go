package document

import (
	"bytes"
	"slices"

	"github.com/xuri/excelize/v2"
)

func excel(body []byte, p *page) error {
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
	if properties, err := f.GetDocProps(); err == nil {
		p.title = properties.Title
	}
	for _, name := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(name); err == nil && !visible {
			continue
		}
		rows, err := sheet(f, name)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			p.element("h2", name)
			p.table(rows)
		}
		if p.full() {
			break
		}
	}
	return nil
}

// sheet are a sheet's rows as they are shown, without the empty ones and the empty
// columns around them, all of one width.
func sheet(f *excelize.File, name string) ([][]string, error) {
	r, err := f.Rows(name)
	if err != nil {
		// A sheet that is a chart has no rows.
		return nil, nil
	}
	defer r.Close()
	var rows [][]string
	left, right := 1<<30, 0
	for r.Next() && len(rows)*(right-left) <= maxCells {
		row, err := r.Columns()
		if err != nil {
			return nil, err
		}
		first := slices.IndexFunc(row, func(s string) bool { return s != "" })
		if first < 0 {
			continue
		}
		left = min(left, first)
		for i, text := range row {
			if text != "" {
				right = max(right, i+1)
			}
		}
		rows = append(rows, row)
	}
	for i, row := range rows {
		full := make([]string, right-left)
		copy(full, row[min(left, len(row)):min(right, len(row))])
		rows[i] = full
	}
	return rows, r.Error()
}
