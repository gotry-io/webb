// Package content turns a response into what is wanted of it: Markdown, HTML, links and
// metadata (docs/design/reading.md, Main content and Formats). It decides by what the
// page declares, so the same page gives the same answer.
package content

import (
	"cmp"
	"context"
	"math"
	"mime"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/failure"
)

// MaxHTML is the largest page that is taken apart.
const MaxHTML = 10 << 20

// A Selection says which part of a page is its content.
type Selection struct {
	Main    bool // the main content, without the page's frame
	Whole   bool // of the main content, all but the frame, whatever the page calls main
	Include []*Selector
	Exclude []*Selector
	Lines   bool // JSON is given in lines, and a table in HTML that Markdown has in rows, for a comparison
	Files   bool // a file that is none of a page's types is described
	Traits  bool // the page's traits are wanted

	Unlinked   bool // the Markdown says what links say, and not where they lead
	Unpictured bool // and what images show, and not where they are

	Banners bool      // a consent banner belongs to the page
	Banner  *Selector // one that another reading of the page had, nil for none

	NoMarkdown, NoHTML, NoLinks bool // what nobody asks for, and is not made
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
	HTML     string // empty for a response that is no HTML
	Links    []Link // of the content, each address once
	Metadata Metadata
	Anchors  []Link   // of the whole page, its frame included
	Whole    bool     // the main content is all but the frame: no part of the page is it
	Empty    bool     // the selection holds nothing a reader would see
	Letters  int      // of the content's text, spaces not counted, and of what was left out of it as said twice
	Traits   []string // what the page is built of; nil when that was not asked for
	Scripts  bool     // the page holds scripts, which may change it
	Shell    bool     // it holds scripts and next to no text: they are to build it
	File     bool     // it is a file that is only described

	Unfinished bool   // it has frames of its own that only a browser fills
	Elsewhere  string // the address of its first frame that is a link here
}

// A Link is an address that a page links to, and what the first of these links that says
// anything says.
type Link struct {
	URL  string `json:"url"`
	Text string `json:"text,omitzero"`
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
	fence, text, inMarkdown := "", Decode(body, contentType), false
	switch {
	case kind == "text/markdown" || kind == "text/x-markdown" || kind == "text/plain":
		inMarkdown = true
	case kind == "application/json" || kind == "text/json" || strings.HasSuffix(kind, "+json"):
		if fence = "json"; s.Lines {
			text = inLines(text)
		}
	case kind == "application/xml" || kind == "text/xml" || strings.HasSuffix(kind, "+xml"):
		fence = "xml"
	case strings.HasPrefix(kind, "text/") || isText(text):
		fence = language(kind)
	case s.Files:
		return ofFile(body), nil
	default:
		return nil, failure.New(failure.UnsupportedType, "webb cannot read a response of type %s", failure.Said(kind))
	}
	said := plain(text)
	if inMarkdown && s.Lines {
		var err error
		if said, err = withRows(NewBudget(ctx, MaxBuilt), said); err != nil {
			return nil, err
		}
	}
	c := &Content{Markdown: said, Empty: said == ""}
	if fence != "" && said != "" {
		c.Markdown = fenced(said, fence)
	}
	return c, nil
}

// language is that of a text, as its media type names it: YAML is application/yaml, and
// application/x-yaml where it had no name yet.
func language(kind string) string {
	of, name, _ := strings.Cut(kind, "/")
	if of != "text" && of != "application" {
		return ""
	}
	return strings.TrimPrefix(name[strings.LastIndexByte(name, '+')+1:], "x-")
}

// IsPage reports whether a response is HTML, which a browser shows as a page.
func IsPage(body []byte, contentType string) bool { return isHTML(TypeOf(body, contentType)) }

func isHTML(kind string) bool { return kind == "text/html" || kind == "application/xhtml+xml" }

