package monitors

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

// said is what a page says, in the form it is compared in.
func said(page *scrape.Page) compare.Content {
	c := compare.Content{At: page.ReadAt, Markdown: page.Markdown, Fields: page.Fields}
	if page.Entries != nil {
		c.Entries = make([]compare.Entry, len(page.Entries))
	}
	for i, fields := range page.Entries {
		c.Entries[i] = compare.Entry{Key: page.Keys[i], Fields: fields}
	}
	return c
}

// compared compares what a page says with what is held of it. before is what it said when
// it was read for the first time in this check, nil when it was not.
func (c *check) compared(p *store.Watched, before jsontext.Value, now compare.Content) (compare.Result, error) {
	if len(p.Held)+len(before)+len(now.Markdown) > content.LargeBytes {
		select {
		case c.large <- struct{}{}:
			defer func() { <-c.large }()
		case <-c.ctx.Done():
			return compare.Result{}, c.ctx.Err()
		}
	}
	var held compare.Held
	if err := json.Unmarshal(p.Held, &held); err != nil {
		return compare.Result{}, err
	}
	held.Awaited = c.def.when.Awaited()
	var first compare.Content
	if before != nil {
		if err := json.Unmarshal(before, &first); err != nil {
			return compare.Result{}, err
		}
	}
	if now.Screenshot != nil {
		pictures := []*compare.Screenshot{held.Screenshot, now.Screenshot}
		if before != nil {
			pictures = append(pictures, first.Screenshot)
		}
		c.looking.Lock()
		defer c.looking.Unlock()
		if err := c.open(c.ctx, pictures...); err != nil {
			return compare.Result{}, err
		}
	}
	if before == nil {
		return compare.Check(held, now), nil
	}
	return compare.Confirm(held, first, now), nil
}

// saidOf is what a page said, of what is held of it.
func saidOf(held []byte) (compare.Content, error) {
	var h compare.Held
	err := json.Unmarshal(held, &h)
	return h.Content, err
}

// written is JSON that is stored, and shown as it is: the same for the same value.
func written(v any) (jsontext.Value, error) { return json.Marshal(v, json.Deterministic(true)) }
