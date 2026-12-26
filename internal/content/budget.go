package content

import (
	"context"

	"github.com/gotry-io/webb/internal/failure"
)

// MaxBuilt is how many bytes may be built of one page: the addresses of its links in full,
// what they say, its HTML, its Markdown, and what fills up its tables.
const MaxBuilt = 64 << 20

// A Budget is what may still be built of a page, however small the page is that asks for
// it, and the time there is for it (docs/design/reading.md, Limits). What builds takes from
// it before it builds, and stops when it is refused. The reason stays in the budget.
type Budget struct {
	ctx  context.Context
	most int
	left int
	err  error
}

// NewBudget is one of so many bytes, a number of whole megabytes, that ends with ctx.
func NewBudget(ctx context.Context, bytes int) *Budget {
	return &Budget{ctx: ctx, most: bytes, left: bytes}
}

// Take takes so many bytes, and reports whether they were there and time is left.
func (b *Budget) Take(bytes int) bool {
	if b.has(bytes) {
		b.left -= bytes
		if b.most-b.left > LargeBytes {
			b.err = Turn(b.ctx)
		}
	}
	return b.err == nil
}

// Goes reports whether time is left. What takes long and builds little asks it now and
// then.
func (b *Budget) Goes() bool { return b.has(0) }

func (b *Budget) has(bytes int) bool {
	switch {
	case b.err != nil:
	case b.ctx.Err() != nil:
		b.err = failure.New(failure.Timeout, "taking the page apart took longer than allowed")
	case bytes > b.left:
		b.err = failure.New(failure.TooLarge, "the page becomes larger than %d MB when it is written out", b.most>>20)
	}
	return b.err == nil
}

// Err is why the budget refused, nil while it did not.
func (b *Budget) Err() error { return b.err }
