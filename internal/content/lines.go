package content

import (
	"html"
	"iter"
	"regexp"
	"strings"
	"unicode/utf8"
)

// A Line is one of a Markdown text.
type Line struct {
	Text string // as it is written
	Seen string // as a reader sees it, without its marks; empty where nothing is to be seen
	Part Part   // what it is of a block, where that has a form of its own
}

// A Part is what a line is of a block that needs others beside it.
type Part byte

// The parts.
const (
	Alone  Part = iota
	Opens       // a block of code, which no reader sees
	Code        // within one
	Closes      // the one that was opened
	Rule        // below the head of a table
)

// Lines are those of a Markdown text as this package writes it.
func Lines(markdown string) iter.Seq[Line] {
	return func(yield func(Line) bool) {
		fence := "" // that opened the block of code
		for text := range strings.SplitSeq(markdown, "\n") {
			l := Line{Text: text}
			bare := strings.TrimSpace(around.ReplaceAllString(text, ""))
			switch {
			case fence != "" && strings.HasPrefix(bare, fence) && strings.Trim(bare, fence[:1]) == "":
				l.Part, fence = Closes, ""
			case fence != "":
				l.Part, l.Seen = Code, oneLine(text)
			case strings.HasPrefix(bare, "```") && !strings.Contains(strings.TrimLeft(bare, "`"), "`"):
				l.Part, fence = Opens, bare[:len(bare)-len(strings.TrimLeft(bare, "`"))]
			case rule.MatchString(bare):
				l.Part = Rule
			default:
				l.Seen = seen(text)
			}
			if !yield(l) {
				return
			}
		}
	}
}

// oneLine is a text with its white space collapsed.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

var (
	linksIn = regexp.MustCompile(`(\\.)|!?\[((?:[^\[\]\\]|\\.)*)\]\((?:[^()\\]|\\.)*\)`)
	begin   = regexp.MustCompile(`^\s*(?:[-+*>] )*(?:#{1,6} )?`)
	around  = regexp.MustCompile(`^\s*(?:(?:[-+*>]|[0-9]{1,9}[.)]) )*`) // what a block stands in
	rule    = regexp.MustCompile(`^\|(?:\s*:?-+:?\s*\|)+$`)
)

// special are the characters that may mean something else in a line than themselves.
const special = "\\`*~|<&"

// inRow stands for a | that does not end a cell.
const inRow = "\x01"

// seen is a line of Markdown without its marks, as this package writes them: what looks like
// one and belongs to the text stands behind a backslash, or neither begins nor ends anything.
func seen(line string) string {
	if strings.Contains(line, "](") {
		line = linksIn.ReplaceAllString(line, "$1$2")
		line = linksIn.ReplaceAllString(line, "$1$2") // an image may stand in a link
	}
	row := strings.HasPrefix(line, "|")
	if row { // of which the cells are told apart before anything else, code too
		line = strings.ReplaceAll(line, `\|`, inRow)
	}
	line = begin.ReplaceAllString(line, "")

	// A sign that opened something, and may be ended still.
	type opened struct {
		sign    byte
		run, at int  // how many are left, and in which part
		all     int  // how many there were
		ends    bool // whether it could end something as well
	}
	var (
		parts []string
		open  []opened
		of    = map[byte]int{} // how many of them there are of a sign
		ticks = ticksIn(line)
		last  = ' '
	)
	for at := 0; at < len(line); {
		rest := line[at:]
		sign, size, said, run := rest[0], 1, rest[:1], 0
		if sign == '`' || sign == '*' || sign == '~' {
			run = len(rest) - len(strings.TrimLeft(rest, said))
		}
		switch {
		case sign == '\\' && len(rest) > 1 && rest[1] < utf8.RuneSelf && isMark(rune(rest[1])):
			size, said = 2, rest[1:2]
		case sign == '`':
			for size, said = run, rest[:run]; len(ticks[run]) > 0; ticks[run] = ticks[run][1:] {
				if end := ticks[run][0]; end >= at+run {
					size, said = end+run-at, line[at+run:end]
					break
				}
			}
		case sign == '~' && run != 2:
			size, said = run, rest[:run]
		case sign == '*' || sign == '~':
			next := ' '
			if size = run; run < len(rest) {
				next, _ = utf8.DecodeRuneInString(rest[run:])
			}
			opens, ends := flanks(last, next)
			for ends && run > 0 && of[sign] > 0 {
				o := &open[len(open)-1]
				if o.sign == sign && (opens || o.ends) && (o.all+size)%3 == 0 && size%3 != 0 {
					break // as the one star in **a*b
				}
				if o.sign == sign {
					both := min(o.run, run)
					o.run, run, parts[o.at] = o.run-both, run-both, parts[o.at][both:]
				}
				if o.sign != sign || o.run == 0 {
					of[o.sign]--
					open = open[:len(open)-1]
				}
			}
			if said = rest[:run]; opens && run > 0 {
				of[sign]++
				open = append(open, opened{sign, run, len(parts), size, ends})
			}
		case sign == '|' && row:
			said = " "
		case strings.HasPrefix(rest, "<br />"):
			size, said = len("<br />"), " "
		case sign == '&' && character.MatchString(rest[:min(len(rest), 40)]):
			size = strings.IndexByte(rest, ';') + 1
			said = html.UnescapeString(rest[:size])
		default:
			if size = 1 + strings.IndexAny(rest[1:], special); size == 0 {
				size = len(rest)
			}
			said = rest[:size]
		}
		parts = append(parts, said)
		last, _ = utf8.DecodeLastRuneInString(rest[:size])
		at += size
	}
	return oneLine(strings.ReplaceAll(strings.Join(parts, ""), inRow, "|"))
}

// ticksIn are the places in a line where so many backticks stand beside each other.
func ticksIn(line string) map[int][]int {
	places := map[int][]int{}
	for at := strings.IndexByte(line, '`'); at >= 0 && at < len(line); {
		run := len(line[at:]) - len(strings.TrimLeft(line[at:], "`"))
		places[run] = append(places[run], at)
		next := strings.IndexByte(line[at+run:], '`')
		if next < 0 {
			break
		}
		at += run + next
	}
	return places
}
