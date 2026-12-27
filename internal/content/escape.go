package content

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
)

// A character of a text that Markdown could take for a sign is escaped where it would be one
// (docs/design/reading.md, Signs in a text). What stands beside it decides, in the text and in
// what is written around it. So it has a mark while the page is written, and is looked at when
// all of it stands there: what has no mark then is a sign.

// No text holds these characters (chars.Clean).
const (
	mark = '\b' // stands before a character of a text
	// The library writes < and > as entities, but not what stands for them until the end.
	less, more = '\x01', '\x02'
)

// markText marks what may have to be escaped in a text.
func markText(text string) string {
	if !strings.ContainsAny(text, "\\`*_[]|~<>&!.)#+-=") {
		return text
	}
	var out strings.Builder
	begin := len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	end := len(strings.TrimRightFunc(text, unicode.IsSpace))
	number := len(text) - len(strings.TrimLeft(text[begin:], "0123456789"))
	for i := range len(text) {
		c, is := text[i], false
		switch c {
		case '\\', '`', '*', '_', '[', ']', '|', '~':
			is = true
		case '<':
			c, is = less, true
		case '>':
			c, is = more, true
		case '#', '+', '-', '=': // at the beginning of a line, and # at its end
			is = i == begin || c == '#' && i == end-1
		case '.', ')': // after the number of an item
			is = i == number
		case '!': // before a link
			is = i == len(text)-1
		case '&':
			is = character.MatchString(text[i:min(len(text), i+40)])
		}
		if is {
			out.WriteByte(mark)
		}
		out.WriteByte(c)
	}
	return out.String()
}

// character is one that is written by its name or number.
var character = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)

// noBrackets escapes the brackets in what stands between two of them.
func noBrackets(text []byte) []byte {
	text = bytes.ReplaceAll(text, []byte{mark, '['}, []byte(`\[`))
	return bytes.ReplaceAll(text, []byte{mark, ']'}, []byte(`\]`))
}

// escape puts a backslash in the place of each mark whose character would be a sign. It goes
// through the text twice, once by its lines and once by its paragraphs.
func escape(_ converter.Context, out []byte) []byte {
	from, row := 0, false // where the paragraph begins, and whether that is a row of a table
	for at := 0; at < len(out); {
		end := at + 1 + bytes.IndexByte(out[at:], '\n')
		if end == at {
			end = len(out)
		}
		p := prefixOf(out[at:end])
		line := bytes.TrimRight(out[at+p.length:end], " \t\n")
		if len(line) == 0 || p.item || p.heading || p.row || row {
			escapeIn(out[from:at], row)
			from = at
		}
		if escapeLine(line, p); p.heading {
			escapeIn(out[from:end], false)
			from = end
		}
		row, at = p.row, end
	}
	escapeIn(out[from:], row)
	return []byte(asSigns.Replace(string(out)))
}

// A prefix is the signs with which a line begins.
type prefix struct {
	length             int
	item, heading, row bool
}

func prefixOf(line []byte) (p prefix) {
	for i := 0; ; {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		p.length = i
		rest := line[i:]
		digits := len(rest) - len(bytes.TrimLeft(rest, "0123456789"))
		switch hashes := len(rest) - len(bytes.TrimLeft(rest, "#")); {
		case len(rest) == 0:
			return p
		case rest[0] == '>':
			i++
		case bytes.IndexByte([]byte("-+*"), rest[0]) >= 0 && endsWord(rest[1:]):
			p.item, i = true, i+1
		case digits > 0 && digits < len(rest) && (rest[digits] == '.' || rest[digits] == ')') && endsWord(rest[digits+1:]):
			p.item, i = true, i+digits+1
		case hashes > 0 && endsWord(rest[hashes:]):
			p.heading, p.length = true, i+hashes+1
			return p
		default:
			p.row = rest[0] == '|'
			return p
		}
	}
}

func endsWord(rest []byte) bool {
	return len(rest) == 0 || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n'
}