// TypeOf is a response's media type, or the one its body shows when the server names none
// or that of a document which the body is not.
func TypeOf(body []byte, contentType string) string {
	kind, _, _ := mime.ParseMediaType(contentType)
	switch {
	case kind == "" || kind == "application/octet-stream":
		return sniff(body)
	case strings.HasPrefix(kind, "application/") && !strings.HasSuffix(kind, "xml") && sniff(body) == "text/html":
		// Programs send a table as a page and call it a spreadsheet, for Excel to open it.
		return "text/html"
	}
	return kind
}

// plain is a text of what a text may hold, without space at the ends of its lines.
func plain(body []byte) string {
	text := chars.Clean(string(body))
	var b strings.Builder
	b.Grow(len(text))
	for line := range strings.Lines(text) {
		said, ended := strings.CutSuffix(line, "\n")
		b.WriteString(strings.TrimRight(said, " \t"))
		if ended {
			b.WriteByte('\n')
		}
	}
	return strings.Trim(b.String(), "\n")
}

// fenced is a text as a code block, its fence longer than any the text holds.
func fenced(text, language string) string {
	longest := 2
	for line := range strings.Lines(text) {
		longest = max(longest, len(line)-len(strings.TrimLeft(line, "`")))
	}
	fence := strings.Repeat("`", longest+1)
	return fence + language + "\n" + text + "\n" + fence
}

// Parse reads an HTML page and the address its links are relative to. What was sent in pieces
// is in its place, its links and images have their addresses in full, where a selector finds
// them as the page writes them too, and its frames hold what the page has of them.
func Parse(b *Budget, body []byte, contentType, address string) (*html.Node, *url.URL, error) {
	if kind := TypeOf(body, contentType); !isHTML(kind) {
		return nil, nil, failure.New(failure.UnsupportedType, "a response of type %s has no elements to select", failure.Said(kind))
	}
	body = inUTF8(body, contentType)
	if len(body) > MaxHTML {
		return nil, nil, failure.New(failure.TooLarge, "the page's HTML is larger than %d MB", MaxHTML>>20)
	}
	if len(body) > LargeBytes {
		if err := Turn(b.ctx); err != nil {
			return nil, nil, err
		}
	}
	doc, nodes, err := parseHTML(b.ctx, body, 0)
	if err != nil {
		return nil, nil, err
	}
	if err := assemble(b, doc); err != nil {
		return nil, nil, err
	}
	base := baseOf(doc, address)
	if absolute(b, doc, base); b.Err() != nil {
		return nil, nil, b.Err()
	}
	if err := (&filler{b, nodes}).fill(doc, base, 0); err != nil {
		return nil, nil, err
	}
	return doc, base, b.Err()
}

