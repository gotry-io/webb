package monitors

import (
	"context"
	"errors"
	"time"

	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/store"
)

// MaxFed is how many changes a feed holds at most, if they are not too large together.
const MaxFed = 500

// Feed is what people are told of, by one monitor or, when it is empty, by all, as an Atom
// feed.
func (r *Runner) Feed(ctx context.Context, monitor string) ([]byte, error) {
	found, more, err := r.store.Latest(ctx, monitor, MaxFed, maxMessage)
	if err != nil {
		return nil, err
	}
	feed := notify.Feed{Store: r.store.ID(), Monitor: monitor, More: more}
	zones := map[string]*time.Location{}
	for _, c := range found {
		if zones[c.Monitor] == nil {
			m, err := r.store.Monitor(ctx, c.Monitor)
			if errors.Is(err, store.ErrNotFound) {
				continue // it was deleted just now, with its changes
			}
			if err != nil {
				return nil, err
			}
			def, err := read(m.Definition)
			if err != nil {
				return nil, err
			}
			zones[c.Monitor] = def.zone
		}
		said := r.said(c, zones[c.Monitor])
		if err := inWords(&said); err != nil {
			return nil, err
		}
		feed.Entries = append(feed.Entries, notify.Message{Monitor: c.Monitor, Changes: []notify.Change{said}})
	}
	return feed.Atom()
}
