package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/mcp"
	"github.com/gotry-io/webb/internal/site"
)

// answerAssistant is an assistant's tool until its input or ctx ends. Standard output
// holds messages of the protocol only.
func answerAssistant(ctx context.Context, c *call) error {
	reach := c.reach()
	private := c.flags.Bool("allow-private", false, "read pages of private networks and of this machine too")
	var hosts list
	c.flags.Var(&hosts, "allow-host", "read the pages of this `host` wherever it is; may be repeated")
	pages := c.flags.Int("browser-pages", 2, "open at most this `number` of pages at a time in the browser")
	at := c.flags.String("server", c.env("WEBB_SERVER"), "also give it the monitors of the webb server at this `address`")
	if _, err := c.parse(0, 0); err != nil {
		return err
	}
	var monitors *client.Client
	if *at != "" {
		var err error
		if monitors, err = client.New(client.Options{Server: *at, Token: c.env("WEBB_TOKEN"), Version: release()}); err != nil {
			return err
		}
		defer monitors.Close()
	}
	if *pages < 1 {
		return usageError{"--browser-pages takes a number from 1"}
	}
	t, err := reach(&address.Guard{Private: *private, Hosts: hosts}, *pages)
	if err != nil {
		return err
	}
	defer t.close()
	log := slog.New(slog.NewTextHandler(c.err, nil))
	log.Info("webb answers an assistant on standard input and output", "version", release())
	crawler := site.Crawler{Client: t.client, Reader: site.Bounded(t.reader, maxPages)}
	s := &mcp.Server{Crawler: crawler, Crawls: crawler, Monitors: monitors, Version: release(), Log: log}
	return s.Serve(ctx, os.Stdin, c.out)
}
