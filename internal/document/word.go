package document

import (
	"errors"
	"strconv"
	"strings"
)

// A wordFile is a Word document being read.
type wordFile struct {
	*page
	links  map[string]relation
	levels map[string]int // heading levels by style
	lists  map[string]map[string]string
	open   []string // the lists that are open, by their elements
}

func word(body []byte, p *page) error {
	a, err := unpack(body)
	if err != nil {
		return err
	}
	const main = "word/document.xml"
	doc, err := a.part(main)
	if err != nil {
		return err
	}
	if doc == nil {
		return errors.New("it has no text part")
	}
	w := &wordFile{page: p, levels: map[string]int{}, lists: map[string]map[string]string{}}
	if w.links, err = a.relations(main); err != nil {
		return err
	}
	if err := w.styles(a); err != nil {
		return err
	}
	if err := w.numbering(a); err != nil {
		return err
	}
	p.title = a.title()
	w.blocks(doc.at("body"))
	w.closeLists(0)
	return nil
}

// styles learns which styles are headings: by their name, which is English in every
// language's Word, or by their outline level, their own or that of the style they are
// based on.
func (w *wordFile) styles(a *archive) error {
	n, err := a.part("word/styles.xml")
	if err != nil {
		return err
	}
	based := map[string]string{}
	for s := range n.all("style") {
		id, name := s.get("styleId"), strings.ToLower(s.at("name").get("val"))
		based[id] = s.at("basedOn").get("val")
		if level, err := strconv.Atoi(strings.TrimPrefix(name, "heading ")); err == nil && strings.HasPrefix(name, "heading ") {
			w.levels[id] = level
		} else if name == "title" {
			w.levels[id] = 1
		} else if level, err := strconv.Atoi(s.at("pPr", "outlineLvl").get("val")); err == nil && level < 9 {
			w.levels[id] = level + 1
		}
	}
	for id := range based {
		for from, steps := based[id], 0; w.levels[id] == 0 && from != "" && steps < 10; from, steps = based[from], steps+1 {
			w.levels[id] = w.levels[from]
		}
	}
	return nil
}

// numbering learns which lists are numbered, by list and level.
func (w *wordFile) numbering(a *archive) error {
	n, err := a.part("word/numbering.xml")
	if err != nil {
		return err
	}
	abstract := map[string]map[string]string{}
	for d := range n.all("abstractNum") {
		levels := map[string]string{}
		for l := range d.all("lvl") {
			levels[l.get("ilvl")] = l.at("numFmt").get("val")
		}
		abstract[d.get("abstractNumId")] = levels
	}
	for d := range n.all("num") {
		w.lists[d.get("numId")] = abstract[d.at("abstractNumId").get("val")]
	}
	return nil
}

// blocks writes the paragraphs and tables of a part, a cell or a field.
func (w *wordFile) blocks(n *node) {
	if n == nil {
		return
	}
	for _, k := range n.kids {
		if w.full() {
			return
		}
		switch k.name {
		case "p":
			w.paragraph(k)
		case "tbl":
			w.closeLists(0)
			w.grid(k)
		case "sdt":
			w.blocks(k.at("sdtContent"))
		case "ins", "smartTag", "customXml":
			w.blocks(k)
		}
	}
}

func (w *wordFile) paragraph(n *node) {
	inside := &wordFile{page: &page{}, links: w.links}
	inside.runs(n)
	text := strings.TrimSpace(inside.body.String())
	properties := n.at("pPr")
	level := w.levels[properties.at("pStyle").get("val")]
	if own, err := strconv.Atoi(properties.at("outlineLvl").get("val")); err == nil && own < 9 {
		level = own + 1
	}
	list := properties.at("numPr", "numId").get("val")
	switch {
	case text == "":
	case level > 0:
		w.closeLists(0)
		h := "h" + strconv.Itoa(min(level, 6))
		w.tag("<", h, ">", text, "</", h, ">\n")
	case list != "" && list != "0":
		depth := properties.at("numPr", "ilvl").get("val")
		w.item(w.lists[list][depth], depth, text)
	default:
		w.closeLists(0)
		w.tag("<p>", text, "</p>\n")
	}
}

