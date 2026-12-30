package content

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// own is what webb writes otherwise than the library.
type own struct{ read bool }

// Name makes it a plugin of the library.
func (own) Name() string { return "own" }

// ahead is the place of what is written here, before what the library would write.
const ahead = converter.PriorityEarly + 1

// Init registers what is to write all but paragraphs, breaks, code within a line and what is emphasized,
// and what escapes the signs in a text.
func (o own) Init(conv *converter.Converter) error {
	conv.Register.RendererFor("span", converter.TagTypeInline, pageBreak, converter.PriorityEarly)
	conv.Register.RendererFor("math", converter.TagTypeInline, formula, converter.PriorityStandard)
	conv.Register.RendererFor("a", converter.TagTypeInline, writeLink, ahead)
	conv.Register.RendererFor("img", converter.TagTypeInline, writeImage, ahead)
	conv.Register.RendererFor("table", converter.TagTypeBlock, writeTable, ahead)
	conv.Register.RendererFor("pre", converter.TagTypeBlock, writeCode, ahead)
	conv.Register.RendererFor("blockquote", converter.TagTypeBlock, writeQuote, ahead)
	conv.Register.RendererFor("ul", converter.TagTypeBlock, writeList, ahead)
	conv.Register.RendererFor("ol", converter.TagTypeBlock, writeList, ahead)
	conv.Register.RendererFor("dl", converter.TagTypeBlock, writeTerms, ahead)
	for _, name := range []string{"h1", "h2", "h3", "h4", "h5", "h6"} {
		conv.Register.RendererFor(name, converter.TagTypeBlock, writeHeading, ahead)
	}
	for block := range blocks { // of which the library knows most
		if block != atom.Br {
			conv.Register.TagType(block.String(), converter.TagTypeBlock, converter.PriorityStandard)
		}
	}
	signs := markText
	if o.read {
		signs = markRead
	}
	conv.Register.TextTransformer(func(_ converter.Context, text string) string { return signs(text) }, converter.PriorityEarly)
	conv.Register.PostRenderer(func(_ converter.Context, text []byte) []byte { return withoutBlanks(text) }, converter.PriorityEarly)
	conv.Register.PostRenderer(escape, converter.PriorityLate)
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

// writeLink writes a link: what it says without the spaces around it, on lines that follow each
// other. One that leads nowhere or says nothing is written as what is in it.
func writeLink(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	to := strings.TrimSpace(attribute(n, "href"))
	if to == "" {
		return converter.RenderTryNext
	}
	var said bytes.Buffer
	ctx.RenderChildNodes(ctx, &said, n)
	text := bytes.TrimSpace(said.Bytes())
	if len(text) == 0 {
		w.Write(said.Bytes())
		return converter.RenderSuccess
	}
	before, after, _ := bytes.Cut(said.Bytes(), text)
	w.Write(before)
	w.WriteString("[")
	w.Write(noBrackets(lineEnds.ReplaceAll(text, []byte("  \n"))))
	w.WriteString("]" + target(to, attribute(n, "title")))
	w.Write(after)
	return converter.RenderSuccess
}

var lineEnds = regexp.MustCompile(`\s*\n\s*`)

// writeImage writes an image that has an address, with what it shows.
func writeImage(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if at := strings.TrimSpace(attribute(n, "src")); at != "" {
		w.WriteString("![" + string(noBrackets([]byte(markText(oneLine(attribute(n, "alt")))))) + "]" + target(at, attribute(n, "title")))
	}
	return converter.RenderSuccess
}

// writeHeading writes a heading on one line.
func writeHeading(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	var said bytes.Buffer
	ctx.RenderChildNodes(ctx, &said, n)
	if text := bytes.TrimSpace(gapsInLine.ReplaceAll(said.Bytes(), []byte(" "))); len(text) > 0 {
		w.WriteString("\n\n" + strings.Repeat("#", int(n.Data[1]-'0')) + " ")
		w.Write(text)
		w.WriteString("\n\n")
	}
	return converter.RenderSuccess
}

var gapsInLine = regexp.MustCompile(`[ \r\n]+`)

// target is where a link leads or an image is.
func target(address, title string) string {
	out := "(" + entity.ReplaceAllString(bare.Replace(address), "&amp;$1")
	if title = oneLine(title); title != "" {
		quote := `"`
		if strings.Contains(title, `"`) && !strings.Contains(title, "'") {
			quote = "'"
		}
		out += " " + quote + strings.NewReplacer(`\`, `\\`, quote, `\`+quote).Replace(title) + quote
	}
	return out + ")"
}

var (
	// bare writes the characters of an address that would end it in Markdown, or in a row of
	// a table, as they are written in one.
	bare = strings.NewReplacer(" ", "%20", "\t", "%09", "\n", "%0A", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "[", "%5B", "\\", "%5C", "]", "%5D", "|", "%7C")
	// entity is what Markdown takes for a character written by its name or number.
	entity = regexp.MustCompile(`&(#[0-9]{1,7};|#[xX][0-9a-fA-F]{1,6};|[A-Za-z][A-Za-z0-9]{1,31};)`)
)
