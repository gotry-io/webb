package browser

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// A page that somebody waits for is not behind all those of the crawls and the monitors, and
// many such pages do not keep these from being read.
func TestThePagesThatWaitTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(Options{Pages: 1})
		first, err := b.Turn(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var opened []string
		var all sync.WaitGroup
		wait := func(ctx context.Context, name string, batch bool) {
			all.Go(func() {
				done, err := b.Turn(ctx, batch)
				if err != nil {
					name += ": " + string(failure.Of(err).Code)
				}
				mu.Lock()
				opened = append(opened, name)
				mu.Unlock()
				if err == nil {
					time.Sleep(time.Second)
					done()
				}
			})
			synctest.Wait()
		}
		for i := range 5 {
			wait(t.Context(), fmt.Sprint("batch-", i), true)
		}
		short, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		wait(short, "short", false)
		for i := range 2 {
			wait(t.Context(), fmt.Sprint("awaited-", i), false)
		}
		time.Sleep(2 * time.Second)
		first()
		all.Wait()
		if want := []string{"short: timeout", "awaited-0", "batch-0", "awaited-1", "batch-1", "batch-2", "batch-3", "batch-4"}; !slices.Equal(opened, want) {
			t.Errorf("opened %q, want %q", opened, want)
		}
		if done, _ := b.Spare(); done == nil {
			t.Error("no place is free when all have ended")
		}
	})
}