func ofHTML(ctx context.Context, body []byte, contentType, address string, s Selection, keepImages bool) (*Content, error) {
	b := NewBudget(ctx, MaxBuilt)
	doc, base, err := Parse(b, body, contentType, address)
	if err != nil {
		return nil, err
	}
	about, isArticle := metadataOf(doc, base)
	c := &Content{Metadata: about, Scripts: scripted(doc)}
	if s.Traits {
		c.Traits = traitsOf(doc, base)
	}
	s.withoutConsent(ctx, doc)
	c.Shell = c.Scripts && letters(bodyOf(doc)) < fewLetters
	c.Letters = saidTwice(doc)
	page := pageOf(address)
	if s.Main && len(s.Include) == 0 {
		emptyPages(ctx, doc)
	}
	uncover(b, doc)
	c.Elsewhere, c.Unfinished = linkFrames(doc, page)
	if c.Anchors = anchors(b, doc); b.Err() != nil {
		return nil, b.Err()
	}
	roots, whole := s.of(ctx, doc, page, c.Metadata)
	c.Whole = whole
	if s.Main && len(s.Include) == 0 {
		remove(listsAround(roots, page, c.Metadata.Title, isArticle))
	}
	c.Empty = !slices.ContainsFunc(roots, ownContent)
	unframe(roots)
	var silent []*html.Node
	for _, root := range roots {
		nameDrawings(root, page)
		silent = append(silent, tidy(b, root, page)...)
	}
	if b.Goes(); b.Err() != nil {
		return nil, b.Err()
	}
	if c.Empty = c.Empty || !slices.ContainsFunc(roots, shows); c.Empty {
		return c, nil
	}
	for _, root := range roots {
		c.Letters += letters(root) - saidTwice(root)
	}
	if !s.NoLinks {
		c.Links = anchors(b, roots...)
	}
	remove(silent)
	if !s.NoHTML {
		if c.HTML, err = render(b, roots); err != nil {
			return nil, err
		}
	}
	if !s.NoMarkdown {
		if c.Markdown, err = markdown(b, doc, roots, s, keepImages); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// unseen are the elements a reader sees nothing of, or nothing that is text.
var unseen = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Template: true, atom.Noscript: true,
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
// it taken out, and whether they are all but the page's frame. page is the page's address,
// and about what it says about itself. They are not to be used once ctx is done.
func (s Selection) of(ctx context.Context, doc *html.Node, page string, about Metadata) (roots []*html.Node, whole bool) {
	for _, m := range s.Exclude {
		remove(outermost(ctx, doc, m))
	}
	var out []*html.Node
	drawings := map[*html.Node]string{}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Svg && !within(n, atom.Svg) {
			linksBefore(n)
		}
		if name := drawnName(n); name != "" {
			drawings[n] = name
		} else if n.Type == html.CommentNode || unseen[n.DataAtom] && n.DataAtom != atom.Textarea {
			out = append(out, n)
		}
	}
	remove(out)
	for n, name := range drawings {
		draw(n, name)
	}
	if len(s.Include) > 0 {
		roots = outermost(ctx, doc, s.Include...)
	}
	textAreas(doc)
	switch {
	case len(s.Include) > 0:
		return slices.DeleteFunc(roots, func(n *html.Node) bool { return n.DataAtom == atom.Textarea }), false
	case !s.Main:
		return []*html.Node{doc}, false
	}
	leaveOut(ctx, doc, page, about.CanonicalURL)
	titles := matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.H1 && !inFrame(n) })
	around := slices.DeleteFunc(outermost(ctx, doc, frame), func(n *html.Node) bool { return within(n, atom.Article, atom.Section) || inFrame(n) })
	content := letters(doc)
	for _, n := range around {
		content -= letters(n)
	}
	// titled are they with the page's title in front, when they are without one.
	titled := func(found []*html.Node) []*html.Node {
		if n := titleOf(titles, found, about.Title); n != nil {
			return append([]*html.Node{n}, found...)
		}
		return found
	}
	// chosen are the elements that match and hold something, none when most of the
	// content is elsewhere.
	chosen := func(m *Selector) []*html.Node {
		if s.Whole {
			return nil
		}
		found := slices.DeleteFunc(outermost(ctx, doc, m), func(n *html.Node) bool { return !shows(n) || inFrame(n) })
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
		return titled(found), false
	}
	if found := chosen(articles); len(found) == 1 {
		return titled(found), false
	}
	remove(around)
	remove(skipping(doc, page))
	if found := titled([]*html.Node{doc}); len(found) > 1 {
		remove(found[:1])
		body := bodyOf(doc)
		body.InsertBefore(found[0], body.FirstChild)
	}
	return []*html.Node{doc}, true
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
func shows(n *html.Node) bool { return showsBut(n, func(*html.Node) bool { return false }) }

// ownContent is shows without what stands on other pages, to which there are links only.
func ownContent(n *html.Node) bool { return showsBut(n, isElsewhere) }

