// Package crawls runs crawls on a server (docs/design/crawling.md, On a server): each
// goes on after a restart, can be cancelled, and is told of when it has ended.
package crawls

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	maxRunning = 10
	maxTaken   = 1000 // crawls that have not ended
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
	named   notify.Named
	sender  Sender
	log     *slog.Logger
	clock   clock.Clock
	over    clock.Bell // rings when a crawl has ended
	news    clock.Bell // rings then, and with each page that was read

	ctx  context.Context // ends when the server stops
	stop context.CancelFunc
	busy sync.WaitGroup

	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// Start returns a Runner, and goes on with the crawls that have not ended. named are the
// destinations a crawl can name.
func Start(s *store.Store, c site.Crawler, named notify.Named, to Sender, log *slog.Logger) *Runner {
	r := newRunner(s, c, named, to, log)
	r.busy.Go(r.expire)
	r.busy.Go(r.tell)
	r.next()
	return r
}

func newRunner(s *store.Store, c site.Crawler, named notify.Named, to Sender, log *slog.Logger) *Runner {
	r := &Runner{store: s, crawler: c, named: named, sender: to, log: log, clock: c.Client.Clock(), running: map[string]context.CancelFunc{}}
	r.ctx, r.stop = context.WithCancel(context.Background())
	return r
}

// News rings with each page of a crawl that was read, and when one has ended.
func (r *Runner) News() *clock.Bell { return &r.news }

// ring says that a crawl has ended.
func (r *Runner) ring() {
	r.over.Ring()
	r.news.Ring()
}

// A teller is a crawl's log that rings once a page is kept.
type teller struct {
	site.Log
	news *clock.Bell
}

func (t teller) Read(p site.Result) error {
	defer t.news.Ring()
	return t.Log.Read(p)
}

// Close stops the crawls, which go on when a Runner is started on the same store.
func (r *Runner) Close() {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	r.busy.Wait()
}

// expire deletes the crawls that ended long ago, every so often.
func (r *Runner) expire() {
	for {
		if err := r.store.Expire(r.ctx, r.clock.Now().Add(-Kept)); err != nil && r.ctx.Err() == nil {
			r.log.Error("deleting expired crawls failed", "error", err)
		}
		if r.clock.Sleep(r.ctx, 10*time.Minute) != nil {
			return
		}
	}
}

// Add adds a crawl of what a request asks for, which was compiled, and has the
// destinations of a list told when it has ended. An address in its list of pages that is
// none becomes a page that could not be read.
func (r *Runner) Add(ctx context.Context, q *site.Request, tell []string) (*store.Crawl, error) {
	named := q.URLs
	if q.Start != nil {
		named = []string{q.URL}
	}
	if err := r.crawler.Reader.Allows(ctx, q.Page, named...); err != nil {
		return nil, err
	}
	c := &store.Crawl{}
	if q.Page.Asks() && r.crawler.Model == nil {
		return nil, model.None()
	}
	if q.Start != nil {
		if err := r.crawler.Client.Allowed(q.Start); err != nil {
			return nil, err
		}
		c.URL = q.Start.String()
	}
	to, err := r.listeners(tell)
	if err != nil {
		return nil, err
	}
	if n, err := r.store.CountRunning(ctx); err != nil {
		return nil, err
	} else if n >= maxTaken {
		return nil, ErrTooMany
	}
	if c.Options, err = wire.Write(q.Options); err != nil {
		return nil, err
	}
	c.ID = uuid.NewV7().String()
	if err := r.store.AddCrawl(ctx, c, q.Targets(), to...); err != nil {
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
	r.ring()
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
			err = failure.New(failure.Internal, "webb failed on this site: %s", failure.Said(fmt.Sprint(p)))
		}
	}()
	log := teller{r.store.Log(c.ID), &r.news}
	from, err := r.store.Progress(ctx, c)
	if err != nil {
		return err
	}
	o := site.Defaults()
	if err := wire.Read(c.Options, &o); err != nil {
		return err
	}
	if c.URL == "" {
		if err := o.Reading.Compile(); err != nil {
			return err
		}
		return r.crawler.List(ctx, from.Waiting, o.Reading, log)
	}
	if err := o.Compile(); err != nil {
		return err
	}
	start, err := address.Parse(c.URL)
	if err != nil {
		return err
	}
	return r.crawler.Crawl(ctx, start, o, from, log)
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
	r.ring()
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel := r.running[id]; cancel != nil {
		cancel()
	}
	return nil
}
