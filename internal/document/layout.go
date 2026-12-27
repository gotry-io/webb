package document

import (
	"bytes"
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium/responses"
)

// A box is where something stands on a page, in points from its lower left corner.
type box struct{ left, top, right, bottom float64 }

func (b box) height() float64 { return b.top - b.bottom }

func (b box) join(o box) box {
	return box{min(b.left, o.left), max(b.top, o.top), max(b.right, o.right), min(b.bottom, o.bottom)}
}

// beside reports whether two boxes are at the same height, by more than half of the
// lower one.
func (b box) beside(o box) bool {
	return min(b.top, o.top)-max(b.bottom, o.bottom) > min(b.height(), o.height())/2
}

// A piece is a run of text in one font.
type piece struct {
	box
	text               string
	size               float64
	bold, italic, code bool
	to                 string // the address it links to
}

// A pdfLink is where a page links to an address.
type pdfLink struct {
	box
	to string
}

var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st",
	"\u00a0", " ", "\u00ad", "", "\ufeff", "", "\u200b", "", "\r", " ", "\n", " ", "\t", " ")

// divided marks a word that PDFium found divided at the end of a line.
const divided = "\x02"

// clean leaves out what is no letter.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || r == '\ufffe' || r < ' ' && string(r) != divided {
			return -1
		}
		return r
	}, ligatures.Replace(text))
}

// pieceOf is a piece at a place in a font, without its text.
func pieceOf(at box, font *responses.FontInformation) piece {
	p := piece{box: at, size: at.height()}
	if font != nil {
		if font.RenderedSize > 0 {
			p.size = font.RenderedSize
		}
		name := strings.ToLower(font.Name)
		p.bold = font.Weight >= 600 || strings.Contains(name, "bold") || strings.Contains(name, "black") || strings.Contains(name, "heavy")
		p.italic = font.Flags&(1<<6) != 0 || strings.Contains(name, "italic") || strings.Contains(name, "oblique")
		p.code = font.Flags&1 != 0 || strings.Contains(name, "mono") || strings.Contains(name, "courier")
	}
	return p
}

// aCell is the least gap between the cells of a table, in sizes of their letters, and
// aSpace the least that may be one where every row leaves it. A justified line may have
// such gaps too: a table needs them in the same places.
const (
	aCell  = 1.0
	aSpace = 0.6
)

// holds reports whether the middle of a letter is in a box, or as near to it as slack.
func (b box) holds(l box, slack float64) bool {
	x, y := (l.left+l.right)/2, (l.top+l.bottom)/2
	return x > b.left-slack && x < b.right+slack && y > b.bottom-slack && y < b.top+slack
}

// apart makes the pieces of a page from its letters: PDFium's pieces are lines in one
// font, whatever the gaps and links in them, and hold what stands at their edges twice.
func apart(ctx context.Context, lines []piece, letters []*responses.GetPageTextStructuredChar, links []pdfLink) []piece {
	var out []piece
	var text []byte // of the last piece
	end := func() {
		if n := len(out); n > 0 {
			out[n-1].text, text = string(text), text[:0]
		}
	}
	at, space, from := 0, false, -1
	for _, c := range letters {
		if ctx.Err() != nil {
			break
		}
		l, letter := boxOf(c.PointPosition), clean(c.Text)
		if strings.TrimSpace(letter) == "" {
			space = space || c.Text == " " || c.Text == "\u00a0" // rather than a line's end
			continue
		}
		// The letters come in the order of the lines, but for a few.
		i := at
		for i < len(lines) && i < at+8 && !lines[i].holds(l, 1) {
			i++
		}
		if i == len(lines) || i == at+8 {
			if i = slices.IndexFunc(lines, func(p piece) bool { return p.holds(l, 1) }); i < 0 {
				continue
			}
		}
		at = i
		if space && len(out) > 0 {
			text = append(text, ' ')
		}
		to := ""
		if n := slices.IndexFunc(links, func(k pdfLink) bool { return k.holds(l, 0) }); n >= 0 {
			to = links[n].to
		}
		if n := len(out); from != i || to != out[n-1].to || l.left-out[n-1].right > aSpace*lines[i].size {
			end()
			p := lines[i]
			p.box, p.to = box{l.left, p.top, l.right, p.bottom}, to
			out, from = append(out, p), i
		}
		text = append(text, letter...)
		last := &out[len(out)-1]
		last.right, space = max(last.right, l.right), false
	}
	end()
	return out
}

