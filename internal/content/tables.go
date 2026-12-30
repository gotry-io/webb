package content

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// tableOf is the table an element is in, itself when it is one, or nil.
func tableOf(n *html.Node) *html.Node {
	for n != nil && n.DataAtom != atom.Table {
		n = n.Parent
	}
	return n
}

// tableParts are the elements a table is made of.
var tableParts = []atom.Atom{atom.Table, atom.Caption, atom.Colgroup, atom.Col, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th}

// partsOf are a table and its own parts, in order, without those of a table within it.
func partsOf(table *html.Node) []*html.Node {
	own := []*html.Node{table}
	for n := range table.Descendants() {
		if n.DataAtom != atom.Table && slices.Contains(tableParts, n.DataAtom) && tableOf(n) == table {
			own = append(own, n)
		}
	}
	return own
}

func isCell(n *html.Node) bool { return n.DataAtom == atom.Td || n.DataAtom == atom.Th }

// cellsOf are a row's cells.
func cellsOf(row *html.Node) []*html.Node {
	var out []*html.Node
	for c := range row.ChildNodes() {
		if isCell(c) {
			out = append(out, c)
		}
	}
	return out
}

// tabular reports whether a table holds rows of values, and is not there to lay out a
// page: it has a row in which more than one cell holds something, no table within it and
// no formula that stands on lines of its own, and does not say itself that it is for
// presentation.
func tabular(table *html.Node) bool {
	for _, a := range table.Attr {
		if a.Key == "role" && (a.Val == "presentation" || a.Val == "none") {
			return false
		}
	}
	columns := 0
	for n := range table.Descendants() {
		switch n.DataAtom {
		case atom.Table:
			return false
		case atom.Math:
			if attribute(n, "display") == "block" {
				return false
			}
		case atom.Tr:
			held := 0
			for _, c := range cellsOf(n) {
				if shows(c) {
					held++
				}
			}
			columns = max(columns, held)
		}
	}
	return columns > 1
}

var headings = []atom.Atom{atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6}

// readyTables makes each table one that Markdown can write: one that lays out the page
// gives way to its cells, each a block, and a cell's blocks to lines. A table the
// converter would not take is written with its cells run together, their values with them.
func readyTables(b *Budget, doc *html.Node) {
	var tables []*html.Node
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Table {
			tables = append(tables, n)
		}
	}
	// What each is stands before any is changed: a table is no longer within one that
	// gave way.
	layout := map[*html.Node]bool{}
	for _, t := range tables {
		layout[t] = !tabular(t) || within(t, atom.A)
	}
	for _, t := range tables {
		if !b.Goes() {
			return
		}
		if layout[t] {
			for _, n := range partsOf(t) {
				becomes(n, atom.Div)
			}
			continue
		}
		if !holdSpans(b, t) {
			return
		}
		dropEmpty(t)
		for _, n := range partsOf(t) {
			if isCell(n) {
				readyCell(b, n)
			}
		}
	}
}

// dropEmpty takes the rows and the columns out of a table that hold nothing in any cell:
// they are there for the distance. In a table whose cells span rows they stay.
func dropEmpty(table *html.Node) {
	var rows [][]*html.Node
	var empty []*html.Node
	wide := 0
	for _, n := range partsOf(table) {
		if n.DataAtom != atom.Tr {
			continue
		}
		row, across, held := cellsOf(n), 0, false
		for _, c := range row {
			if has(c, "rowspan") {
				return
			}
			across += span(c, "colspan", maxSpanned)
			held = held || shows(c)
		}
		if !held && !within(n, atom.Thead) {
			empty = append(empty, n)
			continue
		}
		rows, wide = append(rows, row), max(wide, across)
	}
	remove(empty)
	// each goes through the cells with the columns each stands in.
	each := func(do func(c *html.Node, from, to int)) {
		for _, row := range rows {
			at := 0
			for _, c := range row {
				to := at + span(c, "colspan", maxSpanned)
				do(c, at, to)
				at = to
			}
		}
	}
	held := make([]bool, wide)
	for _, spans := range []bool{false, true} { // what spans several is held by one of them
		each(func(c *html.Node, from, to int) {
			if to-from > 1 == spans && shows(c) && !slices.Contains(held[from:to], true) {
				held[from] = true
			}
		})
	}
	each(func(c *html.Node, from, to int) {
		left := 0
		for _, is := range held[from:to] {
			if is {
				left++
			}
		}
		if left == 0 {
			remove([]*html.Node{c})
			return
		}
		setSpan(c, left, 1)
	})
}

