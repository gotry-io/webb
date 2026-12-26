package condition

import (
	"context"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/compare"
)

// A side is what a page said at one time.
type side struct {
	compare.Content
	read  bool
	lines []string
}

// text is that of the page, line by line, as a reader sees it, as far as there is time.
func (s *side) text(ctx context.Context) []string {
	if s.read {
		return s.lines
	}
	s.read = true
	fence := "" // that opened the block of code
	for line := range strings.SplitSeq(s.Markdown, "\n") {
		if ctx.Err() != nil {
			break
		}
		bare := strings.TrimSpace(begin.ReplaceAllString(line, ""))
		switch {
		case fence != "" && strings.HasPrefix(bare, fence) && strings.Trim(bare, fence[:1]) == "":
			fence = ""
			continue
		case fence != "":
			line = oneLine(line)
		case strings.HasPrefix(bare, "```"):
			fence = bare[:len(bare)-len(strings.TrimLeft(bare, "`"))]
			continue
		default:
			line = shown(line)
		}
		if line != "" {
			s.lines = append(s.lines, line)
		}
	}
	return s.lines
}

var (
	links = regexp.MustCompile(`(\\.)|!?\[((?:[^\[\]\\]|\\.)*)\]\((?:[^()\\]|\\.)*\)`)
	begin = regexp.MustCompile(`^\s*(?:(?:#{1,6}|[-+*>]) )+`)
)

// shown is a line of Markdown without its marks, as internal/content writes them: what
// looks like one and belongs to the text stands behind a backslash there, or opens
// nothing.
func shown(line string) string {
	if strings.Contains(line, "](") {
		line = links.ReplaceAllString(line, "$1$2")
		line = links.ReplaceAllString(line, "$1$2") // an image may stand in a link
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
