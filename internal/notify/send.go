// Package notify tells programs and people what a monitor found
// (docs/design/notifications.md). It makes one attempt at a time. What is still to be
// sent, in which order and when, is its caller's.
package notify

import (
	"context"
	"time"

	"github.com/gotry-io/webb/internal/fetch"
)

// A Sender sends messages.
type Sender struct {
	client *fetch.Client
}

// New returns a Sender whose requests and connections go out through a client.
func New(c *fetch.Client) *Sender { return &Sender{client: c} }

// Allowed refuses, before anything is sent, a destination whose address the client may
// not reach. Send checks again, where the address leads.
func (s *Sender) Allowed(to Destination) error { panic("not written yet") }

// An Error is an attempt that did not deliver. It holds none of the destination's secrets.
type Error struct {
	Reason string
	Final  bool      // another attempt would end the same
	After  time.Time // when the destination asks to be tried again, at most a day from now; zero when it does not say
}

func (e *Error) Error() string { return e.Reason }

// Send makes one attempt to deliver a message, which takes a minute or two at most. Its
// error is an *Error. When ctx ends first, the attempt says nothing of the destination.
func (s *Sender) Send(ctx context.Context, to Destination, m Message) error {
	panic("not written yet")
}

// Pause is how long to wait after so many attempts have failed, unless the destination
// asks for longer. When there have been enough, some three days after the first, it is
// false: the delivery has failed.
func Pause(attempts int) (time.Duration, bool) { panic("not written yet") }
