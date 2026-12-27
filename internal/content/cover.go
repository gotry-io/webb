package content

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// longTitle is how many bytes a title has at most that a link over a card is named by.
const longTitle = 400

// uncover puts a link that lies over a card on the words of the card it is named by. The
// link holds nothing, and the page's style spreads it over what stands beside it.
func uncover(b *Budget, doc *html.Node) {
	var cards []*html.Node
	over := map[*html.Node][]*html.Node{} // the links of each card
	for _, n := range matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.A && has(n, "href") && named(n) != "" }) {
		if !b.Goes() {
			return
		}
		if !shows(n) && n.Parent != nil {
			if over[n.Parent] == nil {
				cards = append(cards, n.Parent)
			}
			over[n.Parent] = append(over[n.Parent], n)
		}
	}
	for _, card := range cards {
		if !b.Goes() {
			return
		}
		said := titles(card)
		for _, link := range over[card] {
			title := said[named(link)]
			if title == nil {
				continue
			}
			delete(said, named(link))
			link.Parent.RemoveChild(link)
			if title.Type == html.TextNode {
				title.Parent.InsertBefore(link, title)
				title.Parent.RemoveChild(title)
				link.AppendChild(title)
				continue
			}
			for c := title.FirstChild; c != nil; c = title.FirstChild {
				title.RemoveChild(c)
				link.AppendChild(c)
			}
			title.AppendChild(link)
		}
	}
}

// named is what an element is called, without its spaces.
func named(n *html.Node) string {
	name := attribute(n, "aria-label")
	if name == "" {
		name = attribute(n, "title")
	}
	if len(name) > longTitle {
		return ""
	}
	return strings.Join(strings.Fields(name), "")
}

// titles are the smallest parts of an element that say something, each by what it says
// without its spaces. What is in a link is not among them, nor what holds one.
func titles(n *html.Node) map[string]*html.Node {
	said := map[string]*html.Node{}
	// walk is what a part says, and whether it can be a title.
	var walk func(*html.Node) (string, bool)
	walk = func(n *html.Node) (string, bool) {
		var out strings.Builder
		is := true
		if n.Type == html.TextNode {
			for word := range strings.FieldsSeq(n.Data) {
				if out.Len() <= longTitle {
					out.WriteString(word)
				}
			}
		}
		for c := range n.ChildNodes() {
			if c.DataAtom == atom.A && has(c, "href") && shows(c) {
				is = false
			} else if !unseen[c.DataAtom] {
				text, may := walk(c)
				if is = is && may; out.Len() <= longTitle {
					out.WriteString(text)
				}
			}
		}
		text := out.String()
		if is = is && len(text) <= longTitle; is && text != "" && said[text] == nil {
			said[text] = n
		}
		return text, is
	}
	for c := range n.ChildNodes() {
		if c.DataAtom != atom.A || !has(c, "href") {
			walk(c)
		}
	}
	return said
}
