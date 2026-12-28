package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/file"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/wire"
)

// patience is how long the command that writes a monitor waits for its check.
const patience = 30 * time.Second

// server adds the option of which server is asked, and returns what makes its client once
// it is parsed.
func (c *call) server() func() (*client.Client, error) {
	at := c.flags.String("server", cmp.Or(c.env("WEBB_SERVER"), client.Default), "ask the webb server at this `address`")
	return func() (*client.Client, error) {
		return client.New(client.Options{Server: *at, Token: c.env("WEBB_TOKEN"), Version: release()})
	}
}

// advice says what may help after a server's failure.
func (c *call) advice(err error) string {
	if _, ok := errors.AsType[*client.Unreachable](err); ok {
		return `Start one with "webb serve", or name yours with --server or WEBB_SERVER.`
	}
	switch {
	case failure.Is(err, client.Unauthorized) && c.env("WEBB_TOKEN") == "":
		return "The server's token is read from WEBB_TOKEN, which is not set here."
	case failure.Is(err, client.Unauthorized):
		return "The token in WEBB_TOKEN is not the one this server was started with."
	case failure.Is(err, client.UnknownMonitor):
		return `"webb monitor list" gives those there are.`
	case failure.Is(err, client.UnknownSession):
		return `"webb session list" gives those there are.`
	case failure.Is(err, client.UnknownDestination):
		return `"webb destination list" gives those there are.`
	}
	return ""
}

// forEach does something with each that is named, and goes on after one it could not be
// done with.
func (c *call) forEach(ctx context.Context, names []string, do func(name string) error) error {
	wrong, tip := false, ""
	for _, name := range names {
		err := do(name)
		switch code := failure.Of(err); {
		case err == nil:
		case errors.Is(err, errReported):
			wrong = true
		case code == nil || code.Code == client.Unauthorized:
			return err
		default:
			c.tell(name, err)
			wrong, tip = true, cmp.Or(tip, c.advice(err))
		}
	}
	if tip != "" {
		fmt.Fprintln(c.err, tip)
	}
	if wrong {
		return errReported
	}
	return nil
}

// named has a command that takes names, and no options but the server, do something with
// each.
func (c *call) named(ctx context.Context, do func(s *client.Client, name string) error) error {
	connect := c.server()
	names, err := c.parse(1, 1000)
	if err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	return c.forEach(ctx, names, func(name string) error { return do(s, name) })
}

func addMonitor(ctx context.Context, c *call) error {
	d := monitors.Defaults()
	var proxy list
	c.flags.Var(&proxy, "proxy", "read the page through the proxy that the server has under this `name`; of several with commas, through the next when it is refused by one")
	page, connect := c.page(func(o *scrape.Options) error { o.Proxy = scrape.Ways(proxy); return nil }), c.server()
	c.crawling(&d.Options)
	f := c.flags
	ofSite := f.Bool("site", false, "watch the site at the address, as webb crawl reads it")
	f.StringVar(&d.Schedule, "schedule", "", "check at these `times`: \"every 30m\", \"daily at 9:00\", or a cron expression")
	f.StringVar(&d.Timezone, "timezone", d.Timezone, "the time `zone` of the schedule's times of day, such as Europe/Berlin")
	f.Var((*repeated)(&d.Notify), "notify", "send changes to this `destination`, by the name the server has for it, or an address; may be repeated")
	f.Var((*repeated)(&d.NotifyWhen), "notify-when", "send only changes that meet a `condition`, such as \"price falls by 5%\"; may be repeated, and one is enough")
	f.StringVar(&d.NotifyAbout, "notify-about", "", "say in `words` which changes matter, and have the server's language model judge them; the others are recorded and not sent")
	f.BoolVar(&d.NotifySummary, "notify-summary", false, "have the server's language model summarize each change")
	f.BoolVar(&d.NotifyScreenshot, "notify-screenshot", false, "show with each change where on the page it is")
	f.IntVar(&d.KeepDays, "keep-days", d.KeepDays, "keep the history for this `number` of days")
	replace := f.Bool("replace", false, "write it even if there is another monitor of this name")
	dry := f.Bool("dry-run", false, "say what would be written, and what it takes from the page now")
	args, err := c.parse(2, 1000)
	if err != nil {
		return err
	}
	if d.Page, err = page(); err != nil {
		return err
	}
	if !c.given("formats") {
		d.Page.Formats = nil // they follow from the other options
	}
	name := args[0]
	for _, at := range args[1:] {
		// A schedule without quotation marks leaves its second word here.
		if !strings.ContainsAny(at, ".:/") && at != "localhost" {
			return usageError{fmt.Sprintf(`%q is no address; what has spaces is written in quotation marks, as in --schedule "every 30m", and a name without a dot as http://%s`, at, at)}
		}
	}
	switch {
	case d.Schedule == "":
		return usageError{`monitor add needs --schedule, such as --schedule "every 30m"`}
	case *ofSite && len(args) > 2:
		return usageError{"--site takes the address of one site"}
	case *ofSite:
		d.Site = args[1]
	default:
		d.URLs = args[1:]
	}
	definition, err := given(d, monitors.Defaults())
	if err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	m, err := s.Try(ctx, name, definition, *dry)
	if err != nil {
		return err
	}
	var old *client.Monitor
	if m.Outcome == client.Changed {
		if old, err = s.Monitor(ctx, name); err != nil {
			return err
		}
		if !*replace {
			c.tell(name, fmt.Errorf("there is a monitor of this name, and writing this one replaces it whole. --replace says that this is meant. What changes: %s", differences(old.Definition, m.Definition)))
			return errReported
		}
	}
	if *dry {
		return c.wrote(m, old, true)
	}
	var checked time.Time
	if old != nil {
		checked = old.CheckedAt
	}
	since, err := s.Newest(ctx)
	if err != nil {
		return err
	}
	if m, err = s.Write(ctx, name, definition); err != nil {
		return err
	}
	if len(d.Notify) == 0 && m.Outcome != client.Unchanged {
		defer fmt.Fprintf(c.err, "Without --notify nobody is told when it changes. \"webb changes %s\" shows it.\n", name)
	}
	if err := c.wrote(m, old, false); err != nil || m.Outcome == client.Unchanged || !s.Due(m, checked) {
		return err
	}
	return c.firstCheck(ctx, s, name, checked, since, patience)
}

