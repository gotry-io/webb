package clock

import (
	"context"
	"sync"
	"time"
)

// A Bell wakes all who wait for something new. The zero Bell can be used.
type Bell struct {
	mu   sync.Mutex
	next chan struct{} // closed when it rings
}

// Next is closed when the bell rings next. Who takes it before looking whether there is
// something new misses nothing.
func (b *Bell) Next() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.next == nil {
		b.next = make(chan struct{})
	}
	return b.next
}

// Ring wakes those who wait.
func (b *Bell) Ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.next != nil {
		close(b.next)
		b.next = nil
	}
}

// Await waits until a bell's Next is closed, but no longer than d or until ctx ends.
func Await(ctx context.Context, c Clock, next <-chan struct{}, d time.Duration) {
	nap, wake := context.WithCancel(ctx)
	defer wake()
	go func() {
		select {
		case <-next:
			wake()
		case <-nap.Done():
		}
	}()
	c.Sleep(nap, d)
}