// A row is what stands at one height, side by side: a line of text, or the cells of a
// table.
type row struct {
	box
	page  int
	cells []cell
	size  float64 // of most of its letters
}

type cell struct {
	box
	pieces []piece
}

func (c *cell) text() string {
	var b strings.Builder
	for _, p := range c.pieces {
		b.WriteString(p.text)
	}
	return b.String()
}

func (r *row) text() string {
	var parts []string
	for i := range r.cells {
		parts = append(parts, strings.TrimSpace(r.cells[i].text()))
	}
	return strings.Join(parts, " ")
}

// every reports whether all letters of a row are so.
func (r *row) every(is func(piece) bool) bool {
	for _, c := range r.cells {
		for _, p := range c.pieces {
			if strings.TrimSpace(p.text) != "" && !is(p) {
				return false
			}
		}
	}
	return true
}

// rows puts a page's pieces into rows, in the order the page draws them.
func rows(page int, pieces []piece) []row {
	var out []row
	for _, p := range pieces {
		// What runs up or down the page is a stamp in its margin or a chart's axis.
		if len([]rune(strings.TrimSpace(p.text))) > 3 && p.height() > 3*p.size && p.height() > p.right-p.left {
			continue
		}
		if strings.TrimSpace(p.text) == "" {
			// A piece of space parts the words around it, wherever it stands.
			if n := len(out); n > 0 && p.beside(out[n-1].box) {
				c := &out[n-1].cells[len(out[n-1].cells)-1]
				if t := &c.pieces[len(c.pieces)-1]; !strings.HasSuffix(t.text, " ") {
					t.text += " "
				}
			}
			continue
		}
		n := len(out)
		if n == 0 || !p.beside(out[n-1].box) || p.left < out[n-1].right-p.size {
			out = append(out, row{box: p.box, page: page, cells: []cell{{box: p.box, pieces: []piece{p}}}})
			continue
		}
		r := &out[n-1]
		c := &r.cells[len(r.cells)-1]
		last := &c.pieces[len(c.pieces)-1]
		gap, em := p.left-last.right, max(p.size, last.size)
		if gap > aCell*em {
			r.cells = append(r.cells, cell{box: p.box, pieces: []piece{p}})
		} else {
			if gap > aSpace*em && !strings.HasSuffix(last.text, " ") && !wide(lastRune(last.text)) && !wide([]rune(p.text)[0]) {
				last.text += " "
			}
			c.pieces, c.box = append(c.pieces, p), c.join(p.box)
		}
		r.box = r.join(p.box)
	}
	for i := range out {
		// The sign or number of a list's item stands apart from its text.
		if cells := out[i].cells; len(cells) == 2 && sign.MatchString(cells[0].text()) {
			t := &cells[0].pieces[len(cells[0].pieces)-1]
			if t.text = strings.TrimSpace(t.text) + " "; t.text == "o " {
				t.text = "• " // Word's sign for a list within a list
			}
			out[i].cells = []cell{{box: cells[0].join(cells[1].box), pieces: append(cells[0].pieces, cells[1].pieces...)}}
		}
		sizes := map[float64]int{}
		for _, c := range out[i].cells {
			for _, p := range c.pieces {
				sizes[p.size] += len(strings.TrimSpace(p.text))
			}
		}
		out[i].size = commonest(sizes)
		out[i].raise()
	}
	return out
}

