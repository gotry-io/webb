package content

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/failure"
)

// The pieces in which React sends a page (docs/design/reading.md, A page that is sent in
// pieces): what is ready first, with a template where something is still to come, and that
// behind it, hidden, for a script to put into its place.

// assemble puts each piece into its place, as that script does. A page that it has run on has
// none left.
func assemble(b *Budget, doc *html.Node) error {
	a := assembly{places: map[string]*html.Node{}, begun: map[*html.Node]bool{}}
	var pieces []*html.Node
	for n := range doc.Descendants() {
		switch kind, name := pieceNamed(n); {
		case kind == 'S':
			pieces = append(pieces, n)
		case kind != 0 && a.places[name] == nil:
			a.places[name] = n
		}
	}
	for _, piece := range pieces {
		if err := a.put(piece); err != nil {
			return err
		}
		if !b.Goes() {
			break
		}
	}
	return b.Err()
}

type assembly struct {
	places map[string]*html.Node // by the name of the piece they are for
	begun  map[*html.Node]bool   // the pieces that have been put into their places, or are being
}

// put puts a piece into its place. Those that the place stands in go before, so that nothing
// is moved twice.
func (a *assembly) put(piece *html.Node) error {
	for waiting := []*html.Node{piece}; len(waiting) > 0; {
		piece = waiting[len(waiting)-1]
		_, name := pieceNamed(piece)
		place := a.places[name]
		a.begun[piece] = true
		if place == nil {
			waiting = waiting[:len(waiting)-1]
			continue
		}
		deep, itself := 0, false
		var around *html.Node
		for n := place.Parent; n != nil && deep <= maxDeep; n = n.Parent {
			if deep++; n == piece {
				itself = true
			} else if kind, _ := pieceNamed(n); kind == 'S' && !a.begun[n] && around == nil {
				around = n
			}
		}
		if around != nil && !itself {
			waiting = append(waiting, around)
			continue
		}
		waiting = waiting[:len(waiting)-1]
		delete(a.places, name)
		if itself {
			continue
		}
		if deep+height(piece) > maxDeep {
			return failure.New(failure.TooLarge, "the page's elements are nested too deep in one another")
		}
		if kind, _ := pieceNamed(place); kind == 'B' {
			if place = cleared(place); place == nil {
				continue
			}
		}
		piece.Parent.RemoveChild(piece)
		for c := piece.FirstChild; c != nil; c = piece.FirstChild {
			piece.RemoveChild(c)
			place.Parent.InsertBefore(c, place)
		}
		if place.Type == html.ElementNode {
			place.Parent.RemoveChild(place)
		}
	}
	return nil
}

// pieceNamed is what an element is for such a page: a piece (S), the place of one (P), or the
// place of one that something else is shown in until then (B). Its name is the same for a
// piece and its place, and has what the author put before those of the page.
func pieceNamed(n *html.Node) (kind byte, name string) {
	if n.Type != html.ElementNode {
		return 0, ""
	}
	id := attribute(n, "id")
	at := strings.LastIndexByte(id, ':')
	if at < 1 {
		return 0, ""
	}
	switch kind = id[at-1]; {
	case kind == 'S' && n.DataAtom != atom.Template, (kind == 'B' || kind == 'P') && n.DataAtom == atom.Template:
		return kind, id[:at-1] + id[at:]
	}
	return 0, ""
}

// cleared takes away what is shown until a piece is there, and returns the comment behind it.
// That stands where the comment that began it is closed. It is nil on a page that has none.
func cleared(place *html.Node) *html.Node {
	end, within := place.NextSibling, 0
	for ; end != nil; end = end.NextSibling {
		if end.Type != html.CommentNode {
			continue
		}
		switch end.Data {
		case "$", "$?", "$~", "$!", "&":
			within++
			continue
		case "/$", "/&":
			within--
		}
		if within < 0 {
			break
		}
	}
	if end == nil {
		return nil
	}
	for n := place; n != end; {
		next := n.NextSibling
		n.Parent.RemoveChild(n)
		n = next
	}
	return end
}
