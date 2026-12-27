package content

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
)

// codeEnds stands for the end of a line of code until all is written, so that nothing takes the
// empty ones for the distance between two paragraphs. No text holds it (chars.Clean).
const codeEnds = '\x0f'

// writeCode writes a block of code, which readyCode left with nothing but its text.
func writeCode(_ converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	var code strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			code.WriteString(c.Data)
		}
	}
	text := strings.TrimSuffix(code.String(), "\n")
	ticks := 0
	for i := strings.IndexByte(text, '`'); i >= 0 && i < len(text); {
		run := len(text[i:]) - len(strings.TrimLeft(text[i:], "`"))
		ticks = max(ticks, run)
		next := strings.IndexByte(text[i+run:], '`')
		if next < 0 {
			break
		}
		i += run + next
	}
	fence := strings.Repeat("`", max(3, ticks+1))
	w.WriteString("\n\n" + fence + languageNamed(n) + "\n")
	w.WriteString(strings.ReplaceAll(text, "\n", string(codeEnds)))
	w.WriteString("\n" + fence + "\n\n")
	return converter.RenderSuccess
}

// writeQuote writes a quotation.
func writeQuote(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if text := said(ctx, slices.Collect(n.ChildNodes())...); len(text) > 0 {
		w.WriteString("\n\n")
		writeLines(w, text, "> ", "> ", ">")
		w.WriteString("\n\n")
	}
	return converter.RenderSuccess
}

// writeList writes a list. Its items have the numbers they have on the page.
func writeList(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	numbered := n.Data == "ol"
	number, step := 1, 1
	if numbered {
		number, step = numbersOf(n)
	}
	w.WriteString("\n\n")
	for c := range n.ChildNodes() {
		if own, is := aNumber(c, "value"); is {
			number = own
		}
		if text := said(ctx, c); len(text) > 0 {
			sign := "- "
			if numbered {
				sign = strconv.Itoa(max(number, 0)) + ". "
			}
			writeLines(w, text, sign, strings.Repeat(" ", len(sign)), "")
			w.WriteString("\n")
		}
		if c.Data == "li" {
			number += step
		}
	}
	w.WriteString("\n")
	return converter.RenderSuccess
}

// numbersOf is the number of a list's first item, and what each has more than the one before.
func numbersOf(list *html.Node) (first, step int) {
	items := 0
	for c := range list.ChildNodes() {
		if c.Data == "li" {
			items++
		}
	}
	first, step = 1, 1
	if has(list, "reversed") {
		first, step = items, -1
	}
	if own, is := aNumber(list, "start"); is {
		first = own
	}
	return first, step
}

// aNumber is one that an element names and that Markdown knows for an item.
func aNumber(n *html.Node, key string) (int, bool) {
	number, err := strconv.Atoi(strings.TrimSpace(attribute(n, key)))
	return number, err == nil && number >= 0 && number < 1e8
}

// writeTerms writes a list of terms and what is said of each. A term and what follows it are
// lines of one paragraph, so that it can be seen which of them belong together.
func writeTerms(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	w.WriteString("\n\n")
	defer w.WriteString("\n\n")
	begun, told := false, false // whether a term is written, and whether anything is said of it
	single := false             // whether the last thing written is one line
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := range n.ChildNodes() {
			if c.Data == "div" {
				begun = false
				walk(c)
				begun = false
				continue
			}
			text := said(ctx, c)
			if len(text) == 0 {
				continue
			}
			if c.Data == "dt" && told {
				begun = false
			}
			end := bytes.Index(text, []byte("\n\n"))
			if end < 0 {
				end = len(text)
			}
			if begun && single && isPlain(text[:end]) {
				w.WriteString("  \n")
			} else {
				w.WriteString("\n\n")
			}
			w.Write(text)
			begun, told, single = true, c.Data != "dt", end == len(text) && isPlain(text)
		}
	}
	walk(n)
	return converter.RenderSuccess
}

// isPlain reports whether a block is a paragraph, and nothing that Markdown has a sign for.
func isPlain(block []byte) bool {
	p := prefixOf(block)
	return p == prefix{} && !bytes.HasPrefix(block, []byte("```")) && !bytes.HasPrefix(block, []byte("$$"))
}

// said is what elements say, without the lines around it on which nothing is seen.
func said(ctx converter.Context, nodes ...*html.Node) []byte {
	var out bytes.Buffer
	ctx.RenderNodes(ctx, &out, nodes...)
	return withoutBlanks(out.Bytes())
}

// withoutBlanks leaves one empty line where there are several, or some on which nothing is seen.
// It changes the text.
func withoutBlanks(text []byte) []byte {
	text = bytes.TrimFunc(text, isBlank)
	out := text[:0]
	for {
		end := bytes.IndexByte(text, '\n')
		if end < 0 {
			return append(out, text...)
		}
		line, rest := text[:end], text[end+1:]
		blank := false
		for next := bytes.IndexByte(rest, '\n'); next >= 0 && len(bytes.TrimLeftFunc(rest[:next], isBlank)) == 0; next = bytes.IndexByte(rest, '\n') {
			rest, blank = rest[next+1:], true
		}
		if blank {
			line = bytes.TrimRightFunc(line, isBlank)
		}
		if out = append(append(out, line...), '\n'); blank {
			out = append(out, '\n')
		}
		text = rest
	}
}

// isBlank reports whether nothing is seen of a character: a space, or one that takes no place.
func isBlank(r rune) bool {
	return unicode.IsSpace(r) || takesNoPlace(r)
}

// takesNoPlace reports whether a character only says where a line may break or may not.
func takesNoPlace(r rune) bool {
	return r == '\u00ad' || r == '\u200b' || r == '\u2060' || r == '\ufeff'
}

// writeLines writes a text with something before its first line, before each of the others, and
// in place of an empty one.
func writeLines(w converter.Writer, text []byte, first, others, empty string) {
	for before := first; len(text) > 0; before = others {
		end := bytes.IndexAny(text, "\n"+string(codeEnds)) + 1
		switch end {
		case 0:
			end = len(text)
		case 1:
			before = empty
		}
		w.WriteString(before)
		w.Write(text[:end])
		text = text[end:]
	}
}