var raised = map[rune]rune{'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴', '5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '(': '⁽', ')': '⁾', 'n': 'ⁿ', 'i': 'ⁱ'}

// raise writes small numbers that stand above the line as such: 10²⁰ is not 1020.
func (r *row) raise() {
	base := math.Inf(1)
	for _, c := range r.cells {
		for _, p := range c.pieces {
			if p.size == r.size {
				base = min(base, p.bottom)
			}
		}
	}
	for _, c := range r.cells {
		for i, p := range c.pieces {
			text := strings.TrimSpace(p.text)
			if p.size > 0.85*r.size || p.bottom < base+0.2*r.size || strings.ContainsFunc(text, func(l rune) bool { return raised[l] == 0 }) {
				continue
			}
			c.pieces[i].text = strings.Map(func(l rune) rune { return cmp.Or(raised[l], l) }, p.text)
		}
	}
}

// commonest is the size of most letters, the larger of two that are as common.
func commonest(sizes map[float64]int) float64 {
	best, most := 0.0, 0
	for size, n := range sizes {
		if n > most || (n == most && size > best) {
			best, most = size, n
		}
	}
	return best
}

var digits = regexp.MustCompile(`\d+`)

// unframed leaves out what stands at the same height at the top or the bottom of most
// pages, numbers aside.
func unframed(pages [][]row) [][]row {
	if len(pages) < 3 {
		return pages
	}
	type place struct {
		text string
		at   int
	}
	placeOf := func(r *row) place {
		return place{digits.ReplaceAllString(r.text(), "#"), int(math.Round(r.bottom / 6))}
	}
	// edges are a page's highest and lowest rows.
	edges := func(rows []row) []int {
		order := make([]int, len(rows))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rows[b].bottom, rows[a].bottom) })
		if len(order) <= 6 {
			return order
		}
		return append(order[:3:3], order[len(order)-3:]...)
	}
	seen := map[place]int{}
	for _, rows := range pages {
		here := map[place]bool{}
		for _, i := range edges(rows) {
			here[placeOf(&rows[i])] = true
		}
		for p := range here {
			seen[p]++
		}
	}
	// Left and right pages may differ, so a third of them is most.
	least := max(3, len(pages)/3)
	if len(pages) < 6 {
		least = max(2, len(pages)-1)
	}
	out := make([][]row, len(pages))
	for n, rows := range pages {
		drop := map[int]bool{}
		for _, i := range edges(rows) {
			drop[i] = seen[placeOf(&rows[i])] >= least
		}
		for i, r := range rows {
			if !drop[i] {
				out[n] = append(out[n], r)
			}
		}
	}
	return out
}

// write turns a PDF's pages into HTML, the first of them with its number in the document.
func write(pages [][]piece, first int, marks bool, p *page) {
	split := make([][]row, len(pages))
	sizes := map[float64]int{}
	for i := range pages {
		split[i] = rows(i, pages[i])
	}
	split = unframed(split)
	for _, rows := range split {
		for _, r := range rows {
			sizes[math.Round(r.size*2)/2] += len(r.text())
		}
	}
	pitches := map[float64]int{}
	for _, rows := range split {
		for i := 1; i < len(rows); i++ {
			if pitch := (rows[i-1].bottom - rows[i].bottom) / rows[i].size; pitch > 0.8 && pitch < 2.5 {
				pitches[math.Round(pitch*20)/20] += len(rows[i].text())
			}
		}
	}
	w := &writer{page: p, usual: commonest(sizes), pitch: cmp.Or(commonest(pitches), 1.2)}
	w.learnHeadings(sizes)
	for i, rows := range split {
		if marks && first+i > 1 && len(rows) > 0 {
			w.turned = first + i
		}
		w.write(rows)
	}
	w.turned = 0
	w.end()
	w.closeList()
}

// A writer writes rows as paragraphs, headings, lists and tables.
type writer struct {
	*page
	usual  float64         // the size of most of the text
	pitch  float64         // the usual distance of two lines, in sizes of their letters
	levels map[float64]int // heading levels by size

	open  string // the element being written, empty for none
	last  row    // the row written before
	left  float64
	right float64
	list  string // the list that is open
	above int    // the level of the last heading that is larger than the text
	parts [6]int // the levels of the last numbered headings, by how deep their numbers are
	line  []piece

	turned int // the page that began since the last mark, 0 for none
}

// learnHeadings gives the sizes larger than the usual one their levels.
func (w *writer) learnHeadings(sizes map[float64]int) {
	w.levels = map[float64]int{}
	var larger []float64
	for size := range sizes {
		if size >= w.usual*1.12 {
			larger = append(larger, size)
		}
	}
	slices.SortFunc(larger, func(a, b float64) int { return cmp.Compare(b, a) })
	level, from := 0, 0.0
	for _, size := range larger {
		// Sizes that a reader takes for the same are of one level.
		if level == 0 || size < from*0.93 {
			level, from = min(level+1, 5), size
		}
		w.levels[size] = level
	}
}

