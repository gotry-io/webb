package monitors

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/schedule"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	defaultKeepDays = 30
	maxKeepDays     = 3650
	maxAbout        = 1000 // characters
)

func invalid(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// A Definition is a monitor as its user writes it: the pages, as a crawl asks for them,
// and when they are checked. Its JSON is the API's (docs/design/api.md, Monitoring).
type Definition struct {
	Site string `json:"site,omitempty"` // where one is whose pages are found, empty for a list
	site.Pages
	Schedule         string   `json:"schedule"`
	Timezone         string   `json:"timezone"`
	Notify           []string `json:"notify"`
	NotifyWhen       []string `json:"notify_when"`
	NotifyAbout      string   `json:"notify_about"`
	NotifySummary    bool     `json:"notify_summary"`
	NotifyScreenshot bool     `json:"notify_screenshot"`
	KeepDays         int      `json:"keep_days"`

	times *schedule.Schedule
	zone  *time.Location
	when  condition.Conditions // nil when every change is told
	asks  string               // a digest of the request
}

// Defaults are a definition that says nothing.
func Defaults() Definition {
	return Definition{Pages: site.NewRequest().Pages, Timezone: "UTC", KeepDays: defaultKeepDays}
}

// read reads a definition and checks it whole, but for its destinations, which the
// server's environment may hold.
func read(text []byte) (*Definition, error) {
	d := new(Defaults())
	if err := wire.Read(text, d); err != nil {
		var asked struct {
			URL jsontext.Value `json:"url"`
		}
		if json.Unmarshal(text, &asked) == nil && asked.URL != nil {
			return nil, invalid("url: a monitor names its pages in urls, or in site one whose pages it finds")
		}
		return nil, err
	}
	if err := d.Pages.Compile("site", d.Site); err != nil {
		return nil, err
	}
	d.Page.Lines, d.Page.Files = true, d.Start == nil
	for _, f := range d.Page.Formats {
		if f != scrape.Markdown && f != scrape.Screenshot {
			return nil, invalid("page.formats: a monitor compares markdown, screenshot, product, fields and entries, and has no use for %s", f)
		}
	}
	if slices.Equal(d.Page.Formats, []string{scrape.Screenshot}) && !d.Page.Product && d.Page.Fields == nil && d.Page.Entries == nil && (len(d.NotifyWhen) > 0 || d.reflects()) {
		return nil, invalid("notify_when, notify_about and notify_summary: these are about what a page says, and this monitor compares only what it looks like; take values with page.product or page.fields, or name markdown beside screenshot in page.formats")
	}
	if d.Page.Asks() {
		return nil, invalid("page.ask and page.summary: a monitor compares what a page says, and a language model says it in other words each time; take values with fields, and have the changes judged and summarized with notify_about and notify_summary")
	}
	if n := utf8.RuneCountInString(d.NotifyAbout); n > maxAbout {
		return nil, invalid("notify_about: say in at most %d characters which changes matter", maxAbout)
	} else if n > 0 && strings.TrimSpace(d.NotifyAbout) == "" {
		return nil, invalid("notify_about: say in words which changes matter")
	}
	if err := d.showable(); err != nil {
		return nil, err
	}
	if d.KeepDays < 1 || d.KeepDays > maxKeepDays {
		return nil, invalid("keep_days: %d is not between 1 and %d", d.KeepDays, maxKeepDays)
	}
	var err error
	if d.when, err = condition.Parse(d.NotifyWhen, d.names()); err != nil {
		return nil, err
	}
	if d.times, err = schedule.Parse(d.Schedule, d.Timezone); err != nil {
		return nil, err
	}
	if d.zone, err = time.LoadLocation(d.Timezone); err != nil {
		return nil, err
	}
	d.asks, err = digest([]any{d.Site, d.Pages})
	return d, err
}

// reflects reports whether a language model reads the changes.
func (d *Definition) reflects() bool { return d.NotifyAbout != "" || d.NotifySummary }

// names are what a condition can be about. A program wrote what is in an attribute or in
// JSON.
func (d *Definition) names() condition.Names {
	written := func(rules map[string]extract.Field) map[string]bool {
		out := map[string]bool{}
		for name, f := range rules {
			out[name] = f.Attribute != "" || f.Path != nil
		}
		return out
	}
	n := condition.Names{Page: slices.Contains(d.Page.Formats, scrape.Markdown), Fields: written(d.Page.Fields), Said: d.ofProduct(), Prices: d.prices()}
	for _, name := range n.Said {
		n.Fields[name] = true
	}
	if e := d.Page.Entries; e != nil {
		n.Entries, n.Key = written(e.Fields), e.Key
		if e.Key == nil {
			n.Key = slices.Collect(maps.Keys(e.Fields)) // of a feed the feed says it
		}
		if e.Fields == nil {
			for _, name := range extract.Listed {
				n.Entries[name] = false
			}
		}
	}
	return n
}

// allowed checks that all addresses are some and may be reached.
func (d *Definition) allowed(may func(at string) error) error {
	for _, t := range d.pages() {
		if err := may(t.URL); err != nil {
			return err
		}
	}
	return nil
}

// pages are those named: the start page of a site, or the list.
func (d *Definition) pages() []site.Target {
	if d.Start != nil {
		return []site.Target{{URL: d.Start.String()}}
	}
	return d.Targets()
}

// of is a page's key: what all addresses of it have in common on a site, and the address
// itself in a list.
func (d *Definition) of(at string) string {
	if d.Start == nil {
		return at
	}
	u, err := address.Parse(at)
	if err != nil {
		return at
	}
	return site.Key(u, d.IgnoreQuery)
}

// next is when the monitor, or one of its pages, is due after so many failures in a row.
// What is not there is waited for, and no site is to be left alone for that.
func (d *Definition) next(name string, after time.Time, failures int, why *failure.Error) time.Time {
	if why != nil && why.Code == failure.NotFound {
		failures = 0
	}
	due := d.times.Next(name, after, failures)
	if why != nil && why.RetryAt.After(due) {
		return d.from(name, why.RetryAt)
	}
	return due
}

// from is the first moment from a time on at which the monitor may be checked.
func (d *Definition) from(name string, at time.Time) time.Time {
	if d.times.Open(at) {
		return at
	}
	return d.times.Next(name, at, 0)
}

// missed is when a check is made that was due within the hours of the schedule and can
// only begin after them, the zero time for at once. What was due outside them was asked
// for by somebody.
func (d *Definition) missed(name string, due, now time.Time) time.Time {
	if now.Sub(due) < late || !d.times.Open(due) || d.times.Open(now) {
		return time.Time{}
	}
	return d.from(name, now)
}

func digest(v any) (string, error) {
	text, err := wire.Write(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:16]), nil
}