// item writes a list's item, opening and closing lists to be as deep as it is.
func (w *wordFile) item(format, depth, text string) {
	kind := "ul"
	if format != "" && format != "bullet" && format != "none" {
		kind = "ol"
	}
	level, _ := strconv.Atoi(depth)
	level = min(max(level, 0), 8)
	w.closeLists(level + 1)
	if len(w.open) == level+1 && w.open[level] != kind {
		w.closeLists(level)
	}
	if len(w.open) == level+1 {
		w.tag("</li>\n")
	}
	for len(w.open) < level+1 {
		w.open = append(w.open, kind)
		w.tag("<", kind, ">")
		if len(w.open) < level+1 {
			w.tag("<li>")
		}
	}
	w.tag("<li>", text)
}

// closeLists closes lists until so many are open.
func (w *wordFile) closeLists(until int) {
	for len(w.open) > until {
		w.tag("</li></", w.open[len(w.open)-1], ">\n")
		w.open = w.open[:len(w.open)-1]
	}
}

// runs writes what a paragraph says.
func (w *wordFile) runs(n *node) {
	for _, k := range n.kids {
		switch k.name {
		case "r":
			w.run(k)
		case "hyperlink":
			to := w.links[k.get("id")]
			if to.external && to.target != "" {
				w.tag(`<a href="`)
				w.text(to.target)
				w.tag(`">`)
			}
			w.runs(k)
			if to.external && to.target != "" {
				w.tag("</a>")
			}
		case "sdt":
			if c := k.at("sdtContent"); c != nil {
				w.runs(c)
			}
		case "ins", "smartTag", "customXml", "fldSimple":
			w.runs(k)
		}
	}
}

func (w *wordFile) run(n *node) {
	on := func(name string) bool {
		p := n.at("rPr", name)
		return p != nil && p.get("val") != "0" && p.get("val") != "false" && p.get("val") != "none"
	}
	if on("vanish") {
		return
	}
	var b strings.Builder
	for _, k := range n.kids {
		switch k.name {
		case "t":
			b.WriteString(k.content())
		case "tab":
			b.WriteByte('\t')
		case "br", "cr":
			b.WriteByte('\n')
		case "noBreakHyphen":
			b.WriteByte('-')
		case "AlternateContent":
			for _, box := range k.at("Fallback").within("txbxContent") {
				b.WriteString(" " + box.content() + " ")
			}
		}
	}
	text := b.String()
	if strings.TrimSpace(text) == "" {
		w.text(text)
		return
	}
	var ends []string
	for _, style := range []struct{ property, element string }{{"b", "strong"}, {"i", "em"}, {"strike", "del"}} {
		if on(style.property) {
			w.tag("<", style.element, ">")
			ends = append(ends, style.element)
		}
	}
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			w.tag("<br>")
		}
		w.text(line)
	}
	for i := len(ends) - 1; i >= 0; i-- {
		w.tag("</", ends[i], ">")
	}
}

// grid writes a table, whose first row names its columns.
func (w *wordFile) grid(n *node) {
	w.tag("<table>")
	first := true
	for row := range n.all("tr") {
		cell := "td"
		if first {
			cell = "th"
		}
		first = false
		w.tag("<tr>")
		for _, c := range row.within("tc") {
			properties := c.at("tcPr")
			if merge := properties.at("vMerge"); merge != nil && merge.get("val") != "restart" {
				w.tag("<", cell, "></", cell, ">")
				continue
			}
			w.tag("<", cell)
			if span, err := strconv.Atoi(properties.at("gridSpan").get("val")); err == nil && span > 1 && span < 1000 {
				w.tag(` colspan="`, strconv.Itoa(span), `"`)
			}
			w.tag(">")
			inside := &wordFile{page: &page{}, links: w.links, levels: w.levels, lists: w.lists}
			inside.blocks(c)
			inside.closeLists(0)
			w.tag(inside.body.String(), "</", cell, ">")
		}
		w.tag("</tr>\n")
	}
	w.tag("</table>\n")
}
