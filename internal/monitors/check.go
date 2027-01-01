package monitors

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

// patience is how many failures in a row are told.
const patience = 3

// pauses are before what could not be read for a reason that may pass is read again, where
// the schedule takes longer.
var pauses = []time.Duration{5 * time.Minute, time.Hour}

// spot and daily are when a page that needs no Chromium is shown in it all the same: at every
// tenth reading, and at each of a page that is read once a day, whose checks may begin some
// minutes apart from their time.
const (
	spot  = 10
	daily = 23 * time.Hour
)

// untold is how long a change is kept that a destination is still to be told of, when the
// monitor keeps its history for less.
const untold = 7 * 24 * time.Hour

// history is how much the changes of a monitor may hold, in bytes as they are stored.
const history = 500 << 20

// A check is one reading of a monitor's pages. It is the log of the crawl that reads
// them.
type check struct {
	*Runner
	ctx     context.Context
	monitor *store.Monitor
	def     *Definition
	asked   string // a digest of how the site is asked for a page
	made    string // a digest of what is made of its answer, and by which webb
	started time.Time
	between bool // it comes before its time, for what could not be read
	counts  map[store.PageState]int

	pages   int         // that were read, or failed
	left    int         // that the limit left out
	soonest time.Time   // when the first of its pages may be read again
	retries []time.Time // when those that failed are to be read before their time
	start   *site.Result
	begun   bool // the site's start page, which was not there, is there now

	seen   map[string]bool // the keys of the pages that were read
	looked bool            // the pages found were all read
	again  []site.Target   // pages that differ, to be read again
	second map[string]bool // the keys of those that are being read again
	direct map[string]bool // the keys of those that are read though they were not found

	thought  time.Duration // that a language model has taken
	used     model.Use
	pictured time.Duration // that the pictures beside changes have taken
}

func (c *check) list() bool { return c.def.Start == nil }

func (c *check) run() (err error) {
	// What a page breaks ends with its check.
	defer func() {
		if p := recover(); p != nil {
			err = failure.New(failure.Internal, "webb failed on this monitor: %s", failure.Said(fmt.Sprint(p)))
		}
	}()
	if c.def, err = read(c.monitor.Definition); err != nil {
		return err
	}
	if err := c.ways(); err != nil {
		return err
	}
	if !c.list() {
		return c.crawler.Crawl(c.ctx, c.def.Start, c.def.Options, nil, c)
	}
	pages, err := c.ready(c.def.Targets())
	if err != nil {
		return err
	}
	return c.crawler.List(c.ctx, pages, c.def.Reading, c)
}

// ways takes the digests that tell whether what is held can be compared with what is read
// now, or can once it is made again. The first says only what is not as by default, so that
// an option which a later webb adds is no other way of asking.
func (c *check) ways() (err error) {
	asking, err := wire.Differences(c.def.Page.Asking(), scrape.Defaults())
	if err != nil {
		return err
	}
	if c.asked, err = digest(map[string]any{"page": asking, "browser": c.crawler.Reader.Browses()}); err != nil {
		return err
	}
	c.made, err = digest(map[string]any{"page": c.def.Page, "by": c.crawler.Client.Product()})
	return err
}

// each goes through the pages the monitor holds, without what they said.
func (c *check) each(do func(p *store.Watched)) error {
	for after := int64(0); ; {
		pages, next, err := c.store.Watched(c.ctx, c.monitor.Name, after, 1000)
		if err != nil || len(pages) == 0 {
			return err
		}
		for _, p := range pages {
			do(p)
		}
		after = next
	}
}

// ready are the listed pages that do not wait after failures, and between two times of the
// schedule only those that have waited. The monitor forgets those that are listed no more.
func (c *check) ready(pages []site.Target) ([]site.Target, error) {
	var keys []string
	for _, t := range pages {
		keys = append(keys, t.URL)
	}
	if err := c.store.Forget(c.ctx, c.monitor.Name, keys); err != nil {
		return nil, err
	}
	reads := map[string]bool{}
	for _, key := range keys {
		reads[key] = !c.between
	}
	err := c.each(func(p *store.Watched) {
		if c.between && !p.Due.IsZero() {
			reads[p.Key] = true
		}
		if p.Due.After(c.started) {
			reads[p.Key] = false
		}
		if !reads[p.Key] {
			c.await(p.Due)
			if c.between && !p.Due.IsZero() {
				c.retries = append(c.retries, p.Due) // one that failed a little later, or waits for longer
			}
		}
	})
	return slices.DeleteFunc(pages, func(t site.Target) bool { return !reads[t.URL] }), err
}