var (
	bullet   = regexp.MustCompile(`^\s*[•◦▪‣●○■□–∙·*\x{f0b7}\x{f0a7}-]\s+[^\s•◦▪‣●○■□–∙·*-]`)
	marker   = regexp.MustCompile(`^\s*([•◦▪‣●○■□–∙·*\x{f0b7}\x{f0a7}-]|\d{1,3}[.)])\s+`)
	sign     = regexp.MustCompile(`^\s*([o•◦▪‣●○■□–∙·*\x{f0b7}\x{f0a7}-]|\d{1,3}[.)])\s*$`)
	numbered = regexp.MustCompile(`^\s*(\d{1,3})[.)]\s+\S`)
	ends     = regexp.MustCompile(`[.!?:;。！？：；]["'”’)\]]*\s*$`)
)

const maxHeading = 200 // letters

// heads reports whether a row is a heading's.
func (w *writer) heads(r *row) bool {
	text := strings.TrimSpace(r.text())
	// A section's number stands as far from its title as a cell from the next.
	one := len(r.cells) == 1 || len(r.cells) == 2 && section.MatchString(r.cells[0].text()+" ")
	if !one || len(text) > maxHeading || strings.IndexFunc(text, unicode.IsLetter) < 0 || bullet.MatchString(text) {
		return false
	}
	return w.levels[math.Round(r.size*2)/2] > 0 || len(text) < 100 && r.size >= w.usual*0.95 && !ends.MatchString(text) && r.every(func(p piece) bool { return p.bold })
}

// level is the level a row has as a heading, 0 when it is none.
func (w *writer) level(r *row) int {
	if !w.heads(r) {
		return 0
	}
	text := strings.TrimSpace(r.text())
	level := w.levels[math.Round(r.size*2)/2]
	if level > 0 {
		w.above = level
	} else {
		level = w.above + 1
	}
	// "3.2" is below "3", whatever they look like.
	if n := section.FindString(text); n != "" {
		depth := min(strings.Count(strings.TrimRight(n, ". "), "."), len(w.parts)-1)
		if depth > 0 && w.parts[depth-1] > 0 {
			level = w.parts[depth-1] + 1
		}
		w.parts[depth] = level
	}
	return min(level, 6)
}

var section = regexp.MustCompile(`^\d{1,2}(\.\d{1,2})*\.?\s`)

func (w *writer) write(rows []row) {
	for i := 0; i < len(rows) && w.Goes(); {
		if n := w.grid(rows[i:]); n > 0 {
			i += n
			continue
		}
		w.add(rows[i])
		i++
	}
}

// add writes a row of text, going on with the element that is open when it belongs to it.
func (w *writer) add(r row) {
	level := w.level(&r)
	kind := "p"
	switch text := r.text(); {
	case level > 0:
		kind = "h" + strconv.Itoa(level)
	case bullet.MatchString(text):
		kind = "ul"
	case numbered.MatchString(text):
		kind = "ol"
	case r.every(func(p piece) bool { return p.code }):
		kind = "pre"
	}
	if w.goesOn(&r, kind) {
		w.join()
	} else {
		w.start(kind, &r)
	}
	for i, c := range r.cells {
		if n := len(w.line); i > 0 && n > 0 && !strings.HasSuffix(w.line[n-1].text, " ") {
			w.line[n-1].text += " "
		}
		w.line = append(w.line, c.pieces...)
	}
	w.last, w.right = r, max(w.right, r.right)
}

// goesOn reports whether a row goes on with the element that is open.
func (w *writer) goesOn(r *row, kind string) bool {
	if w.open == "" || len(w.line) == 0 {
		return false
	}
	pitch := w.last.bottom - r.bottom
	near := r.page == w.last.page && pitch > 0 && pitch < 1.3*w.pitch*max(r.size, w.last.size)
	alike := math.Abs(r.size-w.last.size) < 0.7
	switch {
	case w.open[0] == 'h':
		return kind == w.open && near && alike
	case kind[0] == 'h' || kind == "ul" || kind == "ol":
		return false
	case w.open == "pre" || kind == "pre":
		return w.open == kind && (near || r.page == w.last.page && pitch > 0 && pitch < 3*r.size)
	case !alike:
		return false
	case near:
		// A line further in than those before it begins a paragraph, unless the one before
		// it ran to the end of its column, as within a hanging point.
		return w.open != "p" || r.left < w.left+0.8*r.size || !ends.MatchString(w.last.text()) && w.last.right > w.right-3*r.size
	}
	// The text goes on in the next column or on the next page when a sentence does.
	first := []rune(strings.TrimSpace(r.text()))
	elsewhere := r.page == w.last.page && pitch <= 0 || r.page == w.last.page+1
	return elsewhere && !ends.MatchString(w.last.text()) && len(first) > 0 && unicode.IsLower(first[0])
}

