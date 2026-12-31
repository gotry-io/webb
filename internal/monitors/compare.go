package monitors

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

// said is what a page says, in the form it is compared in.
func said(page *scrape.Page) compare.Content {
	c := compare.Content{At: page.ReadAt, Markdown: page.Text(), Fields: valuesOf(page), Bare: page.Bare}
	if page.Entries != nil {
		c.Entries = make([]compare.Entry, len(page.Entries))
	}
	for i, fields := range page.Entries {
		c.Entries[i] = compare.Entry{Key: page.Keys[i], Fields: fields}
	}
	return c
}

// A doubt is what a page said that was found to differ, until it is read again.
type doubt struct {
	compare.Content
	Bare bool `json:"bare,omitzero"` // the content's, which no answer of the API has
}

// compared compares what a page says, and looks like, with what is held of it. before is
// what it said when it was read for the first time in this check, nil when it was not. What
// nothing is held of has changed. proxy is the one of several that the page was read through,
// empty for none. An error that is a failure is the page's.
func (c *check) compared(p *store.Watched, before jsontext.Value, page *scrape.Page, proxy string) (now compare.Content, r compare.Result, err error) {
	if page.Picture != nil || len(p.Held)+len(before)+len(page.Text()) > content.LargeBytes {
		done, err := c.turn(c.ctx)
		if err != nil {
			return now, r, err
		}
		defer done()
	}
	var held compare.Held
	now = said(page)
	defer func() {
		r.By(proxy, held.Proxy)
		if s := r.Held.Screenshot; s != nil {
			s.ConsentBanner = page.ConsentBanner // it is compared with one that lacks this
		}
	}()
	if now.Screenshot, err = c.def.looks(page, p.Picture); err != nil {
		return now, r, err
	}
	if p.Held == nil || p.Asked != c.asked {
		return now, compare.Result{Verdict: compare.Changed, Held: compare.Hold(now)}, nil
	}
	if err := json.Unmarshal(p.Held, &held); err != nil {
		return now, r, err
	}
	var known condition.Memory
	if p.Judged != nil {
		if err := json.Unmarshal(p.Judged, &known); err != nil {
			return now, r, err
		}
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.def.Page.Timeout)
	defer cancel()
	held.Awaited = c.def.when.Awaited(ctx, known)
	var first compare.Content
	if before != nil {
		var d doubt
		if err := json.Unmarshal(before, &d); err != nil {
			return now, r, err
		}
		first, first.Bare = d.Content, d.Bare
	}
	if now.Screenshot != nil {
		pictures := []*compare.Screenshot{held.Screenshot, now.Screenshot}
		if before != nil {
			pictures = append(pictures, first.Screenshot)
		}
		if err := c.open(c.ctx, pictures...); err != nil {
			return now, r, err
		}
	}
	if before == nil {
		return now, compare.Check(held, now), nil
	}
	return now, compare.Confirm(held, first, now), nil
}

// saidOf is what a page said, of what is held of it.
func saidOf(held []byte) (compare.Content, error) {
	var h compare.Held
	err := json.Unmarshal(held, &h)
	return h.Content, err
}

// written is JSON that is stored, and shown as it is: the same for the same value.
func written(v any) (jsontext.Value, error) { return json.Marshal(v, json.Deterministic(true)) }
