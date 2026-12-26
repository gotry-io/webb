package monitors

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/store"
)

// Comparing a large page takes as much memory as reading it, so those of all monitors are
// compared one at a time, and the others beside them.
func TestLargePagesAreComparedInTurn(t *testing.T) {
	r := &Runner{large: make(chan struct{}, 1)}
	compares := func(ctx context.Context, text string) error {
		held, err := written(compare.Hold(compare.Content{Markdown: text}))
		if err != nil {
			t.Fatal(err)
		}
		c := &check{Runner: r, ctx: ctx, def: &Definition{}}
		_, err = c.compared(&store.Watched{Held: held}, nil, compare.Content{Markdown: text})
		return err
	}
	large := strings.Repeat("a", content.LargeBytes)
	r.large <- struct{}{}
	if err := compares(t.Context(), "a"); err != nil {
		t.Errorf("a small page: %v", err)
	}
	brief, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := compares(brief, large); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a large page beside another: %v", err)
	}
	<-r.large
	for range 2 {
		if err := compares(t.Context(), large); err != nil {
			t.Errorf("a large page in its turn: %v", err)
		}
	}
}