// await takes note of when a page may be read again, the zero time for whenever.
func (c *check) await(due time.Time) {
	if c.pages == 0 || due.Before(c.soonest) {
		c.soonest = due
	}
	c.pages++
}

// Sent is what the server sent of a page when Chromium last showed nothing else, so that the
// page is known by that where the server sends the same (docs/design/monitoring.md, Without
// Chromium). It is empty for a page that is to be read both ways.
func (c *check) Sent(t site.Target) (string, error) {
	key := c.def.of(t.URL)
	if c.second[key] {
		return "", nil
	}
	p, err := c.watched(key)
	if p == nil || err != nil || p.Asked != c.asked || p.Unseen >= spot-1 || c.started.Sub(p.Looked) >= daily {
		return "", err
	}
	return p.Sent, nil
}

// Found is told of the pages to be read.
func (c *check) Found([]site.Target) error { return nil }

// Read takes what came of a page.
func (c *check) Read(r site.Result) error {
	if r.Silent {
		return nil
	}
	if r.Err != nil && !c.looked && !c.list() && r.URL == c.def.Start.String() {
		// It is the site's failure when there is nothing else to read.
		c.start = &r
		return nil
	}
	return c.took(r)
}

// Again returns the pages that are to be read again: those that differ from what the
// monitor holds, and those it holds of a site and that were not found.
func (c *check) Again(left int) ([]site.Target, error) {
	if !c.looked {
		c.looked, c.left = true, left
		if c.start != nil {
			if err := c.took(*c.start); err != nil {
				return nil, err
			}
		}
		if !c.list() {
			if err := c.unseen(); err != nil {
				return nil, err
			}
		}
	}
	again := c.again
	c.again = nil
	return again, nil
}

// unseen has the pages read that the site's crawl did not find, up to its limit, and
// forgets those of which that says nothing.
func (c *check) unseen() error {
	if c.left > 0 && c.monitor.Settled {
		return nil // they may be among those left out
	}
	var keep []string
	var unseen []*store.Watched
	err := c.each(func(p *store.Watched) {
		if c.seen[p.Key] {
			keep = append(keep, p.Key)
		} else if c.monitor.Settled && p.State != store.Removed && !p.Read.IsZero() {
			unseen = append(unseen, p)
		}
	})
	if err != nil {
		return err
	}
	slices.Reverse(unseen) // the newest first
	for _, p := range unseen[:min(len(unseen), max(c.def.Limit-c.pages-len(c.again), 0))] {
		keep = append(keep, p.Key)
		c.direct[p.Key] = true
		c.again = append(c.again, site.Target{URL: p.URL})
	}
	return c.store.Forget(c.ctx, c.monitor.Name, keep)
}

// watched is what the monitor holds of a page, nil when that is nothing.
func (c *check) watched(key string) (*store.Watched, error) {
	p, err := c.store.WatchedPage(c.ctx, c.monitor.Name, key)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return p, err
}

// page finds what the monitor holds of the page a result is of.
func (c *check) page(r *site.Result) (*store.Watched, error) {
	key := c.def.of(r.URL)
	if r.Page != nil && !c.list() {
		final := c.def.of(r.Page.FinalURL)
		switch {
		case final == key:
		case c.direct[key]:
			if c.seen[final] {
				r.Page, r.Err = nil, failure.New(failure.NotFound, "the page leads to %s now", failure.Said(r.Page.FinalURL))
			}
		default:
			c.seen[final] = true
			if p, err := c.watched(final); p != nil || err != nil {
				return p, err
			}
		}
	}
	p, err := c.watched(key)
	if p == nil && err == nil {
		p = &store.Watched{Key: key, URL: r.URL, First: c.list() || !c.monitor.Settled}
	}
	return p, err
}

