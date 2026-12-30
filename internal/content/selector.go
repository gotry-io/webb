package content

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"regexp"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// maxSelector is how many bytes a selector may have.
const maxSelector = 2_000

// A Selector is a CSS selector, or several with commas between them. It is safe for
// concurrent use.
//
// cascadia says what an element itself must be. How elements stand to one another is
// followed here: cascadia tries every way through a page's levels, which for five steps
// on a page made for it takes minutes, and cannot be interrupted.
type Selector struct {
	// Own is that it holds a pseudo-class CSS does not have, which a browser does not know.
	Own    bool
	chains []chain
}

// A chain is what an element and those around it must be, the element itself last.
type chain []link

type link struct {
	how  byte             // it stands to the one before: ' ', '>', '+' or '~', and 0 for the first
	base cascadia.Matcher // nil for the element whose :has() it is in
	with []condition
}

// A condition is a pseudo-class that holds selectors: "not", "is", which is "where" too, or
// "has", whose chains begin with the element it is asked of.
type condition struct {
	name   string
	chains []chain
}

// anXPath tells what browsers and other tools may have copied in place of a selector.
var anXPath = regexp.MustCompile(`^\s*(xpath1?:|\(*\.?/)`)

// ParseSelector reads a selector.
func ParseSelector(text string) (*Selector, error) {
	if len(text) > maxSelector {
		return nil, fmt.Errorf("it has more than %d characters", maxSelector)
	}
	p := selectorParser{text: text}
	chains, err := p.group(false)
	if err == nil && p.at < len(p.text) {
		err = p.wrong()
	}
	if err != nil {
		if anXPath.MatchString(text) {
			return nil, errors.New("it is an XPath, and webb takes CSS, such as h1 or .price")
		}
		return nil, err
	}
	return &Selector{Own: p.own, chains: chains}, nil
}

func mustSelector(text string) *Selector {
	s, err := ParseSelector(text)
	if err != nil {
		panic(err)
	}
	return s
}

type selectorParser struct {
	text   string
	at     int
	within bool // a :has()
	own    bool // as a Selector's
}

func (p *selectorParser) next() byte {
	if p.at < len(p.text) {
		return p.text[p.at]
	}
	return 0
}

// wrong says that something else should stand here.
func (p *selectorParser) wrong() error {
	if p.at >= len(p.text) {
		return errors.New("it ends where something is to follow")
	}
	return fmt.Errorf("%q is not to be in it here", p.text[p.at:p.at+1])
}

// space passes over white space and comments, and reports whether there was any.
func (p *selectorParser) space() bool {
	from := p.at
	for p.at < len(p.text) {
		if strings.IndexByte(" \t\r\n\f", p.text[p.at]) >= 0 {
			p.at++
			continue
		}
		comment, begun := strings.CutPrefix(p.text[p.at:], "/*")
		length := strings.Index(comment, "*/")
		if !begun || length < 0 {
			break
		}
		p.at += len("/*") + length + len("*/")
	}
	return p.at > from
}

// group reads selectors with commas between them, up to the end or a parenthesis. Those of a
// :has() may begin with how what they name stands to its element.
func (p *selectorParser) group(has bool) ([]chain, error) {
	var out []chain
	for {
		c, err := p.chain(has)
		if err != nil {
			return nil, err
		}
		if out = append(out, c); p.next() != ',' {
			return out, nil
		}
		p.at++
	}
}

func (p *selectorParser) chain(has bool) (chain, error) {
	var out chain
	p.space()
	how := byte(0)
	if has {
		out, how = chain{link{}}, ' '
		if c := p.next(); c == '>' || c == '+' || c == '~' {
			how = c
			p.at++
			p.space()
		}
	}
	for {
		l, err := p.link()
		if err != nil {
			return nil, err
		}
		l.how = how
		out = append(out, l)
		if how = 0; p.space() {
			how = ' '
		}
		switch c := p.next(); c {
		case 0, ',', ')':
			return out, nil
		case '>', '+', '~':
			how = c
			p.at++
			p.space()
		}
	}
}

// endOne are the characters that end what one element must be.
const endOne = " \t\r\n\f>+~,)/"

// link reads what one element must be.
func (p *selectorParser) link() (link, error) {
	var l link
	from := p.at
	var base strings.Builder
	keep := func() { base.WriteString(p.text[from:p.at]) }
	for p.at < len(p.text) && strings.IndexByte(endOne, p.text[p.at]) < 0 {
		switch p.text[p.at] {
		case '\\':
			p.escape()
		case '[':
			p.until(']', true)
		case ':':
			keep()
			from = p.at
			name := p.name()
			switch name {
			case "contains", "containsown", "matches", "matchesown":
				p.own = true
			}
			switch name {
			case "haschild": // cascadia has it, and would try every way through what an element holds
				return l, errors.New(":haschild() is not CSS, which writes it as :has(> a)")
			case "not", "is", "where", "has":
				has, outer := name == "has", p.within
				if has && outer {
					return l, errors.New(":has() holds another, which CSS does not allow")
				}
				p.within = outer || has
				p.at++
				chains, err := p.group(has)
				if err == nil && p.next() != ')' {
					err = p.wrong()
				}
				if err != nil {
					return l, err
				}
				p.at++
				p.within = outer
				if p.at < len(p.text) && strings.IndexByte(endOne+".#[:", p.text[p.at]) < 0 {
					return l, p.wrong() // a name stands in front
				}
				l.with = append(l.with, condition{name, chains})
				from = p.at
			case "":
			default:
				p.at++
				p.until(')', name != "matches" && name != "matchesown")
			}
		default:
			p.at++
		}
	}
	keep()
	text := base.String()
	switch {
	case text == "" && l.with == nil:
		return l, p.wrong()
	case text == "":
		text = "*"
	}
	var err error
	l.base, err = cascadia.Parse(text)
	return l, err
}

