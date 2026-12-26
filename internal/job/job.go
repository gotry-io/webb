// Package job runs crawls and batches on a server (docs/design/crawling.md, On a
// server): each goes on after a restart, and can be cancelled.
package job

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"sync"
	"time"
	"uuid"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

const (
	maxRunning = 10
	// MaxUnfinished is how many jobs that have not ended the server takes.
	MaxUnfinished = 1000
	maxPages      = 50 // read at a time by all jobs together
	maxURLs       = 10_000
	// Kept is how long a job can be read after it ended.
	Kept = 24 * time.Hour
)

var (
	// ErrTooMany is returned when the server has as many unfinished jobs as it takes.
	ErrTooMany = errors.New("the server has as many unfinished jobs as it takes")
	// ErrEnded is returned when a job to cancel has ended.
	ErrEnded = errors.New("the job has ended")
)

// A Runner runs jobs.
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

// Start returns a Runner, and goes on with the jobs that have not ended.
func Start(s *store.Store, c site.Crawler, log *slog.Logger) *Runner {
	r := &Runner{store: s, crawler: c, log: log, running: map[string]context.CancelFunc{}}
	r.crawler.Reader = &shared{reader: c.Reader, slots: make(chan struct{}, maxPages)}
	r.ctx, r.stop = context.WithCancel(context.Background())
	r.busy.Go(r.expire)
	r.next()
	return r
}

// Close stops the jobs, which go on when a Runner is started on the same store.
func (r *Runner) Close() {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	r.busy.Wait()
}

// shared is a reader whose pages all jobs read a bounded number of at a time.
type shared struct {
	reader site.Reader
	slots  chan struct{}
}

func (s *shared) Read(ctx context.Context, u *url.URL, o scrape.Options) (*scrape.Page, error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.slots }()
	return s.reader.Read(ctx, u, o)
}

// expire deletes the jobs that ended long ago, every so often.
func (r *Runner) expire() {
	clock := r.crawler.Client.Clock()
	for {
		if err := r.store.Expire(r.ctx, clock.Now().Add(-Kept)); err != nil && r.ctx.Err() == nil {
			r.log.Error("deleting expired jobs failed", "error", err)
		}
		if clock.Sleep(r.ctx, 10*time.Minute) != nil {
			return
		}
	}
}

// Crawl adds a crawl from its request, in the API's JSON.
func (r *Runner) Crawl(ctx context.Context, request scrape.Fields) (*store.Job, error) {
	start, _, stored, err := crawlOf(request)
	if err != nil {
		return nil, err
	}
	u, err := address.Parse(start)
	if err != nil {
		return nil, err
	}
	if err := r.crawler.Client.Allowed(u); err != nil {
		return nil, err
	}
	j := &store.Job{Kind: store.Crawl, URL: u.String(), Request: stored.request, Most: stored.most}
	return j, r.add(ctx, j, nil)
}

// Batch adds a batch from its request, in the API's JSON. invalid are those of its
// addresses that are none, when the request says to go on without them.
func (r *Runner) Batch(ctx context.Context, request scrape.Fields) (j *store.Job, invalid []string, err error) {
	var texts []string
	ignore := false
	if err := request.Take("urls", &texts); err != nil {
		return nil, nil, err
	}
	if err := request.Take("ignoreInvalidURLs", &ignore); err != nil {
		return nil, nil, err
	}
	_, stored, err := batchOf(request)
	if err != nil {
		return nil, nil, err
	}
	if len(texts) == 0 || len(texts) > maxURLs {
		return nil, nil, failure.New(failure.InvalidRequest, "urls: a batch reads 1 to %d addresses, not %d", maxURLs, len(texts))
	}
	var targets []site.Target
	seen := map[string]bool{}
	for _, text := range texts {
		u, err := address.Parse(text)
		if err == nil {
			err = r.crawler.Client.Allowed(u)
		}
		switch {
		case err == nil && !seen[u.String()]:
			seen[u.String()] = true
			targets = append(targets, site.Target{URL: u.String()})
		case err != nil && ignore:
			invalid = append(invalid, text)
		case err != nil:
			return nil, nil, err
		}
	}
	if len(targets) == 0 {
		return nil, nil, failure.New(failure.InvalidRequest, "urls: none of them is an address webb can read")
	}
	j = &store.Job{Kind: store.Batch, Request: stored.request, Most: len(targets)}
	return j, invalid, r.add(ctx, j, targets)
}

// stored is what is kept of a request.
type stored struct {
	request json.RawMessage
	most    int
}

