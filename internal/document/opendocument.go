package document

import (
	"cmp"
	"context"
	"errors"
	"path"
	"strconv"
	"strings"
)

// The parts of an OpenDocument file. One that a password protects holds the second in the
// place of the first, or the first encrypted.
const (
	odfMain     = "content.xml"
	odfPackage  = "encrypted-package"
	odfManifest = "META-INF/manifest.xml"
)

// An odf is an OpenDocument file being read (docs/design/documents.md, OpenDocument).
type odf struct {
	*page
	archive  *archive
	styles   map[string]odfStyle // by family and name
	ordered  map[string]bool     // which lists are numbered, by style and level
	counted  map[string]int      // the last number of each of them
	outline  *[odfLevels]odfNumbers
	formulas map[string]bool // the parts that are one
	damaged  *error          // why one of them could not be read
	apart    []*node         // frames that stand beside the paragraph being written
	level    bool            // texts are written without their emphasis, as in a heading
}

// odfLevels is how deep the numbers of headings go.
const odfLevels = 10

// odfNumbers are the numbers of the headings of a level.
type odfNumbers struct {
	format, before, after string
	shows                 int // how many levels, up to this one
	start, last           int
}

// An odfStyle is what a style says of a text, or of what it is in.
type odfStyle struct {
	based                       string
	level                       int    // as a heading
	bare                        bool   // one without a number
	bold, italic, struck, hides toggle // what is hidden is a text, a sheet or a slide
}

// A toggle is what a style says of one thing: nothing, or 1 for yes and -1 for no.
type toggle int8

func toggleOf(value string, yes func(string) bool) toggle {
	switch {
	case value == "":
		return 0
	case yes(value):
		return 1
	}
	return -1
}

func openDocument(ctx context.Context, body []byte, p *page) error {
	a, err := unpack(ctx, body)
	if err != nil {
		return err
	}
	o := &odf{page: p, archive: a, styles: map[string]odfStyle{}, ordered: map[string]bool{}, counted: map[string]int{},
		outline: &[odfLevels]odfNumbers{}, formulas: map[string]bool{}, damaged: new(error)}
	manifest, err := a.part(odfManifest)
	if err != nil {
		return err
	}
	for f := range manifest.all("file-entry") {
		name := f.get("full-path")
		if (name == odfMain || name == odfPackage) && f.at("encryption-data") != nil {
			return protected(ODF)
		}
		if strings.HasSuffix(f.get("media-type"), "opendocument.formula") {
			o.formulas[path.Clean(name)] = true
		}
	}
	styles, err := a.part("styles.xml")
	if err != nil {
		return err
	}
	doc, err := a.keep(odfMain)
	if err != nil {
		return err
	}
	// The automatic ones of styles.xml are those of headers and footers, under the same names.
	o.learn(styles.at("styles"))
	o.learn(doc.at("automatic-styles"))
	o.resolve()
	about, err := a.part("meta.xml")
	if err != nil {
		return err
	}
	p.title = about.at("meta", "title").content()
	inside := doc.at("body")
	switch {
	case inside.at("text") != nil:
		o.blocks(inside.at("text"))
	case inside.at("spreadsheet") != nil:
		return o.sheets(inside.at("spreadsheet"))
	case inside.at("presentation") != nil:
		o.slides(inside.at("presentation"))
	default:
		return errors.New("it is no text, spreadsheet or presentation")
	}
	return *o.damaged
}

// learn takes what styles say.
func (o *odf) learn(n *node) {
	if n == nil {
		return
	}
	for _, s := range n.kids {
		name := s.get("name")
		switch s.name {
		case "style":
			text := s.at("text-properties")
			style := odfStyle{
				based:  s.get("parent-style-name"),
				bold:   toggleOf(text.get("font-weight"), func(v string) bool { return v == "bold" || v >= "600" && v <= "900" }),
				italic: toggleOf(text.get("font-style"), func(v string) bool { return v != "normal" }),
				struck: toggleOf(text.get("text-line-through-style"), func(v string) bool { return v != "none" }),
				hides: cmp.Or(
					toggleOf(text.get("display"), func(v string) bool { return v == "none" }),
					toggleOf(s.at("table-properties").get("display"), func(v string) bool { return v == "false" }),
					toggleOf(s.at("drawing-page-properties").get("visibility"), func(v string) bool { return v == "hidden" })),
			}
			if level, err := strconv.Atoi(s.get("default-outline-level")); err == nil && level > 0 {
				style.level = level
			} else if name == "Title" {
				style.level = 1
			}
			for _, a := range s.attr {
				style.bare = style.bare || a.Name.Local == "list-style-name" && a.Value == ""
			}
			o.styles[s.get("family")+" "+name] = style
		case "outline-style":
			for _, l := range s.kids {
				if at := l.times("level") - 1; l.name == "outline-level-style" && at < odfLevels {
					o.outline[at] = odfNumbers{l.get("num-format"), l.get("num-prefix"), l.get("num-suffix"), l.times("display-levels"), l.times("start-value"), 0}
				}
			}
		case "list-style":
			for _, l := range s.kids {
				if l.name == "list-level-style-number" && l.get("num-format") != "" {
					o.ordered[name+" "+l.get("level")] = true
				}
			}
		}
	}
}

