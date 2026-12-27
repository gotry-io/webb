package mcp

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	// maxDifference is how much of a difference an answer holds, in characters.
	maxDifference = 4_000
	// maxFound is how many changes the answer about a check holds.
	maxFound = 5
	// lastChecks are how many are listed of a monitor.
	lastChecks = 10
)

const (
	monitorName = `{"type":"string","description":"The monitor's name: letters, digits, -, _ and ."}`
	texts       = `{"type":"array","items":{"type":"string"},"description":`
)

// monitorTools are for the monitors of a server.
var monitorTools = []tool{
	tool{
		Name:        "list_monitors",
		Title:       "List monitors",
		Description: "List the monitors of the user's webb server: how each is doing and when it is checked, and the destinations a monitor can notify. With name, show one: what it was told, its pages, and its last checks.",
		Annotations: reads,
		run:         listMonitors,
		sorry:       notDone,
	}.with(
		[2]string{"name", `{"type":"string","description":"Show this monitor"}`},
		[2]string{"part", part},
	),
	tool{
		Name:        "read_changes",
		Title:       "Read what changed",
		Description: "Read what the monitors found: what came, went or changed on the pages they watch, the newest last. It ends with a cursor; given in a later call, it leads to what has changed since.",
		Annotations: reads,
		run:         readChanges,
		sorry:       notDone,
	}.with(
		[2]string{"monitor", `{"type":"string","description":"Only the changes of the monitor with this name"}`},
		[2]string{"last", `{"type":"integer","minimum":1,"maximum":100,"default":10,"description":"Begin with the newest so many changes. It does not go with cursor"}`},
		[2]string{"cursor", `{"type":"string","description":"Begin after this place, which an earlier answer gave"}`},
		[2]string{"part", part},
	),
	tool{
		Name:        "write_monitor",
		Title:       "Watch pages",
		Description: "Have the user's webb server read pages again and again and keep what changes, also after this conversation. Give urls for pages, or site for a whole site. The answer says what the first check found: if it could not read the page, or a value is not the one that was meant, correct the monitor. Try selectors with scrape first.",
		Annotations: jsontext.Value(`{"readOnlyHint":false,"destructiveHint":true,"idempotentHint":true,"openWorldHint":true}`),
		needs:       []string{"name", "schedule"},
		run:         writeMonitor,
		sorry:       notDone,
	}.with(
		[2]string{"name", monitorName},
		[2]string{"urls", texts + `"The pages to watch"}`},
		[2]string{"site", `{"type":"string","description":"In place of urls: the address of a site, whose pages below it are found and watched"}`},
		[2]string{"schedule", `{"type":"string","description":"When to check: every 30m, daily at 9:00, weekdays at 9:00, mondays at 9:00, or a cron expression"}`},
		[2]string{"timezone", `{"type":"string","default":"UTC","description":"The time zone of the schedule's times of day, such as Europe/Berlin"}`},
		[2]string{"page", `{"type":"object","description":"What of each page is watched, when that is not its whole main content","additionalProperties":false,"properties":{` +
			`"include":` + texts + `"CSS selectors of the only elements to watch"},` +
			`"exclude":` + texts + `"CSS selectors of elements to leave out"},` +
			`"include_lines":` + texts + `"Watch only the lines of the text that have one of these: a text, or a regular expression between slashes"},` +
			`"exclude_lines":` + texts + `"Leave out the lines that have one of these, such as /^\\d+ people are looking/"},` +
			`"content":{"type":"string","enum":["main","all"],"default":"main","description":"The main content, or all of the page"},` +
			`"wait_for":{"type":"string","description":"Wait for an element that matches this CSS selector"},` +
			`"product":{"type":"boolean","default":false,"description":"Watch what a shop's page says of its product for machines: name, price, currency and availability. No selector is needed"},` +
			`"fields":{"type":"object","description":"Values to watch, each a name and a CSS selector, as in {\"price\": \".price\"}; a@href takes an attribute, and h1 /v([0-9.]+)/ a part of the text","additionalProperties":{"type":"string"}},` +
			`"entries":{"type":"object","description":"Watch a list. New entries are told, and what else matters is said in notify_when. {} takes those of a feed or a sitemap, and {\"selector\": \".post\", \"fields\": {\"title\": \"h2\", \"url\": \"a@href\"}} those of a page; key names the field that stays the same when others change"},` +
			`"formats":{"type":"array","items":{"type":"string","enum":["markdown","screenshot"]},"description":"Give markdown to watch the page's text beside its fields or entries, or screenshot to watch what the page, or the elements in include, looks like"}}}`},
		[2]string{"notify_when", texts + `"Send only changes that meet one of these conditions: price falls by 5%, price below 500, stock has 'In stock', page has 'text', page adds 'text', status changes. Page adds is met by each new line with the text. They are about fields, or the page's text; of a product they are about price, currency and availability, which has 'in stock' while it can be bought. Of a list they are about the fields of each entry, and entry appears, entry leaves or entry changes: without one, only new entries are told"}`},
		[2]string{"notify_about", `{"type":"string","maxLength":1000,"description":"Have the server's language model judge which changes matter, and send only these: a sentence in the user's words, such as a price or what a plan includes changes. What a condition can say belongs in notify_when. A server without a model refuses this"}`},
		[2]string{"notify_summary", `{"type":"boolean","default":false,"description":"Have the server's language model summarize each change in its message"}`},
		[2]string{"notify_screenshot", `{"type":"boolean","default":false,"description":"Show in each message where on the page the change is, in a picture. For web pages, on a server with Chromium"}`},
		[2]string{"notify", texts + `"Where to send changes: names of destinations the server has, never addresses. list_monitors gives the names"}`},
		[2]string{"keep_days", `{"type":"integer","minimum":1,"maximum":3650,"default":30,"description":"Keep the history so many days"}`},
		[2]string{"limit", `{"type":"integer","minimum":1,"default":100,"description":"With site: watch at most so many pages"}`},
		[2]string{"scope", `{"type":"string","enum":["path","host","domain"],"default":"path","description":"With site: watch what is below it, everything on its host, or on its domain"}`},
		[2]string{"include_paths", texts + `"With site: regular expressions of the only paths to watch, such as ^/docs/"}`},
		[2]string{"exclude_paths", texts + `"With site: regular expressions of paths to leave out"}`},
		[2]string{"max_depth", `{"type":"integer","minimum":0,"description":"With site: follow links at most so many steps from it"}`},
		[2]string{"replace", `{"type":"boolean","default":false,"description":"Replace the monitor of this name whole, if there is one. Its history stays"}`},
	),
	tool{
		Name:        "control_monitor",
		Title:       "Check, pause or resume a monitor",
		Description: "Have a monitor checked now, which says what it found; or stop its checks for a while, and take them up again.",
		Annotations: jsontext.Value(`{"readOnlyHint":false,"destructiveHint":false,"idempotentHint":false,"openWorldHint":true}`),
		needs:       []string{"name", "action"},
		run:         controlMonitor,
		sorry:       notDone,
	}.with(
		[2]string{"name", monitorName},
		[2]string{"action", `{"type":"string","enum":["check","pause","resume"],"description":"What to do"}`},
	),
	tool{
		Name:        "delete_monitor",
		Title:       "Delete a monitor",
		Description: "Delete a monitor with all it has recorded, for good. To stop it for a while, use control_monitor.",
		Annotations: jsontext.Value(`{"readOnlyHint":false,"destructiveHint":true,"idempotentHint":true,"openWorldHint":false}`),
		needs:       []string{"name"},
		run:         deleteMonitor,
		sorry:       notDone,
	}.with(
		[2]string{"name", monitorName},
	),
}

