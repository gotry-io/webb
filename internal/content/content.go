// Package content turns a response into what is wanted of it: Markdown, HTML, links and
// metadata (docs/design/reading.md, Main content and Formats). It decides by what the
// page declares, so the same page gives the same answer.
package content

import (
	"bytes"
	"context"
	"mime"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	"github.com/gotry-io/webb/internal/failure"
)

// MaxHTML is the largest page that is taken apart.
const MaxHTML = 10 << 20

// A Selection says which part of a page is its content.
type Selection struct {
	Main    bool // the main content, without the page's frame
	Include []*Selector
	Exclude []*Selector
}

// Select compiles a selection. It fails on a selector that is none.
func Select(main bool, include, exclude []string) (Selection, error) {
	s := Selection{Main: main}
	for _, list := range []struct {
		name string
		from []string
		to   *[]*Selector
	}{{"include", include, &s.Include}, {"exclude", exclude, &s.Exclude}} {
		for _, text := range list.from {
			m, err := ParseSelector(text)
			if err != nil {
				return s, failure.New(failure.InvalidRequest, "%s: %q is not a selector: %w", list.name, text, err)
			}
			*list.to = append(*list.to, m)
		}
	}
	return s, nil
}

// A Content is what a response holds.
type Content struct {
	Markdown string
	HTML     string   // empty for a response that is no HTML
	Links    []string // of the content, each once
	Metadata Metadata
	Anchors  []Anchor // of the whole page, its frame included
	Empty    bool     // the selection holds nothing a reader would see
	Letters  int      // of the content's text, spaces not counted
	Scripts  bool     // the page holds scripts, which may change it
	Shell    bool     // it holds scripts and next to no text: they are to build it
}

// An Anchor is a link of a page and what it says.
type Anchor struct {
	URL  string
	Text string
}

// Of takes a response apart. contentType is its header, and address where it came from.
// keepImages keeps, in the Markdown, images whose data the page itself holds.
func Of(ctx context.Context, body []byte, contentType, address string, s Selection, keepImages bool) (*Content, error) {
	kind := TypeOf(body, contentType)
	if isHTML(kind) {
		return ofHTML(ctx, body, contentType, address, s, keepImages)
	}
	if len(s.Include) > 0 {
		return nil, failure.New(failure.UnsupportedType, "a response of type %s has no elements to include", failure.Said(kind))
	}
	var fence string
	switch {
	case kind == "text/markdown" || kind == "text/x-markdown" || kind == "text/plain":
	case kind == "application/json" || kind == "text/json" || strings.HasSuffix(kind, "+json"):
		fence = "json"
	case kind == "application/xml" || kind == "text/xml" || strings.HasSuffix(kind, "+xml"):
		fence = "xml"
	case strings.HasPrefix(kind, "text/"):
		fence = strings.TrimPrefix(kind, "text/")
	default:
		return nil, failure.New(failure.UnsupportedType, "webb cannot read a response of type %s", failure.Said(kind))
	}
	text := plain(Decode(body, contentType))
	c := &Content{Markdown: text, Empty: text == ""}
	if fence != "" && text != "" {
		c.Markdown = fenced(text, fence)
	}
	return c, nil
}

func isHTML(kind string) bool { return kind == "text/html" || kind == "application/xhtml+xml" }

// TypeOf is a response's media type, or the one its body shows when the server names none.
func TypeOf(body []byte, contentType string) string {
	kind, _, _ := mime.ParseMediaType(contentType)
	if kind == "" || kind == "application/octet-stream" {
		kind = sniff(body)
	}
	return kind
}

// Decode is a text response other than HTML in UTF-8, in which it is unless its type
// names another encoding.
func Decode(body []byte, contentType string) []byte {
	if _, params, _ := mime.ParseMediaType(contentType); params["charset"] != "" {
		return utf8(body, contentType)
	}
	return bytes.TrimPrefix(body, []byte("\ufeff"))
}

// UTF8 is a text response in UTF-8, by its header, its byte order mark or its own meta
// element.
func UTF8(body []byte, contentType string) string { return string(utf8(body, contentType)) }