// join readies the open element for its next line.
func (w *writer) join() {
	t := &w.line[len(w.line)-1]
	if w.open == "pre" {
		t.text += "\n"
		return
	}
	text := strings.TrimRight(t.text, " ")
	switch {
	case strings.HasSuffix(text, divided):
		t.text = strings.TrimSuffix(text, divided) + "\x00" // decided with what follows
	case len(text) > 2 && strings.HasSuffix(text, "-") && text[len(text)-2] != ' ' && text[len(text)-2] != '-':
		t.text = strings.TrimSuffix(text, "-") + "\x00"
	case text != "" && !wide(lastRune(text)):
		t.text = text + " "
	default:
		t.text = text
	}
}

// wide reports whether a letter is of a script that sets no spaces between words.
func wide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || (r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xff60)
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func (w *writer) start(kind string, r *row) {
	w.end()
	if kind != w.list && w.list != "" {
		w.tag("</", w.list, ">\n")
		w.list = ""
	}
	w.open, w.left, w.right = kind, r.left, r.right
}

// mark says that a page began, where an element ends: what goes on from the page before
// is read with that one. The element is the one that DPUB-ARIA has for it.
func (w *writer) mark() {
	if w.turned > 0 {
		w.tag(`<span role="doc-pagebreak" aria-label="`, strconv.Itoa(w.turned), `"></span>`)
		w.turned = 0
	}
}

// end writes the open element.
func (w *writer) end() {
	defer w.mark()
	if w.open == "" || len(w.line) == 0 {
		w.closeList()
		return
	}
	kind, line := w.open, w.line
	w.open, w.line = "", nil
	switch kind {
	case "pre":
		w.closeList()
		w.tag("<pre><code>")
		for _, p := range line {
			w.text(strings.ReplaceAll(p.text, divided, "-"))
		}
		w.tag("</code></pre>\n")
	case "ul", "ol":
		if w.list == "" {
			w.tag("<", kind)
			if kind == "ol" {
				n := numbered.FindStringSubmatch(textOfPieces(line))
				if n != nil {
					w.tag(` start="`, n[1], `"`)
				}
			}
			w.tag(">")
			w.list = kind
		}
		w.tag("<li>")
		w.inline(unmarked(line), true)
		if w.turned > 0 {
			w.tag(" ")
			w.mark() // between two items it would end the list
		}
		w.tag("</li>\n")
		return
	default:
		w.closeList()
		if text := strings.TrimSpace(textOfPieces(line)); kind != "p" && len(text) > 120 && ends.MatchString(text) {
			kind = "p" // large print, not a heading
		}
		w.tag("<", kind, ">")
		w.inline(line, kind == "p")
		w.tag("</", kind, ">\n")
	}
}

func (w *writer) closeList() {
	if w.list != "" && (w.open == "" || w.open != w.list) {
		w.tag("</", w.list, ">\n")
		w.list = ""
	}
}

func textOfPieces(line []piece) string {
	var b strings.Builder
	for _, p := range line {
		b.WriteString(p.text)
	}
	return b.String()
}

// unmarked takes a list item's sign or number off its pieces.
func unmarked(line []piece) []piece {
	n := len(marker.FindString(textOfPieces(line)))
	for i := range line {
		if n < len(line[i].text) {
			line[i].text = line[i].text[n:]
			return line[i:]
		}
		n -= len(line[i].text)
	}
	return nil
}

