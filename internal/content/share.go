package content

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	hosts "github.com/gotry-io/webb/internal/address"
)

// longestButton is how many letters a button to share a page has at most. A link that says
// more, such as a sentence to be passed on, is text.
const longestButton = 60

// sharing are the links that hand the page to other sites, with what stands around them and
// says nothing: several, each with one of the page's addresses in its query.
func sharing(doc *html.Node, page, canonical string) []*html.Node {
	bare, _, _ := strings.Cut(page, "?")
	site, names := siteOf(page), []string{}
	for _, address := range []string{page, canonical} {
		_, name, _ := strings.Cut(strings.TrimSuffix(address, "/"), "://")
		if strings.Contains(name, "/") { // a link with a site's front page may be about the site
			names = append(names, strings.TrimPrefix(name, "www."))
		}
	}
	links := 0
	shares := func(n *html.Node) bool {
		address := attribute(n, "href")
		to, err := url.Parse(address)
		if err != nil || to.RawQuery == "" || letters(n) > longestButton {
			return false
		}
		handed := false
		if at, _, _ := strings.Cut(address, "?"); siteOf(address) == site {
			handed = at == bare && to.Query().Has("share")
		} else {
			for _, values := range to.Query() {
				for _, value := range values {
					if again, err := url.QueryUnescape(value); err == nil {
						value = again
					}
					if isOfOthers(value, site) {
						return false // a link to a shop says where its reader comes from
					}
					handed = handed || slices.ContainsFunc(names, func(name string) bool { return holdsAddress(value, name) })
				}
			}
		}
		if handed {
			links++
		}
		return handed
	}
	loose := func(n *html.Node) bool {
		return isControl(n) || n.DataAtom == atom.Label || n.DataAtom == atom.A && placeOf(n, page) != ""
	}
	found := clusters(doc, shares, loose, func(c cluster) bool { return !c.words && c.others == 0 })
	if links < 2 {
		return nil
	}
	return slices.DeleteFunc(found, func(n *html.Node) bool { return !isAlone(n) })
}

// pictures are what the names of pictures end with. A link to share a page may hand one over.
var pictures = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true}

// isOfOthers reports whether a value is the address of a page of another site.
func isOfOthers(value, site string) bool {
	to, err := url.Parse(value)
	return err == nil && (to.Scheme == "http" || to.Scheme == "https") && hosts.Site(to.Hostname()) != site && !pictures[strings.ToLower(path.Ext(to.Path))]
}

// holdsAddress reports whether a text holds an address, and not only one that begins like it.
func holdsAddress(text, address string) bool {
	for {
		_, after, ok := strings.Cut(text, address)
		if !ok {
			return false
		}
		if after = strings.TrimPrefix(after, "/"); after == "" || !says(rune(after[0])) && !strings.ContainsRune("-_%./", rune(after[0])) {
			return true
		}
		text = after
	}
}

// siteOf is what the hosts of one owner have in common, of the host in an address.
func siteOf(address string) string {
	to, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return hosts.Site(to.Hostname())
}
