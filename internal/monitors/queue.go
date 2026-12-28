package monitors

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
)

const (
	// atMost is how long a queue sleeps.
	atMost = time.Hour
	// aPause is before what could not be stored is tried again.
	aPause = time.Minute
	// kept are the places that jobs which give way leave to others.
	kept = 2
)

// A job is something that is due at a time. No two of one name run at a time.
type job struct {
	name string
	due  time.Time
	run  func(ctx context.Context)
	// givesWay is one of many that can come at once and take long. They leave a few places
	// to the others, which would wait for the last of them otherwise.
	givesWay bool
}

// A queue runs jobs when they are due, a number of them at a time. Its jobs are in the
// store, and so are there after a restart.
type queue struct {
	clock clock.Clock
	log   *slog.Logger
	most  int
	// first are the jobs that are due first, at most so many, those that run included.
	first func(ctx context.Context, most int) ([]job, error)

	ctx  context.Context // ends when the server stops
	busy sync.WaitGroup

	mu      sync.Mutex
	running map[string]*running
	wake    context.CancelFunc // ends its sleep
}

type running struct {
	cancel   context.CancelFunc
	done     chan struct{}
	givesWay bool
}

func newQueue(ctx context.Context, c clock.Clock, log *slog.Logger, most int, first func(context.Context, int) ([]job, error)) *queue {
	return &queue{clock: c, log: log, most: most, first: first, ctx: ctx, running: map[string]*running{}, wake: func() {}}
}

// run runs jobs until the server stops.
func (q *queue) run() {
	for q.ctx.Err() == nil {
		nap, wake := context.WithCancel(q.ctx)
		q.mu.Lock()
		q.wake = wake
		wait := q.next()
		q.mu.Unlock()
		q.clock.Sleep(nap, wait)
		wake()
	}
}

// next starts the jobs that are due, and returns how long there will be none unless the
// queue is woken. q.mu is held.
func (q *queue) next() time.Duration {
	// Those that run are due still, and may be all that come first.
	jobs, err := q.first(q.ctx, 2*q.most)
	if err != nil {
		if q.ctx.Err() == nil {
			q.log.Error("reading what is due failed", "error", err)
		}
		return aPause
	}
	now := q.clock.Now()
	for _, j := range jobs {
		if q.running[j.name] != nil {
			continue
		}
		if j.due.After(now) {
			return min(j.due.Sub(now), atMost)
		}
		if len(q.running) >= q.most {
			break
		}
		if j.givesWay && q.givingWay() >= q.most-kept {
			continue
		}
		q.start(j)
	}
	return atMost
}

// givingWay are the jobs that run and leave places to others.
func (q *queue) givingWay() (n int) {
	for _, r := range q.running {
		if r.givesWay {
			n++
		}
	}
	return n
}

func (q *queue) start(j job) {
	ctx, cancel := context.WithCancel(q.ctx)
	r := &running{cancel, make(chan struct{}), j.givesWay}
	q.running[j.name] = r
	q.busy.Go(func() {
		j.run(ctx)
		cancel()
		q.mu.Lock()
		defer q.mu.Unlock()
		delete(q.running, j.name)
		close(r.done)
		q.wake()
	})
}

// still does something while no job of a name runs: one that does is interrupted, and
// runs again when it is still due.
func (q *queue) still(ctx context.Context, name string, do func() error) error {
	for {
		q.mu.Lock()
		r := q.running[name]
		if r == nil {
			defer q.mu.Unlock()
			defer q.wake()
			return do()
		}
		r.cancel()
		q.mu.Unlock()
		select {
		case <-r.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (q *queue) runs(name string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.running[name] != nil
}

// look has the queue see whether something else is due.
func (q *queue) look() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.wake()
}