func becomes(n *html.Node, a atom.Atom) { n.DataAtom, n.Data, n.Attr = a, a.String(), nil }

// readyCell writes a cell's content as a table's row can hold it: its blocks as lines, a
// break between two of them, and its headings strong.
func readyCell(b *Budget, cell *html.Node) {
	content := &html.Node{Type: html.ElementNode, DataAtom: atom.Span, Data: "span"}
	(&flat{budget: b}).move(cell, content, false)
	for c := content.FirstChild; c != nil; c = content.FirstChild {
		content.RemoveChild(c)
		cell.AppendChild(c)
	}
}

// A flat is content being written without blocks.
type flat struct {
	budget        *Budget
	begun, breaks bool
	first         *html.Node // the outermost of the elements that have begun and hold nothing yet
}

// perLine is what a line takes that was one of many in a text and becomes a text of its
// own, with a break before it.
const perLine = 200

// move moves a node's children into another, which takes each block's content in its place.
func (f *flat) move(from, into *html.Node, pre bool) {
	for c := from.FirstChild; c != nil; c = from.FirstChild {
		from.RemoveChild(c)
		switch {
		case c.Type == html.TextNode && pre:
			first := true
			for line := range strings.SplitSeq(c.Data, "\n") {
				if !first && !f.budget.Take(perLine) {
					return
				}
				f.breaks, first = f.breaks || !first, false
				f.text(line, into)
			}
		case c.Type == html.TextNode:
			f.text(c.Data, into)
		case c.Type != html.ElementNode:
		case blocks[c.DataAtom]:
			f.breaks = true
			if slices.Contains(headings, c.DataAtom) {
				f.within(c, &html.Node{Type: html.ElementNode, DataAtom: atom.Strong, Data: "strong"}, into, pre)
			} else {
				f.move(c, into, pre || c.DataAtom == atom.Pre)
			}
			f.breaks = true
		default:
			if c.FirstChild == nil { // such as an image
				f.gap(into)
				f.begun = true
			}
			f.within(c, &html.Node{Type: c.Type, DataAtom: c.DataAtom, Data: c.Data, Attr: c.Attr}, into, pre)
		}
	}
}

// within moves a node's children into an element of a line.
func (f *flat) within(from, to, into *html.Node, pre bool) {
	into.AppendChild(to)
	if f.first == nil {
		f.first = to
	}
	if f.move(from, to, pre); f.first == to {
		f.first = nil
	}
}

func (f *flat) text(text string, into *html.Node) {
	if strings.TrimSpace(text) == "" && (f.breaks || !f.begun) {
		return
	}
	f.gap(into)
	f.begun = true
	into.AppendChild(&html.Node{Type: html.TextNode, Data: text})
}

// gap writes the break due before what comes next, and before the elements that begin with it.
func (f *flat) gap(into *html.Node) {
	if f.breaks && f.begun {
		var next *html.Node
		if f.first != nil {
			into, next = f.first.Parent, f.first
		}
		into.InsertBefore(&html.Node{Type: html.ElementNode, DataAtom: atom.Br, Data: "br"}, next)
	}
	f.breaks, f.first = false, nil
}

const (
	maxSpanned = 10_000 // cells that a table's spans may add to it
	perCell    = 32     // bytes an empty cell takes
)