func utf8(body []byte, contentType string) []byte {
	encoding, _, _ := charset.DetermineEncoding(body[:min(len(body), 1024)], contentType)
	out, err := encoding.NewDecoder().Bytes(body)
	if err != nil {
		return body
	}
	return bytes.TrimPrefix(out, []byte("\ufeff"))
}

// plain is a text with plain line endings and no space at the ends of its lines.
func plain(body []byte) string {
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

var ticks = regexp.MustCompile("(?m)^`{3,}")

// fenced is a text as a code block, its fence longer than any the text holds.
func fenced(text, language string) string {
	fence := "```"
	for _, run := range ticks.FindAllString(text, -1) {
		if len(run) >= len(fence) {
			fence = strings.Repeat("`", len(run)+1)
		}
	}
	return fence + language + "\n" + text + "\n" + fence
}

// Parse reads an HTML page and the address its links are relative to. Its links and
// images have their addresses in full.
func Parse(body []byte, contentType, address string) (*html.Node, *url.URL, error) {
	if kind := TypeOf(body, contentType); !isHTML(kind) {
		return nil, nil, failure.New(failure.UnsupportedType, "a response of type %s has no elements to select", failure.Said(kind))
	}
	body = utf8(body, contentType)
	if len(body) > MaxHTML {
		return nil, nil, failure.New(failure.TooLarge, "the page's HTML is larger than %d MB", MaxHTML>>20)
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, failure.New(failure.UnsupportedType, "the page is not HTML that can be read: %w", err)
	}
	base := baseOf(doc, address)
	absolute(doc, base)
	return doc, base, nil
}

func ofHTML(ctx context.Context, body []byte, contentType, address string, s Selection, keepImages bool) (*Content, error) {
	doc, base, err := Parse(body, contentType, address)
	if err != nil {
		return nil, err
	}
	c := &Content{Metadata: metadataOf(doc, base), Scripts: scripted(doc)}
	c.Shell = c.Scripts && letters(cascadia.Query(doc, cascadia.MustCompile("body"))) < fewLetters
	c.Anchors = anchors(doc)
	roots := s.of(ctx, doc)
	if ctx.Err() != nil {
		return nil, failure.New(failure.Timeout, "finding the page's content took longer than allowed")
	}
	for _, root := range roots {
		tidy(root)
	}
	c.Empty = !slices.ContainsFunc(roots, shows)
	if c.Empty {
		return c, nil
	}
	for _, root := range roots {
		c.Letters += letters(root)
	}
	for _, a := range anchors(roots...) {
		c.Links = append(c.Links, a.URL)
	}
	if c.HTML, err = render(roots); err != nil {
		return nil, err
	}
	c.Markdown, err = markdown(roots, keepImages)
	return c, err
}

// unseen are the elements a reader sees nothing of, or nothing that is text.
var unseen = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Template: true, atom.Noscript: true, atom.Iframe: true,
	atom.Object: true, atom.Embed: true, atom.Svg: true, atom.Canvas: true, atom.Link: true, atom.Meta: true, atom.Title: true,
	atom.Noembed: true, atom.Noframes: true, atom.Input: true, atom.Select: true, atom.Textarea: true}

var (
	navigation = mustSelector(`nav, [role="navigation"]`)
	mains      = mustSelector(`main, [role="main"]`)
	articles   = mustSelector(`article`)
	// frame are the elements around a page's content, when they are the page's own and
	// not an article's or a section's.
	frame = mustSelector(`header, footer, aside, [role="banner"], [role="contentinfo"], [role="complementary"], [role="search"]`)
)

// mostly is the part of a page's content, one in this many, that an element must hold to
// be taken for its main content. Those that do hold half of it and more.
const mostly = 4