// took compares what came of a page with what the monitor holds of it.
func (c *check) took(r site.Result) error {
	p, err := c.page(&r)
	if err != nil {
		return err
	}
	c.seen[p.Key] = true
	before := p.Doubt
	if p.Doubt, p.Doubted = nil, ""; !c.second[p.Key] {
		before = nil
	}
	if r.Err != nil {
		return c.failed(p, r.Err)
	}
	if len(r.Page.Text()) > compare.MaxMarkdown {
		return c.failed(p, failure.New(failure.TooLarge, "the page's Markdown is larger than %d MB, and is not compared", compare.MaxMarkdown>>20))
	}
	if p.Held != nil && p.Asked == c.asked && p.Made != c.made {
		if err := c.remake(p, r.Page); err != nil {
			return err
		}
	}
	if p.Held != nil && p.Asked == c.asked && p.Whole && !r.Page.Whole && slices.Contains(c.def.Page.Formats, scrape.Markdown) {
		if err := c.whole(r.Page); err != nil {
			return err
		}
	}
	switch {
	case r.Page.Unseen:
		p.Unseen++
	case r.Page.Missing == nil:
		p.AsSent, p.Sent, p.Looked, p.Unseen = r.Page.AsSent, r.Page.Sent, c.started, 0
	default:
		p.Sent = "" // what the page's scripts make of what the server sends now is not known
	}
	now, result, err := c.compared(p, before, r.Page, r.Way())
	if failure.Of(err) != nil {
		return c.failed(p, err)
	}
	if err != nil {
		return err
	}
	if r.Page.Missing != nil && !(p.AsSent && p.Asked == c.asked) && (result.Verdict != compare.Same || result.Aside != nil) {
		return c.failed(p, onlyPlain(r.Page))
	}
	if result.Verdict != compare.Unsure {
		return c.holds(p, r, result)
	}
	if p.Doubt, err = written(doubt{now, now.Bare}); err != nil {
		return err
	}
	if p.Doubted, err = hang(p, now.Screenshot); err != nil {
		return err
	}
	c.second[p.Key] = true
	r.By, r.Anew = r.Way(), true // the way by which the first reading came
	c.again = append(c.again, r.Target)
	return c.store.Watch(c.ctx, c.monitor.Name, p)
}

// onlyPlain is the failure of a page of which only the plain answer is there, and what helps
// when that is all there is.
func onlyPlain(page *scrape.Page) *failure.Error {
	why := *page.Missing
	why.Add("; that was in the browser. A plain request was answered, and with the option browser at never, webb goes by that alone")
	return &why
}

// remake makes what is held of a page again from the response it came from, to compare it
// with what was read now. Where that cannot be done, there is nothing to compare that with. A
// webb that knows more consent banners finds none new on the page (docs/design/consent.md, In
// a monitor): the text is made again without the one that is found now, and a picture that
// shows it is none to compare with.
func (c *check) remake(p *store.Watched, read *scrape.Page) error {
	p.Made = c.made
	from, err := c.store.Change(c.ctx, p.Known)
	if errors.Is(err, store.ErrNotFound) {
		p.Asked = ""
		return nil
	}
	if err != nil {
		return err
	}
	o := c.def.Page
	o.Banner = read.ConsentBanner
	page, err := c.crawler.Reader.Remake(c.ctx, from.URL, &fetch.Response{URL: from.Final, Type: from.Type, Body: from.Original, At: from.At}, o)
	if err != nil {
		p.Asked = ""
		return c.ctx.Err()
	}
	var held compare.Held
	if err := json.Unmarshal(p.Held, &held); err != nil {
		return err
	}
	if held.Screenshot != nil && held.Screenshot.ConsentBanner != read.ConsentBanner {
		p.Asked = ""
		return nil
	}
	p.Whole = page.Whole
	now := held.Remade(said(page))
	if p.Judged != nil && !compare.SameEntries(held.Entries, now.Entries) {
		if p.Judged, err = c.unread(p.Judged); err != nil {
			return err
		}
	}
	p.Held, err = written(now)
	return err
}

// unread is what the conditions know of a page without what they know of the entries of its
// list, whose values are read in another way now.
func (c *check) unread(judged []byte) (jsontext.Value, error) {
	var known condition.Memory
	if err := json.Unmarshal(judged, &known); err != nil {
		return nil, err
	}
	if known.Asked, known.Entries = nil, nil; known.Empty() {
		return nil, nil
	}
	return written(known)
}

