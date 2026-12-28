package monitors

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

// Comparing a large page takes as much memory as reading it, and a picture some of it, so
// those of all monitors are compared one at a time, and the others beside them.
func TestLargePagesAreComparedInTurn(t *testing.T) {
	r := &Runner{large: make(chan struct{}, 1)}
	compares := func(ctx context.Context, text string, picture *scrape.Picture) error {
		held, err := written(compare.Hold(compare.Content{Markdown: text}))
		if err != nil {
			t.Fatal(err)
		}
		c := &check{Runner: r, ctx: ctx, def: &Definition{}}
		_, _, err = c.compared(&store.Watched{Held: held}, nil, &scrape.Page{Document: scrape.Document{Markdown: &text}, Picture: picture}, "")
		return err
	}
	large := strings.Repeat("a", content.LargeBytes)
	r.large <- struct{}{}
	if err := compares(t.Context(), "a", nil); err != nil {
		t.Errorf("a small page: %v", err)
	}
	brief, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := compares(brief, large, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a large page beside another: %v", err)
	}
	if err := compares(brief, "a", &scrape.Picture{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a picture beside a large page: %v", err)
	}
	<-r.large
	for range 2 {
		if err := compares(t.Context(), large, nil); err != nil {
			t.Errorf("a large page in its turn: %v", err)
		}
	}
}
