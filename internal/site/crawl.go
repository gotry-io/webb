package site

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/wire"
)

// A Target is an address a crawl knows and how far from the start it was found.
type Target struct {
	URL   string
	Depth int
	By    string // the way out that it is read by, empty for those of the options
	Anew  bool   // it is read a second time, and nothing that was kept is to stand in for what the sites send
}

// A Result is what came of reading a target: its page, or why there is none.
type Result struct {
	Target
	Page *scrape.Page
	Err  error
	// Silent is a page that was read for its links and is not among the results.
	Silent bool
	// Found are the targets that the page led to, in the order they will be read. A log
	// that outlives the crawl keeps them with the page, or an interrupted crawl would take
	// the page for read and never learn of them.
	Found []Target
	// Outside is how many other pages of the host it links to that only the scope of the
	// crawl leaves out, those of earlier results not among them.
	Outside int
	// Reread reads the page once more, with other options, while the log takes the result: as
	// the crawl asks for pages of its host, and within a time that the wait for that is part
	// of. It is nil where there is no page.
	Reread func(ctx context.Context, o scrape.Options, within time.Duration) (*scrape.Page, error)
}

// by are options with the way out that a target is read by.
func (t Target) by(o scrape.Options) scrape.Options {
	if t.By != "" {
		o.Proxy = scrape.Ways{t.By}
	}
	return o
}

// Way is the way out that the page was read by, of several that it could be, and else empty.
func (r *Result) Way() string {
	if r.By == "" && r.Page != nil && len(r.Page.Ways) > 0 {
		return r.Page.Ways[len(r.Page.Ways)-1].Proxy
	}
	return r.By
}

// A Log keeps a crawl's progress, so that a crawl can go on after it was interrupted.
// Its methods are called one at a time.
type Log interface {
	// Found are targets to be read that no page led to, in the order they will be.
	Found(targets []Target) error
	// Read is a target that was found, and what came of it: robots when its host asks not
	// to read it.
	Read(r Result) error
}

// A Rereader is a Log that may want more pages read once all that were found were: some a
// second time, or some that were not found. It compares readings of a page, so that each
// is read the same way, whatever others of its site have shown.
type Rereader interface {
	Log
	// Again returns those pages, or none. It is asked until it returns none. left is how
	// many pages were found and left out for the limit.
	Again(left int) ([]Target, error)
	// Sent is what is known of a page that Chromium has shown just as the server sent it
	// (scrape.Options.Sent), empty where it is to be read both ways.
	Sent(t Target) (string, error)
}

// Progress is where an interrupted crawl stands, as its log kept it.
type Progress struct {
	Waiting []Target // found and not read
	Read    []string // the addresses read, those the pages ended on among them
	Pages   int      // how many results there are
	Start   string   // where the start page ended, empty when it was not read
}

// begun reports whether a crawl got past its start: what the sitemaps list was found.
func (p *Progress) begun() bool { return p != nil && len(p.Waiting)+len(p.Read) > 1 }

// Agent is the name webb goes by in a robots.txt.
const Agent = "webb"

// A Reader reads one page, as a scrape.Reader does.
type Reader interface {
	Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error)
	// Remake makes a page of a response that was kept, to a request for this address.
	Remake(ctx context.Context, at string, resp *fetch.Response, o scrape.Options) (*scrape.Page, error)
	// Allows refuses options with a session that is not for the pages named.
	Allows(ctx context.Context, o scrape.Options, pages ...string) error
	// Browses reports whether it has a browser.
	Browses() bool
}

// Bounded is a reader that reads at most so many pages at a time, whoever asks it to.
func Bounded(r Reader, most int) Reader { return &bounded{r, make(chan struct{}, most)} }

type bounded struct {
	Reader
	slots chan struct{}
}

func (b *bounded) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	select {
	case b.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-b.slots }()
	return b.Reader.Read(ctx, at, o)
}

