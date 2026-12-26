package condition

import (
	"context"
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
	if got := page.text(t.Context()); !slices.Equal(got, want) {
		t.Errorf("it is shown as %q, want %q", got, want)
	}
}

// A page may be one long line, of anything, and so may a value.
func TestALongLineTakesNoLongTime(t *testing.T) {
	var ticks strings.Builder
	for run := 1; ticks.Len() < 500_000; run++ {
		ticks.WriteString(strings.Repeat("`", run) + " ")
	}
	lines := []string{ticks.String()}
	for _, part := range []string{"a", "&", "*", "`a", "~~", "[", "![", "\\", "<", "*a `` ", "$", "1 000 ", "111 ", "1,111"} {
		lines = append(lines, strings.Repeat(part, 500_000/len(part))+"1")
	}
	for _, line := range lines {
		start := time.Now()
		shown(line)
		inText(line)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a line of %.10q takes %v", line, took)
		}
	}
}

// What there is no time to look through is unclear, and is never taken for what is not so.
func TestAConditionEndsWithItsTime(t *testing.T) {
	c := parse(t, shop, "page matches '(a?){1000}b'", "page lacks 'c'", "price below 5")
	now := fields("$4")
	for name, text := range map[string]string{"one line": strings.Repeat("a", 5<<20), "many lines": strings.Repeat(strings.Repeat("a", 1000)+"\n", 5<<10)} {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		now.Markdown = text
		start := time.Now()
		j := c.Judge(ctx, Reading{Now: now, Named: true})
		cancel()
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s: it took %v", name, took)
		}
		const late = "there is too much of it to look through in the time a page has"
		if f := j.Findings; len(f) != 3 || f[0].Met || f[0].Unclear != late || f[1].Met || f[1].Unclear != late || !f[2].Met {
			t.Errorf("%s: %+v", name, f)
		}
	}
}
