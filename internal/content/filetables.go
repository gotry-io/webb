package content

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// A Markdown file can hold tables in HTML, often each on one line, however long it is. Where the
// lines of a file are compared or chosen, such a table stands in it as that of a page does
// (docs/design/monitoring.md, Tables in HTML).

// A fileTable is one in HTML within a Markdown text.
type fileTable struct {
	line, from, to int    // where its line begins, and itself, and where it ends
	next           string // what stands before each further line of the block it is in: "> "
}

var (
	tableTag  = regexp.MustCompile(`(?i)<(/?)table(?:\s[^<>]*|/)?>`)
	tableRow  = regexp.MustCompile(`(?i)<tr[\s>]`)
	ofPage    = regexp.MustCompile(`(?i)^\s*<(?:!doctype|html|head|body)[\s>]`)
	marks     = regexp.MustCompile(`^[ \t>]*(?:(?:[-+*]|[0-9]{1,9}[.)])[ \t]+[ \t>]*)*`)
	codeFence = regexp.MustCompile("^(?:`{3,}|~{3,})")
)

// withRows is a Markdown text whose tables in HTML stand in it by their rows. One that cannot be
// read stays as it is, and so do all of them when what they become is too large.
func withRows(b *Budget, text string) (string, error) {
	if ofPage.MatchString(text) { // served as plain text, to show how it is written
		return text, nil
	}
	tables := tablesIn(text)
	if len(tables) == 0 {
		return text, nil
	}
	w := newWriter(b, true)
	var out strings.Builder
	written, nodes := 0, 0
	for _, t := range tables {
		rows, all, err := t.rows(w, text, nodes)
		if b.ctx.Err() != nil {
			b.Goes()
			return "", b.Err()
		}
		if err != nil || !b.Take((1+strings.Count(rows, "\n"))*len(t.next)) {
			return text, nil
		}
		if nodes = all; rows == "" {
			continue
		}
		out.WriteString(t.above(text, written))
		for i, line := range strings.Split(rows, "\n") {
			switch {
			case i == 0:
			case line == "":
				out.WriteString("\n" + t.blank())
			default:
				out.WriteString("\n" + t.next)
			}
			out.WriteString(line)
		}
		written = t.to
		switch rest := strings.TrimLeft(text[t.to:], " \t"); {
		case rest == "":
		case rest[0] != '\n':
			out.WriteString("\n" + t.blank() + "\n" + t.next)
			written = len(text) - len(rest)
		default:
			if below, _, _ := strings.Cut(rest[1:], "\n"); !emptyLine(below) {
				out.WriteString("\n" + t.blank())
			}
		}
	}
	out.WriteString(text[written:])
	return out.String(), nil
}

// above is what stands before the table, of what is not written yet. An empty line parts them,
// so that nothing else becomes a row.
func (t fileTable) above(text string, written int) string {
	begin := max(written, t.line)
	kept, beside := text[written:begin], text[begin:t.from]
	switch {
	case begin > t.line && strings.TrimSpace(beside) == "": // right behind another table
		return ""
	case begin > t.line || marks.FindString(beside) != beside:
		return kept + strings.TrimRight(beside, " \t") + "\n" + t.blank() + "\n" + t.next
	}
	last := strings.TrimSuffix(text[:t.line], "\n")
	if last = last[strings.LastIndexByte(last, '\n')+1:]; emptyLine(beside) && !emptyLine(last) {
		kept += t.blank() + "\n"
	}
	return kept + beside
}

// blank is an empty line of the block that the table is in.
func (t fileTable) blank() string { return strings.TrimRight(t.next, " \t") }

// emptyLine reports whether a line holds nothing but the marks of a quotation.
func emptyLine(line string) bool { return strings.Trim(line, " \t>") == "" }