// Notes are where a server keeps which pages it is reading, for the server that is started
// after a sudden end of this one.
type Notes interface {
	// Begin is a page about to be read. It returns how many readings of it in a row a
	// server's end has cut short.
	Begin(url string) (cut int, err error)
	// End is a page that was read, whatever came of it.
	End(url string) error
}

// maxCut is how many readings of a page may be cut short before the page is taken for the
// reason.
const maxCut = 2

// Wary is a reader that does not read a page again and again whose reading ends the
// server, as one can that takes all of its memory.
func Wary(r Reader, n Notes) Reader { return &wary{r, n} }

type wary struct {
	Reader
	notes Notes
}

func (w *wary) Read(ctx context.Context, at string, o scrape.Options) (page *scrape.Page, err error) {
	cut, err := w.notes.Begin(at)
	if err != nil {
		return nil, err
	}
	defer func() {
		if end := w.notes.End(at); err == nil && end != nil {
			page, err = nil, end
		}
	}()
	if cut >= maxCut {
		return nil, failure.New(failure.Internal, "webb was ended %d times in a row while it read this page, and leaves it out this time", cut)
	}
	return w.Reader.Read(ctx, at, o)
}

// A Crawler reads sites.
type Crawler struct {
	Client *fetch.Client
	Reader Reader
	Model  Model // nil when its user has named none
}

// A Model says what pages and changes are about: a *model.Model.
type Model interface {
	// Ready says why it cannot be asked now, before a page is read for it.
	Ready(ctx context.Context) error
	Page(ctx context.Context, title, text string, ask *model.Ask, summarize bool) (*model.Said, error)
	Change(ctx context.Context, c model.Change, about string, summarize bool, within time.Duration) (*model.Verdict, error)
}

// Read reads a page, and has the model say what the options want to know of it. When only
// the model fails, the page comes with its failure, so that a crawl can follow the page's
// links.
func (c Crawler) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	if !o.Asks() {
		return c.Reader.Read(ctx, at, o)
	}
	if c.Model == nil {
		return nil, model.None()
	}
	if err := c.Model.Ready(ctx); err != nil {
		return nil, err
	}
	page, err := c.Reader.Read(ctx, at, o.Unasked())
	if err != nil {
		return nil, err
	}
	page.Model, err = c.Model.Page(ctx, page.Title, page.Text(), o.Ask, o.Summary)
	if !slices.Contains(o.Formats, scrape.Markdown) {
		page.Markdown = nil
	}
	return page, err
}

// A crawl is one site being read.
type crawl struct {
	Crawler
	Options
	start  *url.URL // nil when the pages were listed, and links are not followed
	hosts  []string // the hosts of the start page, without www
	log    Log
	robots map[string]*Robots // by host and port, nil while it is asked for them
	ruled  int                // how many rules those have
	seen   map[string]bool
	known  int             // how many bytes those take
	aside  map[string]bool // pages of the host that the scope leaves out, up to maxAside
	queue  []Target
	pages  int
	anew   bool                 // the log's pages are being read
	pauses map[string]*pause    // by host
	begun  map[string]time.Time // when the last page of a host was
}

// A pause is a host's that answered that it is asked too often.
type pause struct {
	until time.Time
	times int // in a row, without a page between them
}

const (
	maxPause = time.Hour
	// briefPause is as long as a check of a list waits: what it finds on the other pages is
	// told when it has ended, and it comes back to the page later.
	briefPause = 2 * time.Minute
	maxPauses  = 5
	// aPause is for a host that does not say how long.
	aPause = 30 * time.Second
)