// firstCheck says what the check found that follows from writing a monitor, as far as it
// ends in a time: the one after its last, whose changes come after a cursor.
func (c *call) firstCheck(ctx context.Context, s *client.Client, name string, last time.Time, since string, within time.Duration) error {
	waiting, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	k, changes, err := s.Wait(waiting, name, last, since)
	if waiting.Err() != nil && ctx.Err() == nil {
		fmt.Fprintf(c.err, "The check is still under way: \"webb monitor check %s\" waits for it and says what was found.\n", name)
		return nil
	}
	if err != nil {
		return err
	}
	first := 0
	for first < len(changes) && changes[first].Kind == "initial" {
		first++
	}
	if first > 0 {
		one, err := s.Change(ctx, changes[0].ID)
		if err != nil {
			return err
		}
		c.stands(one.URL, one.Title, one.After, nil, one.Conditions)
	}
	return c.checked(ctx, s, name, k, changes[first:])
}

// stands says how a page stands: what the rules take from it, which lines were chosen, where
// that is known, and what the conditions make of what is left.
func (c *call) stands(url, title string, says *compare.Content, lines []content.Found, conditions []condition.Finding) {
	fmt.Fprintf(c.out, "  %s\n", strings.TrimSpace(oneLine(url)+"  "+oneLine(title)))
	if says != nil {
		for _, line := range says.Taken() {
			fmt.Fprintf(c.out, "  %s\n", plain(line))
		}
		if says.Entries != nil && conditions == nil {
			fmt.Fprintln(c.out, "  new entries are told, and nothing else until conditions (notify_when) name it")
		}
		if lines != nil {
			c.chosen(lines, says.Markdown)
		}
	}
	for _, f := range conditions {
		fmt.Fprintf(c.out, "  %s\n", judged(f, "so already", "not so now"))
	}
}

// chosen says which lines of a page each text and pattern finds, and how many are left to be
// compared.
func (c *call) chosen(lines []content.Found, left string) {
	for _, f := range lines {
		of := ""
		if f.Found > len(f.First) {
			of = ", the first"
		}
		if f.Found > 0 {
			of += ":"
		}
		fmt.Fprintf(c.out, "  %s %s: %s%s\n", f.Option, plain(oneLine(f.Text)), count(f.Found, "line"), of)
		for _, line := range f.First {
			fmt.Fprintf(c.out, "    %s\n", plain(line))
		}
	}
	n := 0
	for line := range content.Lines(left) {
		if line.Seen != "" {
			n++
		}
	}
	fmt.Fprintf(c.out, "  compared: %s\n", count(n, "line"))
}

