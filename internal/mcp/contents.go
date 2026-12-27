package mcp

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// maxContents is how much text says what is in the parts of a page, in bytes, and
	// minContents what of that is any one part's.
	maxContents = 3000
	minContents = 40
	maxHeading  = 80
)

// A heading is one of a page in Markdown, in its place among the others of its part.
type heading struct {
	level, at int
	text      string
}

// begins is what a PDF's Markdown has where a page begins.
var begins = regexp.MustCompile(`<!-- page (\d+) -->`)

var linked = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// contents says which headings are in each part of a page, and which pages of a PDF, for
// whoever looks for one of them. The highest headings come first where there is no room
// for all.
func contents(parts []string) string {
	each := max(maxContents/len(parts), minContents)
	var lines []string
	fence := ""
	for n, part := range parts {
		var all []heading
		for line := range strings.Lines(part) {
			line = strings.TrimRight(line, "\n")
			if ticks := line[:len(line)-len(strings.TrimLeft(line, "`"))]; len(ticks) >= 3 && (fence == "" || ticks == line && len(ticks) >= len(fence)) {
				if fence == "" {
					fence = ticks
				} else {
					fence = ""
				}
				continue
			}
			text := strings.TrimLeft(line, "#")
			if level := len(line) - len(text); fence == "" && level > 0 && strings.HasPrefix(text, " ") {
				text = strings.TrimSpace(linked.ReplaceAllString(text, "$1"))
				if len(text) > min(maxHeading, each) {
					text, _ = cut(text, min(maxHeading, each))
					text += "…"
				}
				all = append(all, heading{level, len(all), text})
			}
		}
		shown := slices.SortedStableFunc(slices.Values(all), func(a, b heading) int { return cmp.Compare(a.level, b.level) })
		room := each
		for i, h := range shown {
			if room -= len(h.text); i > 0 && room < 0 {
				shown = shown[:i]
				break
			}
		}
		where := fmt.Sprintf("Part %d", n+1)
		if pages := begins.FindAllStringSubmatch(part, -1); pages != nil {
			where += ", up to page " + pages[len(pages)-1][1]
		} else if len(shown) == 0 {
			continue
		}
		slices.SortFunc(shown, func(a, b heading) int { return cmp.Compare(a.at, b.at) })
		var texts []string
		for _, h := range shown {
			texts = append(texts, h.text)
		}
		if len(shown) < len(all) {
			texts = append(texts, "…")
		}
		lines = append(lines, strings.TrimSuffix(where+": "+strings.Join(texts, "; "), ": "))
	}
	return strings.Join(lines, "\n")
}
