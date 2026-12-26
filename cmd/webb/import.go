package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotry-io/webb/internal/changedetection"
	"github.com/gotry-io/webb/internal/file"
)

// importChangedetection prints what a backup of changedetection.io holds as a file of
// monitors.
func importChangedetection(ctx context.Context, c *call) error {
	names, err := c.parse(1, 1)
	if err != nil {
		return err
	}
	b, err := changedetection.Open(names[0])
	if err != nil {
		return err
	}
	made, err := b.Monitors(ctx)
	if err != nil {
		return err
	}
	if err := file.Write(c.out, made.About, made.Monitors); err != nil {
		return err
	}
	active := len(made.Monitors) - len(made.Out)
	left := ""
	if made.Less > 0 {
		left = fmt.Sprintf(", %d with something left out: look for \"left out\" in the file", made.Less)
	}
	fmt.Fprintf(c.err, "%s%s.\n", count(active, "monitor"), left)
	if made.Out != nil {
		fmt.Fprintf(c.err, "Not watched, and written as comments with the reason: %s\n", strings.Join(made.Out, ", "))
	}
	if active > 0 {
		next := ""
		if made.Names != nil {
			next += "set " + strings.Join(made.Names, ", ") + " for the server, "
		}
		if made.Hidden {
			next += "fill in what is …, "
		}
		fmt.Fprintf(c.err, "Next: read the file, %sand try it with \"webb monitor apply <file> --dry-run\".\n", next)
	}
	for _, one := range b.Unread {
		fmt.Fprintf(c.err, "webb: could not read %s\n", one)
	}
	if b.Unread != nil {
		return errReported
	}
	return nil
}