func showsBut(n *html.Node, not func(*html.Node) bool) bool {
	if n.Type == html.TextNode {
		return strings.TrimSpace(n.Data) != ""
	}
	if n.DataAtom == atom.Img {
		return attribute(n, "src") != "" || strings.TrimSpace(attribute(n, "alt")) != ""
	}
	if unseen[n.DataAtom] || not(n) {
		return false
	}
	for c := range n.ChildNodes() {
		if showsBut(c, not) {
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
// sees nothing of. What follows the element, where it is given, is read on with it.
func TextOf(n *html.Node, following ...*html.Node) string {
	return trimWords(textOf(n, math.MaxInt, following...))
}

// trimWords is a text without the characters that take no place and stand at an end of a word:
// a heading's link to itself often has such a one for its text. Within a word they stay.
func trimWords(text string) string {
	if !strings.ContainsFunc(text, takesNoPlace) {
		return text
	}
	words := strings.Fields(text)
	for i, word := range words {
		words[i] = strings.TrimFunc(word, takesNoPlace)
	}
	return strings.Join(slices.DeleteFunc(words, func(word string) bool { return word == "" }), " ")
}

// textOf is the beginning of that text when it is longer than most bytes: all that takes
// the text of an element after its parents' asks for no more than it needs.
func textOf(n *html.Node, most int, following ...*html.Node) string {
	var out strings.Builder
	gap := false // white space stands before what comes next
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		gap = gap || blocks[n.DataAtom]
		if n.Type == html.TextNode {
			for text := n.Data; text != "" && out.Len() <= most; {
				word := strings.TrimLeftFunc(text, unicode.IsSpace)
				gap = gap || len(word) < len(text)
				end := strings.IndexFunc(word, unicode.IsSpace)
				if end < 0 {
					end = len(word)
				}
				if end > 0 {
					if gap && out.Len() > 0 {
						out.WriteByte(' ')
					}
					gap = false
					out.WriteString(word[:end])
				}
				text = word[end:]
			}
		}
		for c := n.FirstChild; c != nil && out.Len() <= most; c = c.NextSibling {
			if !unseen[c.DataAtom] {
				walk(c)
			}
		}
		gap = gap || blocks[n.DataAtom]
	}
	walk(n)
	for _, n := range following {
		if !unseen[n.DataAtom] {
			walk(n)
		}
	}
	return out.String()
}

// fewLetters is how little text a page that is still to be built by its scripts holds.
const fewLetters = 200

// scripted reports whether a page holds scripts that run.
func scripted(doc *html.Node) bool {
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Script && runs(n) {
			return true
		}
	}
	return false
}

// runs reports whether a script runs, and is not data that other scripts use.
func runs(n *html.Node) bool {
	return (attribute(n, "src") != "" || n.FirstChild != nil) && isScript(attribute(n, "type"))
}

// isScript reports whether the type of a script element is one that runs.
func isScript(t string) bool {
	return t == "" || t == "module" || strings.Contains(t, "javascript")
}

// letters counts an element's text without its spaces.
func letters(n *html.Node) int {
	if unseen[n.DataAtom] || isElsewhere(n) {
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

// saidTwice counts the letters of the parts of a page that nobody sees, since it shows the
// same for another window. The browser marks them, and a plain answer has them unmarked.
func saidTwice(n *html.Node) int {
	count := 0
	for _, part := range matching(n, func(n *html.Node) bool { return attribute(n, "hidden") == "twice" }) {
		count += letters(part)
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

// verbatim marks an attribute that holds an address as the page has it, beside the one
// that holds it in full: a selector finds an element by either. No page has an attribute
// with this namespace, and nothing that is made of a page has one.
const verbatim = "verbatim"

// absolute writes the addresses in a page's attributes in full, as long as there is a
// budget for it: each may take over what its base says.
func absolute(b *Budget, doc *html.Node, base *url.URL) {
	for n := range doc.Descendants() {
		place(n)
		plainLink(n)
		for i, a := range n.Attr {
			if text := asBrowsersRead(a.Val); text != "" && a.Namespace == "" && slices.Contains(addresses, a.Key) {
				if to, err := base.Parse(text); err == nil {
					text = to.String()
				}
				if text != a.Val {
					n.Attr[i].Val = text
					n.Attr = append(n.Attr, html.Attribute{Namespace: verbatim, Key: a.Key, Val: a.Val})
				}
				if !b.Take(len(text)) {
					return
				}
			}
		}
	}
}

var broken = strings.NewReplacer("\t", "", "\n", "", "\r", "")

// asBrowsersRead is the address that browsers take a text for: they pass over the space
// around it, and over the tabs and line breaks anywhere in it.
func asBrowsersRead(address string) string { return broken.Replace(strings.TrimSpace(address)) }

// anchors are the links within the elements, each address once, in order, as far as the
// budget goes: links can be in one another, and each says what is in it.
func anchors(b *Budget, roots ...*html.Node) []Link {
	var out []Link
	at := map[string]int{}
	for _, root := range roots {
		visit := func(n *html.Node) bool {
			if n.DataAtom != atom.A && n.DataAtom != atom.Area {
				return true
			}
			to, err := url.Parse(attribute(n, "href"))
			if err != nil || (to.Scheme != "http" && to.Scheme != "https") || to.Host == "" {
				return b.Goes()
			}
			address, text := to.String(), linkText(n)
			i, known := at[address]
			switch {
			case !known:
				at[address] = len(out)
				out = append(out, Link{URL: address, Text: text})
				return b.Take(len(address) + len(text))
			case out[i].Text == "":
				out[i].Text = text
				return b.Take(len(text))
			}
			return b.Goes()
		}
		if !visit(root) {
			break
		}
		for n := range root.Descendants() {
			if !visit(n) {
				break
			}
		}
	}
	return out
}

// linkText is what a link says: its text, without any what its pictures say in place of
// themselves, and without that what the page calls it.
func linkText(n *html.Node) string {
	if text := TextOf(n); text != "" {
		return text
	}
	said := strings.Fields(attribute(n, "alt")) // of a part of an image map
	for c := range n.Descendants() {
		if c.DataAtom == atom.Img {
			said = append(said, strings.Fields(attribute(c, "alt"))...)
		}
	}
	return cmp.Or(strings.Join(said, " "), oneLine(attribute(n, "aria-label")), oneLine(attribute(n, "title")), oneLine(titleIn(n)))
}

var symbols = regexp.MustCompile(`^[^\p{L}\p{N}]*$`)

// setApart puts a space between what an element says that is not on its line, since its own style
// hides it, and a word that touches it.
func setApart(n *html.Node) {
	space := func() *html.Node { return &html.Node{Type: html.TextNode, Data: " "} }
	if beside := n.PrevSibling; beside != nil && beside.Type == html.TextNode {
		first, _ := edges(TextOf(n))
		if _, last := edges(beside.Data); says(last) && (says(first) || first == '(') {
			n.Parent.InsertBefore(space(), n)
		}
	}
	if beside := n.NextSibling; beside != nil && beside.Type == html.TextNode {
		if first, _ := edges(beside.Data); says(first) {
			n.Parent.InsertBefore(space(), beside)
		}
	}
}

// tidy takes out what stands in a page for its reader's convenience and says nothing: links
// that lead nowhere else, and the attributes that only a browser acts on. page is the page's
// address. It gives the links that lead elsewhere and hold nothing, such as an icon's: they are
// links of the page, and no part of its text.
func tidy(b *Budget, root *html.Node, page string) (silent []*html.Node) {
	var out []*html.Node
	passed := map[string]bool{} // the places that are before what is looked at, or around it
	pass := func(n *html.Node) {
		for _, a := range n.Attr {
			if a.Val != "" && (a.Key == "id" || a.Key == "name" && n.DataAtom == atom.A) {
				passed[a.Val] = true
			}
		}
	}
	pass(root)
	strip(root)
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		pass(n)
		if n.DataAtom == atom.A && attribute(n, "href") != "" {
			if !b.Goes() {
				return nil
			}
			to, empty := attribute(n, "href"), !shows(n)
			sign := empty || symbols.MatchString(TextOf(n)) && !hasImage(n)
			switch place := placeOf(n, page); {
			case sign && within(n, headings...) && strings.Contains(to, "#"),
				sign && passed[place],
				sign && nowhere(to, page):
				out = append(out, n)
				continue
			case empty:
				silent = append(silent, n)
				continue
			case nowhere(to, page), passed[place] && stands(n, place):
				n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "href" })
			}
		}
		if !blocks[n.DataAtom] && styled(n, "display") == "none" && shows(n) {
			setApart(n)
		}
		strip(n)
	}
	remove(out)
	return silent
}

// strip takes the attributes from an element that only a browser acts on, the scripts among
// them. An element whose text HTML writes as it is, with each "<" in it, becomes one whose
// text is marked.
func strip(n *html.Node) {
	if n.DataAtom == atom.Xmp || n.DataAtom == atom.Plaintext {
		n.DataAtom, n.Data = atom.Pre, "pre"
	}
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool {
		return a.Namespace == verbatim || strings.HasPrefix(a.Key, "on") || a.Key == "style" || a.Key == "srcset" || a.Key == "sizes" ||
			strings.HasPrefix(a.Key, "data-") && !slices.Contains(languages, a.Key) ||
			slices.Contains(addresses, a.Key) && runsScript(a.Val)
	})
}

// nowhere reports whether an address leads to no other place: to the page as it is, or to
// a script.
func nowhere(address, page string) bool { return address == page || runsScript(address) }

// runsScript reports whether an address is a script that runs where one goes there.
func runsScript(address string) bool {
	scheme, _, ok := strings.Cut(asBrowsersRead(address), ":")
	return ok && strings.EqualFold(scheme, "javascript")
}

// stands reports whether an element is a place on the page or stands within it.
func stands(n *html.Node, place string) bool {
	for ; n != nil; n = n.Parent {
		if attribute(n, "id") == place {
			return true
		}
	}
	return false
}

func hasImage(n *html.Node) bool {
	for c := range n.Descendants() {
		if c.DataAtom == atom.Img {
			return true
		}
	}
	return false
}

func render(b *Budget, roots []*html.Node) (string, error) {
	out := &bounded{budget: b}
	for i, root := range roots {
		if i > 0 {
			out.text.WriteByte('\n')
		}
		if err := html.Render(out, root); err != nil {
			return "", err
		}
	}
	return out.text.String(), nil
}

// A bounded is a text that is written within a budget.
type bounded struct {
	text   strings.Builder
	budget *Budget
}

func (w *bounded) Write(p []byte) (int, error) {
	if !w.budget.Take(len(p)) {
		return 0, w.budget.Err()
	}
	return w.text.Write(p)
}

// blocks start a line of their own.
var blocks = map[atom.Atom]bool{
	atom.Address: true, atom.Article: true, atom.Aside: true, atom.Blockquote: true, atom.Body: true, atom.Br: true, atom.Caption: true,
	atom.Center: true, atom.Dd: true, atom.Details: true, atom.Dialog: true, atom.Dir: true, atom.Div: true, atom.Dl: true, atom.Dt: true,
	atom.Fieldset: true, atom.Figcaption: true, atom.Figure: true, atom.Footer: true, atom.Form: true, atom.Frame: true, atom.Frameset: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Header: true, atom.Hgroup: true, atom.Hr: true,
	atom.Iframe: true, atom.Legend: true, atom.Li: true, atom.Main: true, atom.Menu: true, atom.Nav: true, atom.Ol: true, atom.Optgroup: true,
	atom.Option: true, atom.P: true, atom.Pre: true, atom.Section: true, atom.Summary: true, atom.Table: true, atom.Tbody: true,
	atom.Td: true, atom.Tfoot: true, atom.Th: true, atom.Thead: true, atom.Tr: true, atom.Ul: true,
}
