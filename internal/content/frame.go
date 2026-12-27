package content

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// What stands within a page's main content and is none of it (docs/design/reading.md, What
// stands within it). Each rule goes through the page a fixed number of times.

// leaveOut takes it out. page is the page's address without a place on it, as the links to
// itself have it, and canonical the one the page gives for itself.
func leaveOut(ctx context.Context, doc *html.Node, page, canonical string) {
	navigation := outermost(ctx, doc, navigation)
	remove(append(navigation, namesOf(doc, navigation)...))
	for _, rule := range []func() []*html.Node{
		func() []*html.Node { return overlays(doc) },
		func() []*html.Node { return hidden(doc, page) },
		func() []*html.Node { return translations(doc) },
		func() []*html.Node { return editing(doc, nameIn(page), nameIn(canonical)) },
		func() []*html.Node { return sharing(doc, page, canonical) },
	} {
		if ctx.Err() != nil {
			return
		}
		found := rule()
		if len(found) == 0 {
			continue
		}
		out := 0
		for _, n := range found {
			out += letters(n)
		}
		if out*10 <= letters(doc)*9 {
			remove(found)
		}
	}
}

func remove(elements []*html.Node) {
	for _, n := range elements {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
}

// matching are the outermost elements that something is so of.
func matching(doc *html.Node, is func(*html.Node) bool) []*html.Node {
	var found []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && is(n) {
			found = append(found, n)
			return
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(doc)
	return found
}

// idsIn are the identities that attributes name, each of which holds several with spaces
// between them.
func idsIn(to map[string]bool, n *html.Node, keys ...string) {
	for _, key := range keys {
		for _, id := range strings.Fields(attribute(n, key)) {
			to[strings.TrimPrefix(id, "#")] = true
		}
	}
}

// namesOf are the headings that name some elements and stand outside of them: by what the
// element says, or before it and only heard.
func namesOf(doc *html.Node, elements []*html.Node) (names []*html.Node) {
	ids := map[string]bool{}
	for _, n := range elements {
		idsIn(ids, n, "aria-labelledby")
		if name := nextTo(n, before); name != nil && isHeading(name) && onlyHeard(name) {
			names = append(names, name)
		}
	}
	if len(ids) == 0 {
		return names
	}
	return append(names, matching(doc, func(n *html.Node) bool { return isHeading(n) && ids[attribute(n, "id")] })...)
}

func isHeading(n *html.Node) bool { return slices.Contains(headings, n.DataAtom) }

func isControl(n *html.Node) bool {
	return n.DataAtom == atom.Button || n.DataAtom != atom.Summary && attribute(n, "role") == "button"
}

// overlays are what opens over the page.
func overlays(doc *html.Node) []*html.Node {
	names := map[string]bool{} // what names a control
	for n := range doc.Descendants() {
		if n.DataAtom == atom.A || isControl(n) {
			idsIn(names, n, "aria-labelledby")
		}
	}
	return matching(doc, func(n *html.Node) bool {
		switch attribute(n, "role") {
		case "dialog", "alertdialog", "menu":
			return true
		case "tooltip":
			if attribute(n, "aria-hidden") == "true" || names[attribute(n, "id")] {
				return true
			}
		}
		return n.DataAtom == atom.Dialog || has(n, "popover")
	})
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key && a.Namespace == "" })
}

// hidden are the elements that nobody sees, but for those that something on the page
// opens in their place.
func hidden(doc *html.Node, page string) []*html.Node {
	opened := map[string]bool{}
	for n := range doc.Descendants() {
		idsIn(opened, n, "aria-controls", "data-target", "data-bs-target")
		if n.DataAtom == atom.A {
			if id := placeOf(n, page); id != "" {
				opened[id] = true
			}
		}
	}
	return matching(doc, func(n *html.Node) bool {
		return has(n, "hidden") && !strings.EqualFold(attribute(n, "hidden"), "until-found") &&
			attribute(n, "role") != "tabpanel" && !opened[attribute(n, "id")] && !expands(n.PrevSibling)
	})
}

// expands reports whether the element that ends at n is, or holds, a control that says
// whether what it opens is open.
func expands(n *html.Node) bool {
	for n != nil && n.Type != html.ElementNode {
		n = n.PrevSibling
	}
	if n == nil {
		return false
	}
	if has(n, "aria-expanded") {
		return true
	}
	for c := range n.Descendants() {
		if has(c, "aria-expanded") {
			return true
		}
	}
	return false
}

// pageOf is an address without a place on the page, as the page's links to itself have it.
func pageOf(address string) string {
	to, err := url.Parse(address)
	if err != nil {
		return address
	}
	to.Fragment, to.RawFragment = "", ""
	return to.String()
}

// placeOf is the place on the page itself that a link leads to, or nothing.
func placeOf(n *html.Node, page string) string {
	address, place, ok := strings.Cut(attribute(n, "href"), "#")
	if !ok || address != page {
		return ""
	}
	if id, err := url.PathUnescape(place); err == nil {
		place = id
	}
	return place
}

// A cluster is what an element holds of links of a kind, and beside them.
type cluster struct {
	links, others int  // links of the kind, and other links
	words         bool // text or a picture that is in no link
}

