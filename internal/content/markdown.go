package content

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/marker"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/failure"
)

// markdown writes elements of a page as Markdown. It changes the page.
func markdown(b *Budget, doc *html.Node, roots []*html.Node, s Selection, keepImages bool) (string, error) {
	readyCode(b, doc)
	readyFormulas(b, doc)
	dropIcons(doc)
	sayOnce(b, doc)
	linkLines(doc)
	raiseNumbers(doc)
	spaceApart(doc)
	if len(roots) != 1 || roots[0].Type != html.DocumentNode {
		roots = standing(roots)
	}
	var parts []string
	for _, root := range roots {
		if !keepImages {
			inWords(root, s.Unlinked, s.Unpictured)
		}
		if readyTables(b, root); b.Err() != nil {
			return "", b.Err()
		}
		out, err := convert(b, root)
		if err != nil {
			return "", err
		}
		if out = bytes.TrimSpace(out); len(out) > 0 {
			parts = append(parts, string(out))
		}
	}
	return gaps.ReplaceAllString(strings.Join(parts, "\n\n"), "\n\n"), nil
}

var gaps = regexp.MustCompile(`\n{3,}`)

func plugins() []converter.Plugin {
	return []converter.Plugin{
		base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(commonmark.WithLinkEmptyHrefBehavior(commonmark.LinkBehaviorSkip), commonmark.WithLinkEmptyContentBehavior(commonmark.LinkBehaviorSkip), commonmark.WithListEndComment(false)),
		strikethrough.NewStrikethroughPlugin(),
		table.NewTablePlugin(table.WithNewlineBehavior(table.NewlineBehaviorPreserve), table.WithCellPaddingBehavior(table.CellPaddingBehaviorMinimal)),
		own{},
	}
}

// own is what webb writes otherwise than the library.
type own struct{}

// Name makes it a plugin of the library.
func (own) Name() string { return "own" }

// Init registers what is to write formulas, page breaks and angle brackets.
func (own) Init(conv *converter.Converter) error {
	conv.Register.RendererFor("span", converter.TagTypeInline, pageBreak, converter.PriorityEarly)
	conv.Register.RendererFor("math", converter.TagTypeInline, formula, converter.PriorityStandard)
	conv.Register.TextTransformer(markAngles, converter.PriorityEarly)
	conv.Register.PostRenderer(writeAngles, converter.PriorityLate)
	return nil
}

// pageBreak writes where a page of a document begins, as a comment that no reader of the
// written page sees.
func pageBreak(_ converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	number, err := strconv.Atoi(attribute(n, "aria-label"))
	if err != nil || number < 1 || attribute(n, "role") != "doc-pagebreak" || n.FirstChild != nil {
		return converter.RenderTryNext
	}
	if n.Parent != nil && n.Parent.DataAtom == atom.Li {
		w.WriteString(" ")
	}
	w.WriteString("<!-- page " + strconv.Itoa(number) + " -->")
	return converter.RenderSuccess
}

// The library writes each < and > as an entity. Here they are marked in a text and written
// at the end, with characters that no text holds (chars.Clean): as they are, but for a <
// that could begin a tag and a > that could begin a quotation, which are escaped.
const (
	less, more               = '\x01', '\x02'
	lessEscaped, moreEscaped = '\x03', '\x04'
)

func markAngles(_ converter.Context, text string) string {
	if !strings.ContainsAny(text, "<>") {
		return text
	}
	out := []byte(text)
	for i, c := range out {
		switch {
		case c == '<' && (i+1 == len(out) || tagBegins.Match(out[i+1:i+2])):
			out[i] = lessEscaped
		case c == '<':
			out[i] = less
		case c == '>' && len(bytes.TrimSpace(out[:i])) == 0:
			out[i] = moreEscaped
		case c == '>':
			out[i] = more
		}
	}
	return string(out)
}

var (
	tagBegins = regexp.MustCompile(`[A-Za-z/!?]`)
	angles    = strings.NewReplacer(string(less), "<", string(more), ">", string(lessEscaped), `\<`, string(moreEscaped), `\>`)
)

func writeAngles(_ converter.Context, out []byte) []byte {
	if !bytes.ContainsAny(out, "\x01\x02\x03\x04") {
		return out
	}
	return []byte(angles.Replace(string(out)))
}

// convert is what the library writes for a tree, within a budget.
//
// The library knows no limit and no time: a line in 400 quotations takes 800 characters,
// and a page of 100 KB minutes and 15 MB. It calls what is registered with it for each
// element and each character it may escape, though, and a meter there ends it. What it
// does with the tree before that is bounded by the tree.
func convert(b *Budget, root *html.Node) (out []byte, err error) {
	joinTexts(root)
	if steps(root) > maxSteps {
		return nil, failure.New(failure.TooLarge, "the page's elements are nested too deep in one another")
	}
	m := &meter{budget: b}
	conv := converter.NewConverter(converter.WithPlugins(append([]converter.Plugin{m}, plugins()...)...))
	conv.Register.UnEscaper(m.restore, converter.PriorityLate)
	defer func() {
		switch end := recover().(type) {
		case nil:
		case ended:
			out, err = nil, b.Err()
		default:
			panic(end)
		}
	}()
	if out, err = conv.ConvertNode(root); err == nil && !b.Take(len(out)) {
		err = b.Err()
	}
	return out, err
}

// ended is what a meter panics with to leave the library.
type ended struct{}

// A meter measures the Markdown the library writes, while it writes it.
type meter struct {
	budget  *Budget
	written int        // by the elements that are done, each counted once however deep it is
	within  *html.Node // the element that is about to be given back to the library

	// The text in which brackets are looked at, the last one that was, and the end of
	// what could be a link's text behind it.
	chars     []byte
	last, end int
	hidden    bool
}

