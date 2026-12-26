package condition

import (
	"context"
	"iter"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
)

// A side is what a page said at one time, and which lines came and went then.
type side struct {
	compare.Content
	text, came, went *text
}

// sides are what a page says now and what it said before. With that nothing came or went.
func sides(r Reading) (now, before *side) {
	none := &text{}
	now = &side{r.Now, &text{of: markdown(r.Now.Markdown)}, &text{of: edits(r.Edits, compare.Added)}, &text{of: edits(r.Edits, compare.Removed)}}
	if r.New {
		now.came = now.text
	}
	before = &side{text: none, came: none, went: none}
	if r.Before != nil {
		before.Content, before.text = *r.Before, &text{of: markdown(r.Before.Markdown)}
	}
	return now, before
}

// A text is lines as a reader sees them, made when one of them is asked for.
type text struct {
	of   iter.Seq[string] // nil once they are made
	made []string
}

// lines are those of the text, as far as there is time.
func (t *text) lines(ctx context.Context) []string {
	if t.of != nil {
		for line := range t.of {
			if ctx.Err() != nil {
				break
			}
			t.made = append(t.made, line)
		}
		t.of = nil
	}
	return t.made
}

// markdown are the lines of a page of which there is something to be seen.
func markdown(of string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for line := range content.Lines(of) {
			if line.Seen != "" && !yield(line.Seen) {
				return
			}
		}
	}
}

// edits are the lines that came, or went. One without a word, such as a picture's, is there
// too, for it is told as well.
func edits(all []compare.Edit, op compare.Op) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, e := range all {
			if e.Op != op {
				continue
			}
			seen := oneLine(e.Text)
			if !e.Code {
				for line := range content.Lines(e.Text) {
					seen = line.Seen
				}
			}
			if !yield(seen) {
				return
			}
		}
	}
}
