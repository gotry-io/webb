package content

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Strong, emphasized and struck text (docs/design/reading.md, Emphasis). In a page they are
// elements, which may be around anything. In Markdown they are signs in a line, which count
// only beside certain characters.

// A format is what a text is written as.
type format byte

const (
	struck format = 1 << iota
	strong
	emphasized

	allFormats = struck | strong | emphasized
)

var formats = map[atom.Atom]format{atom.S: struck, atom.Strike: struck, atom.Del: struck, atom.B: strong, atom.Strong: strong, atom.I: emphasized, atom.Em: emphasized}

// These characters stand for the signs until all is written: no text holds them (chars.Clean).
const (
	strongSign     = '\x05'
	emphasizedSign = '\x06'
	struckSign     = '\x0e'
)

var signOf = map[format]string{struck: string(struckSign), strong: string(strongSign), emphasized: string(emphasizedSign)}

// A piece is what stands in a line between two places for a sign: a part of a text, or an
// element that is written as one, such as a link.
type piece struct {
	node        *html.Node
	from, to    int // the part of the text
	as          format
	first, last rune      // of what is seen of it in the Markdown
	apart       bool      // a space stands before it
	mute        bool      // it has no words, such as an image
	within      [][]piece // the lines of a link
}

// emphasize writes strong, emphasized and struck texts with signs, where Markdown takes them
// for such and nowhere else. The elements become ones that mean nothing. It goes through a
// page once, and once through each of its lines for each format.
func emphasize(root *html.Node) {
	var lines [][]piece // the last one is being read
	begin := func() {
		if n := len(lines); n == 0 || len(lines[n-1]) > 0 {
			lines = append(lines, nil)
		}
	}
	space := false // whether one stands before what comes next
	add := func(p piece) {
		p.apart, space = p.apart || space, false
		lines[len(lines)-1] = append(lines[len(lines)-1], p)
	}
	addText := func(n *html.Node, as format) {
		text := strings.TrimRightFunc(n.Data, blank)
		from := len(text) - len(strings.TrimLeftFunc(text, blank))
		space = space || from > 0 || text == "" && n.Data != ""
		for begin := from; from < len(text); { // a mark at an end is a piece of its own
			to := len(text)
			if r, size := utf8.DecodeRuneInString(text[from:]); from == begin && isMark(r) {
				to = from + size
			} else if r, size := utf8.DecodeLastRuneInString(text); from < to-size && isMark(r) {
				to -= size
			}
			seen := strings.TrimRightFunc(text[from:to], blank)
			first, last := edges(seen)
			add(piece{node: n, from: from, to: from + len(seen), as: as, first: first, last: last})
			rest := strings.TrimLeftFunc(text[to:], blank)
			space = len(seen) < to-from || len(rest) < len(text)-to
			from = len(text) - len(rest)
		}
		space = space || len(text) < len(n.Data)
	}
	// apart has the spaces at the ends of an element stand beside it, as a sign does.
	apart := func(n *html.Node) {
		if spaces, _ := trim(n, firstOf, after, strings.TrimLeftFunc); spaces {
			n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, n)
			space = true
		}
		if spaces, _ := trim(n, lastOf, before, strings.TrimRightFunc); spaces {
			n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, n.NextSibling)
		}
	}
	var walk func(n *html.Node, as format)
	walk = func(n *html.Node, as format) {
		for c := range n.ChildNodes() {
			switch {
			case c.Type == html.TextNode:
				addText(c, as)
			case c.Type != html.ElementNode:
			case c.DataAtom == atom.Img:
				add(piece{node: c, first: '!', last: ')', mute: true, as: as})
			case c.DataAtom == atom.Math:
				add(piece{node: c, first: '$', last: '$', as: as})
			case isInlineCode(c):
				mute := textOf(c, 0) == ""
				if !mute {
					apart(c)
				}
				add(piece{node: c, first: '`', last: '`', as: as, mute: mute})
			case c.DataAtom == atom.A && has(c, "href"):
				apart(c)
				outer, before := lines, space
				lines, space = nil, false
				begin()
				walk(c, as)
				link := piece{node: c, first: '[', last: ')', as: allFormats, within: lines, mute: true}
				lines, space = outer, before
				for _, line := range link.within {
					for _, p := range line {
						if !p.mute {
							link.as, link.mute = link.as&p.as, false
						}
					}
				}
				add(link)
			case blocks[c.DataAtom]:
				begin()
				space = false
				if c.DataAtom != atom.Pre {
					walk(c, as)
				}
				begin()
				space = false
			default:
				walk(c, as|formats[c.DataAtom])
				if formats[c.DataAtom] != 0 {
					becomes(c, atom.Font)
				}
			}
		}
	}
	begin()
	walk(root, 0)
	for _, line := range lines {
		write(line, allFormats)
	}
}

func firstOf(n *html.Node) *html.Node { return n.FirstChild }
func lastOf(n *html.Node) *html.Node  { return n.LastChild }

// trim takes the spaces off one end of what is in an element, from the child at that end on.
// It reports whether there were any, and whether anything else is there.
func trim(n *html.Node, end, next func(*html.Node) *html.Node, off func(string, func(rune) bool) string) (spaces, more bool) {
	for c := end(n); c != nil && !more; c = next(c) {
		switch {
		case c.Type == html.TextNode:
			left := off(c.Data, unicode.IsSpace)
			spaces, more = spaces || left != c.Data, left != ""
			c.Data = left
		case c.Type != html.ElementNode:
		case c.FirstChild == nil: // such as an image
			more = true
		default:
			var within bool
			within, more = trim(c, end, next, off)
			spaces = spaces || within
		}
	}
	return spaces, more
}

