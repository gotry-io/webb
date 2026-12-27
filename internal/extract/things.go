package extract

import (
	"cmp"
	"encoding/json/jsontext"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

// The limits of what a page says for machines.
const (
	maxSaid = 100_000 // how much of it is looked at
	maxDeep = 20      // things within one another
	maxText = 2_000   // bytes of a text: what is longer is no name, address or price
)

// A thing is something a page describes for machines, in the words of schema.org.
type thing struct {
	kinds  []string // as Product, without what stands before it in an address
	id     string
	said   []said
	listed bool // it is in a list of things
	open   bool // it is being looked at, so that nothing is a part of itself
}

// A said is one thing that is said of another: a text, a number as it is written, or a
// thing of its own.
type said struct {
	name  string
	text  string
	thing *thing
	shown bool // the text is what the page shows, and written for people
}

// words are what is taken of all that can be said of a thing.
var words = []string{
	"name", "url", "sku", "gtin", "gtin8", "gtin12", "gtin13", "gtin14", "mpn", "productGroupID", "inProductGroupWithID", "isVariantOf",
	"offers", "hasVariant", "price", "priceCurrency", "lowPrice", "highPrice", "priceSpecification", "priceType", "validForMemberTier", "availability",
	"mainEntity", "itemListElement", "item",
}

// is reports whether a thing is of one of the kinds.
func (t *thing) is(kinds ...string) bool {
	return slices.ContainsFunc(t.kinds, func(k string) bool { return slices.Contains(kinds, k) })
}

// text is the first text that is said by one of the names, in their order.
func (t *thing) text(names ...string) said {
	for _, name := range names {
		for _, s := range t.said {
			if s.name == name && s.thing == nil {
				return s
			}
		}
	}
	return said{}
}

// has reports whether anything is said by a name.
func (t *thing) has(name string) bool {
	return slices.ContainsFunc(t.said, func(s said) bool { return s.name == name })
}

// kindOf is the last part of a word that can be an address: InStock of
// https://schema.org/InStock.
func kindOf(word string) string {
	return word[strings.LastIndexAny(word, "/#:")+1:]
}

// things are what a page describes in one of the ways there are, in the page's order.
type things struct {
	r      *reading
	top    []*thing          // those that are no part of another
	byID   map[string]*thing // of which something is said
	count  int
	broken bool // some of it is not to be read
}

// step counts what is looked at, and is a failure when that is too much.
func (t *things) step() error {
	if t.count++; t.count > maxSaid {
		return failure.New(failure.TooLarge, "the page says more than %d things for machines", maxSaid)
	}
	return t.r.late()
}

// say adds a text or a thing to what is said of one.
func (t *things) say(of *thing, s said) error {
	if s.thing == nil {
		if s.name == "name" && !s.shown {
			s.text = html.UnescapeString(s.text) // shops write it as in their HTML
		}
		// JSON and a name written twice have ways to write any character.
		if s.text = strings.Join(strings.Fields(chars.Clean(s.text)), " "); s.text == "" || len(s.text) > maxText {
			return nil
		}
		if err := t.r.count(s.name, jsontext.Value(s.text)); err != nil {
			return err
		}
	}
	of.said = append(of.said, s)
	return nil
}

// jsonLD reads the scripts of a page that hold JSON-LD.
func (r *reading) jsonLD() (*things, error) {
	t := &things{r: r, byID: map[string]*thing{}}
	for n := range r.doc.Descendants() {
		if n.DataAtom != atom.Script || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(attribute(n, "type"))), "application/ld+json") {
			continue
		}
		var text strings.Builder
		for c := range n.ChildNodes() {
			text.WriteString(c.Data)
		}
		// Shops put a description there as it is, with its line breaks. Outside a text these
		// are spaces as well.
		v := jsontext.Value(strings.Map(func(c rune) rune { return max(c, ' ') }, text.String()))
		if !v.IsValid(lenient) {
			t.broken = t.broken || strings.TrimSpace(string(v)) != ""
			continue
		}
		if err := t.value(nil, "", v, 0); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// value takes what a value of JSON-LD says: of a thing by a name, or of the page.
func (t *things) value(of *thing, name string, v jsontext.Value, deep int) error {
	if err := t.step(); err != nil || deep > maxDeep {
		return err
	}
	switch v.Kind() {
	case '"', '0':
		if of == nil {
			return nil
		}
		return t.say(of, said{name: name, text: textIn(v)})
	case '[':
		return t.r.members(v, func(_ string, _ int, item jsontext.Value) (bool, error) {
			return true, t.value(of, name, item, deep+1)
		})
	case '{':
		one := &thing{}
		if err := t.r.members(v, func(name string, _ int, member jsontext.Value) (bool, error) {
			switch {
			case name == "@id" && member.Kind() == '"' && len(member) <= maxText:
				one.id = textIn(member)
			case name == "@type" && member.Kind() == '"':
				one.kinds = []string{kindOf(textIn(member))}
			case name == "@type" && member.Kind() == '[':
				return true, t.r.members(member, func(_ string, _ int, kind jsontext.Value) (bool, error) {
					if kind.Kind() == '"' {
						one.kinds = append(one.kinds, kindOf(textIn(kind)))
					}
					return true, t.step()
				})
			case name == "@graph":
				return true, t.value(nil, "", member, deep+1)
			case slices.Contains(words, name):
				return true, t.value(one, name, member, deep+1)
			}
			return true, nil
		}); err != nil {
			return err
		}
		if one.id != "" && len(one.said) > 0 && t.byID[one.id] == nil {
			t.byID[one.id] = one
		}
		if of == nil {
			t.top = append(t.top, one)
			return nil
		}
		return t.say(of, said{name: name, thing: one})
	}
	return nil
}

// textIn is a text of JSON, or a number as it is written.
func textIn(v jsontext.Value) string {
	if v.Kind() != '"' {
		return string(v)
	}
	text, _ := jsontext.AppendUnquote(nil, v) // it fails only on what is no UTF-8, which it replaces
	return string(text)
}

// microdata reads what the elements of a page say in their attributes.
func (r *reading) microdata() (*things, error) {
	t := &things{r: r}
	return t, t.within(r.doc, nil)
}

// within takes what the elements in one say, of the thing that is described there.
func (t *things) within(n *html.Node, of *thing) error {
	for c := range n.ChildNodes() {
		if c.Type != html.ElementNode {
			continue
		}
		names, inner := strings.Fields(attribute(c, "itemprop")), of
		scope := has(c, "itemscope")
		if scope {
			inner = &thing{}
			for _, kind := range strings.Fields(attribute(c, "itemtype")) {
				inner.kinds = append(inner.kinds, kindOf(kind))
			}
			if len(names) == 0 {
				t.top = append(t.top, inner)
			}
		}
		for _, name := range names {
			if of == nil || !slices.Contains(words, name) {
				continue
			}
			if err := t.step(); err != nil {
				return err
			}
			s := said{name: name, thing: inner}
			if !scope {
				s = saidBy(c, name)
			}
			if err := t.say(of, s); err != nil {
				return err
			}
		}
		if err := t.within(c, inner); err != nil {
			return err
		}
	}
	return nil
}

// saidBy is what an element says by a name: in the attribute that is there for it, or in
// its text.
func saidBy(n *html.Node, name string) said {
	for _, in := range []string{"content", "value", "href"} {
		// A product's name in a link is what the link shows.
		if has(n, in) && (in != "href" || name == "url" || name == "availability") {
			return said{name: name, text: attribute(n, in)}
		}
	}
	return said{name: name, text: content.TextOf(n), shown: true}
}

func has(n *html.Node, name string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Namespace == "" && a.Key == name })
}

