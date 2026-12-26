package notify

import (
	"encoding/json/jsontext"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// A Message is what a monitor has to tell: one change to a program, and those of a check,
// at least one, to a person.
type Message struct {
	Monitor string // its name
	Changes []Change
}

// A Change is what happened to a page. A program gets it as GET /v1/changes gives it.
type Change struct {
	ID         int64 // its number, by which a receiver knows a delivery that comes twice
	URL        string
	Title      string         // the page's, "" when it has none
	Kind       string         // new, changed, removed, failed or recovered
	At         time.Time      // shown to a person in its own time zone
	Difference jsontext.Value // for a program; nil when there is none
	Text       string         // the same for a person: lines that begin with +, - or a space
	Failure    *failure.Error // why the page cannot be read, nil when it can
}
