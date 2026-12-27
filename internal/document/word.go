package document

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"
)

// A wordFile is a Word document being read.
type wordFile struct {
	*items
	links  map[string]relation
	styles map[string]wordStyle
	lists  map[string]*wordList
	counts map[string]*[wordLevels]int     // the last number of each level of the lists, by what they are based on
	said   map[string]map[string]*wordNote // the notes, by the elements that refer to them
}

// A wordStyle is what the style of a paragraph says of it.
type wordStyle struct {
	level    int    // as a heading
	list     string // it is an item of, and how deep
	depth    string
	contents bool // it is one of a table of contents
}

// A wordNote is a footnote or an endnote.
type wordNote struct {
	*node
	links map[string]relation
}

// wordLevels is how deep lists go.
const wordLevels = 9

// A wordList is a list, which goes on with the numbers of others that are based on the same.
type wordList struct {
	based  string
	kinds  [wordLevels]string // how its numbers are written, empty where it has none
	texts  [wordLevels]string // what they stand in, as in "%1.%2"
	starts [wordLevels]int
	begins bool // with its own numbers, once
}

func word(ctx context.Context, body []byte, p *page) error {
	a, err := unpack(ctx, body)
	if err != nil {
		return err
	}
	const main = "word/document.xml"
	doc, err := a.keep(main)
	if err != nil {
		return err
	}
	if doc == nil {
		return errors.New("it has no text part")
	}
	w := &wordFile{items: &items{page: p}, styles: map[string]wordStyle{}, lists: map[string]*wordList{}, counts: map[string]*[wordLevels]int{},
		said: map[string]map[string]*wordNote{}}
	if w.links, err = a.relations(main); err != nil {
		return err
	}
	for _, learn := range []func(*archive) error{w.learnStyles, w.learnLists, w.learnNotes} {
		if err := learn(a); err != nil {
			return err
		}
	}
	p.title = a.title()
	w.blocks(doc.at("body"))
	w.closeLists(0)
	return nil
}

// learnStyles learns which styles are headings: by their name, which is English in every
// language's Word, or by their outline level, their own or that of the style they are
// based on. A style can make a paragraph an item of a list, too.
func (w *wordFile) learnStyles(a *archive) error {
	n, err := a.part("word/styles.xml")
	if err != nil {
		return err
	}
	based := map[string]string{}
	for s := range n.all("style") {
		id, name := s.get("styleId"), strings.ToLower(s.at("name").get("val"))
		based[id] = s.at("basedOn").get("val")
		properties := s.at("pPr")
		style := wordStyle{
			list: properties.at("numPr", "numId").get("val"), depth: properties.at("numPr", "ilvl").get("val"),
			contents: strings.HasPrefix(name, "toc ") || name == "table of figures",
		}
		if level, err := strconv.Atoi(strings.TrimPrefix(name, "heading ")); err == nil && strings.HasPrefix(name, "heading ") {
			style.level = level
		} else if name == "title" {
			style.level = 1
		} else if level, err := strconv.Atoi(properties.at("outlineLvl").get("val")); err == nil && level < 9 {
			style.level = level + 1
		}
		w.styles[id] = style
	}
	for id, style := range w.styles {
		for from, steps := based[id], 0; from != "" && steps < 10; from, steps = based[from], steps+1 {
			style.level = cmp.Or(style.level, w.styles[from].level)
			if style.list == "" {
				style.list, style.depth = w.styles[from].list, cmp.Or(style.depth, w.styles[from].depth)
			}
		}
		w.styles[id] = style
	}
	return nil
}

// learnLists learns which lists are numbered, and from where.
func (w *wordFile) learnLists(a *archive) error {
	n, err := a.part("word/numbering.xml")
	if err != nil {
		return err
	}
	abstract := map[string]wordList{}
	for d := range n.all("abstractNum") {
		list := wordList{based: d.get("abstractNumId")}
		for l := range d.all("lvl") {
			at := levelOf(l.get("ilvl"))
			list.kinds[at], list.texts[at], list.starts[at] = wordNumerals(l.at("numFmt").get("val")), l.at("lvlText").get("val"), startOf(l.at("start"))
		}
		abstract[list.based] = list
	}
	for d := range n.all("num") {
		list := abstract[d.at("abstractNumId").get("val")]
		for o := range d.all("lvlOverride") {
			if start := o.at("startOverride"); start != nil {
				list.starts[levelOf(o.get("ilvl"))], list.begins = startOf(start), true
			}
		}
		w.lists[d.get("numId")] = &list
	}
	return nil
}

