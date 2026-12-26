package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/browser"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/session"
)

// keeps adds the option of the file that a session is written to, and returns what parses
// the command: at least so many arguments, and an address for each host.
func (c *call) keeps(least int) func() (args []string, output string, err error) {
	file := c.flags.String("output", "", "write the session to this `file`, which only you can read")
	return func() ([]string, string, error) {
		args, err := c.parse(least, least-1+session.MaxHosts)
		if err == nil && *file == "" {
			err = usageError{c.name + " needs --output, the file for the session"}
		}
		return args, *file, err
	}
}

func parseAll(addresses []string) (out []*url.URL, err error) {
	for _, at := range addresses {
		u, err := address.Parse(at)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// logIn has a person log in in a window, and keeps the session they have made.
func logIn(ctx context.Context, c *call) error {
	reach, parse := c.reach(), c.keeps(1)
	args, output, err := parse()
	if err != nil {
		return err
	}
	pages, err := parseAll(args)
	if err != nil {
		return err
	}
	// In the window the person goes where a login leads, into their own networks too.
	t, err := reach(&address.Guard{Private: true}, 0)
	if err != nil {
		return err
	}
	defer t.close()
	if t.shown == nil {
		t.shown = browser.New(browser.Options{}) // which says what is missing
	}
	got, err := t.shown.Login(ctx, pages, func(ctx context.Context) error {
		fmt.Fprintln(c.err, "Log in in the window that has opened, and press Enter here when you are done.")
		return enter(ctx)
	})
	if err != nil {
		return err
	}
	if err := c.keep(got.State, output); err != nil {
		return err
	}
	if len(got.Beside) > 0 {
		fmt.Fprintf(c.err, "The pages also asked %s, where it is not sent. If something is missing on a page later, log in again and name these too.\n", strings.Join(got.Beside, ", "))
	}
	return nil
}

// enter waits until a person presses Enter.
func enter(ctx context.Context) error {
	pressed := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(os.Stdin).ReadString('\n')
		pressed <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-pressed:
		if errors.Is(err, io.EOF) {
			return errors.New("session login waits for Enter, and there is no terminal to press it in")
		}
		return err
	}
}

// importSession makes a session of a file that another tool wrote.
func importSession(_ context.Context, c *call) error {
	args, output, err := c.keeps(2)()
	if err != nil {
		return err
	}
	pages, err := parseAll(args[1:])
	if err != nil {
		return err
	}
	var hosts []string
	for _, u := range pages {
		hosts = append(hosts, session.Host(u))
	}
	text, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	s, err := session.Import(text, hosts, clock.System{}.Now())
	if err != nil {
		return err
	}
	return c.keep(s, output)
}

// keep writes a session to a file, and says what it is for.
func (c *call) keep(s *session.State, name string) error {
	if err := s.Save(name); err != nil {
		return err
	}
	ends := ""
	if at := s.Ends(); !at.IsZero() {
		ends = ", which ends on " + at.Local().Format("2006-01-02") + " or before"
	}
	fmt.Fprintf(c.err, "%s holds a session for %s: cookies: %d, local storage: %d%s. Whoever has the file is logged in as you.\n", name, strings.Join(s.Hosts, ", "), len(s.Cookies), s.Entries(), ends)
	return nil
}

// setSession gives a server the login in a file.
func setSession(ctx context.Context, c *call) error {
	connect := c.server()
	args, err := c.parse(2, 2)
	if err != nil {
		return err
	}
	held, err := session.Load(args[1], clock.System{}.Now())
	if err != nil {
		return err
	}
	text, err := held.Write()
	if err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.SetSession(ctx, args[0], text); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "held     %s: for %s\n", args[0], strings.Join(held.Hosts, ", "))
	return nil
}

func listSessions(ctx context.Context, c *call) error {
	connect := c.server()
	asJSON := c.flags.Bool("json", false, "print the API's JSON, a session a line")
	if _, err := c.parse(0, 0); err != nil {
		return err
	}
	s, err := connect()
	if err != nil {
		return err
	}
	defer s.Close()
	all, err := s.Sessions(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		for _, one := range all {
			fmt.Fprintf(c.out, "%s\n", one.Raw)
		}
		return nil
	}
	if len(all) == 0 {
		fmt.Fprintln(c.err, `There are no sessions. "webb session set" gives the server one.`)
		return nil
	}
	t := c.table("NAME", "MADE", "RENEWED", "ENDS", "HOSTS")
	for _, one := range all {
		t.line(one.Name, at(one.CreatedAt), at(one.RenewedAt), at(one.ExpiresAt), strings.Join(one.Hosts, " "))
	}
	return t.Flush()
}

func deleteSessions(ctx context.Context, c *call) error {
	return c.named(ctx, func(s *client.Client, name string) error {
		err := s.DeleteSession(ctx, name)
		if err == nil {
			fmt.Fprintf(c.out, "deleted  %s\n", name)
		}
		return err
	})
}