// holdSpans holds what a table's cells say they span to the table's own rows and
// columns, and drops it altogether when that is still more than a table has: each cell
// spanned is written. It reports whether there is a budget for the cells that make the
// table's rows as wide as the widest, and for what a cell says again in each row it spans.
func holdSpans(b *Budget, table *html.Node) bool {
	var rows [][]*html.Node
	columns := 0
	for _, n := range partsOf(table) {
		if n.DataAtom == atom.Tr {
			rows = append(rows, cellsOf(n))
			columns = max(columns, len(rows[len(rows)-1]))
		}
	}
	// A row of one cell across the table says how wide it is, so spans count too, once.
	wide := columns
	for _, row := range rows {
		n := 0
		for _, c := range row {
			n += span(c, "colspan", 2*columns)
		}
		wide = max(wide, min(n, 2*columns))
	}
	added, cells := 0, 0
	for i, row := range rows {
		cells += len(row)
		for _, c := range row {
			across, down := span(c, "colspan", wide), span(c, "rowspan", len(rows)-i)
			setSpan(c, across, down)
			added += across*down - 1
		}
	}
	if added > maxSpanned {
		wide = columns
		for _, row := range rows {
			for _, c := range row {
				setSpan(c, 1, 1)
			}
		}
	}
	again := 0
	for _, row := range rows {
		for _, c := range row {
			if down := span(c, "rowspan", len(rows)); down > 1 {
				again += (down - 1) * sizeOf(c)
			}
		}
	}
	return b.Take(max(len(rows)*wide-cells, 0)*perCell + again)
}

// sizeOf is how many bytes the texts and the attributes in an element have.
func sizeOf(n *html.Node) int {
	size := 0
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			size += len(c.Data)
		}
		for _, a := range c.Attr {
			size += len(a.Val)
		}
	}
	return size
}

// span is how many rows or columns a cell says it spans, at least 1 and at most most.
func span(cell *html.Node, key string, most int) int {
	for _, a := range cell.Attr {
		if a.Key == key {
			n, err := strconv.Atoi(strings.TrimSpace(a.Val))
			if err != nil {
				return 1
			}
			return max(1, min(n, most))
		}
	}
	return 1
}

func setSpan(cell *html.Node, across, down int) {
	cell.Attr = slices.DeleteFunc(cell.Attr, func(a html.Attribute) bool { return a.Key == "colspan" || a.Key == "rowspan" })
	for key, n := range map[string]int{"colspan": across, "rowspan": down} {
		if n > 1 {
			cell.Attr = append(cell.Attr, html.Attribute{Key: key, Val: strconv.Itoa(n)})
		}
	}
}

// standing are documents that hold each root alone, taken out of the page: a table's
// rows in a table and a list's items in a list, those of one table or list together, and
// a cell as a block.
func standing(roots []*html.Node) []*html.Node {
	var docs []*html.Node
	var from, into *html.Node // the table or list the last roots were in, and what holds them now
	for _, root := range roots {
		var holder *html.Node
		switch root.DataAtom {
		case atom.Tr, atom.Thead, atom.Tbody, atom.Tfoot:
			holder = tableOf(root)
		case atom.Li:
			if p := root.Parent; p != nil && (p.DataAtom == atom.Ul || p.DataAtom == atom.Ol) {
				holder = p
			}
		case atom.Td, atom.Th, atom.Caption:
			becomes(root, atom.Div)
		}
		if root.Parent != nil {
			root.Parent.RemoveChild(root)
		}
		if holder != nil && holder == from {
			into.AppendChild(root)
			continue
		}
		doc := &html.Node{Type: html.DocumentNode}
		docs = append(docs, doc)
		if from, into = holder, doc; holder != nil {
			into = &html.Node{Type: html.ElementNode, DataAtom: holder.DataAtom, Data: holder.Data}
			doc.AppendChild(into)
		}
		into.AppendChild(root)
	}
	return docs
}
