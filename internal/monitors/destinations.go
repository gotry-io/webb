package monitors

import (
	"context"
	"errors"

	"github.com/gotry-io/webb/internal/notify"
)

// ErrNoDestination is returned for a name that the server has no destination for.
var ErrNoDestination = errors.New("there is no such destination")

// Destinations are those a monitor can name, in the order of their names.
func (r *Runner) Destinations() []notify.Destination { return r.named.All() }

// TestDestination makes one attempt to send a test to the destination of a name. Its error
// is a *notify.Error when it was not taken.
func (r *Runner) TestDestination(ctx context.Context, name string) error {
	to, ok := r.named[name]
	if !ok {
		return ErrNoDestination
	}
	return r.sender.Send(ctx, to, notify.Test(r.clock.Now()))
}
