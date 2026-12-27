// Package clock is the one place that reads the current time. Everything that needs
// the time takes a Clock, so tests control it.
package clock

import (
	"context"
	"sync"
	"time"
)

// A Clock tells the current time, always in UTC, and waits.
type Clock interface {
	Now() time.Time
	// Sleep waits for d, or until ctx ends, and then returns ctx's error.
	Sleep(ctx context.Context, d time.Duration) error
	// Later calls f by itself once d has gone by, unless it is stopped before.
	Later(d time.Duration, f func()) (stop func())
}

// System is the wall clock.
type System struct{}

// Now returns the current time in UTC.
func (System) Now() time.Time { return time.Now().UTC() }

// Sleep waits on a timer.
func (System) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Later waits on a timer.
func (System) Later(d time.Duration, f func()) (stop func()) {
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

// Fake is a clock that moves only when told to.
type Fake struct {
	mu    sync.Mutex
	now   time.Time
	later map[*alarm]bool
}

// An alarm is what is called at a time.
type alarm struct {
	at time.Time
	f  func()
}

// NewFake returns a fake clock set to t.
func NewFake(t time.Time) *Fake { return &Fake{now: t.UTC()} }

// Now returns the fake's current time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Sleep moves the fake's time forward by d at once.
func (f *Fake) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d > 0 {
		f.Advance(d)
	}
	return nil
}

// Later calls do once the fake's time has moved forward by d.
func (f *Fake) Later(d time.Duration, do func()) (stop func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := &alarm{f.now.Add(d), do}
	if f.later == nil {
		f.later = map[*alarm]bool{}
	}
	f.later[a] = true
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.later, a)
	}
}

// Advance moves the fake's time forward by d.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	for a := range f.later {
		if !a.at.After(f.now) {
			delete(f.later, a)
			go a.f()
		}
	}
}
