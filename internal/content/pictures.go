package content

import (
	"cmp"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Where the images of a page are (docs/design/reading.md, Images).

// lateSources are the attributes in which a page that loads its images and frames once they
// are looked at holds their addresses meanwhile, as the scripts for it name them, and lateSets
// those with the addresses of one image in several sizes.
var (
	lateSources = []string{"data-src", "data-lazy-src", "data-original", "data-lazy"}
	lateSets    = []string{"data-srcset", "data-lazy-srcset"}
)

// place gives an image and a frame the address they have once they are loaded. In an image
// that loads late, src holds a picture to stand in for it, which is often a file of its own.
func place(n *html.Node) {
	src := strings.TrimSpace(attribute(n, "src"))
	unplaced := src == "" || strings.HasPrefix(src, "data:") || src == "about:blank"
	if isFrame(n) && !unplaced || !isFrame(n) && n.DataAtom != atom.Img {
		return
	}
	var from []string
	for _, key := range lateSources {
		from = append(from, attribute(n, key))
	}
	if n.DataAtom == atom.Img {
		for _, key := range lateSets {
			from = append(from, largest(attribute(n, key)))
		}
		if unplaced {
			from = append(from, largest(attribute(n, "srcset")), ofPicture(n))
		}
	}
	if at := slices.IndexFunc(from, isPlace); at >= 0 {
		setAttribute(n, "src", strings.TrimSpace(from[at]))
	}
}

// isPlace reports whether a value may be an address outside of the page, and is neither JSON
// nor a pattern of an address that a script completes.
func isPlace(value string) bool {
	return strings.ContainsAny(value, "./") && !strings.ContainsAny(value, `{}<>"`) && !strings.HasPrefix(strings.TrimSpace(value), "data:")
}

// largest is the address of the largest image in a set of them, a srcset, or nothing.
func largest(set string) string {
	best, most := "", 0.0
	for {
		set = strings.TrimLeftFunc(set, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
		if set == "" {
			return best
		}
		end := strings.IndexFunc(set, unicode.IsSpace)
		if end < 0 {
			end = len(set)
		}
		address, size := set[:end], ""
		set = set[end:]
		if alone := strings.TrimRight(address, ","); len(alone) < len(address) {
			address = alone
		} else {
			size, set, _ = strings.Cut(set, ",")
		}
		is := 1.0 // as many pixels wide, or as dense, as it says it is
		if size = strings.TrimSpace(size); size != "" {
			is, _ = strconv.ParseFloat(size[:len(size)-1], 64)
		}
		if is > most && isPlace(address) {
			best, most = address, is
		}
	}
}

// ofPicture is the address of an image that only the element around it, its picture, gives.
func ofPicture(n *html.Node) string {
	if n.Parent == nil || n.Parent.DataAtom != atom.Picture {
		return ""
	}
	for c := range n.Parent.ChildNodes() {
		if c.DataAtom == atom.Source {
			for _, key := range append([]string{"srcset"}, lateSets...) {
				if at := largest(attribute(c, key)); at != "" {
					return at
				}
			}
		}
	}
	return ""
}

// namesFile reports whether what an image says of itself is the name of its file: its author
// said nothing, and the program that made the page did.
func namesFile(alt, src string) bool {
	to, err := url.Parse(src)
	if err != nil || alt == "" {
		return false
	}
	alt = strings.ToLower(alt)
	for _, name := range []string{path.Base(to.Path), path.Base(to.EscapedPath())} {
		if path.Ext(name) != "" && len(path.Ext(name)) < len(name) && strings.Contains(alt, strings.ToLower(name)) {
			return true
		}
	}
	return false
}

// spoken are the links that were looked at, and whether they say something in words.
type spoken map[*html.Node]bool

// by reports whether a link around an image has words beside it, or there is none. Without
// them the image is all there is of the link, and holds its address.
func (s spoken) by(n *html.Node) bool {
	link := n.Parent
	for link != nil && link.DataAtom != atom.A {
		link = link.Parent
	}
	if link == nil {
		return true
	}
	if _, known := s[link]; !known {
		s[link] = hasWords(link)
	}
	return s[link]
}

// showOnce takes out the images without a word that were shown before: what stands in for
// others, the sign of a video, a face at each comment. One in a cell of a table is a value.
func showOnce(root *html.Node, shown map[string]bool) {
	links := spoken{}
	var out []*html.Node
	for n := range root.Descendants() {
		src := attribute(n, "src")
		switch {
		case n.DataAtom != atom.Img || src == "" || strings.TrimSpace(attribute(n, "alt")) != "":
		case !shown[src]:
			shown[src] = true
		case !within(n, atom.Td, atom.Th) && links.by(n):
			out = append(out, n)
		}
	}
	inPlace(out, " ")
}

// inPlace puts a text in the place of each element.
func inPlace(elements []*html.Node, text string) {
	for _, n := range elements {
		n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: text}, n)
	}
	remove(elements)
}

// shortLine is how many bytes a line has at most with which the words of an image are
// compared, and longValue how many they have at least: what is shorter, such as "Included",
// means something in each place.
const shortLine, longValue = 400, 20

