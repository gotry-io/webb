package content

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/failure"
)

// MaxNodes is how many elements, texts and attributes a page may hold, those among them
// that a reader of HTML adds.
const MaxNodes = 2_000_000

// ParseHTML reads HTML into a tree, as browsers do, whose texts and attributes hold only
// what a text may.
func ParseHTML(ctx context.Context, text []byte) (*html.Node, error) {
	doc, _, err := parseHTML(ctx, text, 0)
	return doc, err
}

// parseHTML is ParseHTML for a part of a page whose others hold so many elements, texts and
// attributes. It also returns how many they hold with it.
func parseHTML(ctx context.Context, text []byte, others int) (*html.Node, int, error) {
	doc, nodes, err := parse(ctx, text, others)
	if err != nil {
		return nil, 0, err
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode {
			n.Data = chars.CleanName(n.Data)
		} else {
			n.Data = chars.Clean(n.Data)
		}
		for i := range n.Attr {
			a := &n.Attr[i]
			a.Key = chars.CleanName(a.Key)
			if slices.Contains(addresses, a.Key) || slices.Contains(lateSources, a.Key) {
				a.Val = chars.CleanAddress(a.Val)
			} else {
				a.Val = chars.Clean(a.Val)
			}
		}
	}
	return doc, nodes, nil
}

// parse reads HTML into a tree.
//
// Browsers repeat what a page never closed: where a paragraph ends with 400 open <i> in
// it, the next text stands in 400 more. A page of 200 KB becomes hundreds of millions of
// elements that way, inside one call of a library that cannot be interrupted. So the
// library is given the page tag by tag, and between two of them it is seen what it has
// repeated and what the next tag can make it repeat.
func parse(ctx context.Context, text []byte, others int) (*html.Node, int, error) {
	f := &feeder{ctx: ctx, text: text, nodes: others}
	doc, err := html.ParseWithOptions(f, watched(html.ParseOptionEnableScripting(true), f.watch))
	switch {
	case f.err != nil:
		return nil, 0, f.err
	case err != nil && strings.Contains(err.Error(), "open stack of elements exceeds"):
		return nil, 0, failure.New(failure.TooLarge, "the page's elements are nested too deep in one another")
	case err != nil:
		return nil, 0, failure.New(failure.UnsupportedType, "the page is not HTML that can be read: %w", err)
	}
	return doc, f.nodes, nil
}

// watched is an option of the library that shows its parser and does nothing else. The
// parser's type has no name outside the library, so it is taken from an option that is
// there.
func watched[Option ~func(Parser), Parser any](_ Option, show func(any)) Option {
	return func(p Parser) { show(p) }
}

// A feeder is the page as the library reads it: in pieces that each end with a tag. The
// library asks for the next one when it is done with all before it.
type feeder struct {
	ctx   context.Context
	text  []byte
	at    int // how much was given
	until int // where the piece being given ends
	nodes int // that the tree may hold by now, and other parts of the page
	err   error

	// What the library's parser knows: the elements that are open, those among them and
	// before that are to be repeated until they are closed ("active formatting elements"),
	// and the piece of the text it has begun.
	open, active      reflect.Value
	begun             reflect.Value // the start and the end of the piece
	rawTag, inForeign reflect.Value // what a text without tags in it ends with, and whether CDATA is one
	before            []*html.Node  // the active elements when the last piece was given
	from              int           // where they stand among all active ones
	repeats           int           // how often the piece may have repeated each
}

func (f *feeder) watch(parser any) {
	p := reflect.ValueOf(parser).Elem()
	f.open, f.active = p.FieldByName("oe"), p.FieldByName("afe")
	t := p.FieldByName("tokenizer").Elem()
	f.begun, f.rawTag, f.inForeign = t.FieldByName("raw"), t.FieldByName("rawTag"), t.FieldByName("allowCDATA")
}