// name reads a pseudo-class up to its parenthesis. It is empty when there is none.
func (p *selectorParser) name() string {
	from := p.at + 1
	for p.at++; p.at < len(p.text); p.at++ {
		c := p.text[p.at] | 0x20
		if p.text[p.at] != '-' && (c < 'a' || c > 'z') {
			break
		}
	}
	if p.next() != '(' {
		return ""
	}
	return strings.ToLower(p.text[from:p.at])
}

// until passes over what is in brackets up to their end. In a regular expression a
// quotation mark and a backslash are nothing special, as cascadia reads one.
func (p *selectorParser) until(end byte, quotes bool) {
	open := 0
	for p.at < len(p.text) {
		switch c := p.text[p.at]; {
		case quotes && c == '\\':
			p.escape()
			continue
		case quotes && (c == '"' || c == '\''):
			for p.at++; p.at < len(p.text) && p.text[p.at] != c; p.at++ {
				if p.text[p.at] == '\\' {
					p.at++
				}
			}
		case !quotes && (c == '(' || c == '['):
			open++
		case !quotes && (c == ')' || c == ']') && open > 0:
			open--
		case c == end:
			p.at++
			return
		}
		p.at++
	}
	p.at = len(p.text)
}

// escape passes over a backslash and what it escapes: a character, or up to six
// hexadecimal digits and one white space that ends them.
func (p *selectorParser) escape() {
	p.at++
	digits := 0
	for digits < 6 && p.at < len(p.text) && strings.IndexByte("0123456789abcdefABCDEF", p.text[p.at]) >= 0 {
		digits++
		p.at++
	}
	switch {
	case digits == 0:
		p.at = min(p.at+1, len(p.text))
	case strings.HasPrefix(p.text[min(p.at, len(p.text)):], "\r\n"):
		p.at += 2
	case p.at < len(p.text) && strings.IndexByte(" \t\r\n\f", p.text[p.at]) >= 0:
		p.at++
	}
}

// Match reports whether an element is one the selector names. Once ctx is done it says
// no, so whoever goes through a page asks ctx before believing that nothing matched.
func (s *Selector) Match(ctx context.Context, n *html.Node) bool {
	return matches(ctx, s.chains, n)
}

func matches(ctx context.Context, chains []chain, n *html.Node) bool {
	for _, c := range chains {
		if c.at(ctx, n, nil) == yes {
			return true
		}
	}
	return false
}

// A verdict says whether a chain ends at an element, and if not, which others need not
// be asked. With it, a chain is followed once through an element's surroundings, however
// many steps it has.
type verdict int

const (
	yes       verdict = iota
	no                // not at this element
	noSibling         // nor at one before it, beside it
	never             // nor at one around it
)

// at says whether a chain ends at an element. In a :has() it begins at the element of.
func (c chain) at(ctx context.Context, n, of *html.Node) verdict {
	if ctx.Err() != nil {
		return never // what an element holds can take long to look at
	}
	last, before := c[len(c)-1], c[:len(c)-1]
	switch {
	case last.base == nil && n == of:
		return yes
	case n == of:
		return never // all of the chain is in it or behind it
	case last.base == nil:
		return no
	}
	if n.Type != html.ElementNode || !last.fits(ctx, n) {
		return no
	}
	switch last.how {
	case ' ':
		for p := n.Parent; p != nil; p = p.Parent {
			if v := before.at(ctx, p, of); v == yes || v == never {
				return v
			}
		}
		return never
	case '>':
		if n.Parent == nil {
			return never
		}
		if v := before.at(ctx, n.Parent, of); v == yes || v == never {
			return v
		}
		return noSibling
	case '+':
		s := beside(n)
		if s == nil {
			return noSibling
		}
		return before.at(ctx, s, of)
	case '~':
		for s := beside(n); s != nil; s = beside(s) {
			if v := before.at(ctx, s, of); v != no {
				return v
			}
		}
		return noSibling
	}
	return yes
}

// beside is the element before one, on its level.
func beside(n *html.Node) *html.Node {
	for n = n.PrevSibling; n != nil && n.Type != html.ElementNode; n = n.PrevSibling {
	}
	return n
}

func (l link) fits(ctx context.Context, n *html.Node) bool {
	if !l.base.Match(n) {
		return false
	}
	for _, c := range l.with {
		met := false
		switch c.name {
		case "has":
			met = c.held(ctx, n)
		case "not":
			met = !matches(ctx, c.chains, n)
		default:
			met = matches(ctx, c.chains, n)
		}
		if !met {
			return false
		}
	}
	return true
}

// held reports whether one of the chains of a :has() leads from an element to another.
func (c condition) held(ctx context.Context, n *html.Node) bool {
	for _, chain := range c.chains {
		for to := range chain.ends(n) {
			if ctx.Err() != nil {
				return false
			}
			if chain.at(ctx, to, n) == yes {
				return true
			}
		}
	}
	return false
}

// ends are the places where a chain can end that begins at an element.
func (c chain) ends(n *html.Node) iter.Seq[*html.Node] {
	first, alone := c[1].how, len(c) == 2
	switch {
	case first == '>' && alone:
		return n.ChildNodes()
	case first == '>' || first == ' ':
		return n.Descendants()
	}
	return func(yield func(*html.Node) bool) {
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if !yield(s) {
				return
			}
			if alone {
				continue
			}
			for d := range s.Descendants() {
				if !yield(d) {
					return
				}
			}
		}
	}
}
