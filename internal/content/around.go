package content

import (
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	hosts "github.com/gotry-io/webb/internal/address"
)

// The lists around an article (docs/design/reading.md, Around an article).

const (
	listLinks   = 3   // to other pages of the site, at least
	listLetters = 100 // at least, or it costs too little to be left out
	entries     = 3   // side by side with links: they stay or go together
)

// A tally says where an element's letters stand.
type tally struct {
	text   int  // in no link
	linked int  // in links to other pages of the site
	other  int  // in links to other sites, to files and to places on the page
	links  int  // to other pages of the site
	title  bool // it is an h1 or holds one
}

func (t tally) letters() int { return t.text + t.linked + t.other }

// isList reports whether an element is about other pages.
func (t tally) isList() bool {
	return t.links >= listLinks && t.linked*2 > t.letters() && t.letters() >= listLetters
}

// listsAround are the lists beside an article's text, before the title and after the text.
// page is the page's address without a place on it.
func listsAround(roots []*html.Node, page string) []*html.Node {
	of, site, all := map[*html.Node]tally{}, siteOf(page), 0
	for _, root := range roots {
		all += count(of, root, page, site).text
	}
	text := mostText(roots, of, all)
	if text == nil {
		return nil
	}
	around := map[*html.Node]bool{} // what holds the text
	for n := text; n != nil; n = n.Parent {
		around[n] = true
	}
	// Whether the title is still to come. What stands between it and the text is about the text.
	titled := slices.ContainsFunc(roots, func(root *html.Node) bool { return of[root].title })
	var found []*html.Node
	after := false // the text
	var look func(n *html.Node, entry bool)
	look = func(n *html.Node, entry bool) {
		switch t := of[n]; {
		case n == text:
			after = true
			return
		case n.DataAtom == atom.H1 && t.title:
			titled = false
			return
		case !after && !titled || around[n] || t.links < listLinks:
		case t.isList() && (after || !t.title):
			if t.letters() <= of[text].letters() {
				found = append(found, n)
			}
			return
		case entry:
			return
		}
		alike := map[atom.Atom]int{}
		for c := range n.ChildNodes() {
			if of[c].links > 0 {
				alike[c.DataAtom]++
			}
		}
		for c := range n.ChildNodes() {
			if c.Type == html.ElementNode {
				look(c, alike[c.DataAtom] >= entries)
			}
		}
	}
	for _, root := range roots {
		look(root, false)
	}
	return found
}

// mostText is the smallest element that holds more than half of all letters that are in no
// link, nil when none of the roots does.
func mostText(roots []*html.Node, of map[*html.Node]tally, all int) *html.Node {
	var text *html.Node
	for _, root := range roots {
		if of[root].text*2 > all {
			text = root
		}
	}
	for n := text; n != nil; {
		n = nil
		for c := range text.ChildNodes() {
			if of[c].text*2 > all {
				n = c
			}
		}
		if n != nil {
			text = n
		}
	}
	return text
}

// count counts an element's letters, and those of the elements in it.
func count(of map[*html.Node]tally, root *html.Node, page, site string) tally {
	var walk func(*html.Node, *int, *tally)
	walk = func(n *html.Node, to *int, t *tally) {
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				if !unicode.IsSpace(r) {
					*to++
				}
			}
			return
		}
		if unseen[n.DataAtom] || isElsewhere(n) {
			return
		}
		own := tally{title: n.DataAtom == atom.H1 && shows(n)}
		switch {
		case n.DataAtom == atom.A && has(n, "href"):
			if to = &own.other; isOtherPage(attribute(n, "href"), page, site) {
				to, own.links = &own.linked, 1
			}
		case to == &t.linked:
			to = &own.linked
		case to == &t.other:
			to = &own.other
		default:
			to = &own.text
		}
		for c := range n.ChildNodes() {
			walk(c, to, &own)
		}
		if own != (tally{}) {
			of[n] = own
		}
		t.text, t.linked, t.other, t.links = t.text+own.text, t.linked+own.linked, t.other+own.other, t.links+own.links
		t.title = t.title || own.title
	}
	var all tally
	walk(root, &all.text, &all)
	return all
}

// pageEnds are what the names of pages end with, where they do. A name with another end is
// a file's.
var pageEnds = map[string]bool{"": true, ".html": true, ".htm": true, ".shtml": true, ".xhtml": true, ".php": true, ".asp": true, ".aspx": true, ".jsp": true, ".cfm": true}

// isOtherPage reports whether an address is that of another page of the site.
func isOtherPage(address, page, site string) bool {
	to, err := url.Parse(address)
	if err != nil || to.Scheme != "http" && to.Scheme != "https" || !pageEnds[strings.ToLower(path.Ext(to.Path))] {
		return false
	}
	return hosts.Site(to.Hostname()) == site && pageOf(address) != page
}
