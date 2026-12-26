// Package compare decides whether a page a monitor watches has changed, and what the
// difference is (docs/design/monitoring.md, What is compared; docs/adr/0008).
//
// A monitor holds what a page said when it last told of it. A new reading that says the
// same settles the check. One that differs asks for a second, and what both say is the
// change. The package knows only what it is given: it makes no requests, reads no clock
// and stores nothing.
package compare

import (
	"encoding/json/jsontext"
	"time"
)

// Content is what a page said, in the forms it is compared in: its fields and its
// entries where there are rules for them, which are not nil then, and its Markdown
// otherwise.
type Content struct {
	At       time.Time `json:"at"` // when it was read
	Markdown string    `json:"markdown,omitzero"`
	Fields   Values    `json:"fields,omitzero"`
	Entries  []Entry   `json:"entries,omitzero"`
}

// Values are values by name, each as JSON.
type Values = map[string]jsontext.Value

// An Entry is one of a list, told from the others by its key.
type Entry struct {
	Key    string `json:"key"`
	Fields Values `json:"fields"`
}

// Held is what a monitor holds of a page: what the page said when it was last told of,
// which is what a reader is shown, and what comparing has learned about the page.
type Held struct {
	Content
	Memory Memory `json:"memory,omitzero"`
}

// Hold is what a monitor holds after its first reading of a page, or the first one with
// other options.
func Hold(c Content) Held { return Held{Content: c} }

// A Verdict is what a reading, or two, say about a page.
type Verdict string

const (
	Same    Verdict = "same"
	Unsure  Verdict = "unsure" // it is to be read once more
	Changed Verdict = "changed"
)

// A Result is what comparing a page came to.
type Result struct {
	Verdict Verdict
	// Held is what to hold from now on. It is to be stored after every check, also of a
	// page that is the same: what goes back and forth is known by it.
	Held Held
	// Difference is what changed, nil unless the verdict is Changed.
	Difference *Difference
	// Aside is what differs and is not told, with the reason, for whoever asks.
	Aside []Aside
}

// Check compares a reading with what is held. The verdict is Same, or Unsure where the
// page is to be read again for Confirm.
func Check(held Held, first Content) Result { panic("not written yet") }

// Confirm compares two readings with what is held. The verdict is Changed for what both
// say, or Same where they agree on nothing new.
func Confirm(held Held, first, second Content) Result { panic("not written yet") }