// inWords writes images and links as what they say, without their addresses: each image
// that has none, each that is held in the page itself, whose data is long and means nothing
// in a text, unless it is kept, and all of them when asked. What a line of the page says as
// well, such as the title of a story below its picture, is not said again.
func inWords(b *Budget, root *html.Node, s Selection, keep bool) {
	var found []*html.Node
	lines := map[string]bool{}
	for n := range root.Descendants() {
		switch src := attribute(n, "src"); {
		case n.DataAtom == atom.Img:
			if s.Unpictured || src == "" || !keep && strings.HasPrefix(src, "data:") {
				found = append(found, n)
			}
			continue
		case n.DataAtom == atom.A:
			if s.Unlinked {
				n.Attr = nil
			}
		case !blocks[n.DataAtom]:
			continue
		}
		if !b.Goes() {
			return
		}
		if text := textOf(n, shortLine); len(text) >= longValue && len(text) <= shortLine {
			lines[text] = true
		}
	}
	links := spoken{}
	for _, n := range found {
		alt := oneLine(attribute(n, "alt"))
		if lines[alt] && !within(n, atom.Td, atom.Th) && links.by(n) {
			alt = ""
		}
		inPlace([]*html.Node{n}, " "+alt+" ")
	}
}

// nameDrawings puts the words that a page has for a drawing in the place of it, such as
// "4.5 out of 5 stars" for a row of stars. What a control shows is no content, a name that
// programs gave it no words, and what stands beside the drawing is not said again.
func nameDrawings(root *html.Node, page string) {
	beside := map[*html.Node]string{} // what the link or the block around a drawing says
	var drawings []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if attribute(n, "aria-hidden") == "true" || isControl(n) && !has(n, "href") || n.DataAtom == atom.A && strings.HasPrefix(attribute(n, "href"), page+"#") {
			return
		}
		if attribute(n, "role") == "img" && n.DataAtom != atom.Img && !shows(n) {
			drawings = append(drawings, n)
			return
		}
		unrepeat(n)
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(root)
	for _, n := range drawings {
		name := oneLine(attribute(n, "aria-label"))
		around := n.Parent
		for around != nil && around != root && around.DataAtom != atom.A && !blocks[around.DataAtom] {
			around = around.Parent
		}
		if name == "" || around == nil || strings.ContainsAny(name, "-_") && !strings.Contains(name, " ") ||
			slices.ContainsFunc(classes(n), func(c string) bool { return strings.HasSuffix(c, "-"+name) }) {
			continue
		}
		text, known := beside[around]
		if !known {
			text = strings.ToLower(textOf(around, shortLine))
		}
		if said := strings.ToLower(name); !strings.Contains(text, said) {
			draw(n, name)
			n.AppendChild(&html.Node{Type: html.TextNode, Data: name})
			text += " " + said
		}
		beside[around] = text
	}
}

// draw makes an element one that stands for a drawing with a name and holds nothing.
func draw(n *html.Node, name string) {
	becomes(n, atom.Span)
	n.Attr = []html.Attribute{{Key: "role", Val: "img"}, {Key: "aria-label", Val: name}}
	n.FirstChild, n.LastChild, n.Namespace = nil, nil, ""
}

// drawnName is what a page calls a drawing whose name says something: one that is all a cell
// holds, such as the hook that says yes, and a chart, known by the words in it, whose name
// says what is drawn. The names of others are those of icons, and mostly say what is beside
// them.
func drawnName(n *html.Node) string {
	if n.DataAtom != atom.Svg || attribute(n, "aria-hidden") == "true" || !isChart(n) && !fillsCell(n) {
		return ""
	}
	return strings.TrimSpace(cmp.Or(attribute(n, "aria-label"), titleIn(n)))
}

// titleIn is the title that stands in a part of a drawing, where HTML has an attribute.
func titleIn(n *html.Node) string {
	if n.Namespace != "svg" {
		return ""
	}
	for c := range n.ChildNodes() {
		if c.Data == "title" {
			return textIn(c)
		}
	}
	return ""
}

// plainLink gives a link in a drawing the attributes that one of a page has: XLink's are the
// older way to write them, and programs that draw charts and diagrams still do.
func plainLink(n *html.Node) {
	if n.Namespace != "svg" || n.DataAtom != atom.A {
		return
	}
	for _, a := range n.Attr {
		if a.Namespace == "xlink" && (a.Key == "href" || a.Key == "title") && attribute(n, a.Key) == "" {
			setAttribute(n, a.Key, a.Val)
		}
	}
}

// linksBefore puts the links in a drawing before it, each by its name and with nothing in it,
// since what is in a drawing is not read.
func linksBefore(drawing *html.Node) {
	for n := range drawing.Descendants() {
		if n.DataAtom != atom.A || attribute(n, "href") == "" {
			continue
		}
		link := &html.Node{Type: html.ElementNode, DataAtom: atom.A, Data: "a", Attr: []html.Attribute{{Key: "href", Val: attribute(n, "href")}}}
		if name := linkText(n); name != "" {
			link.Attr = append(link.Attr, html.Attribute{Key: "aria-label", Val: name})
		}
		drawing.Parent.InsertBefore(link, drawing)
	}
}

// isChart reports whether a drawing has words of its own, as no icon does.
func isChart(n *html.Node) bool {
	for e := range n.Descendants() {
		if e.Type == html.ElementNode && e.Data == "text" && strings.TrimSpace(textIn(e)) != "" {
			return true
		}
	}
	return false
}

// fillsCell reports whether a drawing is all that a cell holds.
func fillsCell(n *html.Node) bool {
	cell := n.Parent
	for cell != nil && !isCell(cell) && cell.DataAtom != atom.Dd {
		cell = cell.Parent
	}
	return cell != nil && !shows(cell)
}