// resolve gives each style what those say that it is based on.
func (o *odf) resolve() {
	for key, s := range o.styles {
		family, _, _ := strings.Cut(key, " ")
		for from, steps := s.based, 0; from != "" && steps < 10; steps++ {
			b := o.styles[family+" "+from]
			s.level, s.bold, s.italic = cmp.Or(s.level, b.level), cmp.Or(s.bold, b.bold), cmp.Or(s.italic, b.italic)
			s.struck, s.hides, s.bare = cmp.Or(s.struck, b.struck), cmp.Or(s.hides, b.hides), s.bare || b.bare
			from = b.based
		}
		o.styles[key] = s
	}
}

func (o *odf) style(family string, n *node) odfStyle {
	return o.styles[family+" "+n.get("style-name")]
}

// within is an odf that writes to another page.
func (o *odf) within(p *page) *odf {
	inside := *o
	inside.page, inside.apart = p, nil
	return &inside
}

// blocks writes the paragraphs, lists and tables that something holds.
func (o *odf) blocks(n *node) {
	if n == nil {
		return
	}
	for _, k := range n.kids {
		if !o.Goes() {
			return
		}
		switch k.name {
		case "h":
			level, _ := strconv.Atoi(k.get("outline-level"))
			level = max(level, 1)
			label := ""
			if k.get("is-list-header") != "true" && !o.style("paragraph", k).bare {
				label = o.label(level)
			}
			o.paragraph(k, level, label)
		case "p":
			o.paragraph(k, o.style("paragraph", k).level, "")
		case "list":
			o.list(k, "", 1, false)
		case "table":
			o.grid(k)
		case "section":
			if k.get("display") != "none" {
				o.blocks(k)
			}
		case "table-of-content", "illustration-index", "table-index", "object-index", "user-index", "alphabetical-index":
			// It leads to other pages of the document, by their numbers.
			o.tag("<nav>")
			o.blocks(k.at("index-body"))
			o.tag("</nav>\n")
		case "bibliography":
			o.blocks(k.at("index-body"))
		case "index-title", "numbered-paragraph", "text-box", "g", "custom-shape", "rect", "ellipse", "circle", "polygon", "regular-polygon",
			"path", "polyline", "line", "connector", "caption", "measure":
			o.blocks(k)
		case "frame":
			if !o.formula(k) {
				o.blocks(k)
			}
		}
	}
}

// label is the number of the next heading of a level, with those it stands under where they
// are part of it.
func (o *odf) label(level int) string {
	if level > odfLevels || o.outline[level-1].format == "" {
		return ""
	}
	at := &o.outline[level-1]
	at.last = max(at.last+1, at.start)
	for i := range o.outline[level:] {
		o.outline[level+i].last = 0
	}
	var shown []string
	for _, l := range o.outline[max(level-at.shows, 0):level] {
		if l.format != "" {
			// A heading that has none above it is numbered as if it had.
			shown = append(shown, numeral(l.format, max(l.last, l.start)))
		}
	}
	return strings.TrimSpace(at.before+strings.Join(shown, ".")+at.after) + " "
}

// paragraph writes one, as a heading when it has a level, and then what is anchored in it.
func (o *odf) paragraph(n *node, level int, label string) {
	inside := o.within(o.another())
	inside.level = o.level || level > 0
	inside.inline(n)
	if text := strings.TrimSpace(inside.body.String()); text != "" {
		element := "p"
		if level > 0 {
			element = "h" + strconv.Itoa(min(level, 6))
		}
		o.tag("<", element, ">")
		o.text(label)
		o.move(text)
		o.tag("</", element, ">\n")
	}
	o.blocks(&node{kids: inside.apart})
}

