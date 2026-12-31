package fetch

import (
	"context"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
)

// Waited is how long a page stood in line, for the turns of the hosts that it asks or for
// anything else that webb does for one page after the other. That is webb's own doing, and
// nothing of the site's. The methods of nil count nothing.
type Waited struct {
	clock clock.Clock

	mu    sync.Mutex
	lines int           // that it stands in
	since time.Time     // when it came to stand in the first of them
	until time.Duration // what it had waited by then
	turns int           // to ask a host, that it got
}

// NewWaited is of a page that has not waited yet.
func NewWaited(c clock.Clock) *Waited { return &Waited{clock: c} }

type waitedKey struct{}

// In returns a context whose requests count their waits here.
func (w *Waited) In(ctx context.Context) context.Context {
	return context.WithValue(ctx, waitedKey{}, w)
}

func waitedIn(ctx context.Context) *Waited {
	w, _ := ctx.Value(waitedKey{}).(*Waited)
	return w
}

// Stands is called when the page gets in line. What it returns is called when it leaves that.
func (w *Waited) Stands() (leaves func()) {
	if w == nil {
		return func() {}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lines == 0 {
		w.since = w.clock.Now()
	}
	w.lines++
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.lines--; w.lines == 0 {
			w.until += w.clock.Now().Sub(w.since)
		}
	}
}

// Time is how long it has waited. That it stood in two lines at once counts once.
func (w *Waited) Time() time.Duration {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lines > 0 {
		return w.until + w.clock.Now().Sub(w.since)
	}
	return w.until
}

// Turns is how many turns it got to ask a host.
func (w *Waited) Turns() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.turns
}

func (w *Waited) took() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.turns++
}