// whole takes all of a page but its frame for its main content, as it was taken before
// (docs/design/monitoring.md, What is compared). Where that cannot be done, the page stays
// as it was read.
func (c *check) whole(page *scrape.Page) error {
	o := c.def.Page
	o.Whole = true
	all, err := c.crawler.Reader.Remake(c.ctx, page.URL, &fetch.Response{URL: page.FinalURL, Status: page.Status, Type: page.ContentType, Body: page.Original, At: page.ReadAt}, o)
	if err != nil {
		return c.ctx.Err()
	}
	if page.Text() == "" {
		page.Warnings = all.Warnings // which said that there is none
	}
	page.Markdown, page.Whole = all.Markdown, all.Whole
	return nil
}

// keep stores what the monitor holds of a page, and what happened to it.
func (c *check) keep(p *store.Watched, changes []*store.Change) error {
	if err := c.store.Watch(c.ctx, c.monitor.Name, p, changes...); err != nil {
		return err
	}
	if len(changes) > 0 {
		c.found.Ring()
	}
	return nil
}

// told reports whether it was told that a page is gone or cannot be read.
func (c *check) told(p *store.Watched) bool {
	return (p.Held != nil || c.list()) && (p.State == store.Removed || p.Failures >= patience)
}

// holds keeps a page that was read, and what happened to it.
func (c *check) holds(p *store.Watched, read site.Result, r compare.Result) error {
	page := read.Page
	held, err := written(r.Held)
	if err != nil {
		return err
	}
	shows, err := hang(p, r.Held.Screenshot)
	if err != nil {
		return err
	}
	var before *compare.Content
	if p.Held != nil && (c.def.when != nil || r.Difference != nil) {
		was, err := saidOf(p.Held)
		if err != nil {
			return err
		}
		before = &was
	}
	judged, err := c.judge(p, before, &r)
	if err != nil {
		return err
	}
	appears := p.Held == nil && !p.First && p.State == store.CouldNot
	c.begun = c.begun || appears && !c.list() && p.Key == c.def.of(c.def.Site)
	c.def.inCurrency(&r.Held.Content, r.Difference)
	var changes []*store.Change
	if c.told(p) && !appears {
		changes = append(changes, &store.Change{URL: p.URL, At: page.ReadAt, Kind: store.PageRecovered, Title: page.Title})
	}
	p.State = store.Same
	anew := p.Held != nil && p.Asked != c.asked // the site was asked in another way than before
	if p.Held == nil || anew || r.Difference != nil {
		p.Whole = page.Whole
		// What is held is kept with the response it came from, to be made again from that one.
		change := &store.Change{URL: p.URL, At: page.ReadAt, Kind: store.PageNew, Title: page.Title, Original: page.Original, Type: page.ContentType, Final: page.FinalURL, Shows: shows}
		if change.After, err = written(r.Held.Content); err != nil {
			return err
		}
		switch {
		case anew:
			change.Kind = store.PageInitial
		case p.Held == nil:
			if p.State = store.New; p.First {
				change.Kind = store.PageInitial
			}
		default:
			p.State, p.Changed, change.Kind = store.Changed, page.ReadAt, store.PageChanged
			change.Was = p.Picture
			if change.Before, err = written(before); err != nil {
				return err
			}
			if change.Difference, err = written(r.Difference); err != nil {
				return err
			}
		}
		if c.def.when != nil {
			change.HeldBack = change.Kind != store.PageInitial && !judged.Told
			if change.Conditions, err = written(judged.Findings); err != nil {
				return err
			}
		}
		if change.Kind != store.PageInitial {
			if err := c.reflect(change, &r); err != nil {
				return err
			}
		}
		if err := c.show(p, change, read, &r); err != nil {
			return err
		}
		changes = append(changes, change)
	}
	if judged.Unclear != nil {
		change := &store.Change{URL: p.URL, At: page.ReadAt, Kind: store.PageUnclear, Title: page.Title}
		if change.Conditions, err = written(judged.Unclear); err != nil {
			return err
		}
		changes = append(changes, change)
	}
	p.Aside = nil
	if len(r.Aside) > 0 {
		if p.Aside, err = written(r.Aside); err != nil {
			return err
		}
	}
	c.def.warn(page)
	p.Title, p.Asked, p.Made, p.Held, p.Picture, p.Read, p.Warnings = page.Title, c.asked, c.made, held, shows, page.ReadAt, page.Warnings
	p.Failures, p.Tries, p.Failure, p.Due = 0, 0, nil, time.Time{}
	c.counts[p.State]++
	c.await(p.Due)
	return c.keep(p, changes)
}