// real is the thing that is meant by one that only names it by its id.
func (t *things) real(one *thing) *thing {
	if len(one.said) == 0 && t.byID[one.id] != nil {
		return t.byID[one.id]
	}
	return one
}

// parts visits the things that are said of one by a name.
func (t *things) parts(of *thing, name string, visit func(*thing) error) error {
	for _, s := range of.said {
		if s.name != name || s.thing == nil {
			continue
		}
		if err := t.step(); err != nil {
			return err
		}
		if err := visit(t.real(s.thing)); err != nil {
			return err
		}
	}
	return nil
}

// find visits every thing that a page is about, and those in its lists as well.
func (t *things) find(visit func(*thing)) error {
	var look func(one *thing, listed bool) error
	look = func(one *thing, listed bool) error {
		if one.open {
			return nil
		}
		one.open = true
		defer func() { one.open = false }()
		one.listed = one.listed || listed
		visit(one)
		for _, name := range []string{"mainEntity", "itemListElement", "item"} {
			if err := t.parts(one, name, func(part *thing) error { return look(part, listed || name != "mainEntity") }); err != nil {
				return err
			}
		}
		return nil
	}
	for _, one := range t.top {
		if err := look(t.real(one), false); err != nil {
			return err
		}
	}
	return nil
}

// An at is where a page is: its address, and the one it calls its own.
type at struct {
	base   *url.URL
	places []string   // host and path
	asked  url.Values // behind the ?
}

// A fit is how an address stands to that of a page.
type fit int

const (
	elsewhere fit = iota // at another path
	beside               // at the page's, and what stands behind the ? says something else
	near                 // and says more
	here                 // and says nothing else
)

// where is the page's place. What its address has behind the ? counts as it was asked for:
// the scripts of many shops write there which variant they show first, and that is another
// one once this one is sold out.
func (r *reading) where() at {
	a := at{base: r.base, asked: url.Values{}}
	place := func(text string) {
		if u, err := r.base.Parse(text); err == nil {
			a.places = append(a.places, placeOf(u))
		}
	}
	ask := func(text string) {
		u, err := r.base.Parse(text)
		if err != nil {
			return
		}
		for name, values := range u.Query() {
			if !a.asked.Has(name) {
				a.asked[name] = values
			}
		}
	}
	place(r.address)
	ask(cmp.Or(r.sent.Asked, r.address))
	for n := range r.doc.Descendants() {
		if n.DataAtom == atom.Link && slices.Contains(strings.Fields(strings.ToLower(attribute(n, "rel"))), "canonical") {
			place(attribute(n, "href"))
			ask(attribute(n, "href"))
			break
		}
	}
	return a
}

// placeOf is a host and a path, without what makes no difference to which page is meant.
func placeOf(u *url.URL) string {
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
}

// fits says how an address stands to the page's, and how much of what stands behind the
// page's ? it names.
func (a at) fits(text string) (fit, int) {
	u, err := a.base.Parse(strings.TrimSpace(text))
	if err != nil || !slices.Contains(a.places, placeOf(u)) {
		return elsewhere, 0
	}
	how, asked := here, u.Query()
	for name, values := range asked {
		switch {
		case !a.asked.Has(name):
			how = min(how, near)
		case !slices.Equal(a.asked[name], values):
			how = beside
		}
	}
	return how, len(asked)
}