// tablesIn finds the tables that stand as blocks of their own, or behind an element, and none
// that is in another one or in code.
func tablesIn(text string) []fileTable {
	tags := tableTag.FindAllStringSubmatchIndex(text, -1)
	if len(tags) == 0 {
		return nil
	}
	var pairs []fileTable
	var open []int // where those begin that have not ended
	code := codeIn(text)
	for _, tag := range tags {
		for len(code) > 0 && code[0][0] < tag[0] {
			if open = nil; tag[0] < code[0][1] {
				break
			}
			code = code[1:]
		}
		switch ends := tag[2] < tag[3]; {
		case len(code) > 0 && code[0][0] < tag[0]:
		case !ends:
			open = append(open, tag[0])
		case len(open) > 0:
			pairs = append(pairs, fileTable{from: open[len(open)-1], to: tag[1]})
			open = open[:len(open)-1]
		}
	}
	slices.SortFunc(pairs, func(a, b fileTable) int { return a.from - b.from })
	rows := tableRow.FindAllStringIndex(text, -1)
	var found []fileTable
	line, seen, end := 0, 0, 0
	for _, t := range pairs {
		if t.from < end {
			continue
		}
		if at := strings.LastIndexByte(text[seen:t.from], '\n'); at >= 0 {
			line = seen + at + 1
		}
		for seen = t.from; len(rows) > 0 && rows[0][0] < t.from; {
			rows = rows[1:]
		}
		beside := text[line:t.from]
		of := marks.FindString(beside)
		if len(rows) == 0 || rows[0][0] > t.to || of != beside && !strings.HasSuffix(strings.TrimRight(beside, " \t"), ">") {
			continue
		}
		t.line, end = line, t.to
		t.next = strings.Map(func(r rune) rune {
			if r == '>' || r == '\t' {
				return r
			}
			return ' '
		}, of)
		found = append(found, t)
	}
	return found
}

// codeIn is where the blocks of code of a text begin and end.
func codeIn(text string) (blocks [][2]int) {
	fence, begun, at := "", 0, 0
	for line := range strings.Lines(text) {
		if strings.Contains(line, "```") || strings.Contains(line, "~~~") {
			bare := strings.TrimSpace(line[len(marks.FindString(line)):])
			switch of := codeFence.FindString(bare); {
			case of == "":
			case fence == "":
				if of[0] == '~' || !strings.Contains(bare[len(of):], "`") {
					fence, begun = of, at
				}
			case of[0] == fence[0] && len(of) >= len(fence) && of == bare:
				blocks, fence = append(blocks, [2]int{begun, at + len(line)}), ""
			}
		}
		at += len(line)
	}
	if fence != "" {
		blocks = append(blocks, [2]int{begun, len(text)})
	}
	return blocks
}

// rows is the table as Markdown, empty when it holds nothing. others is how many elements, texts
// and attributes those before it hold, and all how many they hold with it.
func (t fileTable) rows(w *writer, text string, others int) (rows string, all int, err error) {
	source := text[t.from:t.to]
	if quotes := strings.Count(t.next, ">"); quotes > 0 {
		var out strings.Builder
		for line := range strings.Lines(source) {
			for range quotes {
				bare, is := strings.CutPrefix(strings.TrimLeft(line, " \t"), ">")
				if !is {
					break
				}
				line = bare
			}
			out.WriteString(line)
		}
		source = out.String()
	}
	doc, all, err := parseHTML(w.budget.ctx, []byte(inHTML(source)), others)
	if err != nil {
		return "", others, err
	}
	raiseNumbers(doc)
	if readyTables(w.budget, doc); w.budget.Err() != nil {
		return "", all, w.budget.Err()
	}
	emphasize(doc)
	out, err := w.write(doc)
	return strings.TrimSpace(string(out)), all, err
}

