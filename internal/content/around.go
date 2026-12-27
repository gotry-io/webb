package content

import (
	"net/url"
	"path"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	hosts "github.com/gotry-io/webb/internal/address"
)

// The lists around an article, and before the title of any page (docs/design/reading.md,
// Around an article and Before the title).

const (
	listLinks   = 3   // to other pages of the site, at least
	listLetters = 100 // at least, or it costs too little to be left out
	entries     = 3   // side by side with links: they stay or go together
)

// A tally says where an element's letters stand.
type tally struct {
	text   int // in no link
	linked int // in links to other pages of the site
	other  int // in links to other sites, to files and to places on the page
	links  int // to other pages of the site
}

func (t tally) letters() int { return t.text + t.linked + t.other }

// isList reports whether an element is about other pages.
func (t tally) isList() bool {
	return t.links >= listLinks && t.linked*2 > t.letters() && t.letters() >= listLetters
}

// listsAround are the lists of a page that are not about what it is about: around an
// article's text, before the title and after the text, and on any other page but a site's
// first one those before the heading that title names. page is the page's address without a
// place on it.
func listsAround(roots []*html.Node, page, title string, isArticle bool) []*html.Node {
	var name, text *html.Node
	best := -1 // where the title has the words of name
	for _, root := range roots {
		for n := range root.Descendants() {
			if best == 0 || n.DataAtom != atom.H1 || !shows(n) || inFrame(n) {
				continue
			}
			if isArticle {
				name, best = n, 0
			} else if at := places(title, n); at == 0 || at > 0 && name == nil {
				name, best = n, at
			}
		}
	}
	if !isArticle && (name == nil || isFirst(page)) {
		return nil
	}
	of, site, all := map[*html.Node]tally{}, siteOf(page), 0
	for _, root := range roots {
		all += count(of, root, page, site).text
	}
	if isArticle {
		if text = mostText(roots, of, all); text == nil {
			return nil
		}
	}
	around := map[*html.Node]bool{} // what holds the text or the title
	for _, n := range []*html.Node{text, name} {
		for ; n != nil; n = n.Parent {
			around[n] = true
		}
	}
	// Whether the title is still to come. What stands between it and the text is about the text.
	titled := name != nil
	var found []*html.Node
	after := false // the text
	var look func(n *html.Node, entry bool)
	look = func(n *html.Node, entry bool) {
		switch t := of[n]; {
		case n == text:
			after = true
			return
		case n == name:
			titled = false
			return
		case !after && !titled || around[n] || t.links < listLinks:
		case t.isList():
			if text == nil || t.letters() <= of[text].letters() {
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

// places is where the words of a heading stand in a page's title, one after another: 0 when
// it begins with them, and -1 when it does not have them.
func places(title string, heading *html.Node) int {
	words := func(text string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !says(r) }), " ") + " "
	}
	name := words(textOf(heading, longestTitle))
	if strings.TrimSpace(name) == "" || len(title) > longestTitle {
		return -1
	}
	return strings.Index(words(title), name)
}

// isFirst reports whether a page is the one a site begins with, whose name is the site's.
func isFirst(page string) bool {
	at, err := url.Parse(page)
	return err != nil || strings.Trim(at.Path, "/") == "" && at.RawQuery == ""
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
		var own tally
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