// same reports whether two definitions say the same, in whatever order.
func same(a, b json.RawMessage) bool {
	x, y := jsontext.Value(bytes.Clone(a)), jsontext.Value(bytes.Clone(b))
	return x.Canonicalize() == nil && y.Canonicalize() == nil && bytes.Equal(x, y)
}

// compact is a definition as it is stored: as it was written, without white space and
// without options that are null, which are left out.
func compact(text []byte) (json.RawMessage, error) {
	var out bytes.Buffer
	from, to := jsontext.NewDecoder(bytes.NewReader(text)), jsontext.NewEncoder(&out)
	for {
		token, err := from.ReadToken()
		if err == io.EOF {
			return bytes.TrimSpace(out.Bytes()), nil
		}
		if err != nil {
			return nil, err
		}
		token = token.Clone() // which looking at what follows ends
		if in, n := from.StackIndex(from.StackDepth()); in == '{' && n%2 == 1 && from.PeekKind() == 'n' {
			if err := from.SkipValue(); err != nil {
				return nil, err
			}
			continue
		}
		if err := to.WriteToken(token); err != nil {
			return nil, err
		}
	}
}

// Check says what is wrong with a monitor whatever server it is for. Which destinations
// there are and which hosts may be reached is for the server to say.
func Check(name string, definition []byte) error {
	if err := wire.Name("a monitor", name); err != nil {
		return err
	}
	_, err := read(definition)
	return err
}
