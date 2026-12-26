package content

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Blocks of code (docs/design/reading.md, Markdown). Each function goes through the page a
// fixed number of times.

// textAreas makes a block of code of each text area that holds something for a reader, and
// takes out the others. Where the same text stands beside it, it is said once: a copy for the
// eye goes, which has the same text and at most the numbers of its lines, and next to a block
// of code the text area does.
func textAreas(doc *html.Node) {
	type piece struct {
		*html.Node
		text string // without spaces
	}
	var pieces []piece // the text areas, and what may say the same
	var read, out []*html.Node
	var walk func(n *html.Node, within bool)
	walk = func(n *html.Node, within bool) {
		switch {
		case n.DataAtom == atom.Textarea:
			if text := compact(n); text != "" && isToRead(n) {
				pieces = append(pieces, piece{n, text})
			} else {
				out = append(out, n)
			}
			return
		case !within && (n.DataAtom == atom.Pre || attribute(n, "aria-hidden") == "true"):
			pieces, within = append(pieces, piece{n, compact(n)}), true
		}
		for c := range n.ChildNodes() {
			walk(c, within)
		}
	}
	walk(doc, false)
	for i, area := range pieces {
		if area.DataAtom != atom.Textarea {
			continue
		}
		read = append(read, area.Node)
		for _, step := range []int{-1, 1} { // as far as the next text area
			for at := i + step; at >= 0 && at < len(pieces) && pieces[at].DataAtom != atom.Textarea; at += step {
				other := pieces[at]
				before, after, ok := strings.Cut(other.text, area.text)
				switch {
				case !ok || strings.ContainsFunc(before+after, unicode.IsLetter):
				case attribute(other.Node, "aria-hidden") == "true":
					out = append(out, other.Node)
				default:
					out = append(out, area.Node)
				}
			}
		}
	}
	for _, n := range read {
		becomes(n, atom.Pre)
	}
	remove(out)
}

// isToRead reports whether a text area is one to read: one that can be written in, when it
// is seen.
func isToRead(n *html.Node) bool {
	if has(n, "readonly") || attribute(n, "aria-readonly") == "true" {
		return !has(n, "hidden")
	}
	return !veiled(n)
}

// compact is the text of an element without its spaces.
func compact(n *html.Node) string {
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			for word := range strings.FieldsSeq(n.Data) {
				out.WriteString(word)
			}
		}
		for c := range n.ChildNodes() {
			if !unseen[c.DataAtom] {
				walk(c)
			}
		}
	}
	walk(n)
	return out.String()
}

// fewBeside is how many letters may stand beside a block of code in an element that is
// there for it: the name of a file or of the language.
const fewBeside = 40

// A holding is what an element holds of blocks of code, and beside them.
type holding struct {
	code            *html.Node // the last block of code
	blocks          int
	letters         int  // outside of code and of buttons
	digits, written bool // whether there are digits, and anything else that is seen
}

// readyCode has each block of code hold its text alone and name its language, and takes
// out what is there to handle it: the buttons, the numbers of its lines, and a label that
// repeats the language.
func readyCode(b *Budget, doc *html.Node) {
	holder := map[*html.Node]*html.Node{} // the outermost element that is there for a block of code
	var walk func(*html.Node) holding
	walk = func(n *html.Node) (all holding) {
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				switch {
				case unicode.IsDigit(r):
					all.digits = true
				case !unicode.IsSpace(r):
					all.written = true
				}
				if says(r) {
					all.letters++
				}
			}
			return all
		}
		var numbers []*html.Node // what may only number the lines
		var held []holding
		code := false
		for c := range n.ChildNodes() {
			one := walk(c)
			if one.digits && !one.written && (one.blocks > 0 || isCell(c)) {
				numbers, held = append(numbers, c), append(held, one)
				continue
			}
			code = code || one.blocks > 0
			all.add(one)
		}
		for i, c := range numbers {
			if code && (isGutter(c) || countsUp(c)) {
				n.RemoveChild(c)
				continue
			}
			all.add(held[i])
		}
		switch {
		case n.DataAtom == atom.Pre:
			all.code, all.blocks, all.letters = n, 1, 0
			holder[n] = n
		case isControl(n) && all.blocks == 0:
			all.letters = 0
		case all.blocks == 1 && all.letters <= fewBeside:
			holder[all.code] = n
		}
		return all
	}
	walk(doc)
	for _, pre := range matching(doc, func(n *html.Node) bool { return n.DataAtom == atom.Pre }) {
		language := languageOf(pre, holder[pre])
		handled(pre, holder[pre], language)
		text := codeOf(pre)
		if !b.Take(len(text)) {
			return
		}
		pre.FirstChild, pre.LastChild, pre.Attr = nil, nil, nil
		pre.AppendChild(&html.Node{Type: html.TextNode, Data: text})
		if language != "" {
			setAttribute(pre, "class", "language-"+language)
		}
	}
}

func (all *holding) add(one holding) {
	if one.blocks > 0 {
		all.code = one.code
	}
	all.blocks += one.blocks
	all.letters += one.letters
	all.digits, all.written = all.digits || one.digits, all.written || one.written
}

// gutters are the class names that highlighters give the numbers of a code's lines.
var gutters = []string{"ln", "lnt", "lineno", "linenos", "linenumber", "linenumbers", "line-number", "line-numbers", "gutter", "hljs-ln-numbers"}

func isGutter(n *html.Node) bool {
	return slices.ContainsFunc(classes(n), func(c string) bool { return slices.Contains(gutters, c) })
}

func classes(n *html.Node) []string { return strings.Fields(attribute(n, "class")) }