// given is what a value says that another does not, as JSON in its order: of a monitor
// that is written, the options that are not as by default.
func given(v, base any) (jsontext.Value, error) {
	text, err := wire.Write(v)
	if err != nil {
		return nil, err
	}
	other, err := wire.Write(base)
	if err != nil {
		return nil, err
	}
	return without(text, other)
}

// without is an object without the members that are the same in another.
func without(object, other jsontext.Value) (jsontext.Value, error) {
	var same map[string]jsontext.Value
	if err := json.Unmarshal(other, &same); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	from, to := jsontext.NewDecoder(bytes.NewReader(object)), jsontext.NewEncoder(&out)
	if _, err := from.ReadToken(); err != nil {
		return nil, err
	}
	if err := to.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	for from.PeekKind() == '"' {
		name, err := from.ReadToken()
		if err != nil {
			return nil, err
		}
		key := name.String()
		value, err := from.ReadValue()
		if err != nil {
			return nil, err
		}
		if bytes.Equal(value, same[key]) {
			continue
		}
		if value.Kind() == '{' && same[key].Kind() == '{' {
			if value, err = without(value.Clone(), same[key]); err != nil {
				return nil, err
			}
		}
		if err := errors.Join(to.WriteToken(jsontext.String(key)), to.WriteValue(value)); err != nil {
			return nil, err
		}
	}
	if err := to.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// wrote says what writing a monitor did, or would do, and what a trial read, which fails
// when it could not. old is the monitor as it was, nil when there was none, and dry that
// nothing was written.
func (c *call) wrote(m, old *client.Monitor, dry bool) error {
	line := fmt.Sprintf("%-9s  %s", m.Outcome, m.Name)
	if dry && m.Outcome != client.Unchanged {
		line += " (dry run)"
	}
	if m.Outcome == client.Changed && old != nil {
		line += ": " + differences(old.Definition, m.Definition)
	}
	fmt.Fprintln(c.out, line)
	r := m.Reading
	if r == nil {
		return nil
	}
	if r.Error != nil {
		c.tell(oneLine(r.URL), errors.New(oneLine(r.Error.Error())))
		return errReported
	}
	c.stands(r.URL, r.Title, r.Content, r.Lines, r.Conditions)
	if r.Warnings != nil {
		c.tell(oneLine(r.URL), errors.New(oneLine(r.Warnings.String())))
	}
	return nil
}

// differences says which options of a monitor change, and how, as far as they are shown.
func differences(old, now jsontext.Value) string {
	var out []string
	var compare func(within string, old, now jsontext.Value)
	compare = func(within string, old, now jsontext.Value) {
		var before, after map[string]jsontext.Value
		if json.Unmarshal(old, &before) != nil || json.Unmarshal(now, &after) != nil {
			return
		}
		names := map[string]bool{}
		for _, options := range []map[string]jsontext.Value{before, after} {
			for name := range options {
				names[name] = true
			}
		}
		for _, name := range sorted(names) {
			was, is := before[name], after[name]
			switch {
			case bytes.Equal(canonical(was), canonical(is)):
			case was == nil && is.Kind() == '{' && name == "page":
				compare(name+".", jsontext.Value("{}"), is)
			case was == nil:
				out = append(out, fmt.Sprintf("%s (now %s)", within+name, short(is)))
			case is == nil && was.Kind() == '{' && name == "page":
				compare(name+".", was, jsontext.Value("{}"))
			case is == nil:
				out = append(out, fmt.Sprintf("%s (no longer %s)", within+name, short(was)))
			case was.Kind() == '{' && is.Kind() == '{' && name == "page":
				compare(name+".", was, is)
			default:
				out = append(out, fmt.Sprintf("%s (%s, now %s)", within+name, short(was), short(is)))
			}
		}
	}
	compare("", old, now)
	if out == nil {
		return "a value that is not shown"
	}
	return strings.Join(out, ", ")
}

func canonical(v jsontext.Value) jsontext.Value {
	v = v.Clone()
	if v != nil {
		v.Canonicalize() // what it cannot read stays as it is
	}
	return v
}

// short is an option's value on a line: a text as it is, a list with commas, and the rest
// as JSON.
func short(v jsontext.Value) string {
	const most = 60
	text := string(v)
	var one string
	var several []string
	if json.Unmarshal(v, &one) == nil {
		text = one
	} else if json.Unmarshal(v, &several) == nil && len(several) > 0 {
		text = strings.Join(several, ", ")
	}
	if text = oneLine(text); len([]rune(text)) > most {
		text = string([]rune(text)[:most]) + "…"
	}
	return text
}

func listMonitors(ctx context.Context, c *call) error {
	connect := c.server()
	asJSON := c.flags.Bool("json", false, "print the API's JSON, a monitor a line")
	if _, err := c.parse(0, 0); err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	all, err := s.Monitors(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		for _, m := range all {
			fmt.Fprintf(c.out, "%s\n", m.Raw)
		}
		return nil
	}
	if len(all) == 0 {
		fmt.Fprintln(c.err, `There are no monitors. "webb monitor add" makes one.`)
		return nil
	}
	t := c.table("NAME", "STATE", "PAGES", "CHECKED", "NEXT", "")
	for _, m := range all {
		t.line(m.Name, m.State, fmt.Sprint(m.PageCount), at(m.CheckedAt), at(m.NextCheckAt), strings.Join(troubles(&m), "; "))
	}
	return t.Flush()
}

// troubles are what is wrong with a monitor, on a line each.
func troubles(m *client.Monitor) (out []string) {
	if m.Error != nil {
		out = append(out, oneLine(m.Error.Error()))
	}
	if m.FailedCount > 0 {
		out = append(out, count(m.FailedCount, "page")+" could not be read")
	}
	for _, u := range m.Undelivered {
		line := oneLine(u.To) + " could not be told: " + oneLine(u.Error.Message)
		if !u.NextTryAt.IsZero() {
			line += ", next try " + at(u.NextTryAt)
		}
		out = append(out, line)
	}
	return out
}

func showMonitors(ctx context.Context, c *call) error {
	connect := c.server()
	pages := c.flags.Bool("pages", false, "list the pages they hold")
	checks := c.flags.Bool("checks", false, "list their last checks")
	asJSON := c.flags.Bool("json", false, "print the API's JSON, an object a line")
	names, err := c.parse(1, 1000)
	if err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	var shown []file.Shown
	hidden := false
	err = c.forEach(ctx, names, func(name string) error {
		if (*pages || *checks) && !*asJSON && len(names) > 1 {
			fmt.Fprintln(c.out, name)
		}
		if *pages {
			if err := c.showPages(ctx, s, name, *asJSON); err != nil {
				return err
			}
		}
		if *checks {
			if err := c.showChecks(ctx, s, name, *asJSON); err != nil {
				return err
			}
		}
		if *pages || *checks {
			return nil
		}
		m, err := s.Monitor(ctx, name)
		if err != nil {
			return err
		}
		if *asJSON {
			fmt.Fprintf(c.out, "%s\n", m.Raw)
			return nil
		}
		about := []string{standing(m)}
		about = append(about, troubles(m)...)
		if missing := hides(m.Definition); missing != "" {
			about, hidden = append(about, missing), true
		}
		shown = append(shown, file.Shown{Name: m.Name, Definition: m.Definition, About: about})
		return nil
	})
	if len(shown) > 0 {
		var top []string
		if hidden {
			top = []string{"… stands for what webb does not show. A file with it cannot be applied:", "write the values in its place first."}
		}
		if wrong := file.Write(c.out, top, shown); wrong != nil {
			return wrong
		}
	}
	return err
}

// standing is how a monitor is doing, on one line.
func standing(m *client.Monitor) string {
	out := m.State + ", " + count(m.PageCount, "page")
	if !m.CheckedAt.IsZero() {
		out += ", checked " + at(m.CheckedAt)
	}
	if !m.NextCheckAt.IsZero() {
		out += ", next " + at(m.NextCheckAt)
	}
	return out
}

// hides says which options of a definition stand without what the server does not show: a
// value, or a part of a destination's address.
func hides(definition jsontext.Value) string {
	const mark = "…"
	var out []string
	from := jsontext.NewDecoder(bytes.NewReader(definition))
	for {
		token, err := from.ReadToken()
		if err != nil {
			break
		}
		at := string(from.StackPointer())
		if token.Kind() == '"' && (token.String() == mark || strings.HasPrefix(at, "/notify/") && strings.Contains(token.String(), mark)) {
			out = append(out, strings.ReplaceAll(at[1:], "/", "."))
		}
	}
	if out == nil {
		return ""
	}
	return "to be filled in: " + strings.Join(out, ", ")
}

func (c *call) showPages(ctx context.Context, s *client.Client, name string, asJSON bool) error {
	pages, err := s.Pages(ctx, name)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if asJSON {
			fmt.Fprintf(c.out, "%s\n", p.Raw)
			continue
		}
		fmt.Fprintf(c.out, "%-7s  %-16s  %s\n", p.State, at(p.ReadAt), strings.TrimSpace(oneLine(p.URL)+"  "+oneLine(p.Title)))
		if !p.ChangedAt.IsZero() {
			fmt.Fprintf(c.out, "         changed %s\n", at(p.ChangedAt))
		}
		if p.Error != nil {
			fmt.Fprintf(c.out, "         %s\n", oneLine(p.Error.Error()))
		}
		if p.Warnings != nil {
			fmt.Fprintf(c.out, "         %s\n", oneLine(p.Warnings.String()))
		}
		for _, aside := range p.SetAside {
			fmt.Fprintf(c.out, "         differs and is not told (%s):\n", aside.Reason)
			for _, line := range aside.Lines {
				fmt.Fprintf(c.out, "           %s %s\n", marks[line.Op], oneLine(line.Text))
			}
			for _, area := range aside.Areas {
				fmt.Fprintf(c.out, "           ~ %s\n", area.Text())
			}
			if aside.CutCount > 0 {
				fmt.Fprintf(c.out, "           … and %d more\n", aside.CutCount)
			}
		}
	}
	return nil
}

