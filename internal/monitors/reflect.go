package monitors

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/store"
)

// maxThought is how long a language model may take for all changes of a check.
const maxThought = 10 * time.Minute

// reflect has the user's language model say whether a change matters and what it is about,
// as far as the monitor asks. It can hold a change back that meets no condition, and
// nothing else: whatever is in doubt is told (docs/design/language-models.md).
func (c *check) reflect(change *store.Change, r *compare.Result) (err error) {
	about, held := c.def.NotifyAbout, change.HeldBack
	if c.def.when != nil && !held {
		about = "" // it meets a condition
	}
	if about == "" && (held || !c.def.NotifySummary) {
		return nil
	}
	asked := model.Change{Title: change.Title, New: r.Difference == nil}
	if asked.New {
		asked.Text = wholly(&r.Held.Content)
	} else {
		texts := *r.Difference
		texts.Areas = nil
		asked.Text, asked.Cut = texts.Marked(), !r.Difference.Whole()
	}
	v, err := c.verdict(asked, about)
	if err != nil {
		return err
	}
	if about != "" {
		change.HeldBack = v.Unimportant()
	}
	change.Model, err = written(v)
	return err
}

// verdict asks the model, or says why it was not asked. It fails when the check is
// interrupted.
func (c *check) verdict(change model.Change, about string) (*model.Verdict, error) {
	left := maxThought - c.thought
	switch {
	case change.Text == "":
		return model.Unread("it is not shown what a page looks like, and nothing else has changed"), nil
	case c.crawler.Model == nil:
		return model.Unread("this server has no language model any more"), nil
	case left <= 0:
		return model.Unread(fmt.Sprintf("the language model has taken the %d minutes it has for a check", int(maxThought.Minutes()))), nil
	}
	ctx, cancel := context.WithTimeout(c.ctx, left)
	defer cancel()
	began := c.clock.Now()
	v, err := c.crawler.Model.Change(ctx, change, about, c.def.NotifySummary, min(model.AnswerTime, left))
	if err != nil {
		return nil, err
	}
	c.thought += c.clock.Now().Sub(began)
	c.used.Add(v.Use)
	return v, nil
}

// wholly is all that a new page says.
func wholly(c *compare.Content) string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(c.Fields)) {
		parts = append(parts, name+": "+compare.ValueText(c.Fields[name]))
	}
	if len(c.Entries) > 0 {
		parts = append(parts, (&compare.Difference{Entries: c.Entries}).Marked())
	}
	return strings.TrimSpace(strings.Join(parts, "\n") + "\n\n" + c.Markdown)
}
