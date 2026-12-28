package monitors

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gotry-io/webb/internal/clock"
)

// Whoever writes a thousand monitors has them read for the first time while those that were
// there before are read on time.
func TestWhatWasWrittenLeavesRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		var mu sync.Mutex // guards the two below
		waiting := map[string]job{}
		var started []string
		end := make(chan struct{}) // ends one of the written
		add := func(name string, due time.Time, givesWay bool) {
			waiting[name] = job{name, due, func(ctx context.Context) {
				mu.Lock()
				started = append(started, name)
				mu.Unlock()
				if givesWay {
					select {
					case <-end:
					case <-ctx.Done():
					}
				}
				mu.Lock()
				delete(waiting, name)
				mu.Unlock()
			}, givesWay}
		}
		for i := range 30 {
			add(fmt.Sprintf("written-%02d", i), now, true)
		}
		add("news-1", now.Add(time.Minute), false)
		add("news-2", now.Add(2*time.Minute), false)
		// want has these started once everything has come to rest.
		want := func(when string, n int, last ...string) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if len(started) != n || !slices.Equal(started[n-len(last):], last) {
				t.Errorf("%s: %d started, want %d with %q at the end: %q", when, len(started), n, last, started)
			}
		}
		ctx, stop := context.WithCancel(t.Context())
		q := newQueue(ctx, clock.System{}, slog.New(slog.DiscardHandler), 10, func(context.Context, int) ([]job, error) {
			mu.Lock()
			defer mu.Unlock()
			var jobs []job
			for _, j := range waiting {
				jobs = append(jobs, j)
			}
			slices.SortFunc(jobs, func(a, b job) int {
				if c := a.due.Compare(b.due); c != 0 {
					return c
				}
				return strings.Compare(a.name, b.name)
			})
			return jobs, nil
		})
		go q.run()
		want("at first", 8)
		time.Sleep(3 * time.Minute)
		want("what came due behind the written", 10, "news-1", "news-2")
		end <- struct{}{}
		want("one of the written has ended", 11)
		stop()
		q.busy.Wait()
	})
}