// inline writes what a paragraph says.
func (o *odf) inline(n *node) {
	for i, k := range n.kids {
		if !o.Goes() {
			return
		}
		switch k.name {
		case "":
			o.text(k.text)
		case "s", "tab":
			o.text(" ")
		case "line-break":
			o.tag("<br>")
		case "span":
			o.span(k)
		case "a":
			// A link is in pieces where its style changes.
			to := k.get("href")
			leads := outside(to)
			if leads && (i == 0 || n.kids[i-1].name != "a" || n.kids[i-1].get("href") != to) {
				o.link(to)
			}
			o.inline(k)
			if leads && (i == len(n.kids)-1 || n.kids[i+1].name != "a" || n.kids[i+1].get("href") != to) {
				o.tag("</a>")
			}
		case "note":
			o.note(func(p *page) { o.within(p).blocks(k.at("note-body")) })
		case "frame":
			if !o.formula(k) {
				o.apart = append(o.apart, k)
			}
		case "g", "custom-shape", "rect", "ellipse", "circle", "polygon", "regular-polygon", "path", "polyline", "line", "connector", "caption":
			o.apart = append(o.apart, k)
		case "annotation", "annotation-end", "hidden-text", "hidden-paragraph", "script":
			// No reader sees them.
		default:
			o.inline(k)
		}
	}
}

// span writes a text in a style.
func (o *odf) span(n *node) {
	style := o.style("text", n)
	if style.hides > 0 {
		return
	}
	var ends []string
	if !o.level && !n.blank() {
		for _, s := range []struct {
			says    toggle
			element string
		}{{style.bold, "strong"}, {style.italic, "em"}, {style.struck, "del"}} {
			if s.says > 0 {
				o.tag("<", s.element, ">")
				ends = append(ends, s.element)
			}
		}
	}
	o.inline(n)
	for i := len(ends) - 1; i >= 0; i-- {
		o.tag("</", ends[i], ">")
	}
}

// formula writes the formula that a frame holds, and reports whether it holds one.
func (o *odf) formula(frame *node) bool {
	name := path.Clean(frame.at("object").get("href"))
	if !o.formulas[name] {
		return false
	}
	math, err := o.archive.part(name + "/" + odfMain)
	if *o.damaged = cmp.Or(*o.damaged, err); math == nil || math.name != "math" {
		return false
	}
	// Each says that it stands on a line of its own, also one within a sentence.
	o.tag("<math>")
	o.markup(math)
	o.tag("</math>")
	return true
}

// list writes a list in the style it names, or else that of the one it is in. One that
// goes on is numbered from where the one before it ended.
func (o *odf) list(n *node, style string, level int, goesOn bool) {
	style = cmp.Or(n.get("style-name"), style)
	goesOn = goesOn || n.get("continue-numbering") == "true" || n.get("continue-list") != ""
	alone, heads := true, false
	for _, item := range n.kids {
		for _, k := range item.kids {
			alone = alone && (k.name == "list" || k.name == "")
			heads = heads || k.name == "h"
		}
	}
	switch {
	case alone:
		// It has no item of its own, and is there for the depth of those in it.
		for _, item := range n.kids {
			for k := range item.all("list") {
				o.list(k, style, level+1, goesOn)
			}
		}
		return
	case heads:
		// It is there for the numbers of headings.
		for _, item := range n.kids {
			o.blocks(item)
		}
		return
	}
	key := style + " " + strconv.Itoa(level)
	kind, next := "ul", 1
	if o.ordered[key] {
		kind = "ol"
		if goesOn {
			next = o.counted[key] + 1
		}
	}
	first := true
	for _, item := range n.kids {
		if item.name != "list-item" && item.name != "list-header" || !o.Goes() {
			continue
		}
		if start, err := strconv.Atoi(item.get("start-value")); err == nil && start >= 0 {
			next = start
		}
		if first {
			o.tag("<", kind)
			if kind == "ol" && next != 1 {
				o.tag(` start="`, strconv.Itoa(next), `"`)
			}
			o.tag(">")
			first = false
		}
		o.tag("<li>")
		o.item(item, style, level)
		o.tag("</li>\n")
		o.counted[key] = next
		next++
	}
	if !first {
		o.tag("</", kind, ">\n")
	}
}

// item writes what an item of a list holds. The first paragraph is the item itself.
func (o *odf) item(n *node, style string, level int) {
	first := true
	for _, k := range n.kids {
		switch {
		case k.name == "list":
			o.list(k, style, level+1, false)
		case first && (k.name == "p" || k.name == "h"):
			first = false
			inside := o.within(o.another())
			inside.inline(k)
			o.move(strings.TrimSpace(inside.body.String()))
			o.blocks(&node{kids: inside.apart})
		default:
			o.blocks(&node{kids: []*node{k}})
		}
	}
}

// rowsOf are the rows of a table, and which of them name its columns.
func rowsOf(n *node, heads bool, each func(row *node, heads bool)) {
	for _, k := range n.kids {
		switch k.name {
		case "table-row":
			each(k, heads)
		case "table-header-rows":
			rowsOf(k, true, each)
		case "table-rows", "table-row-group":
			rowsOf(k, heads, each)
		}
	}
}

// times is how often a cell or a row stands there.
func (n *node) times(attribute string) int {
	times, _ := strconv.Atoi(n.get(attribute))
	return max(times, 1)
}