func (f *feeder) Read(p []byte) (int, error) {
	if f.at == len(f.text) {
		return 0, io.EOF
	}
	if f.at == f.until {
		if f.next(); f.err != nil {
			return 0, f.err
		}
	}
	n := copy(p, f.text[f.at:f.until])
	f.at += n
	return n, nil
}

// next finds the next piece and counts what it brings.
func (f *feeder) next() {
	if f.ctx.Err() != nil {
		f.err = failure.New(failure.Timeout, "reading the page's HTML took longer than allowed")
		return
	}
	begun, rawTag, foreign := f.at-int(f.begun.Field(1).Int()-f.begun.Field(0).Int()), f.rawTag.String(), f.inForeign.Bool()
	end, tag := pieceOf(f.text[begun:], rawTag, foreign)
	if f.until = begun + end; f.until > f.at && begun < f.at {
		return // the rest of what was counted
	}
	if f.until <= f.at {
		// The library looks beyond the piece, or sees a longer one, such as a script with
		// another one in it.
		end, tag = pieceOf(f.text[f.at:], rawTag, foreign)
		f.until = f.at + end
	}
	f.nodes += f.repeated() + tag.nodes
	next := 0 // what the piece can repeat at once
	for _, n := range f.before {
		next += 1 + len(n.Attr)
	}
	f.repeats = 1
	if tag.formats {
		times, each := f.misnested(tag.name)
		f.nodes += times * each
		f.repeats = max(times, 1)
	}
	if tag.name == atom.Html || tag.name == atom.Body {
		// The attributes of another one go to the first, and are compared with all it has.
		for i := range min(f.open.Len(), 2) {
			f.nodes += len(element(f.open, i).Attr)
		}
	}
	if f.nodes+next > MaxNodes {
		f.err = failure.New(failure.TooLarge, "the page holds more than %d elements", MaxNodes)
	} else if f.nodes+next > LargeNodes {
		f.err = Turn(f.ctx)
	}
}

func element(stack reflect.Value, i int) *html.Node {
	return (*html.Node)(stack.Index(i).UnsafePointer())
}

// repeated counts what the last piece repeated: an element that is repeated gives its
// place to the new one. It then notes those that the next one may repeat.
func (f *feeder) repeated() int {
	count, all := 0, f.active.Len()
	for i, n := range f.before {
		if at := f.from + i; at < all {
			if now := element(f.active, at); now != n {
				count += f.repeats * (1 + len(now.Attr))
			}
		}
	}
	f.from = all
	for f.from > 0 && element(f.active, f.from-1).Type == html.ElementNode {
		f.from-- // what stands before a table's cell is not repeated in it
	}
	f.before = f.before[:0]
	for i := f.from; i < all; i++ {
		f.before = append(f.before, element(f.active, i))
	}
	return count
}

// misnested is how often a tag that ends an element repeats it, and those within it: once
// for each block that is open within it, and at most eight times. each is what the element
// itself brings.
func (f *feeder) misnested(name atom.Atom) (times, each int) {
	for i := len(f.before) - 1; i >= 0; i-- {
		if n := f.before[i]; n.DataAtom == name {
			for at := f.open.Len() - 1; at >= 0; at-- {
				if element(f.open, at) == n {
					return min(f.open.Len()-1-at, 8), 1 + len(n.Attr)
				}
			}
			break // it is closed, and to be repeated
		}
	}
	return 0, 0
}

// A tagged says what a piece brings to the tree.
type tagged struct {
	name    atom.Atom
	formats bool // it ends an element that would else be repeated
	nodes   int
}

