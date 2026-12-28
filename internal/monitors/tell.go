package monitors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/store"
)

const (
	maxTelling = 10
	// maxMessage is how much of changes one message is made of, in bytes.
	maxMessage = 4 << 20
	// maxText is how much of a difference a person is shown, in characters.
	maxText = 4000
	// maxPictured is how many attempts to send a message are made with its picture. What is
	// in the way may be how much it is.
	maxPictured = 3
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
		jobs = append(jobs, job{jobOf(d), d.Due, func(ctx context.Context) { r.tell(ctx, d) }, false})
	}
	return jobs, err
}

// tell makes one attempt to tell a destination of the changes it does not know: of the
// first one to a program, and of all to a person.
func (r *Runner) tell(ctx context.Context, d *store.Destination) {
	log := r.log.With("monitor", d.Monitor)
	last, err := r.attempt(ctx, d)
	if err == nil && last == 0 || err != nil && ctx.Err() != nil {
		return
	}
	if last == 0 {
		// It is not known what to give up, and a change has to be told or given up.
		log.Error("reading the changes to tell failed", "error", err)
		r.clock.Sleep(ctx, aPause)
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
		log.Warn("a destination could not be told", "attempts", d.Attempts, "reason", why.Reason)
		var more bool
		d.Due, more = why.Again(d.Attempts, now)
		d.Error = why.Reason
		if !more {
			log.Error("changes were given up", "up to", last, "reason", why.Reason)
			d.Change, d.Attempts = last, 0
		}
	}
	// A server that stops just now has sent it all the same.
	if err := r.store.Told(context.WithoutCancel(ctx), d); err != nil {
		log.Error("storing what was told failed", "error", err)
		r.clock.Sleep(ctx, aPause)
	}
}

// attempt sends a message and returns the last change that it tells of, or was to tell of:
// 0 when there is none, or none could be read.
func (r *Runner) attempt(ctx context.Context, d *store.Destination) (last int64, err error) {
	def, to, lost := r.destination(ctx, d)
	most := maxMessage
	if to.Program() {
		most = 1
	}
	changes, err := r.store.ToTell(ctx, d, most)
	if err != nil || len(changes) == 0 {
		return 0, err
	}
	last = changes[len(changes)-1].ID
	if lost != nil {
		return last, lost
	}
	message := notify.Message{Monitor: d.Monitor}
	for _, c := range changes {
		out := r.said(c, def.zone)
		if !to.Program() {
			if err := inWords(&out); err != nil {
				return last, err
			}
			if why := unpictured(c); why != "" && to.Shows() {
				out.Why = append(out.Why, why)
			}
		}
		message.Changes = append(message.Changes, out)
		if message.Picture == nil && to.Shows() && d.Attempts < maxPictured {
			if message.Picture, err = r.drawn(ctx, c); err != nil { // the change is told all the same
				r.log.Error("drawing a change failed", "monitor", c.Monitor, "change", c.ID, "error", err)
			}
		}
	}
	return last, r.sender.Send(ctx, to, message)
}

// said is a change as a message has it, with its time in a zone.
func (r *Runner) said(c *store.Change, zone *time.Location) notify.Change {
	return notify.Change{ID: c.ID, Name: r.store.Name(c.ID), URL: c.URL, Final: c.Final, Type: c.Type, Title: c.Title, Kind: string(c.Kind), At: c.At.In(zone), Conditions: []byte(c.Conditions), Model: []byte(c.Model), Difference: []byte(c.Difference), Screenshot: []byte(c.Screenshot), Expired: c.Expired, Failure: c.Failure}
}

// destination finds what is to be told in the monitor's definition.
func (r *Runner) destination(ctx context.Context, d *store.Destination) (*Definition, notify.Destination, error) {
	m, err := r.store.Monitor(ctx, d.Monitor)
	if err != nil {
		return nil, notify.Destination{}, err
	}
	def, err := read(m.Definition)
	if err != nil {
		return nil, notify.Destination{}, err
	}
	to, err := r.find(def, d.ID)
	return def, to, err
}

// inWords gives a change the texts that a person reads: the conditions it meets, or that
// cannot be judged, what a language model said of it, and the difference without the values
// that the conditions have named.
func inWords(c *notify.Change) error {
	var findings []condition.Finding
	if c.Conditions != nil {
		if err := json.Unmarshal(c.Conditions, &findings); err != nil {
			return err
		}
	}
	said := map[string]bool{}
	for _, f := range findings {
		if !f.Met && f.Unclear == "" {
			continue
		}
		c.Why = append(c.Why, f.String())
		for _, v := range f.Values {
			said[v.Name] = said[v.Name] || f.Met
		}
	}
	if c.Model != nil {
		var v model.Verdict
		if err := json.Unmarshal(c.Model, &v); err != nil {
			return err
		}
		c.Why = append(c.Why, v.Lines()...)
	}
	if c.Expired {
		c.Text = "webb holds too much that is newer to say what changed."
	}
	if c.Difference == nil {
		return nil
	}
	var difference compare.Difference
	if err := json.Unmarshal(c.Difference, &difference); err != nil {
		return err
	}
	difference.Fields = slices.DeleteFunc(difference.Fields, func(f compare.Field) bool { return said[f.Name] })
	c.Entries, c.Others = difference.News(), difference.Others()
	difference.Entries = nil
	c.Text = difference.Text(maxText)
	return nil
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
	for _, to := range r.named.Missing(d.Notify) {
		if to.ID() == id {
			why = "the server's environment holds no " + notify.Variable(to.String())
		}
	}
	return notify.Destination{}, &notify.Error{Reason: why}
}
