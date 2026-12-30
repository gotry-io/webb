package document

import (
	"bytes"
	"context"
	"regexp"
	"sync"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	render "github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

// The limits of a Markdown text. The library takes it apart in one call that cannot be
// interrupted, needs up to 160 times its size for that, and does more than a text is long
// where these are passed.
const (
	maxMarkdown = 4 << 20
	largeText   = 1 << 20 // from here on it is a large page
	maxNested   = 500     // quotations and lists in one another, and emphasis and images
	maxNames    = 10_000  // lines of one paragraph that may name links
)

// OfMarkdown is a Markdown text as the page that GitHub shows of it, with the elements that
// stand in it. What is said about it in front of it, between two lines of hyphens, is left
// out.
func OfMarkdown(ctx context.Context, source []byte) (page []byte, err error) {
	source = bytes.TrimPrefix(source, []byte("\ufeff"))
	source = source[len(aboutText.Find(source)):]
	switch {
	case len(source) > maxMarkdown:
		return nil, failure.New(failure.TooLarge, "the Markdown is larger than %d MB", maxMarkdown>>20)
	case opens(source) > maxNested:
		return nil, tooNested()
	case len(source) > largeText:
		if err := content.Turn(ctx); err != nil {
			return nil, err
		}
	}
	defer func() {
		// It is how the parser is told to stop.
		switch stop := recover().(type) {
		case nil:
		case *failure.Error:
			page, err = nil, stop
		default:
			panic(stop)
		}
	}()
	w := &watch{ctx: ctx, cells: maxCells}
	state := parser.NewContext()
	state.Set(watching, w)
	tree := markdown().Parse(source, parser.WithContext(state))
	if err := bounds(tree, source); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := written().Render(&out, source, tree); err != nil {
		return nil, failure.New(failure.UnsupportedType, "the Markdown cannot be read: %w", err)
	}
	return out.Bytes(), nil
}

var (
	// aboutText is YAML in front of a text: what many programs that make sites read.
	aboutText = regexp.MustCompile(`^---[ \t]*\r?\n[\w-]+[ \t]*:(?:.*\n)*?(?:---|\.\.\.)[ \t]*(?:\r?\n|$)`)
	markdown  = sync.OnceValue(func() parser.Parser {
		return parser.New(parser.WithExtensions(extension.NewGFMParser()),
			parser.WithInlineParsers(util.Prioritized[parser.InlineParser](watch{}, 0)),
			parser.WithParagraphTransformers(util.Prioritized[parser.ParagraphTransformer](watch{}, 0)))
	})
	written = sync.OnceValue(func() render.Renderer {
		return render.New(render.WithExtensions(extension.NewGFMHTMLRenderer()), render.WithUnsafe())
	})
	watching = parser.NewContextKey()
)

// opens is how many quotations and lists the line opens that opens most.
func opens(source []byte) int {
	most := 0
	for line := range bytes.Lines(source) {
		here := 0
		for ; ; here++ {
			line = bytes.TrimLeft(line, " \t")
			after := bytes.TrimLeft(line, "0123456789")
			sign := byte(0)
			if len(after) > 0 {
				sign, after = after[0], after[1:]
			}
			item := sign == '.' || sign == ')' || (sign == '-' || sign == '+' || sign == '*') && len(after) == len(line)-1
			if sign != '>' && (!item || len(after) > 0 && bytes.IndexByte([]byte(" \t\r\n"), after[0]) < 0) {
				break
			}
			line = after
		}
		most = max(most, here)
	}
	return most
}

func tooNested() error {
	return failure.New(failure.TooLarge, "the Markdown has more than %d quotations, lists or signs in one another", maxNested)
}

// A watch ends the reading of a text whose time is up, or that becomes much more than it is.
// The library asks it before each paragraph, and before each bracket.
type watch struct {
	ctx   context.Context
	cells int // that tables may still have
}

func (watch) Trigger() []byte { return []byte("[]!") }

// Parse takes nothing, and leaves the brackets to the library.
func (watch) Parse(_ ast.Node, _ text.Reader, state parser.Context) ast.Node {
	state.Get(watching).(*watch).goes()
	return nil
}

func (watch) Transform(n *ast.Paragraph, reader text.Reader, state parser.Context) {
	state.Get(watching).(*watch).paragraph(n.Source(), reader.Source())
}

func (w *watch) goes() {
	if w.ctx.Err() != nil {
		panic(failure.New(failure.Timeout, "taking the Markdown apart took longer than allowed"))
	}
}

// paragraph looks at the lines of a paragraph before it is seen what they are. Each row of a
// table is given as many cells as its head has.
func (w *watch) paragraph(lines []text.Segment, source []byte) {
	w.goes()
	if len(lines) > maxNames && bytes.HasPrefix(bytes.TrimSpace(lines[0].Bytes(source)), []byte("[")) {
		panic(failure.New(failure.TooLarge, "the Markdown has more than %d lines in a paragraph that begins with a link's name", maxNames))
	}
	for i, l := range lines[min(1, len(lines)):] {
		line := l.Bytes(source)
		if len(bytes.Trim(line, "|:- \t\r\n")) > 0 {
			continue
		}
		if w.cells -= (bytes.Count(line, []byte("|")) + 1) * (len(lines) - i); w.cells < 0 {
			panic(failure.New(failure.TooLarge, "the Markdown's tables have more than %d cells", maxCells))
		}
		return
	}
}

// bounds looks at what a text holds before it is written: each link by a name has the whole
// address, and how deep they are in one another costs memory that cannot be asked for.
func bounds(tree ast.Node, source []byte) error {
	long, deep := 0, 0
	for n := tree; ; {
		switch n := n.(type) {
		case *ast.Link:
			long += len(n.Destination.Str(source)) + len(n.Title.Str(source))
		case *ast.Image:
			long += len(n.Destination.Str(source)) + len(n.Title.Str(source))
		}
		if deep > 2*maxNested {
			return tooNested()
		}
		if long > content.MaxHTML {
			return failure.New(failure.TooLarge, "the Markdown's links are larger than %d MB", content.MaxHTML>>20)
		}
		if c := n.FirstChild(); c != nil {
			n = c
			deep++
			continue
		}
		for n != tree && n.NextSibling() == nil {
			n = n.Parent()
			deep--
		}
		if n == tree {
			return nil
		}
		n = n.NextSibling()
	}
}
