package content

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// traitsOf are what a page is built of, each once, by which a kind of page is known among
// those of its site: the scripts it loads, the classes of its elements, and what stands empty,
// as a place does that a script is to fill.
func traitsOf(doc *html.Node, base *url.URL) []string {
	var out []string
	seen := map[string]bool{}
	add := func(kind, name string) {
		if trait := kind + name; !seen[trait] {
			seen[trait] = true
			out = append(out, trait)
		}
	}
	for n := range doc.Descendants() {
		switch {
		case n.Type != html.ElementNode || n.Namespace != "":
			continue
		case n.DataAtom == atom.Script:
			if src, err := base.Parse(attribute(n, "src")); err == nil && attribute(n, "src") != "" && runs(n) {
				src.RawQuery, src.Fragment = "", ""
				add("script ", src.String())
			}
			continue
		}
		empty := standsEmpty(n)
		if empty {
			add("empty ", n.Data)
		}
		for _, class := range classes(n) {
			class = unnumbered(class)
			add("class ", class)
			if empty {
				add("empty .", class)
			}
		}
	}
	return out
}

// standsEmpty reports whether an element holds nothing where others of its name hold something.
func standsEmpty(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Img, atom.Br, atom.Hr, atom.Wbr, atom.Input, atom.Source, atom.Track, atom.Area, atom.Base, atom.Col, atom.Embed, atom.Link, atom.Meta, atom.Param, // never
		atom.Style, atom.Title, atom.Iframe, atom.Textarea, atom.Option, atom.Td, atom.Th: // or seldom
		return false
	}
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode || c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" {
			return false
		}
	}
	return true
}

// unnumbered is a class with each number in it as 0. Many sites number their pages there, as in
// "postid-1234".
func unnumbered(class string) string {
	if !strings.ContainsAny(class, "0123456789") {
		return class
	}
	var out strings.Builder
	number := false
	for i := range len(class) {
		digit := class[i] >= '0' && class[i] <= '9'
		switch {
		case !digit:
			out.WriteByte(class[i])
		case !number:
			out.WriteByte('0')
		}
		number = digit
	}
	return out.String()
}