// clusters are the outermost elements that hold links of a kind and beside them only what
// is allowed. Those it is loose about do not count, and a link that stands with more is
// one by itself.
func clusters(doc *html.Node, kind, loose func(*html.Node) bool, may func(cluster) bool) []*html.Node {
	var found []*html.Node
	var walk func(n *html.Node) cluster
	walk = func(n *html.Node) (c cluster) {
		switch {
		case n.Type == html.TextNode:
			return cluster{words: strings.ContainsFunc(n.Data, says)}
		case n.DataAtom == atom.A && kind(n):
			found = append(found, n)
			return cluster{links: 1}
		case n.Type == html.ElementNode && loose(n):
			return cluster{}
		case n.DataAtom == atom.A:
			return cluster{others: 1}
		case n.DataAtom == atom.Img:
			return cluster{words: attribute(n, "alt") != ""}
		}
		before := len(found)
		for child := range n.ChildNodes() {
			one := walk(child)
			c.links, c.others, c.words = c.links+one.links, c.others+one.others, c.words || one.words
		}
		if n.Type == html.ElementNode && n.DataAtom != atom.Body && n.DataAtom != atom.Html && c.links > 0 && may(c) {
			found = append(found[:before], n)
		}
		return c
	}
	walk(doc)
	return found
}

// says reports whether a character is one of a word or a number.
func says(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// translations are the lists of links to the page in other languages.
func translations(doc *html.Node) []*html.Node {
	other := func(n *html.Node) bool { return attribute(n, "hreflang") != "" }
	loose := func(n *html.Node) bool {
		return n.DataAtom == atom.Label || n.DataAtom == atom.Summary || isControl(n)
	}
	found := clusters(doc, other, loose, func(c cluster) bool { return !c.words && c.links > 1 && c.links > c.others })
	return slices.DeleteFunc(found, func(list *html.Node) bool {
		languages, links := map[string]bool{}, 0
		for n := range list.Descendants() {
			if n.DataAtom == atom.A && other(n) {
				languages[strings.ToLower(attribute(n, "hreflang"))] = true
				links++
			}
		}
		return len(languages) < 2 || len(languages)*2 <= links
	})
}

var (
	editsQuery = regexp.MustCompile(`(^|&)(ve)?action=edit(&|$)`)
	editsPath  = regexp.MustCompile(`/_?edit/.*[^/]\.[A-Za-z]{2,8}$`)
)

// editing are the links that open the page's source for its authors, with what stands
// around them and says nothing. names are those the page has: a wiki also links to pages
// that are still to be written, and by the same kind of address.
func editing(doc *html.Node, names ...string) []*html.Node {
	edits := func(n *html.Node) bool {
		address := attribute(n, "href")
		to, err := url.Parse(address)
		return err == nil && (editsQuery.MatchString(to.RawQuery) && slices.Contains(names, nameIn(address)) || editsPath.MatchString(to.Path))
	}
	none := func(*html.Node) bool { return false }
	found := clusters(doc, edits, none, func(c cluster) bool { return !c.words && c.others == 0 })
	return slices.DeleteFunc(found, func(n *html.Node) bool {
		return !within(n, headings...) && !isAlone(n)
	})
}

// isAlone reports whether nothing stands on the line beside an element.
func isAlone(n *html.Node) bool { return blocks[n.DataAtom] || ends(n, before) && ends(n, after) }

// nameIn is the name a wiki's address gives a page: its title, or the end of its path.
func nameIn(address string) string {
	to, err := url.Parse(address)
	if err != nil {
		return ""
	}
	if title := to.Query().Get("title"); title != "" {
		return strings.ReplaceAll(title, " ", "_")
	}
	return path.Base(to.Path)
}

func before(n *html.Node) *html.Node { return n.PrevSibling }
func after(n *html.Node) *html.Node  { return n.NextSibling }

// ends reports whether the line an element stands in ends beside it: with a block, or with
// what holds it.
func ends(n *html.Node, beside func(*html.Node) *html.Node) bool {
	for n = beside(n); n != nil; n = beside(n) {
		if n.Type == html.ElementNode || n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" {
			return blocks[n.DataAtom]
		}
	}
	return true
}

// skipping are the links with which a page begins and that lead further down on it.
func skipping(doc *html.Node, page string) []*html.Node {
	var found []*html.Node
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool { // until something else is seen
		switch {
		case unseen[n.DataAtom]:
			return true
		case n.DataAtom == atom.A && placeOf(n, page) != "" && !stands(n, placeOf(n, page)):
			found = append(found, n)
			return true
		case n.FirstChild == nil:
			return !shows(n)
		}
		for c := range n.ChildNodes() {
			if !walk(c) {
				return false
			}
		}
		return true
	}
	walk(doc)
	return found
}

// longestTitle is how many bytes a title has that is looked for on a page.
const longestTitle = 1000

// titleOf is the heading with the page's title, when none of its content is one: the
// first of some with which the title begins.
func titleOf(candidates, content []*html.Node, title string) *html.Node {
	if len(title) > longestTitle {
		return nil
	}
	told := map[string]bool{}
	for _, root := range content {
		for _, n := range matching(root, isHeading) {
			if inFrame(n) {
				continue
			}
			if n.DataAtom == atom.H1 && shows(n) {
				return nil
			}
			told[textOf(n, longestTitle)] = true
		}
	}
	for _, n := range candidates {
		text := textOf(n, longestTitle)
		if text == "" || len(text) > len(title) || !strings.EqualFold(title[:len(text)], text) || told[text] {
			continue
		}
		if strings.IndexFunc(title[len(text):], says) != 0 {
			return n
		}
	}
	return nil
}