// remedies say what may help when the server does not do something.
var remedies = map[failure.Code]string{
	client.Unauthorized:       "Tell the user: the server wants its token, which webb mcp reads from WEBB_TOKEN in the environment it is started with.",
	client.UnknownMonitor:     "list_monitors gives those there are.",
	client.Paused:             "control_monitor with resume has it checked again.",
	failure.InvalidRequest:    "Correct the options and call again.",
	failure.AddressNotAllowed: "Only the user can allow a host, as the server is started.",
}

// notDone says why the server did not do what a call asked for, and what may help. What a
// server says of a request is webb's own, and holds nothing of a site.
func notDone(_ *call, err error) string {
	if gone, ok := errors.AsType[*client.Unreachable](err); ok {
		return strings.Join([]string{"Not done: no webb server answers at " + written(gone.Server) + ".", oneLine(gone.Why),
			`Tell the user: a server is started with "webb serve", and webb mcp is told another address with --server.`}, "\n")
	}
	f := failed(err)
	lines := []string{"Not done.", oneLine(f.Error())}
	if remedy := remedies[f.Code]; remedy != "" {
		lines = append(lines, remedy)
	}
	return strings.Join(lines, "\n")
}

// there says on which server the monitors are, unless it is the one that is asked.
func (c *call) there() string {
	if at := c.Monitors.Server(); at != "" {
		return " on " + written(at)
	}
	return ""
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// said is what others said of a page or a destination, for the marked lines: of a server's
// answer nobody can tell which of the words are a site's.
func said(f *failure.Error) string { return oneLine(f.Error()) }

func text(words string) []block { return []block{{Type: "text", Text: words}} }

// standing is how a monitor is doing, in webb's words.
func standing(m *client.Monitor) string {
	out := m.Name + ": " + m.State + ", " + count(m.PageCount, "page", "pages")
	if m.FailedCount > 0 {
		out += fmt.Sprintf(", %d could not be read", m.FailedCount)
	}
	if m.CheckedAt.IsZero() {
		out += ", not checked yet"
	} else {
		out += ", checked at " + when(m.CheckedAt)
	}
	if !m.NextCheckAt.IsZero() {
		out += ", next at " + when(m.NextCheckAt)
	}
	if m.Error != nil {
		out += ". The site could not be read: " + string(m.Error.Code)
	}
	if m.Undelivered != nil {
		out += ". Changes could not be sent"
	}
	return out + "."
}

// wrong adds what others said about why a monitor, or its messages, failed.
func (r *reading) wrong(m *client.Monitor) {
	var lines []string
	if m.Error != nil {
		lines = append(lines, said(m.Error))
	}
	for _, u := range m.Undelivered {
		lines = append(lines, oneLine(u.To)+" could not be told: "+oneLine(u.Error.Message))
	}
	if lines != nil {
		r.add("", "message", strings.Join(lines, "\n"))
	}
}

func listMonitors(ctx context.Context, c *call) ([]block, error) {
	q := struct {
		Name string `json:"name"`
		Part string `json:"part"`
	}{}
	if err := c.read(&q); err != nil {
		return nil, err
	}
	part := q.Part
	q.Part = ""
	words, err := c.give(ctx, q, part, func() (*reading, error) {
		if q.Name != "" {
			return c.showMonitor(ctx, q.Name)
		}
		all, err := c.Monitors.Monitors(ctx)
		if err != nil {
			return nil, err
		}
		to, err := c.Monitors.Destinations(ctx)
		if err != nil {
			return nil, err
		}
		r := newReading()
		r.head = count(len(all), "monitor", "monitors") + c.there() + ". " + destinations(to)
		for _, m := range all {
			r.say(standing(&m))
			r.wrong(&m)
		}
		r.end("")
		return r, nil
	})
	return text(words), err
}

// destinations says which there are.
func destinations(all []client.Destination) string {
	if len(all) == 0 {
		return "The server has no destination that notify can name. Its user adds one to the server's environment, as in WEBB_NOTIFY_TEAM for team."
	}
	var names []string
	for _, d := range all {
		names = append(names, d.Name+" ("+d.Kind+")")
	}
	return "Destinations that notify can name: " + strings.Join(names, ", ") + "."
}

func (c *call) showMonitor(ctx context.Context, name string) (*reading, error) {
	m, err := c.Monitors.Monitor(ctx, name)
	if err != nil {
		return nil, err
	}
	pages, err := c.Monitors.Pages(ctx, name)
	if err != nil {
		return nil, err
	}
	checks, err := c.Monitors.Checks(ctx, name)
	if err != nil {
		return nil, err
	}
	r := newReading()
	r.head = standing(m)
	r.wrong(m)
	r.say("It was told: " + string(m.Definition))
	if len(checks) > 0 {
		lines := []string{"Its last checks:"}
		for _, k := range checks[:min(len(checks), lastChecks)] {
			lines = append(lines, when(k.EndedAt)+", "+k.String())
		}
		r.say(strings.Join(lines, "\n"))
	}
	if len(pages) > 0 {
		var lines []string
		for _, p := range pages {
			line := p.State + " " + written(p.URL) + " " + p.Title
			if p.Error != nil {
				line += " (" + said(p.Error) + ")"
			}
			if p.Warnings != nil {
				line += " (" + p.Warnings.String() + ")"
			}
			lines = append(lines, oneLine(line))
		}
		r.add("Its pages, each with what the last check made of it:", "pages", strings.Join(lines, "\n"))
	}
	r.end("")
	return r, nil
}

func readChanges(ctx context.Context, c *call) ([]block, error) {
	const last, most = 10, 100
	q := struct {
		Monitor string `json:"monitor"`
		Last    int    `json:"last"`
		Cursor  string `json:"cursor"`
		Part    string `json:"part"`
	}{}
	if err := c.read(&q); err != nil {
		return nil, err
	}
	if q.Last < 0 || q.Last > most {
		return nil, failure.New(failure.InvalidRequest, "last: %d is not between 1 and %d", q.Last, most)
	}
	if q.Last == 0 && q.Cursor == "" {
		q.Last = last
	}
	part := q.Part
	q.Part = ""
	words, err := c.give(ctx, q, part, func() (*reading, error) {
		changes, next, err := c.Monitors.Changes(ctx, client.Query{Monitor: q.Monitor, Cursor: q.Cursor, Last: q.Last})
		if err != nil {
			return nil, err
		}
		r := newReading()
		more := len(changes) - most
		if more > 0 {
			changes = changes[:most]
			next = changes[most-1].ID
		}
		r.head = count(len(changes), "change", "changes") + ". What comes after them: cursor: " + written(next) + "."
		if more > 0 {
			r.head += " There are more already."
		}
		r.changes(changes)
		r.end("")
		return r, nil
	})
	return text(words), err
}

// changes adds changes, the pages of a monitor's first check as one, unless there is more
// to be seen of them.
func (r *reading) changes(all []client.Change) {
	for i := 0; i < len(all); {
		k := &all[i]
		i++
		if k.Kind == "initial" && (k.Conditions == nil && k.After == nil || i > maxFound) {
			n := 1
			for i < len(all) && all[i].Kind == "initial" && all[i].Monitor == k.Monitor {
				i, n = i+1, n+1
			}
			r.say(fmt.Sprintf("%s, %s: %s of its first check.", when(all[i-1].At), k.Monitor, count(n, "page", "pages")))
			continue
		}
		r.change(k)
	}
}

func (r *reading) change(k *client.Change) {
	own := []string{fmt.Sprintf("%s, %s: %s %s", when(k.At), k.Monitor, k.Kind, written(k.URL))}
	switch {
	case k.Model.Unimportant():
		own[0] += ", held back: a language model judged that it does not matter to the user, and it was not sent"
	case k.HeldBack:
		own[0] += ", held back: it meets no condition, and was not sent"
	}
	if k.Expired {
		own = append(own, "What changed is gone: the monitor holds too much that is newer.")
	}
	var theirs []string
	if k.Title != "" {
		theirs = append(theirs, "title: "+oneLine(k.Title))
	}
	if k.Kind == "initial" && k.After != nil {
		theirs = append(theirs, k.After.Taken()...)
	}
	if k.Error != nil {
		own = append(own, "Why: "+string(k.Error.Code))
		theirs = append(theirs, said(k.Error))
	}
	for _, f := range k.Conditions {
		is := "Not met: "
		switch {
		case f.Unclear != "":
			is = "Cannot be judged: "
		case f.Met:
			is = "Met: "
		}
		line := is + oneLine(f.Condition)
		for _, v := range f.Values {
			if number := v.ReadAs(); number != "" {
				line += "; " + v.Name + " is read as " + number
			}
		}
		own = append(own, line)
		if f.Values != nil || f.Unclear != "" {
			theirs = append(theirs, oneLine(f.String()))
		}
	}
	if k.Model != nil {
		for _, line := range k.Model.Lines() {
			theirs = append(theirs, oneLine(line))
		}
	}
	if k.Difference != nil {
		theirs = append(theirs, "", k.Difference.Text(maxDifference))
	}
	if about := strings.Join(own, "\n"); theirs == nil {
		r.say(about)
	} else {
		r.add(about, "change", strings.TrimSpace(strings.Join(theirs, "\n")))
	}
}

// A watch is what write_monitor offers, with the API's names (docs/design/api.md).
type watch struct {
	Name    string `json:"name"`
	Replace bool   `json:"replace"`

	URLs     []string `json:"urls"`
	Site     string   `json:"site"`
	Schedule string   `json:"schedule"`
	Timezone string   `json:"timezone"`
	Page     struct {
		Include      []string                  `json:"include"`
		Exclude      []string                  `json:"exclude"`
		IncludeLines []string                  `json:"include_lines"`
		ExcludeLines []string                  `json:"exclude_lines"`
		Content      string                    `json:"content"`
		WaitFor      string                    `json:"wait_for"`
		Product      bool                      `json:"product"`
		Fields       map[string]jsontext.Value `json:"fields"`
		Entries      jsontext.Value            `json:"entries"`
		Formats      []string                  `json:"formats"`
	} `json:"page"`
	NotifyWhen       []string `json:"notify_when"`
	NotifyAbout      string   `json:"notify_about"`
	NotifySummary    bool     `json:"notify_summary"`
	NotifyScreenshot bool     `json:"notify_screenshot"`
	Notify           []string `json:"notify"`
	KeepDays         int      `json:"keep_days"`
	Limit            int      `json:"limit"`
	Scope            string   `json:"scope"`
	IncludePaths     []string `json:"include_paths"`
	ExcludePaths     []string `json:"exclude_paths"`
	MaxDepth         int      `json:"max_depth"`
}

// names reports whether all destinations are given by the names the server has.
func (w *watch) names() bool {
	for _, to := range w.Notify {
		if strings.ContainsAny(to, ":/@…") {
			return false
		}
	}
	return true
}

func writeMonitor(ctx context.Context, c *call) ([]block, error) {
	var q watch
	if err := c.read(&q); err != nil {
		return nil, err
	}
	if q.Name == "" {
		return nil, failure.New(failure.InvalidRequest, "name: the call names no monitor")
	}
	if !q.names() {
		return nil, failure.New(failure.InvalidRequest, "notify: give the name of a destination that the server has, not an address. Its user names one in the server's environment, as in WEBB_NOTIFY_TEAM for team")
	}
	definition, err := definitionOf(c.arguments)
	if err != nil {
		return nil, err
	}
	trial, err := c.Monitors.Try(ctx, q.Name, definition, false)
	if err != nil {
		return nil, err
	}
	if trial.Outcome == client.Unchanged {
		m, err := c.Monitors.Monitor(ctx, q.Name)
		if err != nil {
			return nil, err
		}
		return text("It says so already. " + standing(m)), nil
	}
	var before time.Time // of its last check
	if trial.Outcome == client.Changed {
		old, err := c.replaces(ctx, &q)
		if err != nil {
			return nil, err
		}
		before = old.CheckedAt
	}
	since, err := c.Monitors.Newest(ctx)
	if err != nil {
		return nil, err
	}
	m, err := c.Monitors.Write(ctx, q.Name, definition)
	if err != nil {
		return nil, err
	}
	did := m.Name + ": " + m.Outcome + c.there()
	if len(q.Notify) == 0 {
		did += ", and tells nobody, since notify is not given"
	}
	did += "."
	if !c.Monitors.Due(m, before) {
		return text(did + " It reads what it read before. " + standing(m)), nil
	}
	return c.checked(ctx, q.Name, did, func(ctx context.Context) (*client.Check, []client.Change, error) {
		return c.Monitors.Wait(ctx, q.Name, before, since)
	})
}

// definitionOf is what a call says of a monitor.
func definitionOf(arguments jsontext.Value) ([]byte, error) {
	var options map[string]jsontext.Value
	if err := json.Unmarshal(arguments, &options); err != nil {
		return nil, err
	}
	delete(options, "name")
	delete(options, "replace")
	return wire.Write(options)
}

// replaces returns the monitor that is to be replaced. It refuses when nobody spoke of
// that, and when the monitor would lose something this tool cannot say.
func (c *call) replaces(ctx context.Context, q *watch) (*client.Monitor, error) {
	old, err := c.Monitors.Monitor(ctx, q.Name)
	if err != nil {
		return nil, err
	}
	if !q.Replace {
		return nil, failure.New(failure.InvalidRequest, "name: there is a monitor %s already, which was told %s. Take another name or, if it is to be replaced whole, call with replace", q.Name, old.Definition)
	}
	var has watch
	why := ""
	if err := wire.Read(old.Definition, &has); err != nil {
		why = failure.Of(err).Message
	} else if !has.names() {
		why = "it sends changes to an address"
	}
	if why != "" {
		return nil, failure.New(failure.InvalidRequest, "replace: the monitor %s has options that this tool does not (%s), and would lose them. Ask the user to change it, with webb monitor or the API", q.Name, why)
	}
	return old, nil
}

// checked waits for a check and says what it found, below what was done before it.
func (c *call) checked(ctx context.Context, name, did string, check func(ctx context.Context) (*client.Check, []client.Change, error)) ([]block, error) {
	waiting, cancel := context.WithTimeout(ctx, cmp.Or(c.patience, waitForPart))
	defer cancel()
	k, found, err := check(waiting)
	if waiting.Err() != nil && ctx.Err() == nil {
		return text(did + " The check is still under way: list_monitors with name: " + name + " shows later what came of it."), nil
	}
	if err != nil {
		return nil, err
	}
	r := newReading()
	r.head = did + " The check found " + k.String() + "."
	if err := c.aside(ctx, r, name, k); err != nil {
		return nil, err
	}
	if len(found) > 0 && found[0].Kind == "initial" {
		one, err := c.Monitors.Change(ctx, found[0].ID)
		if err != nil {
			return nil, err
		}
		found[0] = *one
	}
	r.changes(found[:min(len(found), maxFound)])
	if len(found) > maxFound {
		r.say("read_changes with monitor: " + name + " gives the others.")
	}
	r.end("")
	return text(r.whole()), nil
}

// aside adds why pages could not be read, and what a reader should know of the others.
func (c *call) aside(ctx context.Context, r *reading, name string, k *client.Check) error {
	var lines, notes, warnings []string
	if k.Error != nil {
		lines = append(lines, said(k.Error))
	}
	pages, err := c.Monitors.Pages(ctx, name)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if p.State == "failed" && p.Error != nil && len(lines) < maxFound {
			lines = append(lines, written(p.URL)+": "+said(p.Error))
		}
		if p.Expected() && len(notes) < maxFound {
			notes = append(notes, "Note: "+written(p.URL)+" was never there, and is told as new when it appears.")
		}
		if p.Warnings != nil && len(warnings) < maxFound {
			warnings = append(warnings, written(p.URL)+": "+oneLine(p.Warnings.String()))
		}
	}
	if notes != nil {
		r.say(strings.Join(notes, "\n"))
	}
	if warnings != nil {
		r.add("To know of what was read:", "note", strings.Join(warnings, "\n"))
	}
	if lines != nil {
		r.add("Not read:", "message", strings.Join(lines, "\n"))
	}
	return nil
}

func controlMonitor(ctx context.Context, c *call) ([]block, error) {
	var q struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := c.read(&q); err != nil {
		return nil, err
	}
	var m *client.Monitor
	var err error
	switch q.Action {
	case "check":
		return c.checked(ctx, q.Name, q.Name+":", func(ctx context.Context) (*client.Check, []client.Change, error) {
			return c.Monitors.Check(ctx, q.Name)
		})
	case "pause":
		m, err = c.Monitors.Pause(ctx, q.Name)
	case "resume":
		m, err = c.Monitors.Resume(ctx, q.Name)
	default:
		return nil, failure.New(failure.InvalidRequest, "action: this is check, pause or resume")
	}
	if err != nil {
		return nil, err
	}
	return text(standing(m)), nil
}

func deleteMonitor(ctx context.Context, c *call) ([]block, error) {
	var q struct {
		Name string `json:"name"`
	}
	if err := c.read(&q); err != nil {
		return nil, err
	}
	if q.Name == "" {
		return nil, failure.New(failure.InvalidRequest, "name: the call names no monitor")
	}
	if err := c.Monitors.Delete(ctx, q.Name); err != nil {
		return nil, err
	}
	return text(q.Name + " is deleted, with all it had recorded."), nil
}
