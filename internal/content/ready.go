package content

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// What a page has for the eye, or for the ear, and a text has otherwise
// (docs/design/reading.md, Markdown). Each function goes through the page a fixed number
// of times.

// smallest is how many pixels wide and high an image is that shows something without a
// word about it, at least.
const smallest = 64

// dropIcons takes out the images that say nothing beside what is said, and leaves a space
// between the words they stood between.
func dropIcons(doc *html.Node) {
	var out, line []*html.Node // line are the images on a line that count only when they are alone on it
	words := false
	ends := func() {
		if words {
			out = append(out, line...)
		}
		line, words = nil, false
	}
	// size is how wide or how high an image says it is, unsized when it does not.
	const unsized = 1 << 30
	size := func(n *html.Node, key string) int {
		if is, err := strconv.Atoi(strings.TrimSuffix(attribute(n, key), "px")); err == nil {
			return is
		}
		return unsized
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			words = words || strings.ContainsFunc(n.Data, says)
			return
		}
		if n.DataAtom == atom.Img {
			if namesFile(attribute(n, "alt"), attribute(n, "src")) {
				setAttribute(n, "alt", "")
			}
			small := min(size(n, "width"), size(n, "height"))
			unsaid := strings.TrimSpace(attribute(n, "alt")) == ""
			switch {
			case small <= 1, unsaid && attribute(n, "aria-hidden") == "true":
				out = append(out, n)
			case !unsaid || !has(n, "alt") || within(n, atom.Figure):
			case small < smallest:
				out = append(out, n)
			case small == unsized:
				line = append(line, n)
			}
			return
		}
		if blocks[n.DataAtom] {
			ends()
			defer ends()
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(doc)
	ends()
	inPlace(out, " ")
}

// shortText is how many bytes a text has that is compared with the same one for the ear.
const shortText = 400

// sayOnce takes out what is said a second time: what is hidden from one who listens and
// stands beside the same for him, and the title of a link or an image that repeats it.
func sayOnce(b *Budget, doc *html.Node) {
	isHidden := func(n *html.Node) bool { return attribute(n, "aria-hidden") == "true" }
	var out []*html.Node
	for _, n := range matching(doc, isHidden) {
		if !b.Goes() {
			return
		}
		seen := textOf(n, shortText)
		if seen == "" || len(seen) > shortText || hasImage(n) {
			continue
		}
		for _, side := range []func(*html.Node) *html.Node{before, after} {
			next := nextTo(n, side)
			if next == nil || isHidden(next) {
				continue
			}
			heard := textOf(next, shortText)
			if len(heard) > shortText {
				continue
			}
			behind, begins := strings.CutPrefix(heard, seen)
			ahead, ends := strings.CutSuffix(heard, seen)
			first, _ := edges(behind)
			_, last := edges(ahead)
			if begins && !says(first) || ends && !says(last) || compact(next) == compact(n) {
				out = append(out, n)
				break
			}
		}
	}
	remove(out)
	for n := range doc.Descendants() {
		if title := attribute(n, "title"); title != "" && (n.DataAtom == atom.A || n.DataAtom == atom.Img) {
			if !b.Goes() {
				return
			}
			if strings.EqualFold(title, attribute(n, "alt")) || strings.EqualFold(title, textOf(n, len(title))) {
				n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "title" })
			}
		}
	}
}

// linkLines moves a link that is around several blocks onto one line of them, which is all
// that a link in Markdown can hold: that of a heading, else the first one with words, else
// the first with an image.
func linkLines(doc *html.Node) {
	for _, link := range matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.A && has(n, "href") }) {
		tall := map[*html.Node]bool{} // what is a block or holds one
		var walk func(*html.Node) bool
		walk = func(n *html.Node) bool {
			is := blocks[n.DataAtom] && n.DataAtom != atom.Br
			for c := range n.ChildNodes() {
				is = walk(c) || is
			}
			if is {
				tall[n] = true
			}
			return is
		}
		if !walk(link) {
			continue
		}
		var first, last *html.Node
		for _, title := range matching(link, isHeading) {
			if first, last = lineIn(title, tall, hasWords); first != nil {
				break
			}
		}
		if first == nil {
			first, last = lineIn(link, tall, hasWords)
		}
		if first == nil {
			first, last = lineIn(link, tall, shows)
		}
		if first == nil {
			continue
		}
		moved := &html.Node{Type: html.ElementNode, DataAtom: atom.A, Data: "a", Attr: link.Attr}
		holder, end := first.Parent, last.NextSibling
		for c := first; c != end; c = first {
			first = c.NextSibling
			holder.RemoveChild(c)
			moved.AppendChild(c)
		}
		holder.InsertBefore(moved, end)
		becomes(link, atom.Div)
	}
}

