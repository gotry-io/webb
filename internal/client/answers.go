package client

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
)

// What the server's answers hold (docs/design/api.md, Monitoring). Raw is each as the
// server wrote it, with what this webb may not know.

// Paused is the state of a monitor that is not checked, and the code of the failure to
// check one. Checking is that of one whose check is under way.
const (
	Paused   = "paused"
	Checking = "checking"
)

// The codes of other failures that are of no page.
const (
	Unauthorized       failure.Code = "unauthorized"
	UnknownMonitor     failure.Code = "unknown_monitor"
	UnknownSession     failure.Code = "unknown_session"
	UnknownDestination failure.Code = "unknown_destination"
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
	PageCount   int            `json:"page_count"`
	FailedCount int            `json:"failed_count"`
	Error       *failure.Error `json:"error"`
	Undelivered []Undelivered  `json:"undelivered"`
	CreatedAt   time.Time      `json:"created_at"`
	CheckedAt   time.Time      `json:"checked_at"`
	NextCheckAt time.Time      `json:"next_check_at"`
	Outcome     string         `json:"outcome"` // of writing it
	Reading     *Reading       `json:"reading"` // of a trial that read

	Raw jsontext.Value `json:"-"`
}

// A Session is what a server tells of a login it holds: nothing that would log anyone in.
type Session struct {
	Name              string    `json:"name"`
	Hosts             []string  `json:"hosts"`
	CookieCount       int       `json:"cookie_count"`
	LocalStorageCount int       `json:"local_storage_count"`
	CreatedAt         time.Time `json:"created_at"`
	RenewedAt         time.Time `json:"renewed_at"`
	ExpiresAt         time.Time `json:"expires_at"`

	Raw jsontext.Value `json:"-"`
}

// A Destination is where a server's monitors can send changes, by the name they give it.
type Destination struct {
	Name string `json:"name"`
	Kind string `json:"kind"`

	Raw jsontext.Value `json:"-"`
}

// A Reading is what a monitor would find on its first page now.
type Reading struct {
	URL        string              `json:"url"`
	Title      string              `json:"title"`
	Content    *compare.Content    `json:"content"`
	Lines      []content.Found     `json:"lines"`
	Conditions []condition.Finding `json:"conditions"`
	Warnings   failure.Warnings    `json:"warnings"`
	Error      *failure.Error      `json:"error"`
}

// An Undelivered is a destination that could not be told the last time.
type Undelivered struct {
	To        string         `json:"to"`
	Error     *failure.Error `json:"error"`
	NextTryAt time.Time      `json:"next_try_at"`
}

// A Page is one a monitor holds.
type Page struct {
	URL       string           `json:"url"`
	Title     string           `json:"title"`
	State     string           `json:"state"`
	ReadAt    time.Time        `json:"read_at"`
	ChangedAt time.Time        `json:"changed_at"`
	Error     *failure.Error   `json:"error"`
	SetAside  []compare.Aside  `json:"set_aside"`
	Warnings  failure.Warnings `json:"warnings"`

	Raw jsontext.Value `json:"-"`
}

// Expected reports whether the page was never there: that it is, will be told as new.
func (p *Page) Expected() bool {
	return p.Error != nil && p.Error.Code == failure.NotFound && p.ReadAt.IsZero()
}

// A Check is one that ended: how many pages had each state.
type Check struct {
	StartedAt  time.Time      `json:"started_at"`
	EndedAt    time.Time      `json:"ended_at"`
	PageCounts map[string]int `json:"page_counts"`
	Left       int            `json:"left"`
	Error      *failure.Error `json:"error"`

	Raw jsontext.Value `json:"-"`
}

// String is how many pages the check read, by what became of them.
func (k *Check) String() string {
	total := 0
	var counts []string
	for _, state := range []struct{ name, words string }{{"same", "same"}, {"changed", "changed"}, {"new", "new"}, {"removed", "removed"}, {"failed", "could not be read"}} {
		if n := k.PageCounts[state.name]; n > 0 {
			total += n
			counts = append(counts, fmt.Sprintf("%d %s", n, state.words))
		}
	}
	out := fmt.Sprintf("%d pages", total)
	if total == 1 {
		out = "1 page"
	}
	if counts != nil {
		out += ": " + strings.Join(counts, ", ")
	}
	if k.Left > 0 {
		out += fmt.Sprintf(", and %d more than its limit", k.Left)
	}
	return out
}

// A Change is what happened to a page.
type Change struct {
	ID         string              `json:"id"` // also a cursor: the changes after it begin there
	Monitor    string              `json:"monitor"`
	URL        string              `json:"url"`
	At         time.Time           `json:"at"`
	Kind       string              `json:"kind"`
	Title      string              `json:"title"`
	HeldBack   bool                `json:"held_back"` // it was not told
	Expired    bool                `json:"expired"`   // what it held is gone
	Conditions []condition.Finding `json:"conditions"`
	Model      *model.Verdict      `json:"model"` // what the server's language model said of it
	Difference *compare.Difference `json:"difference"`
	Screenshot *compare.Shown      `json:"screenshot"` // where on a picture of the page that stands
	Error      *failure.Error      `json:"error"`
	After      *compare.Content    `json:"after"` // what the page says since; nil in a list

	Raw jsontext.Value `json:"-"`
}