// escapeLine escapes what would be the sign of a block at the beginning of a line, and the end
// of a heading.
func escapeLine(line []byte, p prefix) {
	n := len(line)
	switch {
	case p.row || n < 2:
		return
	case p.heading:
		if hashes := bytes.TrimRight(line, "#\b"); line[n-2] == mark && line[n-1] == '#' && (len(hashes) == 0 || hashes[len(hashes)-1] == ' ') {
			line[n-2] = '\\'
		}
		return
	case line[0] != mark:
		digits := n - len(bytes.TrimLeft(line, "0123456789"))
		if digits > 0 && digits < 10 && digits+1 < n && line[digits] == mark && endsWord(line[digits+2:]) {
			line[digits] = '\\'
		}
	default:
		is := false
		switch c := line[1]; c {
		case more, '|': // a quotation, and a row of a table
			is = true
		case '#': // a heading
			rest := bytes.TrimLeft(line, "#\b")
			is = bytes.Count(line[:n-len(rest)], []byte("#")) <= 6 && endsWord(rest)
		case '+', '-', '*': // an item
			is = endsWord(line[2:])
		case '[': // what a name in brackets leads to, and a box to tick
			is = bytes.Contains(line, []byte("]:")) || p.item && n >= 5 && bytes.IndexByte([]byte(" xX"), line[2]) >= 0 && line[3] == mark && line[4] == ']' && endsWord(line[5:])
		case '`', '~': // a block of code
			is = bytes.HasPrefix(line, bytes.Repeat([]byte{mark, c}, 3))
		}
		// A line under a heading or between two blocks.
		c, least := line[1], 0
		switch c {
		case '-', '=':
			least = 1
		case '*', '_':
			least = 3
		}
		if is || least > 0 && bytes.Count(line, []byte{c}) >= least && len(bytes.Trim(line, string([]byte{mark, ' ', c}))) == 0 {
			line[0] = '\\'
		}
	}
	// The line below the head of a table.
	if at := bytes.Index(line, []byte{mark, '|'}); at >= 0 && bytes.IndexByte(line, '-') >= 0 && len(bytes.Trim(line, "\b|:- ")) == 0 {
		line[at] = '\\'
	}
}

// A run is some of the same character in a text, which can begin or end something: what is
// strong, emphasized, struck or code.
type run struct {
	at, length  int
	kind        byte
	opens, ends bool
	inside      bool // of what signs of its kind stand around, or beside one
}

