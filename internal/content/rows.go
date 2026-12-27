package content

import (
	"bytes"
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// writeTable writes a table that readyTables left one: what it is called, its first row, the
// line below that, and the others. Every row has as many cells as the longest.
func writeTable(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	rows := rowsOf(n)
	if len(rows) == 0 {
		return converter.RenderTryNext
	}
	for _, c := range partsOf(n) {
		if c.DataAtom == atom.Caption {
			var said bytes.Buffer
			ctx.RenderChildNodes(ctx, &said, c)
			w.WriteString("\n\n")
			w.Write(bytes.TrimSpace(said.Bytes()))
		}
	}

	var out [][][]byte
	var sides []string // to which the columns are set
	if !namesColumns(rows[0]) {
		out = append(out, nil)
	}
	var taken []int // for how many rows more a cell above holds each column
	for i, row := range rows {
		if i > 0 && row.Parent != rows[i-1].Parent {
			taken = nil
		}
		var cells [][]byte
		for _, c := range cellsOf(row) {
			for len(cells) < len(taken) && taken[len(cells)] > 0 {
				taken[len(cells)]--
				cells = append(cells, nil)
			}
			said, more := inCell(ctx, c), span(c, "rowspan", maxSpanned)-1
			for range span(c, "colspan", maxSpanned) {
				if len(cells) == len(taken) {
					taken = append(taken, 0)
				}
				if i == 0 {
					sides = append(sides, strings.ToLower(attribute(c, "align")))
				}
				taken[len(cells)] = max(taken[len(cells)]-1, more)
				cells, said = append(cells, said), nil
			}
		}
		for x := len(cells); x < len(taken); x++ {
			taken[x] = max(taken[x]-1, 0)
		}
		for len(taken) > 0 && taken[len(taken)-1] == 0 {
			taken = taken[:len(taken)-1]
		}
		out = append(out, cells)
	}

	wide := 0
	for _, cells := range out {
		wide = max(wide, len(cells))
	}
	w.WriteString("\n\n")
	for i, cells := range out {
		w.WriteString("|")
		for x := range wide {
			w.WriteString(" ")
			if x < len(cells) {
				w.Write(cells[x])
			}
			w.WriteString(" |")
		}
		w.WriteString("\n")
		if i > 0 {
			continue
		}
		w.WriteString("|")
		for x := range wide {
			line := "---|"
			if x < len(sides) {
				line = map[string]string{"left": ":--|", "center": ":-:|", "right": "--:|"}[sides[x]]
			}
			w.WriteString(cmp.Or(line, "---|"))
		}
		w.WriteString("\n")
	}
	w.WriteString("\n")
	return converter.RenderSuccess
}

// rowsOf are a table's own rows as they are seen: its first head above all others, its first
// foot below them.
func rowsOf(table *html.Node) (rows []*html.Node) {
	var head, foot *html.Node
	var above, below []*html.Node
	for _, n := range partsOf(table) {
		switch {
		case n.DataAtom == atom.Thead && head == nil:
			head = n
		case n.DataAtom == atom.Tfoot && foot == nil:
			foot = n
		case n.DataAtom != atom.Tr:
		case n.Parent == head:
			above = append(above, n)
		case n.Parent == foot:
			below = append(below, n)
		default:
			rows = append(rows, n)
		}
	}
	return slices.Concat(above, rows, below)
}

// namesColumns reports whether a table's first row holds the names of its columns: it stands in the
// table's head, or all of its cells are names. The first one belongs to the names of the rows
// and may be none.
func namesColumns(row *html.Node) bool {
	if within(row, atom.Thead) {
		return true
	}
	cells := cellsOf(row)
	for i, c := range cells {
		if c.DataAtom == atom.Td && (i > 0 || len(cells) == 1) && shows(c) {
			return false
		}
	}
	return slices.ContainsFunc(cells, func(c *html.Node) bool { return c.DataAtom == atom.Th })
}

// inCell is what a cell says, on one line and without a sign that would end it. A text's own
// is known by its mark; the others stand in code and in titles.
func inCell(ctx converter.Context, n *html.Node) []byte {
	var said bytes.Buffer
	ctx.RenderChildNodes(ctx, &said, n)
	line := anyBreak.ReplaceAll(bytes.TrimSpace(said.Bytes()), []byte("<br />"))
	out := make([]byte, 0, len(line))
	for i, c := range line {
		if c == '|' && (i == 0 || line[i-1] != mark) {
			out = append(out, '\\')
		}
		out = append(out, c)
	}
	return out
}

var anyBreak = regexp.MustCompile(`[ \n]*\n[ \n]*`)