// Name makes the meter a plugin of the library.
func (m *meter) Name() string { return "meter" }

// Init registers what is to come first. The library sorts what is registered, and leaves
// those of one priority in their order only as long as there is nothing to sort: so this
// is the first plugin, and what comes last is registered last.
func (m *meter) Init(conv *converter.Converter) error {
	conv.Register.Renderer(m.element, converter.PriorityEarly)
	conv.Register.TextTransformer(m.text, converter.PriorityEarly)
	conv.Register.UnEscaper(m.bracket, converter.PriorityEarly)
	return nil
}

func (m *meter) need(bytes int) {
	if !m.budget.has(bytes) {
		panic(ended{})
	}
}

// copied are the elements that the library writes on their own and then into what they are
// in, most of them with something added to each line.
var copied = map[string]bool{"blockquote": true, "ul": true, "ol": true, "li": true, "a": true, "table": true,
	"b": true, "strong": true, "i": true, "em": true, "s": true, "strike": true, "del": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true}

// widest is how far a list may indent its items: by the digits of a number and three
// characters more.
const widest = 22

// element has the library write an element into a sheet, which is measured.
func (m *meter) element(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	m.need(0)
	if n == m.within {
		m.within = nil
		return converter.RenderTryNext
	}
	if n.Type != html.ElementNode || !copied[n.Data] { // which the library may have renamed
		return converter.RenderTryNext
	}
	s := &sheet{meter: m, before: m.written}
	m.within = n
	ctx.RenderNodes(ctx, s, n)
	if n.Data == "li" {
		// A block of code is indented in one piece.
		m.need(s.before + s.Len() + widest*bytes.Count(s.Bytes(), marker.BytesMarkerCodeBlockNewline))
	}
	m.written = s.before + s.Len()
	w.Write(s.Bytes())
	return converter.RenderSuccess
}

func (m *meter) text(_ converter.Context, text string) string {
	m.need(0)
	return text
}

// A sheet is what an element is written on.
type sheet struct {
	bytes.Buffer
	meter  *meter
	before int // what was written before the element
}

func (s *sheet) need(bytes int) { s.meter.need(s.before + s.Len() + bytes) }

func (s *sheet) Write(p []byte) (int, error) { s.need(len(p)); return s.Buffer.Write(p) }

func (s *sheet) WriteString(text string) (int, error) {
	s.need(len(text))
	return s.Buffer.WriteString(text)
}

// bracket says whether a bracket is to be escaped, which it is where another one closes it
// on its line. The library looks for that one from each bracket on, up to the line's end.
// Here the place is remembered. Where there is none, the library is kept from looking: the
// bracket is hidden from it until restore.
func (m *meter) bracket(chars []byte, index int) int {
	m.need(0)
	if chars[index] != '[' {
		return -1
	}
	if len(chars) != len(m.chars) || &chars[0] != &m.chars[0] || index < m.last {
		m.chars, m.end = chars, 0
	}
	if m.last = index; m.end <= index {
		m.end = len(chars)
		if n := bytes.IndexAny(chars[index+1:], "]\n"); n >= 0 {
			m.end = index + 1 + n
		}
	}
	if m.end < len(chars) && chars[m.end] == ']' {
		return 1
	}
	chars[index], m.hidden = 0, true
	return -1
}

func (m *meter) restore(chars []byte, index int) int {
	if m.hidden {
		chars[index], m.hidden = '[', false
	}
	return -1
}

// maxSteps is how much of a tree may be gone through again and again, in elements and
// texts. The largest pages come to a tenth of it.
const maxSteps = 100_000_000

// steps is how many elements and texts of a tree the library visits because of what they
// are in, beside visiting each a few times.
func steps(root *html.Node) int {
	total, lists := 0, 0
	var walk func(n *html.Node, depth, spans, open int)
	walk = func(n *html.Node, depth, spans, open int) {
		// It goes through all that is in each span and in each code, and through what
		// follows a list, for each one that ends there.
		total += spans + lists
		switch n.DataAtom {
		case atom.Span, atom.Code:
			spans++
		case atom.Ul, atom.Ol:
			open++
			lists = max(lists, open)
		case atom.A, atom.B, atom.Strong, atom.I, atom.Em, atom.S, atom.Strike, atom.Del:
			total += depth // it looks for another one around each
		}
		for c := range n.ChildNodes() {
			walk(c, depth+1, spans, open)
		}
	}
	walk(root, 0, 0, 0)
	return total
}

// joinTexts makes one text of those that stand beside each other, as elements that were
// taken out leave them. The library does it too, and copies all there is for each.
func joinTexts(root *html.Node) {
	for n := range root.Descendants() {
		if n.Type != html.TextNode || n.NextSibling == nil || n.NextSibling.Type != html.TextNode {
			continue
		}
		var all strings.Builder
		all.WriteString(n.Data)
		for next := n.NextSibling; next != nil && next.Type == html.TextNode; next = n.NextSibling {
			all.WriteString(next.Data)
			n.Parent.RemoveChild(next)
		}
		n.Data = all.String()
	}
}

// inWords writes images and links as what they say, without their addresses: each image
// that is held in the page itself, whose data is long and means nothing in a text, and all
// of them when asked.
func inWords(root *html.Node, links, images bool) {
	var found []*html.Node
	for n := range root.Descendants() {
		switch {
		case n.DataAtom == atom.Img && (images || strings.HasPrefix(attribute(n, "src"), "data:")):
			found = append(found, n)
		case n.DataAtom == atom.A && links:
			n.Attr = nil
		}
	}
	for _, n := range found {
		if alt := strings.TrimSpace(attribute(n, "alt")); alt != "" {
			n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " " + alt + " "}, n)
		}
		n.Parent.RemoveChild(n)
	}
}
