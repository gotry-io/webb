package monitors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/store"
)

const (
	maxTelling = 10
	// maxMessage is how much of changes one message is made of, in bytes.
	maxMessage = 4 << 20
	// maxText is how much of a difference a person is shown, in characters.
	maxText = 4000
)

// A Sender sends messages, as a notify.Sender does.
type Sender interface {
	Allowed(to notify.Destination) error
	Send(ctx context.Context, to notify.Destination, m notify.Message) error
}

// A name of a destination's job is the monitor's, which holds no space, and its own.
func jobOf(d *store.Destination) string { return d.Monitor + " " + d.ID }

// untold are the destinations that something is to be told, the one that is due first at
// the front.
func (r *Runner) untold(ctx context.Context, most int) ([]job, error) {
	to, err := r.store.Untold(ctx, most)
	var jobs []job
	for _, d := range to {
		jobs = append(jobs, job{jobOf(d), d.Due, func(ctx context.Context) { r.tell(ctx, d) }})
	}
	return jobs, err
}

// tell makes one attempt to tell a destination of the changes it does not know: of the
// first one to a program, and of all to a person.
func (r *Runner) tell(ctx context.Context, d *store.Destination) {
	log := r.log.With("monitor", d.Monitor)
	last, err := r.attempt(ctx, d)
	if ctx.Err() != nil || last == 0 && err == nil {
		return
	}
	why, failed := errors.AsType[*notify.Error](err)
	if err != nil && !failed {
		log.Error("telling of changes failed", "error", err)
		why = &notify.Error{Reason: "webb failed; its log says why"}
	}
	now := r.clock.Now()
	if why == nil {
		d.Change, d.Attempts, d.Due, d.Error = last, 0, time.Time{}, ""
	} else {
		d.Attempts++
		pause, more := notify.Pause(d.Attempts)
		log.Warn("a destination could not be told", "attempts", d.Attempts, "reason", why.Reason)
		if d.Due = now.Add(pause); why.After.After(d.Due) {
			d.Due = why.After
		}
		d.Error = why.Reason
		if last != 0 && (why.Final || !more) {
			log.Error("changes were given up", "up to", last, "reason", why.Reason)
			d.Change, d.Attempts = last, 0
		}
	}
	if err := r.store.Told(ctx, d); err != nil && ctx.Err() == nil {
		log.Error("storing what was told failed", "error", err)
		r.clock.Sleep(ctx, aPause)
	}
}

// attempt sends a message and returns the last change in it, 0 when there is none.
func (r *Runner) attempt(ctx context.Context, d *store.Destination) (last int64, err error) {
	m, err := r.store.Monitor(ctx, d.Monitor)
	if err != nil {
		return 0, err
	}
	def, err := read(m.Definition)
	if err != nil {
		return 0, err
	}
	to, err := r.find(def, d.ID)
	if err != nil {
		return 0, err
	}
	most := maxMessage
	if to.Program() {
		most = 1
	}
	changes, err := r.store.ToTell(ctx, d, most)
	if err != nil || len(changes) == 0 {
		return 0, err
	}
	message := notify.Message{Monitor: d.Monitor}
	for _, c := range changes {
		out := notify.Change{ID: c.ID, URL: c.URL, Title: c.Title, Kind: string(c.Kind), At: c.At.In(def.zone), Difference: []byte(c.Difference), Failure: c.Failure}
		if c.Difference != nil && !to.Program() {
			var difference compare.Difference
			if err := json.Unmarshal(c.Difference, &difference); err != nil {
				return 0, err
			}
			out.Text = difference.Text(maxText)
		}
		message.Changes = append(message.Changes, out)
		last = c.ID
	}
	return last, r.sender.Send(ctx, to, message)
}

// find returns the destination of a definition that has an identity.
func (r *Runner) find(d *Definition, id string) (notify.Destination, error) {
	why := "webb knows it no more"
	for _, text := range d.Notify {
		to, err := r.named.Read([]string{text})
		if err != nil {
			why = failure.Of(err).Message
		} else if to[0].ID() == id {
			return to[0], nil
		}
	}
	return notify.Destination{}, &notify.Error{Reason: why}
}