// crawlOf reads a crawl's request.
func crawlOf(f scrape.Fields) (start string, o site.Options, kept stored, err error) {
	if err = f.Take("url", &start); err != nil {
		return
	}
	if kept.request, err = json.Marshal(f); err != nil {
		return
	}
	if o, err = site.TakeOptions(f); err != nil {
		return
	}
	// webb reads each page once in any case.
	if err = f.Rest(map[string]bool{"origin": true, "integration": true, "deduplicateSimilarURLs": true}); err != nil {
		return
	}
	err = o.Compile()
	kept.most = o.Limit
	return
}

// batchOf reads a batch's request, without its addresses.
func batchOf(f scrape.Fields) (o site.Options, kept stored, err error) {
	if kept.request, err = json.Marshal(f); err != nil {
		return
	}
	o = site.Defaults()
	if err = f.Take("maxConcurrency", &o.Concurrency); err != nil {
		return
	}
	if o.Page, err = f.TakeOptions(); err != nil {
		return
	}
	if err = f.Rest(nil); err != nil {
		return
	}
	err = o.Compile()
	return
}

func (r *Runner) add(ctx context.Context, j *store.Job, targets []site.Target) error {
	if n, err := r.store.CountUnfinished(ctx); err != nil {
		return err
	} else if n >= MaxUnfinished {
		return ErrTooMany
	}
	j.ID = uuid.NewV7().String()
	if err := r.store.AddJob(ctx, j, targets); err != nil {
		return err
	}
	r.next()
	return nil
}

// next starts the oldest jobs that have not ended, as many as may run.
func (r *Runner) next() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || len(r.running) >= maxRunning {
		return
	}
	jobs, err := r.store.Unfinished(r.ctx, maxRunning)
	if err != nil {
		r.log.Error("reading the jobs failed", "error", err)
		return
	}
	for _, j := range jobs {
		if r.running[j.ID] != nil || len(r.running) >= maxRunning {
			continue
		}
		ctx, cancel := context.WithCancel(r.ctx)
		r.running[j.ID] = cancel
		r.busy.Go(func() { r.run(ctx, j) })
	}
}

// run runs a job to its end, or until it is cancelled or the server stops.
func (r *Runner) run(ctx context.Context, j *store.Job) {
	log := r.log.With("job", j.ID, "kind", j.Kind)
	log.Info("job started")
	err := r.read(ctx, j)
	if r.ctx.Err() != nil {
		return
	}
	if ctx.Err() == nil {
		state := store.Completed
		if err != nil {
			state = store.Failed
		}
		if _, end := r.store.Finish(r.ctx, j.ID, state, err); end != nil {
			// What cannot be stored cannot go on either. It keeps its place, so that it is
			// not started again and again, and goes on at the server's next start.
			log.Error("storing the job failed", "error", errors.Join(err, end))
			return
		}
	}
	r.ended(log, j)
	r.mu.Lock()
	r.running[j.ID]()
	delete(r.running, j.ID)
	r.mu.Unlock()
	r.next()
}

func (r *Runner) ended(log *slog.Logger, j *store.Job) {
	end, err := r.store.Job(r.ctx, j.Kind, j.ID)
	if err != nil {
		log.Error("reading the job failed", "error", err)
		return
	}
	log = log.With("state", end.State, "pages", end.Pages, "failed", end.Failed, "took", end.Finished.Sub(end.Created))
	if end.Failure != nil {
		log = log.With("code", end.Failure.Code)
	}
	log.Info("job ended")
}

func (r *Runner) read(ctx context.Context, j *store.Job) (err error) {
	// What a site breaks ends with its job.
	defer func() {
		if p := recover(); p != nil {
			err = failure.New(failure.Internal, "webb failed on this site: %v", p)
		}
	}()
	f, err := scrape.ParseFields(j.Request)
	if err != nil {
		return err
	}
	from, err := r.store.Progress(ctx, j)
	if err != nil {
		return err
	}
	if j.Kind == store.Batch {
		o, _, err := batchOf(f)
		if err != nil {
			return err
		}
		return r.crawler.List(ctx, from.Waiting, o, r.store.Log(j.ID))
	}
	_, o, _, err := crawlOf(f)
	if err != nil {
		return err
	}
	start, err := address.Parse(j.URL)
	if err != nil {
		return err
	}
	return r.crawler.Crawl(ctx, start, o, from, r.store.Log(j.ID))
}

// Cancel ends a job that has not ended.
func (r *Runner) Cancel(ctx context.Context, kind store.Kind, id string) error {
	if _, err := r.store.Job(ctx, kind, id); err != nil {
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
