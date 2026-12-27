package content

import (
	"slices"
	"strings"
	"testing"
	"time"
)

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
		"| Pro | $20 \\| month | 1<br />2 | `a\\|b` |":  "Pro $20 | month 1 2 a|b",
		"| \\\\\\| | `a\\\\|b` |":                       "\\| a\\|b",
		"Home | About":                                  "Home | About",
		"  - > a *b* `c` \\[d\\]":                       "a b c [d]",
		"1. First":                                      "1. First",
		"[![A lamp](a.png)](https://example.com/) now":  "A lamp now",
		"[model](https://example.com/a_\\(b\\)) 5":      "model 5",
		"[a](b)[c](d)[![e](f)](g)[![h](i)](j)":          "aceh",
		"*Data is delayed, 2 * 3":                       "*Data is delayed, 2 * 3",
		"**a *b*** and *a **b***, [*a*](b) _c":          "a b and a b, a _c",
		"`` a`b `` [a \\[b\\]](c) \\*d*":                "a`b a [b] *d*",
		"\\[a](b)":                                      "[a](b)",
	} {
		if got := seen(line); got != want {
			t.Errorf("%q is shown as %q, want %q", line, got, want)
		}
	}
}

func TestWhatALineIsOf(t *testing.T) {
	const page = "1. ```\n   a\n   ```\n\n``` `a` ```\n\nRun *this*\n\n````sh\n# comment *x*  <y>\n```\n| pipe\n````\n\n| Plan | |\n| :-- | --- |\n| Pro | $5 |\n\n![](a.png)"
	want := []Line{{Part: Opens}, {Seen: "a", Part: Code}, {Part: Closes}, {}, {Seen: "`a`"}, {}, {Seen: "Run this"}, {}, {Part: Opens}, {Seen: "# comment *x* <y>", Part: Code}, {Seen: "```", Part: Code}, {Seen: "| pipe", Part: Code}, {Part: Closes}, {},
		{Seen: "Plan"}, {Part: Rule}, {Seen: "Pro $5"}, {}, {}}
	for i, text := range strings.Split(page, "\n") {
		want[i].Text = text
	}
	if got := slices.Collect(Lines(page)); !slices.Equal(got, want) {
		t.Errorf("they are %+v, want %+v", got, want)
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
		seen(line)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a line of %.10q takes %v", line, took)
		}
	}
}
