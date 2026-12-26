package compare

import (
	"encoding/json/jsontext"
	"time"
)

// A Difference is what changed on a page. Its JSON is for programs, and Text for people.
type Difference struct {
	Parts   []Part  `json:"parts,omitzero"`   // of the Markdown
	Fields  []Field `json:"fields,omitzero"`  // by name
	Entries []Entry `json:"entries,omitzero"` // the new ones, in the page's order

	Added   int `json:"added,omitzero"`   // lines of the Markdown that came
	Removed int `json:"removed,omitzero"` // and that went
	Cut     int `json:"cut,omitzero"`     // lines, fields and entries that changed and are left out here
}

// A Part is a stretch of a page in which lines changed, with some that did not around
// them.
type Part struct {
	Under []string `json:"under,omitzero"` // the headings it stands under, the page's own first
	Lines []Line   `json:"lines"`
}

// An Op says what became of a line.
type Op string

const (
	Kept    Op = "same"
	Added   Op = "added"
	Removed Op = "removed"
	Moved   Op = "moved" // only among what was set aside
)

// A Line is a line of a page's Markdown.
type Line struct {
	Op   Op     `json:"op"`
	Text string `json:"text"`
	// Words are the text in pieces, where the line took the place of one much like it.
	Words []Words `json:"words,omitzero"`
	Cut   bool    `json:"cut,omitzero"` // the text is shortened, where it holds "…"
}

// Words are a piece of a line, and whether it is in the other line too.
type Words struct {
	Text    string `json:"text"`
	Changed bool   `json:"changed,omitzero"`
}

// A Field is a value that changed.
type Field struct {
	Name string         `json:"name"`
	Old  jsontext.Value `json:"old"`
	New  jsontext.Value `json:"new"`
	Cut  bool           `json:"cut,omitzero"` // a long text is shortened
}

// Text shows the difference in at most so many characters, line by line as "diff" does:
// "- " before what went, "+ " before what came. It says how much it leaves out.
func (d *Difference) Text(limit int) string { panic("not written yet") }

// A Reason is why a difference is not told.
type Reason string

const (
	Clock    Reason = "clock"    // it changes by itself as time goes by
	Order    Reason = "order"    // the same lines in another order
	Unstable Reason = "unstable" // the two readings disagree
	Waiting  Reason = "waiting"  // the page goes back and forth; it is told once it has stayed so for a day
)

// An Aside is what was not told for one reason.
type Aside struct {
	Reason Reason    `json:"reason"`
	Since  time.Time `json:"since,omitzero"` // for what waits, since when the first of it does
	Lines  []Line    `json:"lines"`
	Cut    int       `json:"cut,omitzero"` // lines left out here
}
