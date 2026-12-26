package condition

import (
	"context"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
)

// A side is what a page said at one time.
type side struct {
	compare.Content
	read  bool
	lines []string
}

// text is that of the page, line by line, as a reader sees it, as far as there is time.
func (s *side) text(ctx context.Context) []string {
	if s.read {
		return s.lines
	}
	s.read = true
	for line := range content.Lines(s.Markdown) {
		if ctx.Err() != nil {
			break
		}
		if line.Seen != "" {
			s.lines = append(s.lines, line.Seen)
		}
	}
	return s.lines
}