func (c *call) showChecks(ctx context.Context, s *client.Client, name string, asJSON bool) error {
	checks, err := s.Checks(ctx, name)
	if err != nil {
		return err
	}
	for _, k := range checks {
		if asJSON {
			fmt.Fprintf(c.out, "%s\n", k.Raw)
			continue
		}
		fmt.Fprintf(c.out, "%s  %s, took %s\n", at(k.EndedAt), found(&k), wire.Duration(k.EndedAt.Sub(k.StartedAt).Round(100*time.Millisecond)))
	}
	return nil
}

// found is what a check came to, on one line.
func found(k *client.Check) string {
	if k.Error == nil {
		return k.String()
	}
	return k.String() + "; " + oneLine(k.Error.Error())
}

func checkMonitors(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		k, changes, err := s.Check(ctx, name)
		if err != nil {
			return err
		}
		return c.checked(ctx, s, name, k, changes)
	})
}

// checked says what a check came to: the changes it found, how many pages it read, and
// what is to be known of them. It fails when one could not be read.
func (c *call) checked(ctx context.Context, s *client.Client, name string, k *client.Check, changes []client.Change) error {
	c.showAll(changes, nil)
	fmt.Fprintf(c.out, "%s: %s\n", name, found(k))
	pages, err := s.Pages(ctx, name)
	if err != nil {
		return err
	}
	expected := false
	for _, p := range pages {
		expected = expected || p.Expected()
		switch {
		case p.Error != nil && p.State == "failed":
			c.tell(oneLine(p.URL), errors.New(oneLine(p.Error.Error())))
		case p.Warnings != nil:
			c.tell(oneLine(p.URL), errors.New(oneLine(p.Warnings.String())))
		}
	}
	if expected {
		fmt.Fprintln(c.err, "A page that was never there is told as new when it appears.")
	}
	if k.Error != nil || k.PageCounts["failed"] > 0 {
		return errReported
	}
	return nil
}

func pauseMonitors(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		_, err := s.Pause(ctx, name)
		if err == nil {
			fmt.Fprintf(c.out, "paused   %s\n", name)
		}
		return err
	})
}

func resumeMonitors(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		m, err := s.Resume(ctx, name)
		if err == nil {
			fmt.Fprintf(c.out, "resumed  %s: next check %s\n", name, at(m.NextCheckAt))
		}
		return err
	})
}

func deleteMonitors(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		err := s.Delete(ctx, name)
		if err == nil {
			fmt.Fprintf(c.out, "deleted  %s\n", name)
		}
		return err
	})
}

// A table is written in columns.
type table struct{ *tabwriter.Writer }

func (c *call) table(names ...string) table {
	t := table{tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)}
	t.line(names...)
	return t
}

func (t table) line(cells ...string) {
	for len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	fmt.Fprintln(t, strings.Join(cells, "\t"))
}

func sorted[V any](m map[string]V) []string {
	var out []string
	for name := range m {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func count(n int, what string) string {
	switch {
	case n == 1:
	case strings.HasSuffix(what, "s"):
		what += "es"
	default:
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}
