package content

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/failure"
)

// The pages that a page shows within it (docs/design/reading.md, Frames). While a page is
// taken apart, a frame is an element that holds what stands in its place, and holds nothing
// when that is nothing.

// Advertisements are the sizes in pixels that the Interactive Advertising Bureau names for
// them, those of today and those many sites still have.
var Advertisements = [][2]int{
	{300, 250}, {336, 280}, {728, 90}, {970, 90}, {970, 250}, {300, 600}, {300, 1050}, {160, 600}, {120, 600}, {468, 60}, {320, 50}, {320, 100}, {300, 50},
}

// Thinnest is how many pixels wide and high a frame is, at least, that somebody sees.
const Thinnest = 10

func isFrame(n *html.Node) bool { return n.DataAtom == atom.Iframe || n.DataAtom == atom.Frame }

func inFrame(n *html.Node) bool { return within(n, atom.Iframe, atom.Frame) }

// A filler puts into each frame of a page what the page holds of it in srcdoc, as its author
// wrote it there or as the browser found it.
type filler struct {
	budget *Budget
	nodes  int // that the page and its frames hold
}

// fill fills the frames of a page, which stands so many elements deep in others. base is what
// its addresses are relative to.
func (f *filler) fill(doc *html.Node, base *url.URL, deep int) error {
	for _, n := range matching(doc, isFrame) {
		for c := n.FirstChild; c != nil; c = n.FirstChild {
			n.RemoveChild(c) // it is for browsers that have no frames
		}
		markup := attribute(n, "srcdoc")
		if strings.TrimSpace(markup) == "" || concealed(n) {
			continue
		}
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "srcdoc" })
		own, nodes, err := parseHTML(f.budget.ctx, []byte(markup), f.nodes)
		if err != nil {
			return err
		}
		f.nodes = nodes
		around := deep
		for p := n; p != nil; p = p.Parent {
			around++
		}
		if around+height(own) > maxDeep {
			return failure.New(failure.TooLarge, "the page's frames are nested too deep in one another")
		}
		at := baseOf(own, base.String())
		if absolute(f.budget, own, at); f.budget.Err() != nil {
			return f.budget.Err()
		}
		if err := f.fill(own, at, around); err != nil {
			return err
		}
		body := bodyOf(own)
		scripts := matching(own, func(n *html.Node) bool { return n.DataAtom == atom.Script && runs(n) && !within(n, atom.Body) })
		remove(append(matching(body, aboutPage), scripts...))
		for _, s := range scripts {
			n.AppendChild(s) // they may change the page
		}
		for c := body.FirstChild; c != nil; c = body.FirstChild {
			body.RemoveChild(c)
			n.AppendChild(c)
		}
	}
	return nil
}

// maxDeep is how many elements stand in one another, with those that frames are in.
const maxDeep = 512

func height(n *html.Node) int {
	most := 0
	for c := range n.ChildNodes() {
		most = max(most, height(c))
	}
	return most + 1
}

// bodyOf is the element that holds what is seen of a page.
func bodyOf(doc *html.Node) *html.Node {
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Body || n.DataAtom == atom.Frameset {
			return n
		}
	}
	return doc
}

// aboutPage reports whether an element says something of the page that it is in as a whole,
// which within another page would be said of that one.
func aboutPage(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Base, atom.Link, atom.Meta, atom.Style, atom.Title:
		return true
	case atom.Script:
		return !runs(n)
	}
	return false
}

// elsewhere marks a frame in whose place a link stands. No page has an attribute with this
// namespace.
const elsewhere = "webb"

func isElsewhere(n *html.Node) bool {
	return isFrame(n) && slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Namespace == elsewhere })
}

// emptyPages empties the frames that show another page of the site as a whole, for which a
// link says enough. A reader knows them by their navigation, which is that of the page
// around them.
func emptyPages(ctx context.Context, doc *html.Node) {
	leads := map[*html.Node]map[string]bool{} // where the navigation of each page leads, the frame's or, under nil, the page's own
	for _, n := range outermost(ctx, doc, navigation) {
		var in *html.Node
		for p := n.Parent; p != nil; p = p.Parent {
			if isFrame(p) {
				in = p
			}
		}
		if leads[in] == nil {
			leads[in] = map[string]bool{}
		}
		for a := range n.Descendants() {
			if to := attribute(a, "href"); a.DataAtom == atom.A && strings.HasPrefix(to, "http") {
				leads[in][to] = true
			}
		}
	}
	for frame, there := range leads {
		if frame == nil || attribute(frame, "src") == "" {
			continue
		}
		same := 0
		for to := range there {
			if leads[nil][to] {
				same++
			}
		}
		if same > 1 && same*2 >= len(there) {
			for c := frame.FirstChild; c != nil; c = frame.FirstChild {
				frame.RemoveChild(c)
			}
			frame.Attr = append(frame.Attr, html.Attribute{Namespace: elsewhere, Key: "elsewhere"})
		}
	}
}

