package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/api"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/mcp"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

const (
	// goodbye is how long the requests under way have when the server stops.
	goodbye = 10 * time.Second
	// maxPages are read at a time by all crawls and monitors together, and by webb mcp.
	maxPages = 50
	// dailyTokens are what a language model may use in a day unless its user says otherwise.
	dailyTokens = 1_000_000
	// minToken is how many characters a token has at least, so that it cannot be guessed.
	minToken = 16
)

// serve runs the server until ctx ends.
func serve(ctx context.Context, c *call) error {
	reach, naming := c.reach(), c.naming()
	f := c.flags
	listen := f.String("listen", "127.0.0.1:9322", "answer at this `address`; one that others can reach needs WEBB_TOKEN")
	data := f.String("data", "", "keep everything in this `directory`")
	private := f.Bool("allow-private", false, "read pages of private networks and of this machine too")
	var hosts list
	f.Var(&hosts, "allow-host", "read the pages of this `host` wherever it is; may be repeated")
	pages := f.Int("browser-pages", 2, "open at most this `number` of pages at a time in the browser")
	tokens := f.Int("model-daily-tokens", dailyTokens, "have the language model read and write at most this `number` of tokens in a day")
	if _, err := c.parse(0, 0); err != nil {
		return err
	}
	token, readers := c.env("WEBB_TOKEN"), c.env("WEBB_FEED_TOKEN")
	if _, _, err := net.SplitHostPort(*listen); err != nil {
		return usageError{"--listen takes an address with a port, such as 127.0.0.1:9322"}
	}
	if token == "" && !api.Loopback(*listen) {
		return usageError{"to listen on " + *listen + ", where others can reach it, set a token in WEBB_TOKEN"}
	}
	for _, t := range []struct{ name, value string }{{"WEBB_TOKEN", token}, {"WEBB_FEED_TOKEN", readers}} {
		if t.value != "" && len(t.value) < minToken {
			return usageError{fmt.Sprintf("%s needs at least %d characters; \"openssl rand -hex 32\" makes one", t.name, minToken)}
		}
	}
	if *pages < 1 {
		return usageError{"--browser-pages takes a number from 1"}
	}
	if *tokens < 1 {
		return usageError{"--model-daily-tokens takes a number from 1"}
	}
	if *data == "" {
		var err error
		if *data, err = dataDirectory(c.env); err != nil {
			return err
		}
	}
	named, err := notify.FromEnvironment(c.environ)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(c.err, nil))

	s, err := store.Open(*data, clock.System{})
	if errors.Is(err, store.ErrInUse) {
		return fmt.Errorf("%w; stop that one, or give this one a directory of its own with --data", err)
	}
	if err != nil {
		return err
	}
	defer s.Close()
	c.shelf = filepath.Join(*data, "scripts")
	t, err := reach(&address.Guard{Private: *private, Hosts: hosts}, *pages)
	if err != nil {
		return err
	}
	defer t.close()
	t.reader.Sessions = s
	if err := naming(t, func(o *model.Options) { o.Daily, o.Meter, o.Log = *tokens, s, log }); err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *listen)
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("another program answers at %s already; --listen names another address", *listen)
	}
	if err != nil {
		return err
	}
	crawler, many := t.crawler(t.reader), t.crawler(site.Bounded(site.Wary(t.reader, s), maxPages))
	sender := notify.New(t.client, named)
	runner := crawls.Start(s, many, named, sender, log)
	defer runner.Close()
	watcher := monitors.Start(s, many, named, sender, log)
	defer watcher.Close()
	answers := &api.Server{Crawler: crawler, Crawls: runner, Monitors: watcher, Store: s, Token: token, Readers: readers, Log: log}
	assistants := &mcp.Server{Crawler: crawler, Crawls: many, Monitors: client.Within(answers.Operations(), clock.System{}), Place: answers.Place, Version: release(), Log: log}
	answers.Assistants = assistants.Handler()
	defer assistants.Close()
	server := &http.Server{
		Handler:           answers.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      11 * time.Minute, // a page may take five, and a model as long for it
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	server.RegisterOnShutdown(answers.Leave)
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(listener) }()
	log.Info("webb listens", "address", "http://"+listener.Addr().String(), "data", *data, "version", release())
	if t.shown == nil {
		log.Warn("no Chrome or Chromium was found, so pages with scripts are read as the server sends them; --browser-path names one")
	}
	if t.model != nil {
		log.Info("a language model can be asked", "model", t.model.Name, "at", t.model.Host(), "daily tokens", *tokens)
	}
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	log.Info("webb stops")
	last, cancel := context.WithTimeout(context.WithoutCancel(ctx), goodbye)
	defer cancel()
	if err := server.Shutdown(last); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return server.Close()
}

// dataDirectory is where a server keeps its data unless it is told.
func dataDirectory(env func(string) string) (string, error) {
	if base := env("XDG_DATA_HOME"); base != "" {
		return filepath.Join(base, "webb"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", usageError{"name a directory with --data"}
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "webb"), nil
	case "windows":
		return filepath.Join(home, "AppData", "Local", "webb"), nil
	}
	return filepath.Join(home, ".local", "share", "webb"), nil
}
