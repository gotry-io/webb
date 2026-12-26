package client

import (
	"encoding/json/jsontext"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/failure"
)

// What the server's answers hold (docs/design/api.md, Monitoring). Raw is each as the
// server wrote it, with what this webb may not know.

// Paused is the state of a monitor that is not checked, and the code of the failure to
// check one.
const Paused = "paused"

// The codes of other failures that are of no page.
const (
	Unauthorized   failure.Code = "unauthorized"
	UnknownMonitor failure.Code = "unknown_monitor"
)

// What writing a monitor does.
const (
	Created   = "created"
	Changed   = "changed"
	Unchanged = "unchanged"
)

// A Monitor is what one was told, without what may be secret, and how it stands.
type Monitor struct {
	Name        string         `json:"name"`
	Definition  jsontext.Value `json:",embed"`
	State       string         `json:"state"`
	Pages       int            `json:"pages"`
	Failing     int            `json:"failing"`
	Error       *failure.Error `json:"error"`
	Undelivered []Undelivered  `json:"undelivered"`
	CreatedAt   time.Time      `json:"created_at"`
	CheckedAt   time.Time      `json:"checked_at"`
	NextCheckAt time.Time      `json:"next_check_at"`
	Outcome     string         `json:"outcome"` // of writing it
	Reading     *Reading       `json:"reading"` // of a trial that read

	Raw jsontext.Value `json:"-"`
}

// A Reading is what a monitor would find on its first page now.
type Reading struct {
	URL        string              `json:"url"`
	Title      string              `json:"title"`
	Conditions []condition.Finding `json:"conditions"`
	Error      *failure.Error      `json:"error"`
}

// An Undelivered is a destination that could not be told the last time.
type Undelivered struct {
	To        string    `json:"to"`
	Error     string    `json:"error"`
	NextTryAt time.Time `json:"next_try_at"`
}

// A Page is one a monitor holds.
type Page struct {
	URL       string          `json:"url"`
	Title     string          `json:"title"`
	Status    string          `json:"status"`
	ReadAt    time.Time       `json:"read_at"`
	ChangedAt time.Time       `json:"changed_at"`
	Error     *failure.Error  `json:"error"`
	SetAside  []compare.Aside `json:"set_aside"`

	Raw jsontext.Value `json:"-"`
}

// A Check is one that ended: how many pages had each status.
type Check struct {
	StartedAt time.Time      `json:"started_at"`
	EndedAt   time.Time      `json:"ended_at"`
	Pages     map[string]int `json:"pages"`
	Left      int            `json:"left"`
	Error     *failure.Error `json:"error"`

	Raw jsontext.Value `json:"-"`
}

// A Change is what happened to a page.
type Change struct {
	ID         string              `json:"id"`
	Cursor     string              `json:"cursor"` // where the changes after it begin
	Monitor    string              `json:"monitor"`
	URL        string              `json:"url"`
	At         time.Time           `json:"at"`
	Kind       string              `json:"kind"`
	First      bool                `json:"first"` // it is of the monitor's first check
	Title      string              `json:"title"`
	HeldBack   bool                `json:"held_back"` // it met none of the monitor's conditions
	Conditions []condition.Finding `json:"conditions"`
	Difference *compare.Difference `json:"difference"`
	Error      *failure.Error      `json:"error"`

	Raw jsontext.Value `json:"-"`
}
