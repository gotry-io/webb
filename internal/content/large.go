package content

import (
	"context"

	"github.com/gotry-io/webb/internal/failure"
)

// What makes a page a large one: more elements, texts and attributes, or more bytes
// that were sent, unpacked or written. No page for people is near it (docs/design/reading.md, Limits).
const (
	LargeNodes = 100_000
	LargeBytes = 4 << 20
)

// Large has large pages taken apart one at a time, since each takes several hundred MB.
// The others are read beside it.
type Large struct{ slot chan struct{} }

// NewLarge is for all pages of a process.
func NewLarge() *Large { return &Large{make(chan struct{}, 1)} }

type turnKey struct{}

type turn struct {
	slot chan struct{}
	has  bool
}

// Begin is called before a page is taken apart with the context it returns, by one
// goroutine, and end once nothing is needed of the page but what was made of it.
func (l *Large) Begin(ctx context.Context) (page context.Context, end func()) {
	t := &turn{slot: l.slot}
	return context.WithValue(ctx, turnKey{}, t), func() {
		if t.has {
			t.has = false
			<-t.slot
		}
	}
}

// Turn waits for the turn of a page that turns out to be large, for as long as the page
// has time.
func Turn(ctx context.Context) error {
	t, _ := ctx.Value(turnKey{}).(*turn)
	if t == nil || t.has {
		return nil
	}
	select {
	case t.slot <- struct{}{}:
		t.has = true
		return nil
	case <-ctx.Done():
		return failure.New(failure.Timeout, "the page is a large one, and those before it took longer than it has time")
	}
}