// isInlineCode reports whether an element is written as code within a line.
func isInlineCode(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Code, atom.Kbd, atom.Samp, atom.Var, atom.Tt:
		return true
	}
	return false
}

// blank reports whether nothing is seen of a character.
func blank(r rune) bool { return unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) }

// isMark reports whether Markdown takes a character for punctuation.
func isMark(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

// A stretch is the pieces of a line, from one to another, that have a format.
type stretch struct {
	first, last int
	as          format
}

// write writes the signs of a line for some formats.
func write(line []piece, as format) {
	found := stretches(line, as)
	before, after, covered := map[int]string{}, map[int]string{}, map[int]format{}
	for _, s := range found { // the outer ones first
		before[s.first] += signOf[s.as]
		after[s.last] = signOf[s.as] + after[s.last]
		for i := s.first; i <= s.last; i++ {
			covered[i] |= s.as
		}
	}
	for i := 0; i < len(line); i++ {
		p := line[i]
		for _, l := range p.within {
			write(l, as&^covered[i])
		}
		switch {
		case len(found) == 0:
		case p.node.Type != html.TextNode:
			if after[i] != "" {
				p.node.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: after[i]}, p.node.NextSibling)
			}
			if before[i] != "" {
				p.node.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: before[i]}, p.node)
			}
		default:
			var out strings.Builder
			done := 0
			for ; i < len(line) && line[i].node == p.node; i++ {
				out.WriteString(p.node.Data[done:line[i].from] + before[i] + p.node.Data[line[i].from:line[i].to] + after[i])
				done = line[i].to
			}
			i--
			p.node.Data = out.String() + p.node.Data[done:]
		}
	}
}

// stretches are the stretches of a line, in order, the outer ones first, none of which ends within
// another.
func stretches(line []piece, as format) []stretch {
	var found [3][]stretch // for each format
	for f := range found {
		is := format(1) << f
		for i := 0; as&is != 0 && i < len(line); i++ {
			first := i
			for i < len(line) && line[i].as&is != 0 {
				i++
			}
			if s, ok := placed(line, stretch{first, i - 1, is}); ok {
				found[f] = append(found[f], s)
			}
		}
	}
	// A sign for struck text is punctuation to the stars beside it, and they to it: between
	// it and a letter outside neither would mean something. That a price is struck does.
	begin, end := map[int]bool{}, map[int]bool{}
	for _, s := range found[0] {
		begin[s.first], end[s.last] = !opens(line, s.first), !closes(line, s.last)
	}
	for f := 1; f < len(found) && len(found[0]) > 0; f++ {
		found[f] = slices.DeleteFunc(found[f], func(s stretch) bool { return begin[s.first] || end[s.last] })
	}

	for f := range found {
		slices.Reverse(found[f]) // the next one is the last
	}
	var out, open []stretch
	for {
		next, s := -1, stretch{}
		for f := range found {
			if n := len(found[f]); n > 0 {
				if t := found[f][n-1]; next < 0 || t.first < s.first || t.first == s.first && t.last > s.last {
					next, s = f, t
				}
			}
		}
		if next < 0 {
			return out
		}
		found[next] = found[next][:len(found[next])-1]
		if n := len(open); n > 0 && open[0].last == s.first-1 && !line[s.first].apart && open[0].as != struck && s.as != struck {
			continue // the stars of both would be one sign
		}
		open = slices.DeleteFunc(open, func(o stretch) bool { return o.last < s.first })
		for _, o := range open {
			if o.last < s.last { // it ends within this one, whose rest may go on behind a space
				if rest, ok := placed(line, stretch{o.last + 1, s.last, s.as}); ok && (rest.first > o.last+1 || line[rest.first].apart) {
					found[next] = append(found[next], rest)
				}
				s.last = o.last
			}
		}
		out, open = append(out, s), append(open, s)
	}
}

// placed is a stretch whose signs mean something. One between a letter and punctuation does
// not: in **Note:**now nothing is strong. It stands behind the punctuation then, as in
// **Note**:now. A link alone has the signs in its text.
func placed(line []piece, s stretch) (stretch, bool) {
	trim := func() {
		for s.first <= s.last && line[s.first].mute {
			s.first++
		}
		for s.first <= s.last && line[s.last].mute {
			s.last--
		}
	}
	trim()
	if s.first <= s.last && isMark(line[s.first].first) && !opens(line, s.first) {
		s.first++
	}
	if s.first <= s.last && isMark(line[s.last].last) && !closes(line, s.last) {
		s.last--
	}
	trim()
	return s, s.first < s.last || s.first == s.last && line[s.first].within == nil
}

// opens reports whether a sign before a piece has no letter in front of it, and closes
// whether one behind a piece has none behind it.
func opens(line []piece, i int) bool {
	return i == 0 || line[i].apart || isMark(line[i-1].last)
}

func closes(line []piece, i int) bool {
	return i == len(line)-1 || line[i+1].apart || isMark(line[i+1].first)
}