// inline writes pieces with their links and, when asked, their emphasis.
func (w *writer) inline(line []piece, emphasis bool) {
	// What is set wholly in one style is not emphasized by it.
	all := func(is func(piece) bool) bool {
		return !slices.ContainsFunc(line, func(p piece) bool { return strings.TrimSpace(p.text) != "" && !is(p) })
	}
	bold := emphasis && !all(func(p piece) bool { return p.bold })
	italic := emphasis && !all(func(p piece) bool { return p.italic })
	// Pieces of one style are one.
	type run struct {
		piece
		text []byte
	}
	var runs []run
	for _, p := range line {
		says := strings.IndexFunc(p.text, unicode.IsLetter) >= 0
		p.bold, p.italic = p.bold && bold && says, p.italic && italic && says
		if n := len(runs); n > 0 {
			last := &runs[n-1]
			last.text = meet(last.text, p.text)
			if last.bold == p.bold && last.italic == p.italic && last.to == p.to || strings.TrimSpace(p.text) == "" {
				last.text = append(last.text, p.text...)
				continue
			}
		}
		runs = append(runs, run{p, []byte(p.text)})
	}
	for i, p := range runs {
		text := strings.ReplaceAll(strings.ReplaceAll(string(p.text), divided, "-"), "\x00", "-")
		if i == 0 {
			text = strings.TrimLeft(text, " ")
		}
		if i == len(runs)-1 {
			text = strings.TrimRight(text, " ")
		}
		core := strings.TrimSpace(text)
		if core == "" {
			w.text(text)
			continue
		}
		at := strings.Index(text, core)
		w.text(text[:at])
		var closing string
		if p.to != "" {
			w.tag(`<a href="`)
			w.text(p.to)
			w.tag(`">`)
			closing = "</a>"
		}
		if p.bold {
			w.tag("<strong>")
			closing = "</strong>" + closing
		}
		if p.italic {
			w.tag("<em>")
			closing = "</em>" + closing
		}
		w.text(core)
		w.tag(closing)
		w.text(text[at+len(core):])
	}
}

var compound = regexp.MustCompile(`^\p{Ll}+-\p{L}`)

// maxWord is how far back the start of a word is looked for, in bytes.
const maxWord = 1_000

// meet readies a text for the one that follows it, when it may end in a word that a
// line's end divided: the hyphen goes when the word goes on in lower case, unless it is
// one of several in a compound, as in "state-of-the-art".
func meet(a []byte, b string) []byte {
	if !bytes.HasSuffix(a, []byte("\x00")) {
		return a
	}
	a = a[:len(a)-1]
	word := a[max(len(a)-maxWord, 0):] // a text without a space can be as long as the page
	word = word[bytes.LastIndexByte(word, ' ')+1:]
	if first, _ := utf8.DecodeRuneInString(b); unicode.IsLower(first) && !bytes.Contains(word, []byte("-")) && !compound.MatchString(b) {
		return a
	}
	return append(a, '-')
}

var number = regexp.MustCompile(`^[\s\d.,%$€£¥+±()–−-]*\d[\s\d.,%$€£¥+±()–−-]*$`)

// The largest table of one page.
const (
	maxRows    = 500
	maxColumns = 100
)

// grid writes a table when rows begin one, and returns how many rows it has.
func (w *writer) grid(rows []row) int {
	if len(rows[0].cells) < 2 {
		return 0
	}
	// The table's rows are those of several cells, and single cells that go on with one.
	n, several := 0, 0
	for i := range rows[:min(len(rows), maxRows)] {
		r := &rows[i]
		if i > 0 {
			if pitch := rows[i-1].bottom - r.bottom; r.page != rows[i-1].page || pitch <= 0 || pitch > 4*max(r.size, w.usual) {
				break
			}
		}
		if w.heads(r) && r.size > w.usual*1.05 || section.MatchString(r.text()) && w.heads(r) {
			break
		}
		if len(r.cells) > 1 {
			n, several = i+1, several+1
		} else if i-n >= 3 {
			break
		}
	}
	if n == 0 {
		return 0
	}
	rows = w.parted(rows[:n])
	columns := columnsOf(rows)
	// A line of text that runs across the columns ends the table.
	for i := range rows {
		if slices.ContainsFunc(rows[i].cells, func(c cell) bool {
			return w.Goes() && len(c.text()) > 60 && across(columns, c.box) > 1 && !number.MatchString(c.text())
		}) {
			if rows = rows[:i]; i == 0 {
				return 0
			}
			columns = columnsOf(rows)
			break
		}
	}
	n, several = len(rows), 0
	letters, cells := 0, 0
	for _, r := range rows {
		if len(r.cells) > 1 {
			several++
		}
		for _, c := range r.cells {
			letters, cells = letters+len(strings.TrimSpace(c.text())), cells+1
		}
	}
	if len(columns) < 2 || len(columns) > maxColumns || several < 3 && (several < 2 || len(rows[0].cells) < 3) {
		return 0
	}
	in := func(c cell) int {
		best, most := 0, math.Inf(-1)
		for i, o := range columns {
			if shared := min(c.right, o.right) - max(c.left, o.left); shared > most {
				best, most = i, shared
			}
		}
		return best
	}
	if letters/cells > 40 {
		// Columns of text that a page draws line by line are read one after the other.
		for i := range columns {
			for _, r := range rows {
				one := row{page: r.page, size: r.size, box: r.box}
				for _, c := range r.cells {
					if in(c) == i {
						one.cells = append(one.cells, c)
						one.left, one.right = c.left, c.right
					}
				}
				if len(one.cells) > 0 {
					w.add(one)
				}
			}
		}
		return n
	}
	var out [][][]string // what stands in each cell
	for i := range rows {
		r := &rows[i]
		fresh := len(out) == 0 || len(r.cells) > 1 && in(r.cells[0]) == 0
		if len(r.cells) == 1 && in(r.cells[0]) == 0 && i > 0 && rows[i-1].bottom-r.bottom > 1.5*r.size {
			fresh = true
		}
		if !fresh && len(r.cells) > 1 {
			// Numbers are not the rest of what stands above them.
			fresh = !slices.ContainsFunc(r.cells, func(c cell) bool { return !number.MatchString(c.text()) })
		}
		if fresh {
			out = append(out, make([][]string, len(columns)))
		}
		to := out[len(out)-1]
		for _, c := range r.cells {
			at := in(c)
			to[at] = append(to[at], strings.TrimSpace(strings.ReplaceAll(c.text(), divided, "-")))
		}
	}
	table := make([][]string, len(out))
	for i := range out {
		for _, parts := range out[i] {
			table[i] = append(table[i], strings.Join(parts, " "))
		}
	}
	w.end()
	w.closeList()
	w.table(table)
	w.last = row{}
	return n
}

