package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/file"
)

// applyFiles writes the monitors of files, once the server would take them all.
func applyFiles(ctx context.Context, c *call) error {
	connect := c.server()
	dry := c.flags.Bool("dry-run", false, "say what would be written and deleted, and do neither")
	only := c.flags.Bool("delete-others", false, "delete the monitors that are in none of the files, with their history")
	names, err := c.parse(1, 1000)
	if err != nil {
		return err
	}
	all, wrong := inFiles(names)
	if wrong != nil {
		return c.mistakes(wrong)
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	there, err := s.Monitors(ctx)
	if err != nil {
		return err
	}
	held := map[string]*client.Monitor{}
	for i, m := range there {
		held[m.Name] = &there[i]
	}
	tried := make([]*client.Monitor, len(all))
	for i, m := range all {
		tried[i], err = s.Try(ctx, m.Name, m.Definition, false)
		switch code := failure.Of(err); {
		case err == nil:
		case code != nil && (code.Code == failure.InvalidRequest || code.Code == failure.AddressNotAllowed):
			wrong = append(wrong, m.Mistake(code.Message))
		default:
			return err
		}
	}
	if wrong != nil {
		return c.mistakes(wrong)
	}
	var unread error // of the pages a dry run read
	for i, m := range all {
		shown := tried[i]
		switch {
		case shown.Outcome == client.Unchanged:
		case !*dry:
			if shown, err = s.Write(ctx, m.Name, m.Definition); err != nil {
				return fmt.Errorf("%s: %w", m.Name, err)
			}
		case tries(m):
			if shown, err = s.Try(ctx, m.Name, m.Definition, true); err != nil {
				return fmt.Errorf("%s: %w", m.Name, err)
			}
		}
		if c.wrote(shown, held[m.Name], *dry) != nil {
			unread = errReported
		}
		delete(held, m.Name)
	}
	others := sorted(held)
	if !*only {
		if others != nil {
			fmt.Fprintf(c.err, "In none of the files, and left as they are: %s\n", strings.Join(others, ", "))
		}
		return unread
	}
	for _, name := range others {
		if *dry {
			fmt.Fprintf(c.out, "%-9s  %s (dry run)\n", "deleted", name)
			continue
		}
		if err := s.Delete(ctx, name); err != nil && !failure.Is(err, client.UnknownMonitor) {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(c.out, "%-9s  %s\n", "deleted", name)
	}
	return unread
}

// inFiles reads the monitors of all files. A name stands in one of them once.
func inFiles(names []string) (all []*file.Monitor, wrong []*file.Mistake) {
	for _, name := range names {
		text, err := os.ReadFile(name)
		if err != nil {
			wrong = append(wrong, &file.Mistake{File: name, What: plainly(err).Error()})
			continue
		}
		monitors, mistakes := file.Read(name, text)
		wrong = append(wrong, mistakes...)
		for _, m := range monitors {
			if i := slices.IndexFunc(all, func(other *file.Monitor) bool { return other.Name == m.Name }); i >= 0 {
				wrong = append(wrong, m.Mistake("this monitor is in "+all[i].Place()+" too"))
				continue
			}
			all = append(all, m)
		}
	}
	return all, wrong
}

func (c *call) mistakes(all []*file.Mistake) error {
	for _, m := range all {
		fmt.Fprintf(c.err, "webb: %v\n", m)
	}
	fmt.Fprintln(c.err, "Nothing was written.")
	return errMistaken
}

// tries reports whether a monitor looks for texts, or waits for something, so that a dry run
// shows what it finds.
func tries(m *file.Monitor) bool {
	var d struct {
		NotifyWhen []string `json:"notify_when"`
		Page       struct {
			IncludeLines []string `json:"include_lines"`
			ExcludeLines []string `json:"exclude_lines"`
		} `json:"page"`
	}
	return json.Unmarshal(m.Definition, &d) == nil && (d.NotifyWhen != nil || d.Page.IncludeLines != nil || d.Page.ExcludeLines != nil)
}