// judge has the monitor's conditions look at a page, whether it changed or not: what a
// condition cannot judge is to be told in any case. It puts the entries that meet one first
// in the difference, and marks the others.
func (c *check) judge(p *store.Watched, before *compare.Content, r *compare.Result) (condition.Judgment, error) {
	if c.def.when == nil {
		p.Judged = nil
		return condition.Judgment{}, nil
	}
	reading := condition.Reading{Before: before, Now: r.Held.Content, Entries: r.Entries, Edits: r.Edits, Named: c.list()}
	if before == nil || p.Asked != c.asked { // it is held for the first time, or anew
		reading.Before, reading.Entries, reading.New = nil, slices.Clone(r.Held.Entries), before == nil && !p.First
		for i := range reading.Entries {
			if reading.New {
				reading.Entries[i].Op = compare.Came
			}
		}
	} else if p.Judged != nil {
		if err := json.Unmarshal(p.Judged, &reading.Memory); err != nil {
			return condition.Judgment{}, err
		}
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.def.Page.Timeout)
	defer cancel()
	judged := c.def.when.Judge(ctx, reading)
	if err := c.ctx.Err(); err != nil {
		return judged, err
	}
	// What meets no condition may still be what its user described in words.
	if judged.Wanted != nil && c.def.NotifyAbout == "" {
		r.Want(judged.Wanted)
	}
	if p.Judged = nil; !judged.Memory.Empty() {
		var err error
		if p.Judged, err = written(judged.Memory); err != nil {
			return judged, err
		}
	}
	return judged, nil
}

// offline reports whether a page could not be read because this machine is offline, which
// says nothing of the page, and adds it to the reason.
func (c *check) offline(at string, why *failure.Error) bool {
	root := why // that of a robots.txt that could not be read is what kept it from being
	for f := failure.Of(root.Err); f != nil; f = failure.Of(root.Err) {
		root = f
	}
	u, err := address.Parse(at)
	if root.Code != failure.Network || err != nil || c.crawler.Client.Online(c.ctx, u) {
		return false
	}
	why.Add("; neither do the sites that answered last, so this machine seems to be offline")
	return true
}

// failed keeps that a page could not be read. What it said stays.
func (c *check) failed(p *store.Watched, err error) error {
	why := failure.Of(err)
	switch {
	case why == nil:
		return err
	case why.Code == failure.Robots && p.Held == nil && !c.list():
		return nil // a page that is not to be read is none of the monitor's
	}
	now := c.clock.Now()
	if why.Code == failure.NotFound && p.Held == nil {
		p.First = false // it is new when it comes to be there
	}
	gone := why.Code == failure.NotFound && p.Failure != nil && p.Failure.Code == failure.NotFound
	counts := !c.offline(p.URL, why) && !c.between
	if counts {
		p.Failures++
	}
	if !c.between {
		p.Tries = 0
	}
	var changes []*store.Change
	was := p.State
	if was != store.Removed {
		p.State = store.CouldNot
	}
	switch {
	case was == store.Removed && c.list():
	case p.Held != nil && gone:
		p.State, p.Changed = store.Removed, now
		held, err := saidOf(p.Held)
		if err != nil {
			return err
		}
		before, err := written(held)
		if err != nil {
			return err
		}
		changes = append(changes, &store.Change{URL: p.URL, At: now, Kind: store.PageRemoved, Title: p.Title, Failure: why, Before: before, Was: p.Picture})
		if !c.list() {
			p.Held, p.Picture, p.Judged, p.First = nil, "", nil, false // a page that comes back to a site is a new one
		}
	case counts && p.Failures == patience && (p.Held != nil || c.list()):
		changes = append(changes, &store.Change{URL: p.URL, At: now, Kind: store.PageFailed, Title: p.Title, Failure: why})
	}
	p.Failure, p.Warnings = why, nil
	if c.list() {
		p.Due = time.Time{}
		if p.Failures >= patience || !why.RetryAt.IsZero() {
			p.Due = c.def.next(c.monitor.Name, now, p.Failures, why)
		} else if p.Due = c.sooner(p.Tries, why); !p.Due.IsZero() {
			p.Tries++
			c.retries = append(c.retries, p.Due)
		}
	}
	c.counts[p.State]++
	c.await(p.Due)
	return c.keep(p, changes)
}