// columnsOf are the columns of a table: what the cells of its fullest rows leave gaps
// between. Others may have cells that span several.
func columnsOf(rows []row) []box {
	most := 0
	for _, r := range rows {
		most = max(most, len(r.cells))
	}
	var cells []box
	for _, r := range rows {
		if len(r.cells) == most {
			for _, c := range r.cells {
				cells = append(cells, c.box)
			}
		}
	}
	return merged(cells)
}

// merged joins the boxes that stand above one another, from left to right.
func merged(boxes []box) []box {
	slices.SortFunc(boxes, func(a, b box) int { return cmp.Compare(a.left, b.left) })
	var out []box
	for _, b := range boxes {
		if n := len(out); n > 0 && b.left < out[n-1].right {
			out[n-1] = out[n-1].join(b)
		} else {
			out = append(out, b)
		}
	}
	return out
}

// across counts the columns that something stands on.
func across(columns []box, b box) int {
	n := 0
	for _, c := range columns {
		if min(c.right, b.right)-max(c.left, b.left) > 0 {
			n++
		}
	}
	return n
}

// parted splits the cells of a table where all of its rows leave a gap, if only a narrow
// one: the columns of a dense table stand closer than aCell.
func (w *writer) parted(rows []row) []row {
	var pieces, spaces []box // the spaces are those of cells, wide enough to part them
	for _, r := range rows {
		for _, c := range r.cells {
			for i, p := range c.pieces {
				pieces = append(pieces, p.box)
				if i > 0 && p.left-c.pieces[i-1].right > aSpace*r.size {
					spaces = append(spaces, box{left: c.pieces[i-1].right, right: p.left})
				}
			}
		}
	}
	spaces = merged(spaces)
	// A gap parts columns when three rows go on after it, one of them after such a space.
	var gaps []float64
	stands := merged(pieces)
	for i := 1; i < len(stands) && w.Goes(); i++ {
		x, n := (stands[i-1].right+stands[i].left)/2, 0
		if !slices.ContainsFunc(spaces, func(s box) bool { return s.left <= x && x <= s.right }) {
			continue
		}
		for _, r := range rows {
			if r.left < x && x < r.right {
				n++
			}
		}
		if n >= 3 {
			gaps = append(gaps, x)
		}
	}
	if len(gaps) == 0 {
		return rows
	}
	out := slices.Clone(rows)
	for i := range out {
		var cells []cell
		for _, c := range out[i].cells {
			for j, p := range c.pieces {
				if j > 0 {
					next, _ := slices.BinarySearch(gaps, c.pieces[j-1].right)
					if next == len(gaps) || gaps[next] > p.left {
						last := &cells[len(cells)-1]
						last.pieces, last.box = append(last.pieces, p), last.join(p.box)
						continue
					}
				}
				cells = append(cells, cell{box: p.box, pieces: []piece{p}})
			}
		}
		out[i].cells = cells
	}
	return out
}
