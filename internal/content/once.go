package content

import (
	"iter"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	// shortText is how many bytes a text has that is compared with the same one for the ear.
	shortText = 400
	// near is how many hidden elements may stand between the two.
	near = 4
)

// sayOnce takes out what is said a second time: what is hidden from one who listens and
// stands beside the same for him, and the title of a link or an image that repeats it.
func sayOnce(b *Budget, doc *html.Node) {
	isHidden := func(n *html.Node) bool { return attribute(n, "aria-hidden") == "true" }
	hidden, gone := matching(doc, isHidden), map[*html.Node]bool{}
	for _, n := range hidden {
		if !b.Goes() {
			return
		}
		seen := textOf(n, shortText)
		if seen == "" || len(seen) > shortText || hasImage(n) || inTable(n) {
			continue
		}
		for _, side := range []func(*html.Node) *html.Node{before, after} {
			next := nextTo(n, side)
			for i := 0; i < near && next != nil && isHidden(next); i++ {
				next = nextTo(next, side)
			}
			if next == nil || isHidden(next) {
				continue
			}
			heard := textOf(next, shortText)
			if len(heard) > shortText {
				continue
			}
			same, way := compact(next) == compact(n), !holdsNoWay(n)
			if same && (!way || !holdsNoWay(next)) || !way && isPhrase(next) && (tells(heard, seen) || tells(heard, inParts(n))) {
				gone[n] = true
				break
			}
		}
	}
	var out []*html.Node
	for _, n := range hidden {
		// The sign between two, as in $10 – $20, goes with them.
		if gone[n] || !hasWords(n) && !hasImage(n) && gone[nextTo(n, before)] && gone[nextTo(n, after)] {
			out = append(out, n)
		}
	}
	remove(out)
	for n := range doc.Descendants() {
		if title := attribute(n, "title"); title != "" && (n.DataAtom == atom.A || n.DataAtom == atom.Img) {
			if !b.Goes() {
				return
			}
			if strings.EqualFold(title, attribute(n, "alt")) || strings.EqualFold(title, textOf(n, len(title))) {
				n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "title" })
			}
		}
	}
}

// inTable reports whether an element has a place in a table, which the others keep theirs by.
func inTable(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Td, atom.Th, atom.Tr, atom.Thead, atom.Tbody, atom.Tfoot:
		return true
	}
	return false
}

// inParts is the text of an element with a space between any two that it is made of, as in
// the 19 and the raised 99 of a price.
func inParts(n *html.Node) string {
	var parts []string
	for c := range n.Descendants() {
		if c.Type == html.TextNode && !unseen[c.Parent.DataAtom] {
			parts = append(parts, c.Data)
		}
	}
	return strings.Join(parts, " ")
}

// holdsNoWay reports whether an element neither is nor holds a link, a button or a heading.
func holdsNoWay(n *html.Node) bool {
	is := func(n *html.Node) bool {
		return n.DataAtom == atom.A || n.DataAtom == atom.Button || isHeading(n)
	}
	if is(n) {
		return false
	}
	for c := range n.Descendants() {
		if is(c) {
			return false
		}
	}
	return true
}

// isPhrase reports whether an element is a line of words: no block in it has any.
func isPhrase(n *html.Node) bool {
	is := n.Type == html.ElementNode
	var walk func(*html.Node) bool // whether it has words
	walk = func(n *html.Node) bool {
		has := n.Type == html.TextNode && strings.ContainsFunc(n.Data, says)
		for c := range n.ChildNodes() {
			if walk(c) {
				has, is = true, is && !blocks[c.DataAtom]
			}
		}
		return has
	}
	walk(n)
	return is
}

// tells reports whether a text says every word and every number of another one, in their
// order. It may write them out: 1h is 1 hour, 17 Dec is 17 December, 0:58 is 00:00:58.
func tells(heard, seen string) bool {
	told := slices.Collect(wordsOf(heard))
	any, number := false, false // whether the word before this one was a number
	for word := range wordsOf(seen) {
		first, _ := edges(word)
		at := slices.Index(told, word)
		if at < 0 && !unicode.IsDigit(first) && (number || len(word) > utf8.RuneLen(first)) {
			// It is the next word, and at the beginning, as in "per month", the second.
			next := told[:min(len(told), 1)]
			if !any {
				next = told[:min(len(told), 2)]
			}
			at = slices.IndexFunc(next, func(long string) bool { return shortens(word, long) })
		}
		if at < 0 {
			return false
		}
		told, any, number = told[at+1:], true, unicode.IsDigit(first)
	}
	return any
}

// shortens reports whether a word is another one without some of its letters, but with its first.
func shortens(short, long string) bool {
	if first, _ := edges(short); !strings.HasPrefix(long, string(first)) {
		return false
	}
	for _, r := range short {
		at := strings.IndexRune(long, r)
		if at < 0 {
			return false
		}
		long = long[at+utf8.RuneLen(r):]
	}
	return true
}

// wordsOf are the words of a text in small letters, and its numbers without zeros in front.
func wordsOf(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		text = strings.ToLower(text)
		for text != "" {
			first, size := utf8.DecodeRuneInString(text)
			if !says(first) {
				text = text[size:]
				continue
			}
			end := strings.IndexFunc(text, func(r rune) bool {
				return unicode.IsDigit(r) != unicode.IsDigit(first) || !says(r) && !unicode.IsMark(r)
			})
			if end < 0 {
				end = len(text)
			}
			word := text[:end]
			if unicode.IsDigit(first) {
				word = strings.TrimLeft(word[:end-1], "0") + word[end-1:]
			}
			if !yield(word) {
				return
			}
			text = text[end:]
		}
	}
}

// unrepeat leaves one of the copies in an element that holds nothing but its own name, over
// and over: a style moves one away as the other comes.
func unrepeat(n *html.Node) {
	const copies = 4
	name := oneLine(attribute(n, "aria-label"))
	if name == "" {
		return
	}
	word := strings.ReplaceAll(name, " ", "")
	text := strings.ReplaceAll(textOf(n, copies*len(name)), " ", "")
	if len(text) <= len(word) || strings.ReplaceAll(text, word, "") != "" || hasImage(n) {
		return
	}
	n.FirstChild, n.LastChild = nil, nil
	n.AppendChild(&html.Node{Type: html.TextNode, Data: name})
}