// escapeIn escapes what would be a sign within a paragraph, a heading or a row of a table.
func escapeIn(text []byte, row bool) {
	if bytes.IndexByte(text, mark) < 0 {
		return
	}
	var runs []run
	open := map[byte]bool{} // the signs that are to be ended
	ended := map[byte]int{} // the last run of a kind that can end something
	var brackets []int
	link := 0              // the end of what a link in brackets would say, the last one
	ticks := map[int]int{} // how many runs of so many there are
	last := ' '            // the character before
	for i := 0; i < len(text); {
		c, is := text[i], text[i] == mark && i+1 < len(text)
		if is {
			c = text[i+1]
		}
		switch {
		case is && (c == '*' || c == '_' || c == '~' || c == '`'):
			r := run{at: i, kind: c}
			for i+1 < len(text) && text[i] == mark && text[i+1] == c {
				i, r.length = i+2, r.length+1
			}
			next := characterAt(text[i:])
			r.inside = c == '*' && (open[strongSign] || open[emphasizedSign]) || c == '~' && open[struckSign] || signAt(text, r.at-1) == c || signAt(text, i) == c
			opens, ends := flanks(last, next)
			switch r.opens, r.ends = opens, ends; c {
			case '_':
				r.opens, r.ends = opens && (!ends || isMark(last)), ends && (!opens || isMark(next))
			case '`':
				r.opens, r.ends = false, false
				ticks[r.length]++
			}
			runs, last = append(runs, r), rune(c)
			continue
		case is:
			next := characterAt(text[i+2:])
			switch c {
			case '\\':
				is = next == '\n' || signOrMark(text[i+2:])
			case less:
				is = tagBegins.Match(text[i+2:])
			case '!':
				is = i+2 < len(text) && text[i+2] == '['
			case '|':
				is = row
			case '&':
			case '[':
				is, brackets = false, append(brackets, i)
			case ']':
				if is = false; next == '(' {
					link = i
				}
			default:
				is = false
			}
			if is {
				text[i] = '\\'
			}
			last = characterAt(text[i+1:])
			i += 2
			continue
		case c == strongSign || c == emphasizedSign || c == struckSign:
			if _, ends := flanks(last, characterAt(text[i+1:])); ends && !open[c] {
				ended[signAt(text, i)] = i // it begins something, and could end what a text begins
			}
			open[c], last = !open[c], '*'
			i++
		case c == '`':
			i, last = codeEnd(text, i, ticks), '`'
		case c == '\\' && signOrMark(text[i+1:]): // escaped already
			i, last = i+2, characterAt(text[i+1:])
		default:
			r, size := utf8.DecodeRune(text[i:])
			last, i = r, i+size
		}
	}

	// What opens something is a sign when another one behind it can end it.
	code := false
	for _, r := range runs {
		if r.ends && !r.inside {
			ended[r.kind] = max(ended[r.kind], r.at)
		}
		code = code || r.kind == '`' && (r.inside || ticks[r.length] > 1)
	}
	for _, r := range runs {
		if r.inside && (r.opens || r.ends) || r.opens && ended[r.kind] > r.at || r.kind == '`' && code {
			for i := range r.length {
				text[r.at+2*i] = '\\'
			}
		}
	}
	for _, i := range brackets {
		if i < link {
			text[i] = '\\'
		}
	}
}

// flanks reports whether signs between two characters can begin something, and whether they can
// end it.
func flanks(last, next rune) (opens, ends bool) {
	opens = !unicode.IsSpace(next) && (!isMark(next) || unicode.IsSpace(last) || isMark(last))
	ends = !unicode.IsSpace(last) && (!isMark(last) || unicode.IsSpace(next) || isMark(next))
	return opens, ends
}

// codeEnd is where the code ends that begins at a place, with as many ticks as it began with.
// ticks counts the runs of so many.
func codeEnd(text []byte, at int, ticks map[int]int) int {
	first, end := 0, len(text)
	for i := at; i < len(text); {
		length := len(text[i:]) - len(bytes.TrimLeft(text[i:], "`"))
		ticks[length]++
		if i += length; length == first {
			return i
		}
		if first == 0 {
			first, end = length, i
		}
		next := bytes.IndexByte(text[i:], '`')
		if next < 0 {
			break
		}
		i += next
	}
	return end
}

// signAt is the sign that stands at a place, if any does.
func signAt(text []byte, i int) byte {
	if i < 0 || i >= len(text) {
		return 0
	}
	switch text[i] {
	case strongSign, emphasizedSign:
		return '*'
	case struckSign:
		return '~'
	case '`':
		return '`'
	}
	return 0
}

// signOrMark reports whether a text goes on with a character that a backslash can stand before.
func signOrMark(text []byte) bool {
	next := characterAt(text)
	return next < utf8.RuneSelf && isMark(next)
}

// characterAt is the one with which a text goes on, a space at its end.
func characterAt(text []byte) rune {
	if len(text) > 1 && text[0] == mark {
		text = text[1:]
	}
	if len(text) == 0 {
		return ' '
	}
	switch text[0] {
	case less, more:
		return '<'
	case strongSign, emphasizedSign, struckSign:
		return '*'
	}
	r, _ := utf8.DecodeRune(text)
	return r
}

var tagBegins = regexp.MustCompile(`^[A-Za-z/!?]`)

// asSigns writes what stood for something else until the end.
var asSigns = strings.NewReplacer(string(mark), "", string(less), "<", string(more), ">", string(strongSign), "**", string(emphasizedSign), "*", string(struckSign), "~~", string(codeEnds), "\n")
