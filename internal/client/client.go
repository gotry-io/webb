// Package client asks a webb server, as a program does that uses its API (docs/design/
// api.md): for the commands about monitors, and for an assistant's tools.
package client

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// Default is where a server listens unless it is told.
const Default = "http://127.0.0.1:9322"

const (
	patience = 30 * time.Second // for an answer
	// longest is how long a page may take at most, by its timeout.
	longest = 5 * time.Minute
	// attempt is how long one to send a message may take.
	attempt = 2 * time.Minute
	// An answer of the API holds up to 10 MB, and one item more.
	maxAnswer = 64 << 20
	// The server is its user's own, and is not spaced as a site is.
	spacing = time.Millisecond
)

// Options say which server is asked.
type Options struct {
	Server  string // its address
	Token   string // empty when it takes none
	Version string // webb's
	Clock   clock.Clock
}

// A Client asks one server, and sends its token there only.
type Client struct {
	base  *url.URL
	token string
	fetch *fetch.Client

	within bool // the server is the one this runs in
	post   func(context.Context, fetch.Post) (*fetch.Response, error)
}

// New returns a Client. It asks nothing yet.
func New(o Options) (*Client, error) {
	base, err := address.Parse(o.Server)
	if err != nil || !strings.Contains(o.Server, "://") || base.RawQuery != "" || base.Fragment != "" {
		return nil, failure.New(failure.InvalidRequest, "the address of a server is written as %s", Default)
	}
	if o.Token != "" && address.Overheard(base) {
		return nil, failure.New(failure.InvalidRequest, `%s is asked over http, where others can read the token in WEBB_TOKEN; give its https address, or that of a tunnel to it, such as %s after "ssh -L 9322:127.0.0.1:9322 %s"`, base.Hostname(), Default, base.Hostname())
	}
	guard := &address.Guard{Hosts: []string{base.Hostname()}}
	f := fetch.New(fetch.Options{Version: o.Version, Guard: guard, Spacing: spacing, Clock: o.Clock})
	return &Client{base: base, token: o.Token, fetch: f, post: f.Post}, nil
}

// Server is the address of the server it asks, empty for the one it runs in.
func (c *Client) Server() string {
	if c.within {
		return ""
	}
	return c.base.String()
}

// Close ends the connections no request uses.
func (c *Client) Close() { c.fetch.Close() }

// An Unreachable is a server that does not answer, or not as webb's do.
type Unreachable struct {
	Server string // its address
	Why    string
}

func (u *Unreachable) Error() string {
	return fmt.Sprintf("no webb server answers at %s: %s", u.Server, u.Why)
}

// ask sends one request and reads its answer into a value, unless that is nil.
func (c *Client) ask(ctx context.Context, method, path string, query url.Values, body []byte, wait time.Duration, into any) error {
	resp, err := c.send(ctx, method, path, query, body, wait)
	if err != nil {
		return err
	}
	if into != nil && json.Unmarshal(resp.Body, into) != nil {
		return c.other(resp)
	}
	return nil
}

// other is an answer that is none of webb's.
func (c *Client) other(resp *fetch.Response) error {
	return &Unreachable{c.base.String(), fmt.Sprintf("what answers there is something else, with status %d", resp.Status)}
}

// send sends one request. A failure the server answers is returned as it is.
func (c *Client) send(ctx context.Context, method, path string, query url.Values, body []byte, wait time.Duration) (*fetch.Response, error) {
	u := c.base.JoinPath(path)
	u.RawQuery = query.Encode()
	header := http.Header{"Accept": {"application/json"}}
	if body != nil {
		header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.post(ctx, fetch.Post{Method: method, URL: u, Header: header, Body: body, Timeout: patience + wait, Most: maxAnswer})
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case resp == nil && failure.Of(err) != nil:
		return nil, &Unreachable{c.base.String(), failure.Of(err).Message}
	case resp == nil:
		return nil, err
	}
	if resp.Status >= 200 && resp.Status < 300 {
		if f := failure.Of(err); f != nil {
			return nil, &Unreachable{c.base.String(), f.Message}
		}
		return resp, nil
	}
	var refusal struct {
		Error *failure.Error `json:"error"`
	}
	if json.Unmarshal(resp.Body, &refusal) == nil && refusal.Error != nil && refusal.Error.Code != "" {
		return nil, refusal.Error
	}
	return nil, c.other(resp)
}

// list asks for a list, all of its parts, and gives what it holds under a key.
func list[T any](ctx context.Context, c *Client, path, key string, raw func(*T, jsontext.Value)) ([]T, error) {
	var out []T
	query := url.Values{}
	for {
		part, next, err := page(ctx, c, path, key, query, 0, raw)
		if out = append(out, part...); err != nil || next == "" {
			return out, err
		}
		query.Set("cursor", next)
	}
}