// of are the elements the content is in, in the page's order, with what is not part of
// it taken out. They are not to be used once ctx is done.
func (s Selection) of(ctx context.Context, doc *html.Node) []*html.Node {
	remove := func(m *Selector, unless func(*html.Node) bool) {
		for _, n := range outermost(ctx, doc, m) {
			if unless == nil || !unless(n) {
				n.Parent.RemoveChild(n)
			}
		}
	}
	for _, m := range s.Exclude {
		remove(m, nil)
	}
	var hidden []*html.Node
	for n := range doc.Descendants() {
		if n.Type == html.CommentNode || unseen[n.DataAtom] {
			hidden = append(hidden, n)
		}
	}
	for _, n := range hidden {
		n.Parent.RemoveChild(n)
	}
	switch {
	case len(s.Include) > 0:
		return outermost(ctx, doc, s.Include...)
	case !s.Main:
		return []*html.Node{doc}
	}
	remove(navigation, nil)
	own := func(n *html.Node) bool { return within(n, atom.Article, atom.Section) }
	content := letters(doc)
	for _, n := range outermost(ctx, doc, frame) {
		if !own(n) {
			content -= letters(n)
		}
	}
	// chosen are the elements that match and hold something, none when most of the
	// content is elsewhere.
	chosen := func(m *Selector) []*html.Node {
		found := slices.DeleteFunc(outermost(ctx, doc, m), func(n *html.Node) bool { return !shows(n) })
		held := 0
		for _, n := range found {
			held += letters(n)
		}
		if held*mostly < content {
			return nil
		}
		return found
	}
	if found := chosen(mains); len(found) > 0 {
		return found
	}
	if found := chosen(articles); len(found) == 1 {
		return found
	}
	remove(frame, own)
	return []*html.Node{doc}
}

// outermost are the elements any of the selectors match, in the page's order, without
// the ones inside another of them.
func outermost(ctx context.Context, doc *html.Node, selectors ...*Selector) []*html.Node {
	var found []*html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if ctx.Err() != nil {
			return
		}
		if slices.ContainsFunc(selectors, func(m *Selector) bool { return m.Match(ctx, n) }) {
			found = append(found, n)
			return
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(doc)
	return found
}

// shows reports whether a reader sees something of an element: text or an image.
func shows(n *html.Node) bool {
	if n.Type == html.TextNode {
		return strings.TrimSpace(n.Data) != ""
	}
	if n.DataAtom == atom.Img {
		return attribute(n, "src") != ""
	}
	if unseen[n.DataAtom] {
		return false
	}
	for c := range n.ChildNodes() {
		if shows(c) {
			return true
		}
	}
	return false
}

func within(n *html.Node, elements ...atom.Atom) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if slices.Contains(elements, p.DataAtom) {
			return true
		}
	}
	return false
}

