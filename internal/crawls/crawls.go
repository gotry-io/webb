// Package crawls runs crawls on a server (docs/design/crawling.md, On a server): each
// goes on after a restart, and can be cancelled.
package crawls

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	maxRunning = 10
	maxTaken   = 1000 // crawls that have not ended
	maxPages   = 50   // read at a time by all crawls together
	maxListed  = 10_000
	// Kept is how long a crawl can be read after it ended.
	Kept = 24 * time.Hour
)

var (
	// ErrTooMany is returned when the server has as many unfinished crawls as it takes.
	ErrTooMany = errors.New("the server has as many unfinished crawls as it takes")
	// ErrEnded is returned when a crawl to cancel has ended.
	ErrEnded = errors.New("the crawl has ended")
)

// A Runner runs crawls.
type Runner struct {
	store   *store.Store
	crawler site.Crawler
	log     *slog.Logger

	ctx  context.Context // ends when the server stops
	stop context.CancelFunc
	busy sync.WaitGroup

	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// Start returns a Runner, and goes on with the crawls that have not ended.
func Start(s *store.Store, c site.Crawler, log *slog.Logger) *Runner {
	r := &Runner{store: s, crawler: c, log: log, running: map[string]context.CancelFunc{}}
	r.crawler.Reader = &shared{reader: c.Reader, slots: make(chan struct{}, maxPages)}
	r.ctx, r.stop = context.WithCancel(context.Background())
	r.busy.Go(r.expire)
	r.next()
	return r
}

// Close stops the crawls, which go on when a Runner is started on the same store.
func (r *Runner) Close() {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	r.busy.Wait()
}

// shared is a reader that all crawls together read a bounded number of pages with.
type shared struct {
	reader site.Reader
	slots  chan struct{}
}

func (s *shared) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.slots }()
	return s.reader.Read(ctx, at, o)
}

// expire deletes the crawls that ended long ago, every so often.
func (r *Runner) expire() {
	clock := r.crawler.Client.Clock()
	for {
		if err := r.store.Expire(r.ctx, clock.Now().Add(-Kept)); err != nil && r.ctx.Err() == nil {
			r.log.Error("deleting expired crawls failed", "error", err)
		}
		if clock.Sleep(r.ctx, 10*time.Minute) != nil {
			return
		}
	}
}

// Site adds a crawl of the site at an address, with options that were compiled.
func (r *Runner) Site(ctx context.Context, start *url.URL, o site.Options) (*store.Crawl, error) {
	if err := r.crawler.Client.Allowed(start); err != nil {
		return nil, err
	}
	options, err := wire.Write(o)
	if err != nil {
		return nil, err
	}
	return r.add(ctx, &store.Crawl{URL: start.String(), Options: options}, nil)
}

// List adds a crawl of the pages at the addresses, with options that were compiled. An
// address that is none becomes a page that could not be read.
func (r *Runner) List(ctx context.Context, addresses []string, o site.Reading) (*store.Crawl, error) {
	if len(addresses) == 0 || len(addresses) > maxListed {
		return nil, failure.New(failure.InvalidRequest, "urls: a crawl reads 1 to %d listed pages, not %d", maxListed, len(addresses))
	}
	var pages []site.Target
	seen := map[string]bool{}
	for _, at := range addresses {
		if at = strings.TrimSpace(at); !seen[at] {
			seen[at] = true
			pages = append(pages, site.Target{URL: at})
		}
	}
	options, err := wire.Write(o)
	if err != nil {
		return nil, err
	}
	return r.add(ctx, &store.Crawl{Options: options}, pages)
}

func (r *Runner) add(ctx context.Context, c *store.Crawl, pages []site.Target) (*store.Crawl, error) {
	if n, err := r.store.CountRunning(ctx); err != nil {
		return nil, err
	} else if n >= maxTaken {
		return nil, ErrTooMany
	}
	c.ID = uuid.NewV7().String()
	if err := r.store.AddCrawl(ctx, c, pages); err != nil {
		return nil, err
	}
	r.next()
	return c, nil
}

// next starts the oldest crawls that have not ended, as many as may run.
func (r *Runner) next() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || len(r.running) >= maxRunning {
		return
	}
	crawls, err := r.store.Running(r.ctx, maxRunning)
	if err != nil {
		r.log.Error("reading the crawls failed", "error", err)
		return
	}
	for _, c := range crawls {
		if r.running[c.ID] != nil || len(r.running) >= maxRunning {
			continue
		}
		ctx, cancel := context.WithCancel(r.ctx)
		r.running[c.ID] = cancel
		r.busy.Go(func() { r.run(ctx, c) })
	}
}

// run runs a crawl to its end, or until it is cancelled or the server stops.
func (r *Runner) run(ctx context.Context, c *store.Crawl) {
	log := r.log.With("crawl", c.ID)
	log.Info("crawl started")
	err := r.read(ctx, c)
	if r.ctx.Err() != nil {
		return
	}
	if ctx.Err() == nil {
		state := store.Completed
		if err != nil {
			state = store.Failed
		}
		if _, end := r.store.Finish(r.ctx, c.ID, state, err); end != nil {
			// What cannot be stored cannot go on either. It keeps its place, so that it is
			// not started again and again, and goes on at the server's next start.
			log.Error("storing the crawl failed", "error", errors.Join(err, end))
			return
		}
	}
	r.ended(log, c)
	r.mu.Lock()
	r.running[c.ID]()
	delete(r.running, c.ID)
	r.mu.Unlock()
	r.next()
}

func (r *Runner) ended(log *slog.Logger, c *store.Crawl) {
	end, err := r.store.Crawl(r.ctx, c.ID)
	if err != nil {
		log.Error("reading the crawl failed", "error", err)
		return
	}
	log = log.With("state", end.State, "read", end.Read, "failed", end.Failed, "left", end.Left, "took", end.Ended.Sub(end.Created))
	if end.Failure != nil {
		log = log.With("code", end.Failure.Code)
	}
	log.Info("crawl ended")
}

func (r *Runner) read(ctx context.Context, c *store.Crawl) (err error) {
	// What a site breaks ends with its crawl.
	defer func() {
		if p := recover(); p != nil {
			err = failure.New(failure.Internal, "webb failed on this site: %v", p)
		}
	}()
	from, err := r.store.Progress(ctx, c)
	if err != nil {
		return err
	}
	if c.URL == "" {
		o := site.ListDefaults()
		if err := wire.Read(c.Options, &o); err != nil {
			return err
		}
		if err := o.Compile(); err != nil {
			return err
		}
		return r.crawler.List(ctx, from.Waiting, o, r.store.Log(c.ID))
	}
	o := site.Defaults()
	if err := wire.Read(c.Options, &o); err != nil {
		return err
	}
	if err := o.Compile(); err != nil {
		return err
	}
	start, err := address.Parse(c.URL)
	if err != nil {
		return err
	}
	return r.crawler.Crawl(ctx, start, o, from, r.store.Log(c.ID))
}

// Cancel ends a crawl that has not ended.
func (r *Runner) Cancel(ctx context.Context, id string) error {
	if _, err := r.store.Crawl(ctx, id); err != nil {
		return err
	}
	ended, err := r.store.Finish(ctx, id, store.Cancelled, nil)
	if err != nil {
		return err
	}
	if !ended {
		return ErrEnded
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel := r.running[id]; cancel != nil {
		cancel()
	}
	return nil
}