// Crawl reads a site from its start address with options that were compiled. from is nil
// for a new crawl. It returns an error when the site could not be read at all, or the
// log failed; what happened to each page is in the log.
func (c Crawler) Crawl(ctx context.Context, start *url.URL, o Options, from *Progress, log Log) error {
	if err := c.Client.Knows(o.Page.Proxy); err != nil {
		return err
	}
	r := &crawl{Crawler: c, Options: o, start: start, hosts: []string{bare(start.Host)}, log: log, robots: map[string]*Robots{}, seen: map[string]bool{}, pauses: map[string]*pause{}, begun: map[string]time.Time{}}
	if !o.IgnoreRobots {
		robots, err := robotsOf(ctx, start, r.patiently)
		switch {
		case failure.Is(err, failure.RateLimited):
			return err // it says when to come back
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			return unknown(start, err)
		}
		r.robots[start.Host] = robots
	}
	if !from.begun() {
		if err := r.begin(ctx); err != nil {
			return err
		}
	} else {
		r.moved(from.Start)
		r.queue, r.pages = slices.Clone(from.Waiting), from.Pages
		for _, t := range from.Waiting {
			r.mark(t.URL)
		}
		for _, text := range from.Read {
			r.mark(text)
		}
	}
	return r.run(ctx)
}

// List reads the pages named and nothing else, with options that were compiled. After
// an interruption it is given those that wait.
func (c Crawler) List(ctx context.Context, pages []Target, o Reading, log Log) error {
	r := &crawl{Crawler: c, Options: Options{Limit: max(len(pages), 1), Reading: o}, log: log, queue: slices.Clone(pages), pauses: map[string]*pause{}, begun: map[string]time.Time{}}
	return r.run(ctx)
}

func (r *crawl) mark(text string) bool {
	u, err := address.Parse(text)
	if err != nil {
		return false
	}
	key := Key(u, r.IgnoreQuery)
	if r.seen[key] {
		return false
	}
	r.seen[key], r.known = true, r.known+len(key)
	return true
}

// asks is how long a host asks to wait between two of its pages.
func (r *crawl) asks(host string) time.Duration {
	if robots := r.robots[host]; robots != nil {
		return robots.delay
	}
	return 0
}