// wordNumerals is how the numbers of a list are written.
func wordNumerals(format string) string {
	switch format {
	case "", "none", "bullet":
		return ""
	case "lowerLetter":
		return "a"
	case "upperLetter":
		return "A"
	case "lowerRoman":
		return "i"
	case "upperRoman":
		return "I"
	}
	return "1"
}

func levelOf(text string) int {
	level, _ := strconv.Atoi(text)
	return min(max(level, 0), wordLevels-1)
}

// startOf is the number a list begins with, 1 when it does not say.
func startOf(n *node) int {
	if start, err := strconv.Atoi(n.get("val")); err == nil && start >= 0 {
		return start
	}
	return 1
}

// learnNotes learns what the notes say. Their links are those of parts of their own.
func (w *wordFile) learnNotes(a *archive) error {
	for _, kind := range []string{"footnote", "endnote"} {
		name := "word/" + kind + "s.xml"
		n, err := a.keep(name)
		if err != nil {
			return err
		}
		links, err := a.relations(name)
		if err != nil {
			return err
		}
		notes := map[string]*wordNote{}
		for note := range n.all(kind) {
			notes[note.get("id")] = &wordNote{note, links}
		}
		w.said[kind+"Reference"] = notes
	}
	return nil
}

// blocks writes the paragraphs and tables of a part, a cell or a field.
func (w *wordFile) blocks(n *node) {
	if n == nil {
		return
	}
	for _, k := range n.kids {
		if !w.Goes() {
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

// within is the same document, written to another page.
func (w *wordFile) within(p *page) *wordFile {
	inside := *w
	inside.items = &items{page: p}
	return &inside
}

func (w *wordFile) paragraph(n *node) {
	inside := w.within(w.another())
	inside.runs(n)
	text := strings.TrimSpace(inside.body.String())
	properties := n.at("pPr")
	style := w.styles[properties.at("pStyle").get("val")]
	level := style.level
	if own, err := strconv.Atoi(properties.at("outlineLvl").get("val")); err == nil && own < 9 {
		level = own + 1
	}
	list, depth := style.list, style.depth
	if own := properties.at("numPr"); own != nil {
		list, depth = cmp.Or(own.at("numId").get("val"), list), cmp.Or(own.at("ilvl").get("val"), depth)
	}
	at, number, numbered := levelOf(depth), unnumbered, w.lists[list]
	if numbered != nil && numbered.kinds[at] != "" {
		number = w.next(numbered, at)
	}
	switch {
	case text == "":
	case style.contents || level == 0 && (list == "" || list == "0"):
		w.items.paragraph(0, style.contents, text)
	case level > 0:
		label := w.another()
		if number != unnumbered {
			label.text(w.label(numbered, at))
		}
		w.items.paragraph(level, false, label.body.String()+text)
	default:
		w.item(at, number, text)
	}
}

// label is the number of a heading, with those it stands under where they are part of it.
func (w *wordFile) label(list *wordList, at int) string {
	text := list.texts[at]
	if len(text) > 100 {
		return ""
	}
	for i := range at + 1 {
		// A heading that has none above it is numbered as if it had.
		number := max(w.counts[list.based][i], list.starts[i])
		text = strings.ReplaceAll(text, "%"+strconv.Itoa(i+1), numeral(list.kinds[i], number))
	}
	return strings.TrimSpace(text) + " "
}

// next is the number of a list's next item on a level. Those below it begin again.
func (w *wordFile) next(list *wordList, level int) int {
	counts := w.counts[list.based]
	if counts == nil || list.begins {
		counts = &[wordLevels]int{}
		for i, start := range list.starts {
			counts[i] = start - 1
		}
		w.counts[list.based], list.begins = counts, false
	}
	counts[level]++
	for i := level + 1; i < wordLevels; i++ {
		counts[i] = list.starts[i] - 1
	}
	return counts[level]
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
				w.link(to.target)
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
	defer w.noted(n)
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
	w.lines(text)
	for i := len(ends) - 1; i >= 0; i-- {
		w.tag("</", ends[i], ">")
	}
}

// noted writes the notes that a run refers to.
func (w *wordFile) noted(n *node) {
	for _, k := range n.kids {
		if note := w.said[k.name][k.get("id")]; note != nil {
			w.note(func(p *page) {
				inside := w.within(p)
				inside.links = note.links
				inside.blocks(note.node)
				inside.closeLists(0)
			})
		}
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
			inside := w.within(w.another())
			inside.blocks(c)
			inside.closeLists(0)
			w.move(inside.body.String())
			w.tag("</", cell, ">")
		}
		w.tag("</tr>\n")
	}
	w.tag("</table>\n")
}