// page asks for one part of a list, and returns where the next one begins. raw is given
// each item as the server wrote it.
func page[T any](ctx context.Context, c *Client, path, key string, query url.Values, wait time.Duration, raw func(*T, jsontext.Value)) ([]T, string, error) {
	var body map[string]jsontext.Value
	if err := c.ask(ctx, http.MethodGet, path, query, nil, wait, &body); err != nil {
		return nil, "", err
	}
	other := func(err error) error {
		return &Unreachable{c.base.String(), "its answer is of another kind than this webb knows: " + err.Error()}
	}
	var items []jsontext.Value
	if err := json.Unmarshal(body[key], &items); err != nil {
		return nil, "", other(err)
	}
	out := make([]T, len(items))
	for i, item := range items {
		if err := json.Unmarshal(item, &out[i]); err != nil {
			return nil, "", other(err)
		}
		raw(&out[i], item)
	}
	var next string
	if body["next_cursor"] != nil {
		if err := json.Unmarshal(body["next_cursor"], &next); err != nil {
			return nil, "", other(err)
		}
	}
	return out, next, nil
}

// at is the path of a monitor, or of something of it.
func at(name string, rest ...string) string {
	return strings.Join(append([]string{"v1", "monitors", url.PathEscape(name)}, rest...), "/")
}

// Monitors are all of the server's, by name.
func (c *Client) Monitors(ctx context.Context) ([]Monitor, error) {
	return list(ctx, c, "v1/monitors", "monitors", func(m *Monitor, raw jsontext.Value) { m.Raw = raw })
}

// one asks for something that is answered with a monitor.
func (c *Client) one(ctx context.Context, method, path string, query url.Values, body []byte) (*Monitor, error) {
	var raw jsontext.Value
	wait := time.Duration(0)
	if query.Has("read") {
		wait = longest
	}
	if err := c.ask(ctx, method, path, query, body, wait, &raw); err != nil {
		return nil, err
	}
	m := &Monitor{Raw: raw}
	if err := json.Unmarshal(raw, m); err != nil || m.Name == "" {
		return nil, &Unreachable{c.base.String(), "its answer is no monitor"}
	}
	return m, nil
}

// Monitor is the one of a name.
func (c *Client) Monitor(ctx context.Context, name string) (*Monitor, error) {
	return c.one(ctx, http.MethodGet, at(name), nil, nil)
}

// Write writes a monitor whole, and says in its Outcome what that did.
func (c *Client) Write(ctx context.Context, name string, definition []byte) (*Monitor, error) {
	return c.one(ctx, http.MethodPut, at(name), nil, definition)
}

// Due reports whether a check follows from writing a monitor, as one does when it is to read
// anything else than before: it is about to begin, is under way or has ended by now. last is
// when the check before ended.
func (c *Client) Due(m *Monitor, last time.Time) bool {
	const soon = 10 * time.Second // the server's clock need not be this one
	return m.CheckedAt.After(last) || m.State == Checking || m.State != Paused && m.NextCheckAt.Before(c.fetch.Clock().Now().Add(soon))
}

// Try writes nothing, and returns the name, the definition and the outcome that writing
// it would have. If read is set, it also has the first page read.
func (c *Client) Try(ctx context.Context, name string, definition []byte, read bool) (*Monitor, error) {
	var query url.Values
	if read {
		query = url.Values{"read": {"true"}}
	}
	return c.one(ctx, http.MethodPost, at(name, "try"), query, definition)
}

// Delete deletes a monitor with all it holds.
func (c *Client) Delete(ctx context.Context, name string) error {
	return c.ask(ctx, http.MethodDelete, at(name), nil, nil, 0, nil)
}

// Sessions are the logins the server holds, by name.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	return list(ctx, c, "v1/sessions", "sessions", func(s *Session, raw jsontext.Value) { s.Raw = raw })
}

// SetSession gives the server a login, in place of what it held under the name.
func (c *Client) SetSession(ctx context.Context, name string, state []byte) error {
	return c.ask(ctx, http.MethodPut, "v1/sessions/"+url.PathEscape(name), nil, state, 0, nil)
}

// DeleteSession has the server forget a login.
func (c *Client) DeleteSession(ctx context.Context, name string) error {
	return c.ask(ctx, http.MethodDelete, "v1/sessions/"+url.PathEscape(name), nil, nil, 0, nil)
}

// Destinations are those that the server's monitors can name, by name.
func (c *Client) Destinations(ctx context.Context) ([]Destination, error) {
	return list(ctx, c, "v1/destinations", "destinations", func(d *Destination, raw jsontext.Value) { d.Raw = raw })
}

// TestDestination has the server send a destination a test message, and waits until it was
// taken.
func (c *Client) TestDestination(ctx context.Context, name string) error {
	return c.ask(ctx, http.MethodPost, "v1/destinations/"+url.PathEscape(name)+"/test", nil, nil, attempt, nil)
}

// Pause has a monitor not checked until it is resumed.
func (c *Client) Pause(ctx context.Context, name string) (*Monitor, error) {
	return c.one(ctx, http.MethodPost, at(name, "pause"), nil, nil)
}

