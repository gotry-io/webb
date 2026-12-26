package condition

import (
	"context"
	"strings"
	"testing"
	"time"
)

// What there is no time to look through is unclear, and is never taken for what is not so.
func TestAConditionEndsWithItsTime(t *testing.T) {
	c := parse(t, shop, "page has '/(a?){1000}b/'", "page lacks 'c'", "price below 5", "page adds 'c'")
	now := fields("$4")
	for name, text := range map[string]string{"one line": strings.Repeat("a", 5<<20), "many lines": strings.Repeat(strings.Repeat("a", 1000)+"\n", 5<<10)} {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		now.Markdown = text
		start := time.Now()
		j := c.Judge(ctx, Reading{Now: now, New: true, Named: true})
		cancel()
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s: it took %v", name, took)
		}
		const late = "there is too much of it to look through in the time a page has"
		if f := j.Findings; len(f) != 4 || f[0].Met || f[0].Unclear != late || f[1].Met || f[1].Unclear != late || !f[2].Met || f[3].Unclear != late {
			t.Errorf("%s: %+v", name, f)
		}
	}
}