// sooner is when what could not be read is read again before its time, after so many times
// that it was, or the zero time where the schedule comes first or the reason will not pass.
func (c *check) sooner(tries int, why *failure.Error) time.Time {
	passes := failure.Is(why, failure.Network, failure.Timeout, failure.Busy, failure.Browser) || why.Code == failure.HTTPError && why.Status >= 500
	if !passes || tries >= len(pauses) {
		return time.Time{}
	}
	now, all := c.clock.Now(), c.monitor.All
	if !c.between {
		all = c.def.next(c.monitor.Name, now, 0, nil)
	}
	at := now.Add(pauses[tries])
	if !at.Before(all) || !c.def.times.Open(at) {
		return time.Time{}
	}
	return at
}

// retry is when the first of those that failed are read again before all are, or the zero time
// for never. Pages fail one after the other, and those of one minute are read together, none
// before its time.
func (c *check) retry(all time.Time) (at time.Time) {
	slices.SortFunc(c.retries, time.Time.Compare)
	for _, r := range c.retries {
		if r.Before(all) && r.Sub(c.retries[0]) <= time.Minute {
			at = r
		}
	}
	return at
}

// absent keeps that a site's start page is not there, when it never was, though there is
// nothing else to read.
func (c *check) absent() error {
	if c.start == nil || !failure.Is(c.start.Err, failure.NotFound) {
		return nil
	}
	p, err := c.page(c.start)
	if err != nil || p.Held != nil {
		return err
	}
	return c.failed(p, c.start.Err)
}

// end keeps what the check came to, and says when the next one is due. why is the
// failure of the site as a whole.
func (c *check) end(why *failure.Error) error {
	m, now := c.monitor, c.clock.Now()
	came := &store.Check{Started: c.started, Ended: now, Counts: c.counts, Left: c.left, Failure: why}
	if c.def == nil {
		// Its definition was written by another version, which knows more.
		m.Due = now.Add(24 * time.Hour)
		return c.store.EndCheck(c.ctx, m, came)
	}
	if why != nil {
		if err := c.absent(); err != nil {
			return err
		}
	}
	var changes []*store.Change
	tell := func(kind store.Kind) {
		changes = append(changes, &store.Change{URL: c.def.Site, At: now, Kind: kind, Failure: why})
	}
	if why == nil || !c.between {
		m.Tries = 0
	}
	switch {
	case why != nil && (c.offline(c.def.Site, why) || c.between):
	case why != nil:
		if m.Failures++; m.Failures == patience {
			tell(store.PageFailed)
		}
	default:
		if m.Failures >= patience && !c.begun {
			tell(store.PageRecovered)
		}
		m.Failures, m.Settled = 0, c.left == 0
	}
	m.Due = c.def.next(m.Name, now, m.Failures, why)
	if c.list() && c.soonest.After(m.Due) {
		m.Due = c.def.from(m.Name, c.soonest)
	}
	if c.between && !m.All.After(now) && (why == nil || why.RetryAt.IsZero()) {
		m.Due = m.All // which came while this one ran, and is still to be made
	}
	if why != nil && m.Failures < patience && why.RetryAt.IsZero() {
		if at := c.sooner(m.Tries, why); !at.IsZero() {
			m.Tries++
			c.retries = append(c.retries, at)
		}
	}
	m.All = time.Time{}
	if retry := c.retry(m.Due); !retry.IsZero() {
		m.All, m.Due = m.Due, retry
	}
	if err := c.store.EndCheck(c.ctx, m, came, changes...); err != nil {
		return err
	}
	if len(changes) > 0 {
		c.found.Ring()
	}
	return c.store.ExpireChanges(c.ctx, m.Name, now.AddDate(0, 0, -c.def.KeepDays), now.Add(-untold), history)
}