// countsUp reports whether an element holds numbers only, each one more than the one
// before it.
func countsUp(n *html.Node) bool {
	numbers := strings.Fields(TextOf(n))
	for i := range numbers {
		is, err := strconv.Atoi(numbers[i])
		if err != nil {
			return false
		}
		if i > 0 {
			if last, _ := strconv.Atoi(numbers[i-1]); is != last+1 {
				return false
			}
		}
	}
	return len(numbers) > 1
}

// handled takes out of the element around a block of code what is there to handle it. A
// button that leads to an address, opens something or chooses among several stays.
func handled(pre, holder *html.Node, language string) {
	around := map[*html.Node]bool{}
	for n := pre; n != holder; n = n.Parent {
		around[n.Parent] = true
	}
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n == pre, slices.Contains(headings, n.DataAtom):
			return
		case n.Type == html.TextNode && language != "" && strings.EqualFold(strings.TrimSpace(n.Data), language),
			isControl(n) && !around[n] && !has(n, "href") && !has(n, "aria-expanded") && attribute(n, "role") != "tab":
			out = append(out, n)
			return
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(holder)
	remove(out)
}

// languages are the attributes that name the language of a block of code.
var languages = []string{"data-lang", "data-language"}

var (
	aLanguage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+#._-]{0,30}$`)
	// noLanguage are the names that say there is none.
	noLanguage = []string{"none", "default", "undefined", "unknown", "auto", "nohighlight", "no-highlight"}
)

// languageOf is the language that a block of code, an element within it or one around it
// up to holder names, or nothing.
func languageOf(pre, holder *html.Node) string {
	from := []*html.Node{pre}
	for n := pre.FirstChild; n != nil; n = n.NextSibling {
		if n.DataAtom == atom.Code {
			from = append(from, n)
			break
		}
	}
	for n := pre; n != holder; n = n.Parent {
		from = append(from, n.Parent)
	}
	for _, n := range from {
		if name := languageNamed(n); aLanguage.MatchString(name) && !slices.Contains(noLanguage, strings.ToLower(name)) {
			return name
		}
	}
	return ""
}

// languageNamed is what an element says its language is, in the ways of the highlighters
// and of what makes pages from Markdown.
func languageNamed(n *html.Node) string {
	for _, key := range languages {
		if name := attribute(n, key); name != "" {
			return name
		}
	}
	names := classes(n)
	for i, c := range names {
		for _, prefix := range []string{"language-", "lang-", "highlight-source-"} {
			if name, ok := strings.CutPrefix(c, prefix); ok && name != "" {
				return name
			}
		}
		if name, ok := strings.CutPrefix(c, "highlight-text-"); ok { // such as html-basic
			name, _, _ = strings.Cut(name, "-")
			return name
		}
		if name, ok := strings.CutPrefix(c, "highlight-"); ok && slices.Contains(names, "notranslate") { // Sphinx
			return name
		}
		if name, ok := strings.CutPrefix(c, "brush:"); ok { // SyntaxHighlighter
			if name == "" && i+1 < len(names) {
				name = names[i+1]
			}
			return strings.TrimSuffix(name, ";")
		}
		if len(names) == 2 && (c == "hljs" || c == "sourceCode") { // highlight.js, Pandoc
			return names[1-i]
		}
	}
	// GitHub writes the language of a block of code so, where others name that of its words.
	if name := attribute(n, "lang"); n.DataAtom == atom.Pre && len(name) > 2 && !strings.Contains(name, "-") {
		return name
	}
	return ""
}

// lines are the class names of elements that hold a line of code each.
var lines = []string{"line", "token-line", "code-line"}

// codeOf is the text of a block of code, its lines as they are seen. A button is none of
// it, unless it stands in the code: some have a word of it lead somewhere.
func codeOf(pre *html.Node) string {
	var out strings.Builder
	begun, due := true, false // whether a line is empty yet, and whether one is to end before what comes next
	write := func(text string) {
		if text == "" {
			return
		}
		if due && text[0] != '\n' {
			out.WriteByte('\n')
		}
		due = false
		out.WriteString(text)
		begun = text[len(text)-1] == '\n'
	}
	marked := len(matching(pre, isCode)) > 0
	last := func(n *html.Node) bool { // whether nothing but blocks follows
		for ; n != pre; n = n.Parent {
			if !ends(n, after) {
				return false
			}
		}
		return true
	}
	numbered := false // whether what is looked at is in a gutter that holds more than numbers
	var walk func(n *html.Node, code bool)
	walk = func(n *html.Node, code bool) {
		line := slices.ContainsFunc(classes(n), func(c string) bool { return slices.Contains(lines, c) })
		code = code || isCode(n)
		switch {
		case n.Type == html.TextNode:
			write(n.Data)
			return
		case n.DataAtom == atom.Br:
			write("\n")
			return
		case unseen[n.DataAtom], isControl(n) && !code && (marked || begun && !due || last(n)):
			return
		case !numbered && isGutter(n):
			if !strings.ContainsFunc(TextOf(n), unicode.IsLetter) {
				return
			}
			numbered = true
			defer func() { numbered = false }()
		}
		if n == pre || !line && !blocks[n.DataAtom] {
			for c := range n.ChildNodes() {
				walk(c, code)
			}
			return
		}
		if due || !begun {
			write("\n")
		}
		before := out.Len()
		for c := range n.ChildNodes() {
			walk(c, code)
		}
		if wrote := out.Len() > before; wrote && !begun || !wrote && line {
			due = true
		}
	}
	walk(pre, false)
	return strings.TrimSuffix(out.String(), "\n")
}

func isCode(n *html.Node) bool { return n.DataAtom == atom.Code }