// linkFrames puts a link into each frame that is not filled and that a reader would miss.
// first is where the first of them leads, and unfinished whether there is one that a browser
// fills. page is the page's address.
func linkFrames(doc *html.Node, page string) (first string, unfinished bool) {
	forms := map[*html.Node]bool{} // those that are none of the content's own
	all := -1
	field := func(n *html.Node) bool { // a field of a form
		for ; n != nil; n = n.Parent {
			if n.DataAtom != atom.Form {
				continue
			}
			is, known := forms[n]
			if !known {
				if all < 0 {
					all = letters(doc)
				}
				is = letters(n)*2 <= all
				forms[n] = is
			}
			return is
		}
		return false
	}
	at, err := url.Parse(page)
	if err != nil {
		return "", false
	}
	for _, n := range matching(doc, func(n *html.Node) bool { return isFrame(n) && n.FirstChild == nil }) {
		to, err := url.Parse(attribute(n, "src"))
		if err != nil || to.Scheme != "http" && to.Scheme != "https" || to.Host == "" || concealed(n) {
			continue
		}
		own := to.Scheme == at.Scheme && to.Host == at.Host
		if own && !isElsewhere(n) && (!has(n, "sandbox") || slices.Contains(strings.Fields(strings.ToLower(attribute(n, "sandbox"))), "allow-same-origin")) {
			unfinished = true // one that shows a page of the site was filled
		}
		if !own && (slices.Contains(Advertisements, [2]int{pixels(n, "width"), pixels(n, "height")}) || field(n)) {
			continue
		}
		name := func(key string) string { return strings.Join(strings.Fields(attribute(n, key)), " ") }
		link := &html.Node{Type: html.ElementNode, DataAtom: atom.A, Data: "a", Attr: []html.Attribute{{Key: "href", Val: to.String()}}}
		link.AppendChild(&html.Node{Type: html.TextNode, Data: cmp.Or(name("title"), name("aria-label"), strings.TrimPrefix(to.Host, "www."))})
		n.AppendChild(link)
		n.Attr = append(n.Attr, html.Attribute{Namespace: elsewhere, Key: "elsewhere"})
		first = cmp.Or(first, to.String())
	}
	return first, unfinished
}

// concealed reports whether a frame says that nobody sees it, or that it is decoration.
func concealed(n *html.Node) bool {
	role := attribute(n, "role")
	if veiled(n) || role == "presentation" || role == "none" {
		return true
	}
	for _, key := range []string{"width", "height"} {
		if size := pixels(n, key); size >= 0 && size < Thinnest {
			return true
		}
	}
	return false
}

// veiled reports whether an element hides itself.
func veiled(n *html.Node) bool {
	return has(n, "hidden") || attribute(n, "aria-hidden") == "true" || styled(n, "display") == "none" || styled(n, "visibility") == "hidden" || styled(n, "opacity") == "0"
}

// styled is what an element's own style says of one property, in lower case.
func styled(n *html.Node, property string) string {
	style := attribute(n, "style")
	if style == "" {
		return ""
	}
	said := ""
	for one := range strings.SplitSeq(strings.ToLower(style), ";") {
		if name, value, ok := strings.Cut(one, ":"); ok && strings.TrimSpace(name) == property {
			value, _, _ = strings.Cut(value, "!")
			said = strings.TrimSpace(value)
		}
	}
	return said
}

// pixels is how wide or high an element says it is, -1 when it does not in pixels.
func pixels(n *html.Node, key string) int {
	for _, text := range []string{styled(n, key), attribute(n, key)} {
		if size, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(text), "px")); err == nil {
			return size
		}
	}
	return -1
}

// unframe makes blocks of the frames that hold something, and takes out the others.
func unframe(roots []*html.Node) {
	var empty []*html.Node
	for _, root := range roots {
		settle := func(n *html.Node) {
			switch {
			case n.DataAtom == atom.Frameset, isFrame(n) && n.FirstChild != nil:
				becomes(n, atom.Div)
			case isFrame(n):
				empty = append(empty, n)
			}
		}
		settle(root)
		for n := range root.Descendants() {
			settle(n)
		}
	}
	remove(empty)
}
