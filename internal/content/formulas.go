package content

import (
	"regexp"
	"slices"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Formulas are written in TeX (docs/design/reading.md, Markdown): the TeX a page gives
// with its MathML, or what is made of the MathML.

// readyFormulas has each formula hold its TeX alone, and takes out the picture of it for
// the eye that stands beside it or beside what it is in.
func readyFormulas(b *Budget, doc *html.Node) {
	for _, n := range matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.Math }) {
		tex := texOf(n)
		if !b.Take(len(tex)) {
			return
		}
		n.FirstChild, n.LastChild = nil, nil
		if tex != "" {
			n.AppendChild(&html.Node{Type: html.TextNode, Data: tex})
		}
		for at := n; ; at = at.Parent {
			for _, side := range []func(*html.Node) *html.Node{before, after} {
				for next := nextTo(at, side); next != nil && attribute(next, "aria-hidden") == "true"; next = nextTo(at, side) {
					next.Parent.RemoveChild(next)
				}
			}
			if at.Parent == nil || blocks[at.Parent.DataAtom] || nextTo(at, before) != nil || nextTo(at, after) != nil {
				break
			}
		}
	}
}

// nextTo is what comes next in a direction and is no space.
func nextTo(n *html.Node, next func(*html.Node) *html.Node) *html.Node {
	for n = next(n); n != nil && n.Type == html.TextNode && strings.TrimSpace(n.Data) == ""; {
		n = next(n)
	}
	return n
}

// displayed reports whether a formula stands on lines of its own, as it can but in what
// takes one line.
func displayed(n *html.Node) bool {
	return attribute(n, "display") == "block" && !within(n, headings...) && !within(n, atom.Td, atom.Th, atom.A)
}

// formulas are written by a renderer: their characters are not Markdown's.
func formula(_ converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if n.FirstChild == nil {
		return converter.RenderSuccess
	}
	switch tex := inDollars(n.FirstChild.Data); {
	case tex == "":
	case displayed(n):
		w.WriteString("\n\n$$\n" + tex + "\n$$\n\n")
	default:
		w.WriteString("$" + strings.ReplaceAll(tex, "|", string(mark)+"|") + "$") // which is escaped in a table
	}
	return converter.RenderSuccess
}