var (
	// cellSigns is what means something in a cell beside its text: a character that Markdown takes
	// as it is, code, a comment, an empty line, an element.
	cellSigns = regexp.MustCompile("\\\\[\\\\`<>&\\n]|`+|<!--|\\n[ \\t]*\\n\\s*|</?([A-Za-z][\\w.:-]*)[^<>]*>|<")
	cellTag   = regexp.MustCompile(`(?i)</?(?:table|caption|colgroup|col|thead|tbody|tfoot|tr|td|th)[\s/>]`)
	inBraces  = regexp.MustCompile(`=\{([0-9]+)\}`)
	// plainly are the elements that say with their names all there is to say, beside where a link
	// leads and what a picture shows.
	plainly = map[string]bool{}
)

func init() {
	for name := range strings.FieldsSeq(`table caption colgroup col thead tbody tfoot tr td th
		p div span br hr h1 h2 h3 h4 h5 h6 ul ol li dl dt dd blockquote pre code kbd samp var tt a img image
		b strong i em u s del ins mark small big sub sup center font cite q`) {
		plainly[name] = true
	}
}

// mostCode is how long code within a line is at most, in bytes.
const mostCode = 1000

// inHTML is a table's source as HTML that says the same. Its cells hold Markdown: what stands in
// code there, or behind a backslash, is text. An element that HTML does not know, or whose
// attributes say something, is text as well, so that nothing of it is lost.
func inHTML(source string) string {
	var out strings.Builder
	comments := true
	for len(source) > 0 {
		m := cellSigns.FindStringSubmatchIndex(source)
		if m == nil {
			break
		}
		out.WriteString(source[:m[0]])
		sign, rest := source[m[0]:m[1]], source[m[1]:]
		switch {
		case sign == "\\\n":
			out.WriteString("<br>")
		case sign == `\<` || sign == `\>`:
			out.WriteString(html.EscapeString(sign[1:]))
		case sign[0] == '\\' || sign == "<":
			out.WriteString(html.EscapeString(sign))
		case sign[0] == '`':
			if end := codeUntil(rest, sign); end > 0 {
				sign, rest = sign+rest[:end], rest[end:]
			}
			out.WriteString(html.EscapeString(sign))
		case sign == "<!--":
			end := -1
			if comments {
				end = strings.Index(rest, "-->")
			}
			if comments = end >= 0; comments {
				rest = rest[end+len("-->"):]
			} else {
				out.WriteString(html.EscapeString(sign))
			}
		case sign[0] == '\n':
			out.WriteString("<p></p>")
		case plainly[strings.ToLower(source[m[2]:m[3]])]:
			out.WriteString(inBraces.ReplaceAllString(sign, `="$1"`))
		default:
			out.WriteString(html.EscapeString(sign))
		}
		source = rest
	}
	out.WriteString(source)
	return out.String()
}

// codeUntil is where the code ends that so many ticks begin, behind those that end it, or 0 when
// none do in the same cell.
func codeUntil(text, ticks string) int {
	text = text[:min(len(text), mostCode)]
	for at := 0; ; {
		next := strings.IndexByte(text[at:], '`')
		if next < 0 {
			return 0
		}
		at += next
		length := len(text[at:]) - len(strings.TrimLeft(text[at:], "`"))
		if length == len(ticks) {
			if cellTag.MatchString(text[:at]) {
				return 0
			}
			return at + length
		}
		at += length
	}
}

// markRead marks what may have to be escaped in a text that is Markdown already: what stood for
// something else in HTML. A sign that would end a cell is escaped with the cell, once.
func markRead(text string) string {
	if !strings.ContainsAny(text, "|<>&") {
		return text
	}
	var out strings.Builder
	escaped := false // by a backslash in front of it
	for i := range len(text) {
		switch c := text[i]; {
		case c == '\\' && !escaped && strings.HasPrefix(text[i+1:], "|"):
		case c == '<':
			out.Write([]byte{mark, less})
		case c == '>':
			out.Write([]byte{mark, more})
		case c == '&' && character.MatchString(text[i:min(len(text), i+40)]):
			out.Write([]byte{mark, c})
		default:
			out.WriteByte(c)
		}
		escaped = text[i] == '\\' && !escaped
	}
	return out.String()
}
