package condition

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
)

// The lines are what internal/content writes of a page.
func TestALineAsAReaderSeesIt(t *testing.T) {
	for line, want := range map[string]string{
		"# Laptop & more, AT&T":                         "Laptop & more, AT&T",
		"a &lt; b, x&gt;y &copy;":                       "a < b, x>y ©",
		"5* and 5\\*7\\*3 and * alone, **5\\***":        "5* and 5*7*3 and * alone, 5*",
		"Not in **st**ock, *a **b** c* ***both***":      "Not in stock, a b c both",
		"**a*b*c** and ***d* e**":                       "abc and d e",
		"**2 * 3**":                                     "2 * 3",
		"`a*b*c <x> \\d &lt;` and \\`tick\\` and a ` b": "a*b*c <x> \\d &lt; and `tick` and a ` b",
		"\\~\\~x\\~~ ~~old~~ ~~9.99~~ ~5":               "~~x~~ old 9.99 ~5",
		"snake_case a\\_b \\_c_":                        "snake_case a_b _c_",
		"| Pro | $20 \\| month | 1  <br />2 | `a|b` |":  "Pro $20 | month 1 2 a|b",
		"Home | About":                                  "Home | About",
		"  - > a *b* `c` \\[d\\]":                       "a b c [d]",
		"1. First":                                      "1. First",
		"[![A lamp](a.png)](https://example.com/) now":  "A lamp now",
		"[model](https://example.com/a_\\(b\\)) 5":      "model 5",
		"[a](b)[c](d)[![e](f)](g)[![h](i)](j)":          "aceh",
		"\\[a](b)":                                      "[a](b)",
	} {
		if got := shown(line); got != want {
			t.Errorf("%q is shown as %q, want %q", line, got, want)
		}
	}
}

func TestCodeIsShownAsItIs(t *testing.T) {
	page := &side{Content: compare.Content{Markdown: "Run *this*\n\n````sh\n# comment *x*  <y>\n```\n| pipe\n````\n\n*done*"}}
	want := []string{"Run this", "# comment *x* <y>", "```", "| pipe", "done"}
	if got := page.text(); !slices.Equal(got, want) {
		t.Errorf("it is shown as %q, want %q", got, want)
	}
}

// A page may be one long line, of anything.
func TestALongLineTakesNoLongTime(t *testing.T) {
	for _, part := range []string{"a", "&", "*", "`a", "~~", "[", "![", "\\", "<", "*a `` "} {
		line := strings.Repeat(part, 500_000/len(part))
		start := time.Now()
		shown(line)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a line of %q takes %v", part, took)
		}
	}
}