// grid writes a table of a text or a slide. Its first row names its columns when it does
// not say which do.
func (o *odf) grid(n *node) {
	named := false
	rowsOf(n, false, func(_ *node, heads bool) { named = named || heads })
	o.tag("<table>")
	rowsOf(n, false, func(row *node, heads bool) {
		if heads = heads || !named; heads {
			named = true
		}
		cell := "td"
		if heads {
			cell = "th"
		}
		for range row.times("number-rows-repeated") {
			if !o.Goes() {
				return
			}
			o.tag("<tr>")
			for c := range row.all("table-cell") {
				o.cell(c, cell)
			}
			o.tag("</tr>\n")
		}
	})
	o.tag("</table>\n")
}

func (o *odf) cell(n *node, element string) {
	for range n.times("number-columns-repeated") {
		if !o.Goes() {
			return
		}
		o.tag("<", element)
		for _, span := range [][2]string{{"number-columns-spanned", "colspan"}, {"number-rows-spanned", "rowspan"}} {
			if over := n.times(span[0]); over > 1 && over < 1000 {
				o.tag(" ", span[1], `="`, strconv.Itoa(over), `"`)
			}
		}
		o.tag(">")
		o.blocks(n)
		o.tag("</", element, ">")
	}
}

// sheets writes the sheets of a spreadsheet that are shown, each a heading and a table.
func (o *odf) sheets(n *node) error {
	for s := range n.all("table") {
		if !o.Goes() {
			break
		}
		if o.style("table", s).hides > 0 {
			continue
		}
		if err := o.sheet(s); err != nil {
			return err
		}
	}
	return nil
}

// sheet writes a sheet without its empty rows and the empty columns around it. A file
// says of the empty ones how often they repeat, up to the end of the largest sheet.
func (o *odf) sheet(n *node) error {
	type cell struct {
		column int
		text   string
	}
	var rows [][]cell
	left, right, all := 1<<30, 0, 0
	rowsOf(n, false, func(row *node, _ bool) {
		var cells []cell
		column := 0
		for _, c := range row.kids {
			if c.name != "table-cell" && c.name != "covered-table-cell" || !o.Goes() || all > maxCells {
				continue
			}
			times := c.times("number-columns-repeated")
			if text := o.says(c); text != "" {
				for i := range min(times, maxCells) {
					cells = append(cells, cell{column + i, text})
				}
				all += times
			}
			column = min(column+times, 1<<24)
		}
		if len(cells) == 0 {
			return
		}
		left, right = min(left, cells[0].column), max(right, cells[len(cells)-1].column+1)
		for range min(row.times("number-rows-repeated"), maxCells) {
			rows = append(rows, cells)
			if all += len(cells); all > maxCells {
				break
			}
		}
	})
	if all > maxCells || len(rows)*(right-min(left, right)) > maxCells {
		return tooLarge("has a sheet of more than %d cells", maxCells)
	}
	if len(rows) == 0 {
		return nil
	}
	o.element("h2", n.get("name"))
	o.tag("<table>")
	for i, row := range rows {
		element := "td"
		if i == 0 {
			element = "th"
		}
		o.tag("<tr>")
		column := left
		for _, c := range append(row[:len(row):len(row)], cell{column: right}) {
			for ; column < c.column; column++ {
				o.tag("<", element, "></", element, ">")
			}
			if column < right {
				o.tag("<", element, ">", c.text, "</", element, ">")
				column++
			}
		}
		o.tag("</tr>\n")
	}
	o.tag("</table>\n")
	return nil
}

// says is what a cell of a sheet shows, which is the text beside its value.
func (o *odf) says(c *node) string {
	inside := o.within(o.another())
	first := true
	for line := range c.all("p") {
		if !first {
			inside.tag("<br>")
		}
		first = false
		inside.inline(line)
	}
	if first {
		inside.text(cmp.Or(c.get("string-value"), c.get("date-value"), c.get("time-value"), c.get("boolean-value"), c.get("value")))
	}
	return strings.TrimSpace(inside.body.String())
}

// slides writes the slides of a presentation that are shown, each with its title as a
// heading. What each has at its edge is left out, and so are the notes of who speaks.
func (o *odf) slides(n *node) {
	o.level = true // all of a slide is large, and much of it bold
	for slide := range n.all("page") {
		if o.style("drawing-page", slide).hides > 0 {
			continue
		}
		for _, k := range slide.kids {
			switch k.get("class") {
			case "title":
				o.element("h2", oneLine(spaced(k)))
			case "page-number", "footer", "header", "date-time":
			default:
				if k.name != "notes" {
					o.blocks(&node{kids: []*node{k}})
				}
			}
		}
	}
}
