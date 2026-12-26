package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
)

const (
	// maxShown is how much of a difference is shown to a person, in characters.
	maxShown = 4000
	// A server is asked to wait this long for changes to come.
	waiting = 30 * time.Second
	// One that does not answer is asked again after a pause, and so is one that did not wait.
	pauseSilent = 2 * time.Second
	pauseEmpty  = time.Second
)

func showChanges(ctx context.Context, c *call) error {
	connect := c.server()
	f := c.flags
	last := f.Int("last", 20, "begin with the newest, this `number` of them")
	cursor := f.String("cursor", "", "begin after the change with this `cursor`")
	follow := f.Bool("follow", false, "go on with those that come, until it is stopped")
	asJSON := f.Bool("json", false, "print the API's JSON, a change a line")
	args, err := c.parse(0, 1)
	if err != nil {
		return err
	}
	if *last < 1 {
		return usageError{"--last takes a number from 1"}
	}
	q := client.Query{Cursor: *cursor}
	if *cursor == "" {
		q.Last = *last
	} else if c.given("last") {
		return usageError{"--last and --cursor are two ways to say where to begin"}
	}
	if len(args) > 0 {
		q.Monitor = args[0]
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	say := c.showAll
	if *asJSON {
		say = func(changes []client.Change) {
			for _, k := range changes {
				fmt.Fprintf(c.out, "%s\n", k.Raw)
			}
		}
	}
	for {
		changes, next, err := s.Changes(ctx, q)
		if err != nil {
			return err
		}
		say(changes)
		q.Cursor, q.Last = next, 0
		if len(changes) == 0 {
			break
		}
	}
	if !*follow {
		return nil
	}
	return c.follow(ctx, clock.System{}, s, q, say)
}

// given reports whether an option was given.
func (c *call) given(name string) (is bool) {
	c.flags.Visit(func(f *flag.Flag) { is = is || f.Name == name })
	return is
}

// follow goes on with the changes that come until ctx ends, whatever becomes of the
// server meanwhile.
func (c *call) follow(ctx context.Context, clock clock.Clock, s *client.Client, q client.Query, say func([]client.Change)) error {
	q.Wait = waiting
	silent := false
	for {
		asked := clock.Now()
		changes, next, err := s.Changes(ctx, q)
		_, gone := errors.AsType[*client.Unreachable](err)
		var pause time.Duration
		switch {
		case ctx.Err() != nil:
			return nil
		case gone:
			if !silent {
				fmt.Fprintf(c.err, "webb: %v; asking again until it does\n", err)
			}
			silent, pause = true, pauseSilent
		case err != nil:
			return err
		default:
			if silent {
				fmt.Fprintln(c.err, "webb: the server answers again")
			}
			silent = false
			say(changes)
			q.Cursor = next
			if len(changes) == 0 && clock.Now().Sub(asked) < pauseEmpty {
				pause = pauseEmpty // it is about to stop
			}
		}
		if clock.Sleep(ctx, pause) != nil {
			return nil
		}
	}
}

// showAll shows changes to a person, the pages of a monitor's first check as one.
func (c *call) showAll(changes []client.Change) {
	for i := 0; i < len(changes); {
		k := &changes[i]
		n := 1
		if k.First {
			for i+n < len(changes) && changes[i+n].First && changes[i+n].Monitor == k.Monitor {
				n++
			}
		}
		i += n
		if k.First {
			fmt.Fprintf(c.out, "%s  %s  %s of its first check\n", at(changes[i-1].At), k.Monitor, count(n, "page"))
			continue
		}
		c.show(k)
	}
}

func (c *call) show(k *client.Change) {
	kind := k.Kind
	if k.HeldBack {
		kind += ", held back"
	}
	fmt.Fprintf(c.out, "%s  %s  %s\n", at(k.At), k.Monitor, strings.TrimSpace(kind+"  "+oneLine(k.Title)))
	fmt.Fprintf(c.out, "  %s\n", oneLine(k.URL))
	if k.Error != nil {
		fmt.Fprintf(c.out, "  %s\n", oneLine(k.Error.Error()))
	}
	for _, f := range k.Conditions {
		fmt.Fprintf(c.out, "  %s\n", judged(f, "met", "not met"))
	}
	if k.Model != nil {
		for _, line := range k.Model.Lines() {
			fmt.Fprintf(c.out, "  %s\n", oneLine(line))
		}
	}
	if k.Difference == nil {
		return
	}
	for line := range strings.SplitSeq(plain(k.Difference.Text(maxShown)), "\n") {
		switch {
		case line == "":
		case c.colors() && line[0] == '+':
			line = "\x1b[32m" + line + "\x1b[0m"
		case c.colors() && line[0] == '-':
			line = "\x1b[31m" + line + "\x1b[0m"
		}
		fmt.Fprintln(c.out, strings.TrimRight("  "+line, " "))
	}
	fmt.Fprintln(c.out)
}

// marks are what stands before a line of a page that changed.
var marks = map[compare.Op]string{compare.Added: "+", compare.Removed: "-", compare.Moved: "~", compare.Kept: " "}

// judged is what became of a condition, on one line, with the number that was taken from
// each value.
func judged(f condition.Finding, met, unmet string) string {
	is := unmet
	switch {
	case f.Unclear != "":
		is = "cannot be judged"
	case f.Met:
		is = met
	}
	var numbers []string
	for _, v := range f.Values {
		if v.Number != nil {
			numbers = append(numbers, fmt.Sprint(*v.Number))
		}
	}
	out := is + ": " + oneLine(f.String())
	if numbers != nil {
		out += ", read as " + strings.Join(numbers, " and ")
	}
	return out
}

// colors reports whether a person sees the output in a terminal that shows them.
func (c *call) colors() bool {
	f, ok := c.out.(*os.File)
	if !ok || c.env("NO_COLOR") != "" || cmp.Or(c.env("TERM"), "dumb") == "dumb" {
		return false
	}
	about, err := f.Stat()
	return err == nil && about.Mode()&os.ModeCharDevice != 0
}

// at is a time as a person reads it, where the command runs.
func at(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// plain is a text from outside without what a terminal would act on: beside what no text
// holds, all that turns the direction of what follows, since webb's own words follow.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, chars.Clean(text))
}

func oneLine(text string) string { return strings.Join(strings.Fields(plain(text)), " ") }