// Resume has a paused monitor checked on its schedule again.
func (c *Client) Resume(ctx context.Context, name string) (*Monitor, error) {
	return c.one(ctx, http.MethodPost, at(name, "resume"), nil, nil)
}

// Check has a monitor checked now, and waits for what the check comes to and finds. The
// end of ctx ends the waiting, and not the check.
func (c *Client) Check(ctx context.Context, name string) (*Check, []Change, error) {
	m, err := c.Monitor(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	since, err := c.Newest(ctx)
	if err != nil {
		return nil, nil, err
	}
	if _, err := c.one(ctx, http.MethodPost, at(name, "check"), nil, nil); err != nil {
		return nil, nil, err
	}
	return c.Wait(ctx, name, m.CheckedAt, since)
}

// Wait waits for a check of a monitor that ends after a time, and returns it with the
// changes after a cursor.
func (c *Client) Wait(ctx context.Context, name string, after time.Time, since string) (*Check, []Change, error) {
	check, err := c.wait(ctx, name, after)
	if err != nil {
		return nil, nil, err
	}
	var found []Change
	for q := (Query{Monitor: name, Cursor: since}); ; {
		some, next, err := c.Changes(ctx, q)
		if found = append(found, some...); err != nil || len(some) == 0 {
			return check, found, err
		}
		q.Cursor = next
	}
}

func (c *Client) wait(ctx context.Context, name string, after time.Time) (*Check, error) {
	for pause := 100 * time.Millisecond; ; pause = min(2*pause, 2*time.Second) {
		m, err := c.Monitor(ctx, name)
		switch {
		case err != nil:
			return nil, err
		case m.CheckedAt.After(after):
			checks, err := c.Checks(ctx, name)
			if err != nil || len(checks) == 0 {
				return nil, err
			}
			return &checks[0], nil
		case m.State == Paused:
			return nil, failure.New(Paused, "the monitor was paused before the check had ended")
		}
		if err := c.fetch.Clock().Sleep(ctx, pause); err != nil {
			return nil, err
		}
	}
}

// Pages are those a monitor holds.
func (c *Client) Pages(ctx context.Context, name string) ([]Page, error) {
	return list(ctx, c, at(name, "pages"), "pages", func(p *Page, raw jsontext.Value) { p.Raw = raw })
}

// Checks are the last ones of a monitor, the newest first.
func (c *Client) Checks(ctx context.Context, name string) ([]Check, error) {
	return list(ctx, c, at(name, "checks"), "checks", func(k *Check, raw jsontext.Value) { k.Raw = raw })
}

// A Query says which changes are asked for: those after a cursor, the last ones, or all
// that are kept.
type Query struct {
	Monitor string // of all monitors when empty
	URL     string // of all pages when empty
	Cursor  string
	Last    int           // begin with so many, 0 for all
	Wait    time.Duration // for one to come when there is none
}

// Newest is the cursor after the newest change there is.
func (c *Client) Newest(ctx context.Context) (string, error) {
	_, cursor, err := c.Changes(ctx, Query{Last: 1})
	return cursor, err
}

// Changes are some of those asked for, the oldest first, and the cursor of what comes
// after them. There are more until an answer holds none.
func (c *Client) Changes(ctx context.Context, q Query) ([]Change, string, error) {
	query := url.Values{}
	if q.Monitor != "" {
		query.Set("monitor", q.Monitor)
	}
	if q.URL != "" {
		query.Set("url", q.URL)
	}
	if q.Cursor != "" {
		query.Set("cursor", q.Cursor)
	}
	if q.Last > 0 {
		query.Set("last", strconv.Itoa(q.Last))
	}
	if q.Wait > 0 {
		query.Set("wait", q.Wait.String())
	}
	return page(ctx, c, "v1/changes", "changes", query, q.Wait, func(k *Change, raw jsontext.Value) { k.Raw = raw })
}

// Change is the one of a number, with what the page says since.
func (c *Client) Change(ctx context.Context, id string) (*Change, error) {
	var raw jsontext.Value
	if err := c.ask(ctx, http.MethodGet, "v1/changes/"+url.PathEscape(id), nil, nil, 0, &raw); err != nil {
		return nil, err
	}
	k := &Change{Raw: raw}
	if err := json.Unmarshal(raw, k); err != nil || k.ID == "" {
		return nil, &Unreachable{c.base.String(), "its answer is no change"}
	}
	return k, nil
}

// Picture shows what a change made look different, before above after, and says whether it
// is a "png" or a "jpeg".
func (c *Client) Picture(ctx context.Context, change string) (data []byte, kind string, err error) {
	resp, err := c.send(ctx, http.MethodGet, "v1/changes/"+url.PathEscape(change)+"/screenshots/difference", nil, nil, 0)
	if err != nil {
		return nil, "", err
	}
	kind, is := strings.CutPrefix(resp.Type, "image/")
	if !is || kind != "png" && kind != "jpeg" {
		return nil, "", c.other(resp)
	}
	return resp.Body, kind, nil
}
