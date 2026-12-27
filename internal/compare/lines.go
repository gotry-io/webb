package compare

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/address"
)

// How many pieces a text is compared in. What follows them is one piece more.
const (
	maxLines = 500_000
	maxWords = 200_000
)

// A line is a line of a page's Markdown that holds something.
type line struct {
	text    string // as the page has it, but for the white space at its end
	gap     bool   // blank lines stand before it
	said    string // what counts of it
	key     int32  // the number of it without its spaces
	moments []moment
}

// A table numbers texts: equal texts have equal numbers.
type table map[string]int32

func (t table) number(text string) int32 {
	n, ok := t[text]
	if !ok {
		n = int32(len(t))
		t[text] = n
	}
	return n
}

// lines takes a page's Markdown apart. The texts to be compared share one table.
func (t table) lines(markdown string) []line {
	var out []line
	gap := false
	for markdown != "" {
		text, rest, _ := strings.Cut(markdown, "\n")
		if len(out) == maxLines {
			text, rest = markdown, ""
		}
		markdown = rest
		l, ok := t.line(text)
		if !ok {
			gap = true
			continue
		}
		l.gap = gap && len(out) > 0
		out = append(out, l)
		gap = false
	}
	ownStamp(out, t)
	return out
}

// line reads one line, and says whether it holds something.
func (t table) line(text string) (line, bool) {
	said := plain(text)
	if said == "" {
		return line{}, false
	}
	said, moments := withoutClocks(said)
	return line{text: strings.TrimRightFunc(text, unicode.IsSpace), said: said, key: t.number(tight(said)), moments: moments}, true
}

// join is the Markdown of lines, which lines takes apart into the same ones.
func join(lines []line) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		if l.gap {
			b.WriteByte('\n')
		}
		b.WriteString(l.text)
	}
	return b.String()
}

func keys(lines []line) []int32 {
	out := make([]int32, len(lines))
	for i, l := range lines {
		out[i] = l.key
	}
	return out
}

var (
	numbered = regexp.MustCompile(`^\d{1,9}[.)] `)
	query    = regexp.MustCompile(`\?[^\s()<>"\]]+`)
	pictured = regexp.MustCompile(`(!\[(?:[^\[\]\\]|\\.)*\]\()(?:https?:)?//[^/?#\s()]+`)
)

// plain is what a line says without what does not count: white space, signs that show
// nothing, the number of a list's item, what tracks visitors in its links, and which of
// its hosts a site has a picture from.
func plain(text string) string {
	simple := true
	for i := 0; i < len(text); i++ {
		if c := text[i]; c >= utf8.RuneSelf || c < ' ' || c == ' ' && (i == 0 || i == len(text)-1 || text[i-1] == ' ') {
			simple = false
			break
		}
	}
	if !simple {
		text = strings.Join(strings.Fields(strings.Map(seen, text)), " ")
	}
	if text != "" && text[0] >= '0' && text[0] <= '9' {
		text = numbered.ReplaceAllString(text, "1. ")
	}
	if strings.Contains(text, "?") && strings.Contains(text, "=") {
		text = query.ReplaceAllStringFunc(text, untracked)
	}
	if strings.Contains(text, "![") {
		text = pictured.ReplaceAllString(text, "$1")
	}
	return text
}

// seen leaves out signs that show nothing.
func seen(r rune) rune {
	switch r {
	case '\u00ad', '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff': // soft hyphen, zero width
		return -1
	}
	return r
}

// tight is what a line is known by: what it says without its spaces, but for those
// between two figures, which part two numbers. Whether two texts have a space between them
// can be the style's doing (docs/design/reading.md, Texts that stand apart).
func tight(said string) string {
	if !strings.Contains(said, " ") {
		return said
	}
	digit := func(i int) bool { return said[i] >= '0' && said[i] <= '9' }
	out := make([]byte, 0, len(said))
	for i := range len(said) {
		if said[i] != ' ' || i > 0 && i < len(said)-1 && digit(i-1) && digit(i+1) {
			out = append(out, said[i])
		}
	}
	return string(out)
}

func untracked(query string) string {
	query, fragment, found := strings.Cut(query[1:], "#")
	if found {
		fragment = "#" + fragment
	}
	var kept []string
	for part := range strings.SplitSeq(query, "&") {
		if name, _, _ := strings.Cut(part, "="); !address.Tracks(name) {
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return fragment
	}
	return "?" + strings.Join(kept, "&") + fragment
}

// words takes a line apart into words, figures, white space and signs, which together
// are the line. A character of a script that sets no spaces between words is a word, and so
// is a value in the query of an address: what two of them have in common says nothing.
func words(text string) []string {
	var out []string
	name := false // in a query, before its value
	for text != "" && len(out) < maxWords {
		n := wordEnd(text)
		w := text[:n]
		out = append(out, w)
		text = text[n:]
		switch {
		case w == "?" || w == "&":
			name = true
		case name && w == "=":
			name = false
			if n := valueEnd(text); n > 0 && len(out) < maxWords {
				out = append(out, text[:n])
				text = text[n:]
			}
		case strings.TrimSpace(w) == "" || strings.ContainsAny(w, `"()<>#/`):
			name = false
		}
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}

// words numbers the words of a line. All white space is the same.
func (t table) words(said []string) []int32 {
	out := make([]int32, len(said))
	for i, w := range said {
		if strings.TrimSpace(w) == "" {
			w = " "
		}
		out[i] = t.number(w)
	}
	return out
}

func wordEnd(text string) int {
	first, size := utf8.DecodeRuneInString(text)
	kind := kindOf(first)
	if kind != 'w' && kind != ' ' {
		return size
	}
	last := first
	for i, r := range text[size:] {
		at := size + i
		if kindOf(r) != kind && !(unicode.IsDigit(last) && inFigure(text[at:])) {
			return at
		}
		last = r
	}
	return len(text)
}

// valueEnd is where a value ends that begins the text.
func valueEnd(text string) int {
	end := strings.IndexFunc(text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`&#"()<>]`, r) })
	if end < 0 {
		return len(text)
	}
	return end
}

// inFigure says whether text, which follows a digit, goes on with the same figure after a
// point, a comma or a colon, as in 1,299.50 and 16:42.
func inFigure(text string) bool {
	if text[0] != '.' && text[0] != ',' && text[0] != ':' {
		return false
	}
	next, _ := utf8.DecodeRuneInString(text[1:])
	return unicode.IsDigit(next)
}

func kindOf(r rune) byte {
	switch {
	case unicode.IsSpace(r):
		return ' '
	case unspaced(r):
		return 'c'
	case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		return 'w'
	}
	return '.'
}

// unspaced says whether a letter is of a script that sets no spaces between words.
func unspaced(r rune) bool {
	return r >= 0x0e00 && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// letters is how much a text says, in letters. A Chinese or Japanese character says about
// as much as three.
func letters(text string) (n int) {
	for _, r := range text {
		switch {
		case r >= 0x3040 && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana):
			n += 3
		case unicode.IsLetter(r):
			n++
		}
	}
	return n
}