// lineIn is the first line within an element that holds something, from its first node to
// its last.
func lineIn(n *html.Node, tall map[*html.Node]bool, holds func(*html.Node) bool) (first, last *html.Node) {
	held := false
	for c := range n.ChildNodes() {
		if !tall[c] {
			if first == nil {
				first = c
			}
			last, held = c, held || holds(c)
			continue
		}
		if held {
			return first, last
		}
		if first, last := lineIn(c, tall, holds); first != nil {
			return first, last
		}
		first, last = nil, nil
	}
	if held {
		return first, last
	}
	return nil, nil
}

func hasWords(n *html.Node) bool {
	if n.Type == html.TextNode {
		return strings.ContainsFunc(n.Data, says)
	}
	for c := range n.ChildNodes() {
		if hasWords(c) {
			return true
		}
	}
	return false
}

var (
	raised  = signs("0123456789+-−=()ni", "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁻⁼⁽⁾ⁿⁱ")
	lowered = signs("0123456789+-−=()ni", "₀₁₂₃₄₅₆₇₈₉₊₋₋₌₍₎ₙᵢ")
)

func signs(from, to string) map[rune]rune {
	out, with := map[rune]rune{',': ',', '–': '–', ' ': ' '}, []rune(to)
	for i, r := range []rune(from) {
		out[r] = with[i]
	}
	return out
}

// raiseNumbers writes the numbers that are raised or lowered with the characters for
// them: 10⁶ is no 106.
func raiseNumbers(doc *html.Node) {
	for _, n := range matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.Sup || n.DataAtom == atom.Sub }) {
		text := n.FirstChild
		if text == nil || text.Type != html.TextNode || text.NextSibling != nil || within(n, atom.Code, atom.Kbd, atom.Samp) {
			continue
		}
		as := raised
		if n.DataAtom == atom.Sub {
			as = lowered
		}
		said := strings.TrimSpace(text.Data)
		if strings.ContainsFunc(said, func(r rune) bool { return as[r] == 0 }) || !strings.ContainsFunc(said, says) {
			continue
		}
		text.Data = strings.Map(func(r rune) rune { return as[r] }, said)
	}
}

// heard are the class names of what is there for one who listens alone.
var heard = []string{"sr-only", "visually-hidden", "visuallyhidden", "screen-reader-text", "screen-reader-only"}

// unspaced are the scripts that have no space between two words.
var unspaced = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}

// spaceApart puts a space between two links or buttons that touch, and between words that
// are seen and those that are heard alone: a page has the distance in its style.
func spaceApart(doc *html.Node) {
	last := ' '                                // the last character on the line
	ended, begun, apart := false, false, false // what was passed since: the end of a link, the beginning of one, a bound of what is only heard
	texts := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			if n.Data == "" {
				return
			}
			first, end := edges(n.Data)
			if (ended && begun || apart) && (says(last) || strings.ContainsRune(`.,;:!?)]"'%`, last)) && (says(first) || unicode.Is(unicode.Sc, first) || first == '(') &&
				!unicode.In(last, unspaced...) && !unicode.In(first, unspaced...) {
				n.Data = " " + n.Data
			}
			last, ended, begun, apart = end, false, false, false
			texts++
			return
		case blocks[n.DataAtom], n.DataAtom == atom.Img:
			last = ' '
			defer func() { last = ' ' }()
		}
		link := n.DataAtom == atom.A || isControl(n)
		alone := slices.ContainsFunc(classes(n), func(c string) bool { return slices.Contains(heard, c) })
		begun, apart = begun || link, apart || alone
		had := texts
		for c := range n.ChildNodes() {
			walk(c)
		}
		if link {
			ended, begun = ended || texts > had, false
		}
		apart = apart || alone
	}
	walk(doc)
}

// edges are the first and the last character of a text.
func edges(text string) (first, last rune) {
	for _, first = range text {
		break
	}
	for _, last = range text[max(0, strings.LastIndexFunc(text, func(rune) bool { return true })):] {
	}
	return first, last
}
