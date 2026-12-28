// Package monitors checks pages again and again, on a schedule, keeps what changed, and
// tells it (docs/design/monitoring.md).
package monitors

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

// maxChecks are made at a time.
const maxChecks = 10

// late is how long after it was due a check may begin outside the hours of its schedule.
const late = 2 * time.Minute

// ErrPaused is returned when a monitor that is to be checked is paused.
var ErrPaused = errors.New("the monitor is paused; resume it to have it checked")

// A Runner checks the monitors when they are due, and tells what they found.
type Runner struct {
	store   *store.Store
	crawler site.Crawler
	named   notify.Named
	sender  Sender
	log     *slog.Logger
	clock   clock.Clock
	large   chan struct{} // what turn waits for

	stop   context.CancelFunc
	checks *queue
	news   *queue
	found  clock.Bell // rings with each change
}

// turn waits until nobody else compares a large page or a picture, or draws one: one after
// the other, since each takes a processor and up to hundreds of megabytes. done ends it.
func (r *Runner) turn(ctx context.Context) (done func(), err error) {
	select {
	case r.large <- struct{}{}:
		return func() { <-r.large }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Start returns a Runner that checks the monitors of a store. named are the destinations
// a monitor can name.
func Start(s *store.Store, c site.Crawler, named notify.Named, to Sender, log *slog.Logger) *Runner {
	r := newRunner(s, c, named, to, log)
	r.checks.busy.Go(r.checks.run)
	r.news.busy.Go(r.news.run)
	r.checks.busy.Go(r.rewind)
	r.checks.busy.Go(func() { r.missing(r.checks.ctx) })
	return r
}

// missing has the log name the destinations that monitors name and the environment holds no
// more: whoever started the server should not learn of it from what never came.
func (r *Runner) missing(ctx context.Context) {
	by := map[string][]string{}
	for after := ""; ; {
		some, err := r.store.Monitors(ctx, after, 100)
		if err != nil || len(some) == 0 {
			if err != nil && ctx.Err() == nil {
				r.log.Error("looking for missing destinations failed", "error", err)
			}
			break
		}
		for _, m := range some {
			after = m.Name
			if d, err := read(m.Definition); err == nil {
				for _, to := range r.named.Missing(d.Notify) {
					by[to.String()] = append(by[to.String()], m.Name)
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(by)) {
		who := by[name]
		if n := len(who) - 10; n > 0 {
			who = append(who[:10], fmt.Sprintf("%d more", n))
		}
		r.log.Warn("monitors name a destination that the environment does not hold", "missing", notify.Variable(name), "monitors", strings.Join(who, ", "))
	}
}

// rewind sees every hour that nothing waits for a time that a wrong clock has named: one
// that was ahead and was set right.
func (r *Runner) rewind() {
	for ctx := r.checks.ctx; ; {
		if err := r.store.Rewind(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("looking for what a wrong clock put off failed", "error", err)
		}
		r.checks.look()
		r.news.look()
		if r.clock.Sleep(ctx, time.Hour) != nil {
			return
		}
	}
}

func newRunner(s *store.Store, c site.Crawler, named notify.Named, to Sender, log *slog.Logger) *Runner {
	r := &Runner{store: s, crawler: c, named: named, sender: to, log: log, clock: c.Client.Clock(), large: make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(context.Background())
	r.stop = stop
	r.checks = newQueue(ctx, r.clock, log, maxChecks, r.due)
	r.news = newQueue(ctx, r.clock, log, maxTelling, r.untold)
	return r
}

// Close stops the checks under way, which are made again when a Runner is started on the
// same store.
func (r *Runner) Close() {
	r.stop()
	r.checks.busy.Wait()
	r.news.busy.Wait()
}

// News rings with each change that is found.
func (r *Runner) News() *clock.Bell { return &r.found }

// due are the monitors that are not paused, the one that is due first at the front. Those
// that were written, a thousand from a file perhaps, give way to those on their schedule.
func (r *Runner) due(ctx context.Context, most int) ([]job, error) {
	monitors, err := r.store.Scheduled(ctx, most)
	var jobs []job
	for _, m := range monitors {
		jobs = append(jobs, job{m.Name, m.Due, func(ctx context.Context) { r.check(ctx, m) }, m.Written})
	}
	return jobs, err
}

// An Outcome is what writing a monitor does.
type Outcome string

const (
	Created   Outcome = "created"
	Changed   Outcome = "changed"
	Unchanged Outcome = "unchanged" // it says the same already
)

// A writing is a monitor that can be written.
type writing struct {
	*Definition
	text         []byte
	destinations []string
	outcome      Outcome // as the store stands now
}

// prepare checks all of a monitor that is to be written.
func (r *Runner) prepare(ctx context.Context, name string, text []byte) (*writing, error) {
	if err := wire.Name("a monitor", name); err != nil {
		return nil, err
	}
	d, err := read(text)
	if err != nil {
		return nil, err
	}
	if err := unhidden(text); err != nil {
		return nil, err
	}
	if d.reflects() && r.crawler.Model == nil {
		return nil, model.None()
	}
	if d.NotifyScreenshot && !r.crawler.Reader.Browses() {
		return nil, invalid("notify_screenshot: a picture is taken in a browser, and this server has found no Chrome or Chromium; install one, or name it with --browser-path")
	}
	err = d.allowed(func(at string) error {
		u, err := address.Parse(at)
		if err != nil {
			return err
		}
		return r.crawler.Client.Allowed(u)
	})
	if err != nil {
		return nil, err
	}
	var pages []string
	for _, t := range d.pages() {
		pages = append(pages, t.URL)
	}
	if err := r.crawler.Reader.Allows(ctx, d.Page, pages...); err != nil {
		return nil, err
	}
	w := &writing{Definition: d, outcome: Created}
	to, err := r.named.Read(d.Notify)
	if err != nil {
		return nil, err
	}
	for _, to := range to {
		if err := r.sender.Allowed(to); err != nil {
			return nil, err
		}
		w.destinations = append(w.destinations, to.ID())
	}
	if w.text, err = compact(text); err != nil {
		return nil, err
	}
	old, err := r.store.Monitor(ctx, name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if old != nil {
		if w.outcome = Changed; same(old.Definition, w.text) {
			w.outcome = Unchanged
		}
	}
	return w, nil
}

// Try checks all that Put checks and writes nothing. It returns what Put would do.
func (r *Runner) Try(ctx context.Context, name string, text []byte) (Outcome, error) {
	w, err := r.prepare(ctx, name, text)
	if err != nil {
		return "", err
	}
	return w.outcome, nil
}

// A Reading is a page as the first check of a monitor would find it. Its JSON is the
// API's.
type Reading struct {
	URL        string              `json:"url"`
	Title      string              `json:"title,omitzero"`
	Content    *compare.Content    `json:"content,omitzero"` // what is compared from then on
	Lines      []content.Found     `json:"lines,omitzero"`   // what a choice of lines finds
	Conditions []condition.Finding `json:"conditions,omitzero"`
	Warnings   failure.Warnings    `json:"warnings,omitzero"`
	Error      *failure.Error      `json:"error,omitzero"` // why it could not be read
}

// Read reads the first page of a monitor, the start page of a site. Nothing of it is kept.
func (r *Runner) Read(ctx context.Context, text []byte) (*Reading, error) {
	d, err := read(text)
	if err != nil {
		return nil, err
	}
	out := &Reading{URL: d.pages()[0].URL}
	ctx, cancel := context.WithTimeout(ctx, d.Page.Timeout)
	defer cancel()
	page, err := r.crawler.Read(ctx, out.URL, d.Page)
	if err == nil && page.Missing != nil {
		err = onlyPlain(page)
	}
	var now compare.Content
	if err == nil {
		now = said(page)
		now.Screenshot, err = r.looks(ctx, d, page)
	}
	if out.Error = failure.Of(err); err != nil {
		if out.Error == nil {
			return nil, err
		}
		return out, nil
	}
	d.warn(page)
	out.Title, out.Warnings, out.Content, out.Lines = page.Title, page.Warnings, &now, page.Lines
	out.Conditions = d.when.Judge(ctx, condition.Reading{Now: now, Entries: now.Entries, Named: d.Start == nil}).Findings
	return out, nil
}

// looks is what a page looks like that nothing is held of.
func (r *Runner) looks(ctx context.Context, d *Definition, page *scrape.Page) (*compare.Screenshot, error) {
	done, err := r.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return d.looks(page, "")
}

// Put writes a monitor whole. One that is there keeps what it holds. It is checked at
// once when it is to read something else than before.
func (r *Runner) Put(ctx context.Context, name string, text []byte) (Outcome, error) {
	w, err := r.prepare(ctx, name, text)
	if err != nil || w.outcome == Unchanged {
		return Unchanged, err
	}
	err = r.checks.still(ctx, name, func() error {
		now := r.clock.Now()
		due, anew := now, true
		if old, err := r.store.Monitor(ctx, name); err == nil && !old.Checked.IsZero() {
			if before, err := read(old.Definition); err == nil && before.asks == w.asks {
				due, anew = w.next(name, now, old.Failures, nil), false
			}
		}
		created, err := r.store.PutMonitor(ctx, name, w.text, due, anew, w.destinations)
		if w.outcome = Changed; created {
			w.outcome = Created
		}
		return err
	})
	return w.outcome, err
}

// Delete deletes a monitor and all it holds.
func (r *Runner) Delete(ctx context.Context, name string) error {
	return r.checks.still(ctx, name, func() error { return r.store.DeleteMonitor(ctx, name) })
}

// Pause has a monitor not checked until it is resumed.
func (r *Runner) Pause(ctx context.Context, name string) error {
	return r.checks.still(ctx, name, func() error { return r.store.Pause(ctx, name, true) })
}

// Resume has a paused monitor checked again, at once when it was due meanwhile.
func (r *Runner) Resume(ctx context.Context, name string) error {
	defer r.checks.look()
	return r.store.Pause(ctx, name, false)
}

// Check has a monitor checked now, the pages that wait after failures too. A check under
// way is taken for it, as its end says anew when the monitor is due. One that has ended and
// is not done with yet is not, or whoever waits for the check would wait for the next one.
func (r *Runner) Check(ctx context.Context, name string) error {
	m, err := r.store.Monitor(ctx, name)
	switch {
	case err != nil:
		return err
	case m.Paused:
		return ErrPaused
	}
	defer r.checks.look()
	return r.store.Hurry(ctx, name)
}

// Checking reports whether a monitor is being checked.
func (r *Runner) Checking(name string) bool { return r.checks.runs(name) }

// check makes one check of a monitor, and keeps what it came to unless it was
// interrupted.
func (r *Runner) check(ctx context.Context, m *store.Monitor) {
	log := r.log.With("monitor", m.Name)
	if d, err := read(m.Definition); err == nil {
		if due := d.missed(m.Name, m.Due, r.clock.Now()); !due.IsZero() {
			log.Info("a check that was missed waits for the hours of its schedule", "due", due)
			if err := r.store.Postpone(ctx, m.Name, due); err != nil && ctx.Err() == nil {
				log.Error("storing when the check is due failed", "error", err)
				r.clock.Sleep(ctx, aPause)
			}
			return
		}
	}
	c := &check{Runner: r, ctx: ctx, monitor: m, started: r.clock.Now(), between: m.All.After(r.clock.Now()), counts: map[store.PageState]int{}, seen: map[string]bool{}, second: map[string]bool{}, direct: map[string]bool{}}
	err := c.run()
	if ctx.Err() != nil {
		return
	}
	if err != nil && failure.Of(err) == nil {
		log.Error("the check failed", "error", err)
		err = failure.New(failure.Internal, "webb failed; its log says why")
	}
	if err := c.end(failure.Of(err)); err != nil {
		if ctx.Err() == nil {
			log.Error("storing the check failed", "error", err)
			r.clock.Sleep(ctx, aPause)
		}
		return
	}
	r.news.look()
	log = log.With("took", r.clock.Now().Sub(c.started))
	for state, n := range c.counts {
		log = log.With(string(state), n)
	}
	if c.used.Tokens() > 0 {
		log = log.With("input tokens", c.used.Input, "output tokens", c.used.Output)
	}
	if err != nil {
		log = log.With("code", failure.Of(err).Code)
	}
	log.Info("monitor checked")
}