// inDollars is TeX as it stands between dollar signs. A page can give any text for one, and
// what TeX passes over or has another way for must not end the formula, nor be a link or a
// tag to a program that knows no formulas.
func inDollars(tex string) string {
	var out strings.Builder
	dollars, inner := dollarsIn(tex), false // whether a formula within a text is open
	for i := 0; i < len(tex); i++ {
		c, next := tex[i], byte(' ')
		if i+1 < len(tex) {
			next = tex[i+1]
		}
		switch {
		case c == '\\' && i+1 == len(tex): // it would take the sign behind it
		case c == '\\':
			out.WriteString(tex[i : i+2])
			i++
		case c == '$' && dollars == 1 && !inner:
			out.WriteString(`\$`)
		case c == '$':
			out.WriteString(map[bool]string{false: `\(`, true: `\)`}[inner])
			dollars, inner = dollars-1, !inner
		case c == '<' && (next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' || strings.IndexByte("/!?", next) >= 0), c == ']' && next == '(':
			out.WriteString(tex[i:i+1] + " ")
		default:
			out.WriteByte(c)
		}
	}
	return strings.TrimSpace(out.String())
}

// dollarsIn is how many dollar signs in TeX begin or end a formula.
func dollarsIn(tex string) (n int) {
	for i := 0; i < len(tex); i++ {
		switch tex[i] {
		case '\\':
			i++
		case '$':
			n++
		}
	}
	return n
}

var (
	texComment = regexp.MustCompile(`(^|[^\\])%[^\n]*(\n|$)`)
	// texStyle is the braces in which MediaWiki gives a formula, for its style.
	texStyle     = regexp.MustCompile(`^\{(\\(?:display|text)style .*)\}$`)
	displayStyle = regexp.MustCompile(`^\\(display|text)style\b`)
)

// texOf is a formula in TeX.
func texOf(math *html.Node) string {
	given := attribute(math, "alttext")
	for n := range math.Descendants() {
		if n.Data == "annotation" && attribute(n, "encoding") == "application/x-tex" && n.FirstChild != nil {
			given = n.FirstChild.Data
			break
		}
	}
	if strings.TrimSpace(given) == "" {
		t := &tex{}
		t.children(math)
		given = t.out.String()
	}
	given = strings.Join(strings.Fields(texComment.ReplaceAllString(given, "$1 ")), " ")
	if m := texStyle.FindStringSubmatch(given); m != nil {
		given = m[1]
	}
	return strings.TrimSpace(displayStyle.ReplaceAllString(given, ""))
}

// A tex is TeX being made of MathML.
type tex struct {
	out     strings.Builder
	command bool // it ends with a command, whose name a letter would go on
}

func (t *tex) write(text string) {
	if text == "" {
		return
	}
	if t.command && (text[0] >= 'a' && text[0] <= 'z' || text[0] >= 'A' && text[0] <= 'Z') {
		t.out.WriteByte(' ')
	}
	t.out.WriteString(text)
	name := strings.TrimRight(text, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	t.command = strings.HasSuffix(name, `\`) && len(name) < len(text) || t.command && name == ""
}

func (t *tex) children(n *html.Node) {
	for c := range n.ChildNodes() {
		t.element(c)
	}
}

// group writes an element between braces.
func (t *tex) group(n *html.Node) {
	t.write("{")
	if n != nil {
		t.element(n)
	}
	t.write("}")
}

var (
	// texSpecial are the characters that mean something in TeX, and those that have a plain
	// form in it. The last ones say something to a program alone.
	texSpecial = strings.NewReplacer(`\`, `\backslash `, "{", `\{`, "}", `\}`, "$", `\$`, "#", `\#`, "%", `\%`, "&", `\&`, "_", `\_`,
		"−", "-", "′", "'", "″", "''", "\u00a0", " ", "\u2061", "", "\u2062", "", "\u2063", "", "\u2064", "")
	// texNames are the functions TeX has a command for.
	texNames = []string{"arccos", "arcsin", "arctan", "arg", "cos", "cosh", "cot", "det", "dim", "exp", "gcd", "inf", "ker", "lim", "ln",
		"log", "max", "min", "sin", "sinh", "sup", "tan", "tanh"}
	// texAccents are the commands for what stands above something or below it.
	texAccents = map[string]string{"^": "hat", "ˆ": "hat", "~": "tilde", "˜": "tilde", "¯": "overline", "‾": "overline", "―": "overline",
		"→": "vec", "⃗": "vec", "˙": "dot", "¨": "ddot", "⏞": "overbrace", "_": "underline", "⏟": "underbrace"}
	texFonts = map[string]string{"bold": "mathbf", "double-struck": "mathbb", "script": "mathcal", "-tex-calligraphic": "mathcal", "fraktur": "mathfrak"}
)

func (t *tex) element(n *html.Node) {
	parts := make([]*html.Node, 0, 3)
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode {
			parts = append(parts, c)
		}
	}
	part := func(i int) *html.Node {
		if i < len(parts) {
			return parts[i]
		}
		return nil
	}
	scripts := func(marks string) {
		t.base(part(0))
		for i, mark := range marks {
			switch text := opening(part(i + 1)); {
			case mark == '^' && text != "" && strings.Trim(text, "′'") == "":
				t.write(strings.ReplaceAll(text, "′", "'"))
			case text != "":
				t.write(string(mark))
				t.group(part(i + 1))
			}
		}
	}
	switch n.Data {
	case "annotation", "annotation-xml", "mphantom":
	case "mi", "mo", "mn":
		text := strings.TrimSpace(TextOf(n))
		font := texFonts[attribute(n, "mathvariant")]
		switch letters := []rune(text); {
		case slices.Contains(texNames, text):
			t.write(`\` + text)
		case text == "<" || text == ">":
			t.write(" " + text + " ") // or a letter behind it makes a tag of it
		case font != "":
			t.write(`\` + font + "{" + texSpecial.Replace(text) + "}")
		case len(letters) > 1 && !strings.ContainsFunc(text, func(r rune) bool { return !says(r) }) && n.Data != "mn":
			t.write(`\mathrm{` + text + "}")
		default:
			t.write(texSpecial.Replace(text))
		}
	case "mtext", "ms":
		if text := texSpecial.Replace(textIn(n)); strings.TrimSpace(text) != "" {
			t.write(`\text{` + text + "}")
		} else {
			t.write(" ")
		}
	case "mspace":
		t.write(" ")
	case "mfrac":
		t.write(`\frac`)
		t.group(part(0))
		t.group(part(1))
	case "msqrt":
		t.write(`\sqrt{`)
		t.children(n)
		t.write("}")
	case "mroot":
		t.write(`\sqrt[`)
		if part(1) != nil {
			t.element(part(1))
		}
		t.write("]")
		t.group(part(0))
	case "msub":
		scripts("_")
	case "msup":
		scripts("^")
	case "msubsup":
		scripts("_^")
	case "munder", "mover", "munderover":
		t.around(n.Data, part(0), part(1), part(2), scripts)
	case "mtable":
		t.write(`\begin{matrix}`)
		for i, row := range parts {
			if i > 0 {
				t.write(` \\`)
			}
			cells := 0
			for c := range row.ChildNodes() {
				if c.Data != "mtd" {
					continue
				}
				if cells > 0 {
					t.write(" &")
				}
				t.write(" ")
				t.children(c)
				cells++
			}
		}
		t.write(` \end{matrix}`)
	case "mfenced":
		open, end, between := "(", ")", ","
		for _, a := range n.Attr {
			switch a.Key {
			case "open":
				open = a.Val
			case "close":
				end = a.Val
			case "separators":
				between = strings.TrimSpace(a.Val)
			}
		}
		t.write(texSpecial.Replace(open))
		for i, c := range parts {
			if i > 0 && between != "" {
				t.write(texSpecial.Replace(between[:1]))
			}
			t.element(c)
		}
		t.write(texSpecial.Replace(end))
	default:
		t.children(n)
	}
}

// base writes what an index or an exponent belongs to: all of it.
func (t *tex) base(n *html.Node) {
	alone := n
	for alone != nil && alone.FirstChild != nil && alone.FirstChild.NextSibling == nil && alone.FirstChild.Type == html.ElementNode {
		alone = alone.FirstChild
	}
	if alone == nil || alone.Data == "mi" || alone.Data == "mo" || alone.Data == "mn" || strings.HasPrefix(alone.Data, "munder") || alone.Data == "mover" {
		if alone != nil {
			t.element(alone)
		}
		return
	}
	t.group(n)
}

// around writes what stands above something, below it, or both: the bounds of a sum, an
// accent, or anything else.
func (t *tex) around(kind string, base, first, second *html.Node, scripts func(marks string)) {
	marks := map[string]string{"munder": "_", "mover": "^", "munderover": "_^"}[kind]
	if second == nil && first != nil {
		if accent := texAccents[opening(first)]; accent != "" {
			t.write(`\` + accent)
			t.group(base)
			return
		}
	}
	name := opening(base)
	command := map[string]string{"munder": `\underset`, "mover": `\overset`}[kind]
	if command == "" || strings.ContainsAny(name, "∑∏∐∫∮⋂⋃⋀⋁⨁⨂⏞⏟") || slices.Contains(texNames, name) {
		scripts(marks)
		return
	}
	t.write(command)
	t.group(first)
	t.group(base)
}

// opening is what an element's text begins with, spaces left out: enough to know a sign or
// the name of a function by.
func opening(n *html.Node) string {
	var out strings.Builder
	if n != nil {
		for c := range n.Descendants() {
			if c.Type != html.TextNode {
				continue
			}
			for word := range strings.FieldsSeq(c.Data) {
				if out.WriteString(word[:min(len(word), 16)]); out.Len() >= 16 {
					return out.String()
				}
			}
		}
	}
	return out.String()
}

// textIn is an element's text as it is.
func textIn(n *html.Node) string {
	var out strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			out.WriteString(c.Data)
		}
	}
	return out.String()
}
