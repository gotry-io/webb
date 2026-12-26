package main

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"io"
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	tables "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	render "github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
)

// A document is a Markdown file of the repository.
type document struct {
	file     string
	text     []byte
	tree     ast.Node
	title    string
	sections []section
	anchors  map[string]bool
	line     int // of the file, when the text is a part of one
}

// A section is a part of a page that a link can lead to.
type section struct {
	ID, Title string
	Sections  []section
}

var markdown = parser.New(parser.WithExtensions(extension.NewGFMParser()))

// parse reads Markdown, and gives each heading the anchor it has on GitHub.
func parse(file string, source []byte) *document {
	d := &document{file: file, text: source, tree: markdown.Parse(source), anchors: map[string]bool{}}
	for n := range nodes(d.tree) {
		h, ok := n.(*ast.Heading)
		if !ok {
			continue
		}
		title := plain(h, source)
		if h.Level == 1 && d.title == "" {
			d.title = title
		}
		id := d.anchor(title)
		h.SetAttribute("id", text.NewMultiLineValueFromString(id, text.IdentityDecoder))
		if h.Level == 2 {
			d.sections = append(d.sections, section{ID: id, Title: title})
		}
	}
	return d
}

// notInAnchor are the characters GitHub leaves out of an anchor: all but letters, their
// marks, digits, what connects words, hyphens and spaces.
var notInAnchor = regexp.MustCompile(`[^\p{L}\p{M}\p{Nd}\p{Pc}\- ]`)

// anchor is what GitHub makes of a heading. One that is there already gets a number.
func (d *document) anchor(title string) string {
	first := strings.ReplaceAll(notInAnchor.ReplaceAllString(strings.ToLower(title), ""), " ", "-")
	id := first
	for n := 1; d.anchors[id]; n++ {
		id = fmt.Sprintf("%s-%d", first, n)
	}
	d.anchors[id] = true
	return id
}

// lineAt is the line of the file that a place in the text is on.
func (d *document) lineAt(place int) int {
	if d.line > 0 {
		return d.line
	}
	return 1 + bytes.Count(d.text[:max(place, 0)], []byte("\n"))
}

// nodes are a node and all below it, in the order of the text.
func nodes(top ast.Node) iter.Seq[ast.Node] {
	return func(yield func(ast.Node) bool) {
		// Walk ends early only when its function says so.
		_ = ast.Walk(top, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if entering && !yield(n) {
				return ast.WalkStop, nil
			}
			return ast.WalkContinue, nil
		})
	}
}

// plain is what a reader sees of a node, as text.
func plain(top ast.Node, source []byte) string {
	var b strings.Builder
	for n := range nodes(top) {
		switch n := n.(type) {
		case *ast.Text:
			b.WriteString(n.Value.Value(source))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.CodeSpan:
			b.WriteString(n.Value.Value(source))
		case *ast.AutoLink:
			b.WriteString(n.Label.Value(source))
		}
	}
	return b.String()
}

// html is the document as HTML, without its title. A text of one paragraph is given
// without the paragraph, so that it fits into a cell of a table.
func (d *document) html() template.HTML {
	var b bytes.Buffer
	show := func(top ast.Node) {
		for n := range top.Children() {
			if h, ok := n.(*ast.Heading); ok && h.Level == 1 {
				continue
			}
			if err := pages.Render(&b, d.text, n); err != nil {
				panic(err) // a buffer takes everything
			}
		}
	}
	if first := d.tree.FirstChild(); d.title == "" && d.tree.ChildCount() == 1 && first.Kind() == ast.KindParagraph {
		show(first)
	} else {
		show(d.tree)
	}
	return template.HTML(b.String())
}

// pages writes HTML. Headings have a link to themselves, blocks of code say what they are, and
// wide tables have a frame to scroll in.
var pages = render.New(
	render.WithExtensions(extension.NewGFMHTMLRenderer()),
	render.WithNodeRenderer(ast.KindHeading, render.NodeRendererFunc(heading)),
	render.WithNodeRenderer(ast.KindCodeSpan, render.NodeRendererFunc(codeSpan)),
	render.WithNodeRenderer(ast.KindCodeBlock, render.NodeRendererFunc(codeBlock)),
	render.WithNodeRendererDecorator(tables.KindTable, func(table render.NodeRenderer) render.NodeRenderer {
		return render.NodeRendererFunc(func(w io.Writer, source []byte, n ast.Node, entering bool, rc renderer.Context) (ast.WalkStatus, error) {
			if entering {
				fmt.Fprint(w, `<div class="table" tabindex="0">`, "\n")
				return table.Render(w, source, n, entering, rc)
			}
			status, err := table.Render(w, source, n, entering, rc)
			fmt.Fprint(w, "</div>\n")
			return status, err
		})
	}),
)

func heading(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	level := n.(*ast.Heading).Level
	value, _ := n.Attribute("id")
	id := html.EscapeString(value.Value(source))
	if entering {
		_, err := fmt.Fprintf(w, `<h%d id="%s">`, level, id)
		return ast.WalkContinue, err
	}
	_, err := fmt.Fprintf(w, ` <a class="here" href="#%s" aria-label="Link to this"></a></h%d>`+"\n", id, level)
	return ast.WalkContinue, err
}

func codeSpan(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	_, err := io.WriteString(w, string(inline(n.(*ast.CodeSpan).Value.Value(source))))
	return ast.WalkSkipChildren, err
}

// inline is code within a text. What is too long for a line of a phone says so. The rest
// can stay in one piece: a browser would break --dry-run after its first hyphen.
func inline(source string) template.HTML {
	class := ""
	if utf8.RuneCountInString(source) > 28 {
		class = ` class="long"`
	}
	return template.HTML(fmt.Sprintf("<code%s>%s</code>", class, inText.Replace(source)))
}

func codeBlock(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	block := n.(*ast.CodeBlock)
	language, _ := block.Language(source)
	_, err := io.WriteString(w, string(code(language, block.Value.Str(source)))+"\n")
	return ast.WalkSkipChildren, err
}

// files are the languages of what a file holds. The others are what comes back.
var files = []string{"ini", "js", "python", "toml", "ts", "xml", "yaml"}

// code shows code as what it is: a command that is typed, a file, or what came back. In
// the latter, lines of a difference are marked.
func code(language, source string) template.HTML {
	class, body := "output", inText.Replace(source)
	switch {
	case language == "bash":
		class = "command"
	case slices.Contains(files, language):
		class = "file"
	case language == "text":
		body = added.ReplaceAllString(removed.ReplaceAllString(body, "$1<del>$2</del>"), "$1<ins>$2</ins>")
	}
	if language != "" {
		language = fmt.Sprintf(` class="language-%s"`, html.EscapeString(language))
	}
	return template.HTML(fmt.Sprintf(`<pre class="%s" tabindex="0"><code%s>%s</code></pre>`, class, language, body))
}

// inText is all that has to be escaped between tags.
var inText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

var (
	added   = regexp.MustCompile(`(?m)^( *)(\+ .*)$`)
	removed = regexp.MustCompile(`(?m)^( *)(- .*)$`)
)