func attribute(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

func setAttribute(n *html.Node, key, value string) {
	for i, a := range n.Attr {
		if a.Key == key && a.Namespace == "" {
			n.Attr[i].Val = value
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

// TextOf is an element's text on one line, without that of the elements in it a reader
// sees nothing of.
func TextOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := range n.ChildNodes() {
			if !unseen[c.DataAtom] {
				walk(c)
			}
		}
		if blocks[n.DataAtom] {
			b.WriteByte(' ')
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// fewLetters is how little text a page that is still to be built by its scripts holds.
const fewLetters = 200

// scripted reports whether a page holds scripts that run.
func scripted(doc *html.Node) bool {
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Script && (attribute(n, "src") != "" || n.FirstChild != nil) {
			if t := attribute(n, "type"); t == "" || t == "module" || strings.Contains(t, "javascript") {
				return true
			}
		}
	}
	return false
}

// letters counts an element's text without its spaces.
func letters(n *html.Node) int {
	if unseen[n.DataAtom] {
		return 0
	}
	count := 0
	if n.Type == html.TextNode {
		for _, r := range n.Data {
			if !unicode.IsSpace(r) {
				count++
			}
		}
	}
	for c := range n.ChildNodes() {
		count += letters(c)
	}
	return count
}

// baseOf is the address a page's links are relative to.
func baseOf(doc *html.Node, address string) *url.URL {
	base, err := url.Parse(address)
	if err != nil {
		base = &url.URL{}
	}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Base {
			if href := strings.TrimSpace(attribute(n, "href")); href != "" {
				if to, err := base.Parse(href); err == nil && (to.Scheme == "http" || to.Scheme == "https") {
					return to
				}
			}
		}
	}
	return base
}

// addresses are the attributes that hold one.
var addresses = []string{"href", "src", "poster", "action", "formaction", "cite"}

// absolute writes the addresses in a page's attributes in full.
func absolute(doc *html.Node, base *url.URL) {
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Img {
			src := strings.TrimSpace(attribute(n, "src"))
			// A page that loads its images late holds the address elsewhere meanwhile.
			if late := strings.TrimSpace(attribute(n, "data-src")); late != "" && (src == "" || strings.HasPrefix(src, "data:")) {
				setAttribute(n, "src", late)
			}
		}
		for i, a := range n.Attr {
			if text := strings.TrimSpace(a.Val); text != "" && a.Namespace == "" && slices.Contains(addresses, a.Key) {
				if to, err := base.Parse(text); err == nil {
					n.Attr[i].Val = to.String()
				}
			}
		}
	}
}

// anchors are the links within the elements, each address once, in order.
func anchors(roots ...*html.Node) []Anchor {
	var out []Anchor
	at := map[string]int{}
	for _, root := range roots {
		visit := func(n *html.Node) {
			if n.DataAtom != atom.A && n.DataAtom != atom.Area {
				return
			}
			to, err := url.Parse(attribute(n, "href"))
			if err != nil || (to.Scheme != "http" && to.Scheme != "https") || to.Host == "" {
				return
			}
			text := TextOf(n)
			i, known := at[to.String()]
			switch {
			case !known:
				at[to.String()] = len(out)
				out = append(out, Anchor{URL: to.String(), Text: text})
			case out[i].Text == "":
				out[i].Text = text
			}
		}
		visit(root)
		for n := range root.Descendants() {
			visit(n)
		}
	}
	return out
}

var symbols = regexp.MustCompile(`^[^\p{L}\p{N}]*$`)

// tidy takes out what stands in a page for its reader's convenience and says nothing:
// the sign that links a heading to itself, links that hold nothing, and the attributes
// that only a browser acts on.
func tidy(root *html.Node) {
	var out []*html.Node
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.DataAtom == atom.A && attribute(n, "href") != "" {
			if !shows(n) || (within(n, headings...) && strings.Contains(attribute(n, "href"), "#") && symbols.MatchString(TextOf(n)) && !hasImage(n)) {
				out = append(out, n)
				continue
			}
		}
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool {
			return strings.HasPrefix(a.Key, "on") || a.Key == "style" || a.Key == "srcset" || a.Key == "sizes" || strings.HasPrefix(a.Key, "data-")
		})
	}
	for _, n := range out {
		n.Parent.RemoveChild(n)
	}
}

func hasImage(n *html.Node) bool {
	for c := range n.Descendants() {
		if c.DataAtom == atom.Img {
			return true
		}
	}
	return false
}

func render(roots []*html.Node) (string, error) {
	var b strings.Builder
	for i, root := range roots {
		if i > 0 {
			b.WriteByte('\n')
		}
		if err := html.Render(&b, root); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// blocks start a line of their own.
var blocks = map[atom.Atom]bool{
	atom.Address: true, atom.Article: true, atom.Aside: true, atom.Blockquote: true, atom.Br: true, atom.Caption: true,
	atom.Dd: true, atom.Details: true, atom.Div: true, atom.Dl: true, atom.Dt: true, atom.Fieldset: true, atom.Figcaption: true,
	atom.Figure: true, atom.Footer: true, atom.Form: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true,
	atom.H5: true, atom.H6: true, atom.Header: true, atom.Hr: true, atom.Li: true, atom.Main: true, atom.Nav: true,
	atom.Ol: true, atom.P: true, atom.Pre: true, atom.Section: true, atom.Summary: true, atom.Table: true, atom.Tbody: true,
	atom.Tfoot: true, atom.Thead: true, atom.Tr: true, atom.Td: true, atom.Th: true, atom.Ul: true, atom.Body: true,
}
