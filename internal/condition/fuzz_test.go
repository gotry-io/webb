package condition

import (
	"testing"

	"github.com/gotry-io/webb/internal/compare"
)

// What a page says is a stranger's, and what a condition says anyone's.
func FuzzJudge(f *testing.F) {
	f.Add("price falls by 5% and price below 1.5", "$1,299.00 (−5%)", "1.299,00 €")
	f.Add(`page has '/^a/' and page lacks "b"`, "| [a](b) | \\* |", "# a")
	f.Add("page adds and page removes 'a'", "a", "b")
	f.Fuzz(func(t *testing.T, text, before, now string) {
		c, err := Parse([]string{text}, Names{Page: true, Fields: map[string]bool{"price": false}})
		if err != nil {
			return
		}
		was, is := fields(before), fields(now)
		was.Markdown, is.Markdown = before, now
		c.Judge(t.Context(), Reading{Before: &was, Now: is, Edits: []compare.Edit{{Op: compare.Added, Text: now}, {Op: compare.Removed, Text: before}}, Named: true})
	})
}