// pieceOf is the length of the piece a text begins with, and what it brings: the text up
// to a tag, and the tag. rawTag is the element that a text without tags ends with.
func pieceOf(text []byte, rawTag string, foreign bool) (int, tagged) {
	var out tagged
	at := 0
	if rawTag != "" {
		at = endOfRaw(text, rawTag)
		out.nodes++
	}
	for ; at+1 < len(text); at++ {
		n := bytes.IndexByte(text[at:], '<')
		if n < 0 || at+n+1 == len(text) {
			break
		}
		if at += n; at > 0 {
			out.nodes = 1
		}
		switch c := text[at+1]; {
		case letter(c):
			end, name, attributes := tagOf(text[at+1:])
			out.name, out.nodes = name, out.nodes+1+attributes
			out.formats = name == atom.A || name == atom.Nobr
			return at + 1 + end, out
		case c == '/' && at+2 < len(text) && letter(text[at+2]):
			end, name, _ := tagOf(text[at+2:])
			if name == atom.P || name == atom.Br {
				out.nodes++ // one that ends nothing is an element of its own
			}
			out.name, out.formats = name, true
			return at + 2 + end, out
		case c == '/' || c == '!' || c == '?':
			out.nodes++
			if at > 0 {
				return at + 2, out // whether CDATA may follow is known after the text
			}
			return declaration(text, foreign), out
		}
	}
	return len(text), tagged{nodes: 1}
}

func letter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func space(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' }

// tagOf reads a tag from its name on: where it ends, its name, and how many attributes it
// has. What follows is as the library reads them.
func tagOf(text []byte) (end int, name atom.Atom, attributes int) {
	at := 0
	skip := func() {
		for at < len(text) && space(text[at]) {
			at++
		}
	}
	for at < len(text) && !space(text[at]) && text[at] != '/' && text[at] != '>' {
		at++
	}
	name = atom.Lookup(bytes.ToLower(text[:min(at, 20)]))
	for skip(); at < len(text); skip() {
		if text[at] == '>' {
			return at + 1, name, attributes
		}
		from := at
		for at < len(text) && !space(text[at]) && text[at] != '/' && text[at] != '>' && (text[at] != '=' || at == from) {
			at++
		}
		if at > from {
			attributes++
		}
		if skip(); at == len(text) {
			break
		}
		if text[at] == '/' {
			at++
			continue
		}
		if text[at] != '=' {
			continue
		}
		at++
		if skip(); at == len(text) {
			break
		}
		if quote := text[at]; quote == '"' || quote == '\'' {
			n := bytes.IndexByte(text[at+1:], quote)
			if n < 0 {
				return len(text), name, attributes
			}
			at += n + 2
			continue
		}
		for at < len(text) && !space(text[at]) && text[at] != '>' {
			at++
		}
	}
	return len(text), name, attributes
}

// endOfRaw is where the text of an element ends that holds no tags, such as a script.
func endOfRaw(text []byte, tag string) int {
	for at := 0; tag != "plaintext"; at++ {
		n := bytes.Index(text[at:], []byte("</"))
		if n < 0 {
			break
		}
		at += n
		if end := at + 2 + len(tag); end < len(text) && bytes.EqualFold(text[at+2:end], []byte(tag)) && (space(text[end]) || text[end] == '/' || text[end] == '>') {
			return at
		}
	}
	return len(text)
}

// declaration is where a comment ends, or what is read as one.
func declaration(text []byte, foreign bool) int {
	ends := func(from int, with string) int {
		if n := bytes.Index(text[min(from, len(text)):], []byte(with)); n >= 0 {
			return min(from, len(text)) + n + len(with)
		}
		return len(text)
	}
	switch {
	case bytes.HasPrefix(text, []byte("<!-->")), bytes.HasPrefix(text, []byte("<!--->")):
		return ends(0, ">")
	case bytes.HasPrefix(text, []byte("<!--")):
		end := ends(4, "-->")
		if n := bytes.Index(text[4:end], []byte("--!>")); n >= 0 {
			return 4 + n + 4
		}
		return end
	case foreign && bytes.HasPrefix(text, []byte("<![CDATA[")):
		return ends(9, "]]>")
	}
	return ends(2, ">")
}
