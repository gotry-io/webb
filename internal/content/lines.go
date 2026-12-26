package content

import (
	"html"
	"iter"
	"regexp"
	"strings"
	"unicode"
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
			bare := strings.TrimSpace(begin.ReplaceAllString(text, ""))
			switch {
			case fence != "" && strings.HasPrefix(bare, fence) && strings.Trim(bare, fence[:1]) == "":
				l.Part, fence = Closes, ""
			case fence != "":
				l.Part, l.Seen = Code, oneLine(text)
			case strings.HasPrefix(bare, "```"):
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
	begin   = regexp.MustCompile(`^\s*(?:(?:#{1,6}|[-+*>]) )+`)
	rule    = regexp.MustCompile(`^\|(?:\s*:?-+:?\s*\|)+$`)
)

// seen is a line of Markdown without its marks, as this package writes them: what looks like
// one and belongs to the text stands behind a backslash, or opens nothing.
func seen(line string) string {
	if strings.Contains(line, "](") {
		line = linksIn.ReplaceAllString(line, "$1$2")
		line = linksIn.ReplaceAllString(line, "$1$2") // an image may stand in a link
	}
	row := strings.HasPrefix(line, "|")
	line = begin.ReplaceAllString(line, "")

	var out strings.Builder
	var open []int // the stars that opened what is emphasized
	var struck bool
	alone := len(line) + 1 // ticks that no others close, nor would more of them
	last := ' '
	for line != "" {
		mark, run := line[0], 1
		if mark == '`' || mark == '*' || mark == '~' {
			run = len(line) - len(strings.TrimLeft(line, line[:1]))
		}
		next, _ := utf8.DecodeRuneInString(line[run:])
		word := run < len(line) && !unicode.IsSpace(next) // it goes on without a space
		text, size := line[:1], 1
		switch {
		case mark == '\\' && len(line) > 1 && strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", line[1]) >= 0:
			text, size = line[1:2], 2
		case mark == '`':
			text, size = line[:run], run
			if run >= alone {
				break
			}
			if code, _, closed := strings.Cut(line[run:], line[:run]); closed {
				text, size = code, run+len(code)+run
			} else {
				alone = run
			}
		case mark == '*':
			text, size = "", run
			if !unicode.IsSpace(last) {
				for len(open) > 0 && run >= open[len(open)-1] {
					run -= open[len(open)-1]
					open = open[:len(open)-1]
				}
			}
			switch {
			case run == 0:
			case word:
				open = append(open, run)
			case len(open) > 0 && !unicode.IsSpace(last):
				open[len(open)-1] -= run
			default:
				text = line[:run]
			}
		case mark == '~':
			text, size = line[:run], run
			if run == 2 && (struck || word) {
				text, struck = "", !struck
			}
		case mark == '|' && row:
			text = " "
		case strings.HasPrefix(line, "<br />"):
			text, size = " ", len("<br />")
		case mark == '&':
			if end := strings.IndexByte(line[:min(len(line), 40)], ';'); end > 0 {
				if sign := html.UnescapeString(line[:end+1]); !strings.HasSuffix(sign, ";") {
					text, size = sign, end+1
				}
			}
		default:
			_, size = utf8.DecodeRuneInString(line)
			text = line[:size]
		}
		out.WriteString(text)
		last, _ = utf8.DecodeLastRuneInString(line[:size])
		line = line[size:]
	}
	return oneLine(out.String())
}
