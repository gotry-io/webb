package document

import (
	"maps"
	"strings"
	"testing"
)

const (
	bookNames = ` xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	bookTypes = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
)

// book is a workbook of one sheet, whose rows are given as they are written. Other parts
// can be given with it.
func book(t testing.TB, rows string, more map[string]string) []byte {
	parts := map[string]string{
		"[Content_Types].xml":        `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"_rels/.rels":                related("rId1", "officeDocument", "xl/workbook.xml"),
		"xl/workbook.xml":            sheets(`<sheet name="S" sheetId="1" r:id="rId1"/>`),
		"xl/_rels/workbook.xml.rels": related("rId1", "worksheet", "worksheets/sheet1.xml"),
		"xl/worksheets/sheet1.xml":   `<worksheet` + bookNames + `><sheetData>` + rows + `</sheetData></worksheet>`,
	}
	maps.Copy(parts, more)
	return packedOf(t, parts)
}

func related(id, kind, target string) string {
	return `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="` + id + `" Type="` + bookTypes + kind + `" Target="` + target + `"/></Relationships>`
}

func sheets(all string) string {
	return `<workbook` + bookNames + `><sheets>` + all + `</sheets></workbook>`
}

// sharing are the texts that cells share, each written as it is in its element.
func sharing(texts ...string) map[string]string {
	return map[string]string{"xl/sharedStrings.xml": `<sst` + bookNames + `><si>` + strings.Join(texts, "</si><si>") + `</si></sst>`}
}

// styled are the styles of cells: 1 has a number format of its own.
func styled(format string) string {
	return `<styleSheet` + bookNames + `><numFmts><numFmt numFmtId="200" formatCode="` + format + `"/></numFmts><cellXfs><xf/><xf numFmtId="200"/></cellXfs></styleSheet>`
}