// begin reads the start page, whose failure is the crawl's, and the sitemaps.
func (r *crawl) begin(ctx context.Context) error {
	first := Target{URL: r.start.String()}
	r.mark(first.URL)
	if robots := r.robots[r.start.Host]; robots != nil && !robots.Allows(r.start) {
		return failure.New(failure.Robots, "the robots.txt of %s asks not to read %s", r.start.Host, r.start.Path)
	}
	if err := r.log.Found([]Target{first}); err != nil {
		return err
	}
	var listed []Target
	if r.Sitemap != Skip {
		pages, err := sitemapped(ctx, r.sitemaps(), func(ctx context.Context, u *url.URL) (*fetch.Response, error) {
			if err := r.Client.Clock().Sleep(ctx, r.asks(r.start.Host)); err != nil {
				return nil, err
			}
			return r.patiently(ctx, u)
		})
		if err != nil {
			return err
		}
		for _, u := range pages {
			listed = append(listed, Target{URL: u.String()})
		}
	}
	if err := r.Client.Clock().Sleep(ctx, r.asks(r.start.Host)); err != nil {
		return err
	}
	r.begun[r.start.Hostname()] = r.Client.Clock().Now()
	var page *scrape.Page
	o := r.Page
	if o.Asks() && !r.chosen(r.start) {
		o = o.Unasked() // it is read for its links
	}
	err := r.again(ctx, r.start.Hostname(), func() (err error) {
		page, err = r.Read(ctx, first.URL, o)
		return err
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if page == nil && len(listed) == 0 {
			r.log.Read(Result{Target: first, Err: err})
			return err
		}
	}
	if page != nil {
		r.moved(page.FinalURL)
	}
	if fresh := r.fresh(listed); len(fresh) > 0 {
		if err := r.log.Found(fresh); err != nil {
			return err
		}
		if err := r.wait(ctx, fresh); err != nil {
			return err
		}
	}
	return r.took(ctx, Result{Target: first, Page: page, Err: err})
}

// moved takes the host the start page ended on for the site's: it may have moved to
// another as a whole.
func (r *crawl) moved(to string) {
	if u, err := address.Parse(to); err == nil && !slices.Contains(r.hosts, bare(u.Host)) {
		r.hosts = append(r.hosts, bare(u.Host))
	}
}

// sitemaps are where a site's sitemaps are said to be, or usually are.
func (r *crawl) sitemaps() []string {
	if robots := r.robots[r.start.Host]; robots != nil && len(robots.Sitemaps) > 0 {
		return robots.Sitemaps
	}
	return []string{r.start.Scheme + "://" + r.start.Host + "/sitemap.xml"}
}

// A reading is what came of a target, and of the robots.txt of its host when that was
// asked for first.
type reading struct {
	Result
	host   string
	robots *Robots
}

// run reads what is waiting, and what is found on the way, up to the limit.
func (r *crawl) run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	if _, compares := r.log.(Rereader); !compares {
		r.Page.Sites = scrape.NewSites()
	}
	results := make(chan reading)
	var readers sync.WaitGroup
	defer readers.Wait()
	defer cancel()
	underWay := 0
	for {
		var ready time.Time
		for underWay < r.Concurrency && (r.anew || r.pages+underWay < r.Limit) {
			var t Target
			var ok bool
			if t, ready, ok = r.next(); !ok {
				break
			}
			if refused, err := r.refused(t); err != nil {
				return err
			} else if refused {
				continue
			}
			o := t.by(r.Page)
			o.Anew = t.Anew
			o.Found = r.start != nil && t.URL != r.start.String()
			var ask *url.URL // whose host has not been asked yet what may be read
			if u, err := address.Parse(t.URL); err == nil && r.start != nil {
				if _, known := r.robots[u.Host]; !known && !r.IgnoreRobots {
					ask, r.robots[u.Host] = u, nil
				}
			}
			o.Headers = r.headers(t.URL, o.Headers)
			if log, compares := r.log.(Rereader); compares {
				var err error
				if o.Sent, err = log.Sent(t); err != nil {
					return err
				}
			}
			r.begun[host(t.URL)] = r.Client.Clock().Now()
			underWay++
			readers.Go(func() {
				result := reading{Result: Result{Target: t}}
				if ask != nil {
					result.host, result.robots = ask.Host, r.ask(ctx, ask)
					result.Err = result.robots.refuses(ask)
				}
				if result.Err == nil {
					result.Page, result.Err = r.Read(ctx, t.URL, o)
				}
				select {
				case results <- result:
				case <-ctx.Done():
				}
			})
		}
		if underWay == 0 {
			if ready.IsZero() {
				if more, err := r.more(ctx); err != nil || !more {
					return err
				}
				continue
			}
			if err := r.Client.Clock().Sleep(ctx, ready.Sub(r.Client.Clock().Now())); err != nil {
				return err
			}
			continue
		}
		select {
		case result := <-results:
			underWay--
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if result.robots != nil {
				r.learn(result.host, result.robots)
				r.begun[host(result.URL)] = r.Client.Clock().Now() // it was asked for them first
			}
			if err := r.took(ctx, result.Result); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// more queues the pages the log wants read again, and reports whether there are any.
func (r *crawl) more(ctx context.Context) (bool, error) {
	log, ok := r.log.(Rereader)
	if !ok {
		return false, nil
	}
	targets, err := log.Again(len(r.queue))
	if err != nil || len(targets) == 0 {
		return false, err
	}
	r.anew, r.queue = true, targets
	return true, nil
}

// ask reads what the robots.txt of another host than the crawl's own allows. The crawl
// does not wait for one that asks to be left alone.
func (r *crawl) ask(ctx context.Context, u *url.URL) *Robots {
	robots, err := robotsOf(ctx, u, r.get)
	if err != nil {
		return &Robots{unknown: unknown(u, err)}
	}
	return robots
}

// maxRules is how many rules a crawl remembers beside those of its site, about 25 MB.
const maxRules = 500_000

// learn remembers what a host's robots.txt says. Each host can have half a megabyte of rules,
// and a crawl can come to very many: when they are too many, those of the other hosts are
// forgotten. A host that it comes to again is asked for them again.
func (r *crawl) learn(host string, robots *Robots) {
	if r.ruled += len(robots.rules); r.ruled > maxRules {
		for name, known := range r.robots {
			if known != nil && name != r.start.Host {
				delete(r.robots, name)
			}
		}
		r.ruled = len(robots.rules)
	}
	r.robots[host] = robots
}

// next takes the first page that waits and whose host may be asked. Without one, it says
// when there will be, or the zero time when that is not known or nothing waits.
func (r *crawl) next() (t Target, ready time.Time, ok bool) {
	now := r.Client.Clock().Now()
	for i, t := range r.queue {
		at, ok := r.ready(t.URL)
		if !ok {
			continue
		}
		if !at.After(now) {
			if i == 0 {
				r.queue = r.queue[1:]
			} else {
				r.queue = slices.Delete(r.queue, i, i+1)
			}
			return t, time.Time{}, true
		}
		if ready.IsZero() || at.Before(ready) {
			ready = at
		}
	}
	return Target{}, ready, false
}

// ready is when a page may be begun: the delay after the last one of its host, or when the
// host is not to be left alone any more. It is not known while the host is asked for its
// robots.txt.
func (r *crawl) ready(text string) (at time.Time, known bool) {
	u, err := address.Parse(text)
	if err != nil {
		return time.Time{}, true
	}
	if robots, asked := r.robots[u.Host]; asked && robots == nil {
		return time.Time{}, false
	}
	at = r.begun[u.Hostname()]
	if !at.IsZero() {
		at = at.Add(max(r.Delay, r.asks(u.Host)))
	}
	if p := r.pauses[u.Hostname()]; p != nil && p.until.After(at) {
		return p.until, true
	}
	return at, true
}

func host(text string) string {
	u, err := address.Parse(text)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// later puts a page off whose host is to be left alone for now.
func (r *crawl) later(result Result) bool {
	if !r.pause(host(result.URL), result.Err) {
		return false
	}
	r.queue = slices.Insert(r.queue, 0, result.Target)
	return true
}

// again does what asks a host, and does it again after each of the host's pauses. It is
// for what the crawl cannot go on without.
func (r *crawl) again(ctx context.Context, host string, ask func() error) error {
	for {
		err := ask()
		if !r.pause(host, err) {
			return err
		}
		clock := r.Client.Clock()
		if err := clock.Sleep(ctx, r.pauses[host].until.Sub(clock.Now())); err != nil {
			return err
		}
	}
}

// pause takes note of what a host answered with, and reports whether that was that it is
// asked too often. It is then to be asked again after a pause, unless it said so again and
// again, or asks for a long one.
func (r *crawl) pause(name string, err error) bool {
	p := r.pauses[name]
	if !failure.Is(err, failure.RateLimited) {
		if p != nil && err == nil {
			p.times = 0
		}
		return false
	}
	now := r.Client.Clock().Now()
	until := failure.Of(err).RetryAt
	if until.IsZero() {
		until = now.Add(aPause)
	}
	if p == nil {
		p = &pause{}
		r.pauses[name] = p
	}
	if !p.until.After(now) {
		p.times++
	}
	most := maxPause
	if _, check := r.log.(Rereader); check && r.start == nil {
		most = briefPause
	}
	if p.times > maxPauses || until.Sub(now) > most {
		return false
	}
	p.until = until
	return true
}

// took keeps a result and follows the page's links.
func (r *crawl) took(ctx context.Context, result Result) error {
	if r.later(result) {
		return nil
	}
	if r.start == nil || r.anew {
		r.pages++
		return r.keep(result)
	}
	result.Silent = result.Page != nil && result.URL == r.start.String() && !r.chosen(r.start)
	if result.Page != nil && !result.Silent {
		asked, _ := address.Parse(result.URL)
		final, err := address.Parse(result.Page.FinalURL)
		// A page that led to one already read is not another.
		if err == nil && Key(asked, r.IgnoreQuery) != Key(final, r.IgnoreQuery) && !r.mark(final.String()) {
			result.Silent = true
		}
	}
	if !result.Silent {
		r.pages++
	}
	links := r.links(result)
	result.Found, result.Outside = r.fresh(links), r.outside(links)
	if err := r.keep(result); err != nil {
		return err
	}
	return r.wait(ctx, result.Found)
}

// keep has the log take a result. A page of which the model said nothing is one that
// failed, but for its links.
func (r *crawl) keep(result Result) error {
	if result.Err != nil {
		result.Page = nil
	} else {
		result.Reread = func(ctx context.Context, o scrape.Options, within time.Duration) (*scrape.Page, error) {
			return r.reread(ctx, result.URL, Target{By: result.Way()}.by(o), within)
		}
	}
	return r.log.Read(result)
}

// reread reads a page once more for the log.
func (r *crawl) reread(ctx context.Context, at string, o scrape.Options, within time.Duration) (*scrape.Page, error) {
	clock := r.Client.Clock()
	ready, _ := r.ready(at)
	wait := max(ready.Sub(clock.Now()), 0)
	if wait >= within {
		return nil, failure.New(failure.Timeout, "%s is not to be asked for another page for %s", host(at), wire.Duration(wait.Round(time.Second)))
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	if err := clock.Sleep(ctx, wait); err != nil {
		return nil, err
	}
	r.begun[host(at)] = clock.Now()
	o.Headers = r.headers(at, o.Headers)
	return r.Read(ctx, at, o)
}

// headers are those a page is asked for with. They may be secret, and are for the site as the
// user named it.
func (r *crawl) headers(at string, all map[string]string) map[string]string {
	if u, err := address.Parse(at); err == nil && r.start != nil && (u.Scheme != r.start.Scheme || bare(u.Host) != bare(r.start.Host)) {
		return nil
	}
	return all
}

// links are those of a page that are to be followed.
func (r *crawl) links(result Result) (out []Target) {
	if result.Page == nil || r.Sitemap == Only || (r.MaxDepth >= 0 && result.Depth >= r.MaxDepth) {
		return nil
	}
	if final, err := address.Parse(result.Page.FinalURL); err == nil && r.external(final) {
		return nil
	}
	for _, a := range result.Page.Anchors {
		out = append(out, Target{URL: a.URL, Depth: result.Depth + 1})
	}
	return out
}

// fresh are the targets that belong to the crawl and are new to it.
func (r *crawl) fresh(targets []Target) (fresh []Target) {
	for _, t := range targets {
		u, err := address.Parse(t.URL)
		if err != nil {
			continue
		}
		u.Fragment = ""
		if !r.belongs(u) || r.Page.Session != "" && session.LogsOut(u) {
			continue
		}
		at := u.String()
		if len(r.seen) >= maxSitemapped+r.Limit || r.known+len(at) > maxKnown || !r.mark(at) {
			continue
		}
		fresh = append(fresh, Target{URL: at, Depth: t.Depth})
	}
	return fresh
}

// maxAside is how many pages outside of the scope are counted. A crawl that reads more than
// that has not been given too narrow a one.
const maxAside = 1000

// outside counts the pages of the host that links lead to and only the scope leaves out,
// each once.
func (r *crawl) outside(links []Target) (n int) {
	if r.Scope != ScopePath {
		return 0
	}
	for _, l := range links {
		u, err := address.Parse(l.URL)
		if err != nil || isFile(u) || !r.chosen(u) || r.external(u) || r.below(u) {
			continue
		}
		if key := Key(u, r.IgnoreQuery); !r.aside[key] && len(r.aside) < maxAside {
			if r.aside == nil {
				r.aside = map[string]bool{}
			}
			r.aside[key] = true
			n++
		}
	}
	return n
}

// wait queues targets that were found, but for those of which it is known that they may
// not be read.
func (r *crawl) wait(ctx context.Context, targets []Target) error {
	for _, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err() // the rules of a host may be many
		}
		if refused, err := r.refused(t); err != nil {
			return err
		} else if !refused {
			r.queue = append(r.queue, t)
		}
	}
	return nil
}

// refused reports whether the robots.txt of a target's host is known to ask not to read
// it, and has the log take that.
func (r *crawl) refused(t Target) (bool, error) {
	u, err := address.Parse(t.URL)
	if err != nil {
		return false, nil
	}
	why := r.robots[u.Host].refuses(u)
	if why == nil {
		return false, nil
	}
	return true, r.log.Read(Result{Target: t, Err: why})
}

func (r *crawl) external(u *url.URL) bool {
	host := bare(u.Host)
	if slices.Contains(r.hosts, host) {
		return false
	}
	return r.Scope != ScopeDomain || !slices.ContainsFunc(r.hosts, func(h string) bool {
		return address.Site((&url.URL{Host: h}).Hostname()) == address.Site((&url.URL{Host: host}).Hostname())
	})
}

// belongs reports whether an address is one the crawl reads.
func (r *crawl) belongs(u *url.URL) bool {
	if isFile(u) || !r.chosen(u) {
		return false
	}
	if r.external(u) {
		return r.ExternalLinks
	}
	return r.Scope != ScopePath || r.below(u)
}

// below reports whether an address is the start's or below it.
func (r *crawl) below(u *url.URL) bool {
	top := strings.TrimSuffix(strings.TrimSuffix(r.start.EscapedPath(), "/index.html"), "/")
	path := u.EscapedPath()
	return top == "" || path == top || strings.HasPrefix(path, top+"/")
}

// A get makes a request of a crawl's own.
type get func(ctx context.Context, u *url.URL) (*fetch.Response, error)

// get asks once, by the ways out of the crawl's pages.
func (r *crawl) get(ctx context.Context, u *url.URL) (resp *fetch.Response, err error) {
	_, err = r.Client.Through(ctx, u.Hostname(), r.Page.Proxy, func(way string, _ int) error {
		by, err := r.Client.By(way, "")
		if err != nil {
			return err
		}
		resp, err = by.Get(ctx, fetch.Request{URL: u})
		return err
	})
	return resp, err
}

// patiently asks as often as the crawl would for a page.
func (r *crawl) patiently(ctx context.Context, u *url.URL) (resp *fetch.Response, err error) {
	err = r.again(ctx, u.Hostname(), func() (err error) {
		resp, err = r.get(ctx, u)
		return err
	})
	return resp, err
}

// robotsOf reads a host's robots.txt. A host without one allows everything. One that
// fails to answer may well have rules, and is an error.
func robotsOf(ctx context.Context, u *url.URL, get get) (*Robots, error) {
	resp, err := get(ctx, &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/robots.txt"})
	if err == nil {
		return ParseRobots(string(resp.Body), Agent), nil
	}
	if f := failure.Of(err); f != nil && f.Status >= 400 && f.Status < 500 && f.Code != failure.RateLimited {
		return &Robots{}, nil
	}
	return nil, err
}

// unknown is the failure of the pages of a host whose robots.txt could not be read.
func unknown(u *url.URL, why error) error {
	f := failure.New(failure.Robots, "the robots.txt of %s could not be read, so its rules are not known: %w", u.Host, why)
	if of := failure.Of(why); of != nil {
		f.RetryAt = of.RetryAt
	}
	return f
}
