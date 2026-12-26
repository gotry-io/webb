package monitors

import (
	"context"
	"sync"
	"time"
)

// A bell wakes all who wait for something new.
type bell struct {
	mu  sync.Mutex
	new chan struct{} // closed when it rings
}

func (b *bell) next() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.new == nil {
		b.new = make(chan struct{})
	}
	return b.new
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.new != nil {
		close(b.new)
		b.new = nil
	}
}

// News is closed when the next change is found.
func (r *Runner) News() <-chan struct{} { return r.found.next() }

// Await waits for news, but no longer than d or until ctx ends.
func (r *Runner) Await(ctx context.Context, news <-chan struct{}, d time.Duration) {
	nap, wake := context.WithCancel(ctx)
	defer wake()
	go func() {
		select {
		case <-news:
			wake()
		case <-nap.Done():
		}
	}()
	r.clock.Sleep(nap, d)
}
