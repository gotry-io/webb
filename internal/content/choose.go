package content

import (
	"context"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/pattern"
)

// The limits of a choice of lines, and of what is shown of it.
const (
	maxLineRules = 100
	firstLines   = 3
	firstLength  = 200 // characters
)

// A Choice says which lines of a page's Markdown count (docs/design/reading.md, Lines).
type Choice struct {
	rules   []lineRule
	include bool // only those lines that one of the rules names
}

type lineRule struct {
	option string
	text   string
	what   *pattern.Pattern
}

// The options that choose lines.
const (
	IncludeLines = "include_lines"
	ExcludeLines = "exclude_lines"
)

// A Found is what one text or pattern of a choice finds on a page. Its JSON is the API's.
type Found struct {
	Option string   `json:"option"`
	Text   string   `json:"text"`
	Found  int      `json:"found"`          // how many lines have it
	First  []string `json:"first,omitzero"` // some of them, shortened
}

// ChooseLines compiles a choice, nil for none. It fails on a pattern that is none.
func ChooseLines(include, exclude []string) (*Choice, error) {
	if len(include)+len(exclude) == 0 {
		return nil, nil
	}
	if len(include)+len(exclude) > maxLineRules {
		return nil, failure.New(failure.InvalidRequest, "include_lines and exclude_lines: at most %d texts and patterns", maxLineRules)
	}
	c := &Choice{include: len(include) > 0}
	add := func(option string, texts []string) error {
		for _, text := range texts {
			what, err := pattern.Parse(text)
			if err != nil {
				return failure.New(failure.InvalidRequest, "%s: %q: %s", option, text, err.Error())
			}
			c.rules = append(c.rules, lineRule{option, text, what})
		}
		return nil
	}
	if err := add(IncludeLines, include); err != nil {
		return nil, err
	}
	return c, add(ExcludeLines, exclude)
}

// Includes reports whether only lines that are named count.
func (c *Choice) Includes() bool { return c != nil && c.include }

// Of is a Markdown text without the lines that do not count, and what each of the rules
// found. What stands around lines goes with them: the fence of a block of code, and the
// rule below the head of a table. The text is empty when no word of the page is left, though
// there be pictures.
func (c *Choice) Of(ctx context.Context, markdown string) (string, []Found, error) {
	found := make([]Found, len(c.rules))
	for i, r := range c.rules {
		found[i] = Found{Option: r.option, Text: r.text}
	}
	var out chosen
	stays, goes := false, false // a line with words does
	for l := range Lines(markdown) {
		switch l.Part {
		case Opens:
			out.opens(l.Text)
			continue
		case Closes:
			out.closes(l.Text)
			continue
		case Rule:
			if out.last {
				out.keep(l.Text)
			}
			continue
		}
		switch {
		case strings.TrimSpace(l.Text) == "":
			out.blank()
		case c.counts(ctx, l.Seen, found):
			out.keep(l.Text)
			stays = stays || l.Seen != ""
		default:
			out.leave()
			goes = true
		}
		if ctx.Err() != nil {
			return "", nil, failure.New(failure.Timeout, "looking through the page's lines took longer than allowed")
		}
	}
	if goes && !stays {
		return "", found, nil
	}
	out.closes("")
	return strings.Join(out.lines, "\n"), found, nil
}

// counts reports whether a line does, and takes note of what is found in it. One on which
// nothing is to be seen, such as a picture without a word, has no text to be named by.
func (c *Choice) counts(ctx context.Context, seen string, found []Found) bool {
	if seen == "" {
		return !c.include
	}
	named, left := false, false
	for i, r := range c.rules {
		if !r.what.In(ctx, seen) {
			continue
		}
		f := &found[i]
		if f.Found++; len(f.First) < firstLines {
			f.First = append(f.First, begins(seen))
		}
		if r.option == IncludeLines {
			named = true
		} else {
			left = true
		}
	}
	return (named || !c.include) && !left
}

// begins is a line as far as it is shown.
func begins(line string) string {
	if text := []rune(line); len(text) > firstLength {
		return string(text[:firstLength-1]) + "…"
	}
	return line
}

// chosen are the lines that count, with the blank ones between them.
type chosen struct {
	lines []string
	gap   int    // blank lines before the next one
	cut   bool   // one was left out since the last that stayed, or since the block began
	last  bool   // the line before stayed
	fence string // of the block of code that no line stayed of yet
	above int    // the gap before it
}

func (c *chosen) blank() {
	if !c.cut || c.gap == 0 {
		c.gap++
	}
	c.last = false
}

func (c *chosen) leave() {
	c.gap = min(c.gap, 1)
	c.cut, c.last = true, false
}

func (c *chosen) keep(line string) {
	if c.fence != "" {
		fence, gap := c.fence, c.gap
		if c.cut {
			gap = 0
		}
		c.fence, c.gap = "", c.above
		c.keep(fence)
		c.gap = gap
	}
	if len(c.lines) > 0 {
		c.lines = slices.Grow(c.lines, c.gap+1)
		for range c.gap {
			c.lines = append(c.lines, "")
		}
	}
	c.lines = append(c.lines, line)
	c.gap, c.cut, c.last = 0, false, true
}

func (c *chosen) opens(fence string) {
	c.fence, c.above, c.gap, c.cut = fence, c.gap, 0, false
}

func (c *chosen) closes(fence string) {
	switch {
	case c.fence != "":
		c.fence, c.gap = "", c.above
		c.leave()
	case fence != "":
		if c.cut {
			c.gap = 0
		}
		c.keep(fence)
	}
}
