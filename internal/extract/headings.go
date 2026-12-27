package extract

import (
	"slices"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/content"
)

// A span is where an element stands in the page's order: its own place, and that of the
// last element in it.
type span struct{ at, last int }

// placed finds the span of each of the page's elements, once.
func (r *reading) placed() {
	if r.spans != nil {
		return
	}
	r.spans = map[*html.Node]span{}
	var walk func(*html.Node)
	next := 0
	walk = func(n *html.Node) {
		at := next
		if n.Type == html.ElementNode {
			next++
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode {
			r.spans[n] = span{at, next - 1}
		}
	}
	walk(r.doc)
}

// matching are the page's elements that a selector matches, in its order.
func (r *reading) matching(root *html.Node, s *content.Selector) (out []*html.Node, err error) {
	err = r.each(root, s, func(n *html.Node) (bool, error) {
		out = append(out, n)
		return true, nil
	})
	return out, err
}

// after is the place in a list, in the page's order, of the first element that begins
// behind a place in the page.
func (r *reading) after(list []*html.Node, at int) int {
	return sort.Search(len(list), func(i int) bool { return r.spans[list[i]].at > at })
}

// above is the last element that a selector matches among those that begin before one,
// nil for none.
func (r *reading) above(n *html.Node, s *content.Selector) (*html.Node, error) {
	r.placed()
	list, known := r.over[s]
	if !known {
		var err error
		if list, err = r.matching(r.doc, s); err != nil {
			return nil, err
		}
		if r.over == nil {
			r.over = map[*content.Selector][]*html.Node{}
		}
		r.over[s] = list
	}
	if i := r.after(list, r.spans[n].at-1); i > 0 {
		return list[i-1], nil
	}
	return nil, nil
}

// sections visits each element that a selector matches with what follows it: up to the
// next one, to a heading above its own, or to the end of the element that all are in.
func (r *reading) sections(root *html.Node, s *content.Selector, visit func(place) error) error {
	heads, err := r.matching(root, s)
	if err != nil || len(heads) == 0 {
		return err
	}
	r.placed()
	var headings []*html.Node
	for n := range root.Descendants() {
		if level(n) > 0 {
			headings = append(headings, n)
		}
	}
	around := r.around(heads)
	for _, head := range heads {
		if err := r.late(); err != nil {
			return err
		}
		of := r.spans[head]
		var end *html.Node
		if next := r.after(heads, of.last); next < len(heads) {
			end = heads[next]
		}
		if i := r.after(headings, of.at-1); i < len(headings) && r.spans[headings[i]].at <= of.last {
			own := level(headings[i])
			for _, h := range headings[r.after(headings, of.last):] {
				if end != nil && r.spans[h].at >= r.spans[end].at {
					break
				}
				if level(h) < own {
					end = h
					break
				}
			}
		}
		if err := visit(place{node: head, section: true, following: r.following(head, around, end)}); err != nil {
			return err
		}
	}
	return nil
}

// level is that of a heading, 0 for what is none.
func level(n *html.Node) int {
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return int(n.Data[1] - '0')
	}
	return 0
}

// around is the innermost element that all of a list's are in. A single one may have an
// element of its own around it, with what follows behind that.
func (r *reading) around(heads []*html.Node) *html.Node {
	in := heads[0].Parent
	if len(heads) == 1 {
		for n := heads[0]; in.Type == html.ElementNode && in.Parent != nil && !followed(n); n, in = in, in.Parent {
		}
		return in
	}
	last := r.spans[heads[len(heads)-1]].at
	for in.Type == html.ElementNode && r.spans[in].last < last {
		in = in.Parent
	}
	return in
}

// followed says whether an element has something to read behind it, beside it.
func followed(n *html.Node) bool {
	for n = n.NextSibling; n != nil; n = n.NextSibling {
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" || n.Type == html.ElementNode && content.TextOf(n) != "" {
			return true
		}
	}
	return false
}

// following are the largest elements and texts that stand whole between one element and
// another, or the end of the one around both when that is nil.
func (r *reading) following(head, around, end *html.Node) (out []*html.Node) {
	stop := -1
	if end != nil {
		stop = r.spans[end].at
	}
	var take func(*html.Node) (ended bool)
	take = func(n *html.Node) bool {
		if n.Type == html.ElementNode && stop >= 0 && r.spans[n].last >= stop {
			if n != end {
				for c := n.FirstChild; c != nil && !take(c); c = c.NextSibling {
				}
			}
			return true
		}
		out = append(out, n)
		return false
	}
	for n := head; n != nil && n != around; n = n.Parent {
		for c := n.NextSibling; c != nil; c = c.NextSibling {
			if take(c) {
				return slices.Clip(out)
			}
		}
	}
	return slices.Clip(out)
}
