package main

import (
	"context"
	"fmt"

	"github.com/gotry-io/webb/internal/client"
)

func listDestinations(ctx context.Context, c *call) error {
	connect := c.server()
	asJSON := c.flags.Bool("json", false, "print the API's JSON, a destination a line")
	if _, err := c.parse(0, 0); err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	all, err := s.Destinations(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		for _, d := range all {
			fmt.Fprintf(c.out, "%s\n", d.Raw)
		}
		return nil
	}
	if len(all) == 0 {
		fmt.Fprintln(c.err, "The server knows no destinations. WEBB_NOTIFY_<NAME> in its environment holds the address of one.")
		return nil
	}
	t := c.table("NAME", "KIND")
	for _, d := range all {
		t.line(d.Name, d.Kind)
	}
	return t.Flush()
}

func testDestinations(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		err := s.TestDestination(ctx, name)
		if err == nil {
			fmt.Fprintf(c.out, "sent  %s\n", name)
		}
		return err
	})
}
