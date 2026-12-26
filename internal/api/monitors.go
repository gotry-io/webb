package api

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	maxMonitors = 100         // in one answer
	maxWatched  = 1000        // pages of a monitor in one answer
	maxWait     = time.Minute // for changes to come
)

// answer sends what is written with version 2 of the package, which can take a
// definition into an object as it is.
func answer(w http.ResponseWriter, status int, body any) error {
	text, err := json.Marshal(body, json.Deterministic(true))
	if err != nil {
		return err
	}
	send(w, status, jsontext.Value(text))
	return nil
}

// none makes the store's answer that something is not there that of an operation.
func none(err error, code failure.Code, what string) error {
	if errors.Is(err, store.ErrNotFound) {
		return missing{code, what}
	}
	return err
}

func (s *Server) named(r *http.Request) (*store.Monitor, error) {
	m, err := s.Store.Monitor(r.Context(), r.PathValue("name"))
	return m, noMonitor(err)
}

func noMonitor(err error) error { return none(err, unknownMonitor, "there is no such monitor") }

// The states of a monitor.
const (
	active   = "active"
	checking = "checking"
	atRest   = "paused"
)

// A watching is a monitor as it was written, and how it stands.
type watching struct {
	Name        string         `json:"name"`
	Definition  jsontext.Value `json:",embed"`
	State       string         `json:"state"`
	Pages       int            `json:"pages"`
	Failing     int            `json:"failing"`
	Error       *failure.Error `json:"error,omitzero"`
	Undelivered []undelivered  `json:"undelivered,omitzero"`
	CreatedAt   time.Time      `json:"created_at"`
	CheckedAt   time.Time      `json:"checked_at,omitzero"`
	NextCheckAt time.Time      `json:"next_check_at,omitzero"`

	Outcome monitors.Outcome `json:"outcome,omitzero"` // of writing it
}

// A trial is a monitor that was not written: how it would be shown, and what writing it
// would do.
type trial struct {
	Name       string            `json:"name"`
	Definition jsontext.Value    `json:",embed"`
	Outcome    monitors.Outcome  `json:"outcome"`
	Reading    *monitors.Reading `json:"reading,omitzero"`
}

// An undelivered is a destination that could not be told.
type undelivered struct {
	To        string    `json:"to"`
	Error     string    `json:"error"`
	NextTryAt time.Time `json:"next_try_at,omitzero"`
}

func (s *Server) watchingOf(r *http.Request, m *store.Monitor) (*watching, error) {
	out := &watching{Name: m.Name, State: active, Pages: m.Pages, Failing: m.Failing, Error: m.Failure, CreatedAt: m.Created, CheckedAt: m.Checked, NextCheckAt: m.Due}
	switch {
	case m.Paused:
		out.State, out.NextCheckAt = atRest, time.Time{}
	case s.Monitors.Checking(m.Name):
		out.State = checking
	}
	var err error
	if out.Definition, err = s.Monitors.Show(m.Definition); err != nil {
		return nil, err
	}
	to, err := s.Monitors.Untold(r.Context(), m)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(to)) {
		out.Undelivered = append(out.Undelivered, undelivered{name, to[name].Error, to[name].Due})
	}
	return out, nil
}

func (s *Server) monitor(w http.ResponseWriter, r *http.Request) error {
	return s.showMonitor(w, r, http.StatusOK, "")
}

func (s *Server) showMonitor(w http.ResponseWriter, r *http.Request, status int, outcome monitors.Outcome) error {
	m, err := s.named(r)
	if err != nil {
		return err
	}
	out, err := s.watchingOf(r, m)
	if err != nil {
		return err
	}
	out.Outcome = outcome
	return answer(w, status, out)
}

func (s *Server) putMonitor(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	name := r.PathValue("name")
	outcome, err := s.Monitors.Put(r.Context(), name, text)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if outcome == monitors.Created {
		w.Header().Set("Location", "/v1/monitors/"+name)
		status = http.StatusCreated
	}
	return s.showMonitor(w, r, status, outcome)
}

func (s *Server) tryMonitor(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	out := trial{Name: r.PathValue("name")}
	if out.Outcome, err = s.Monitors.Try(r.Context(), out.Name, text); err != nil {
		return err
	}
	if out.Definition, err = s.Monitors.Show(text); err != nil {
		return err
	}
	switch reads := r.URL.Query().Get("read"); reads {
	case "", "false":
	case "true":
		done, err := s.atOnce()
		if err != nil {
			return err
		}
		defer done()
		if out.Reading, err = s.Monitors.Read(r.Context(), text); err != nil {
			return err
		}
	default:
		return failure.New(failure.InvalidRequest, "read: this is true or false, and not %q", reads)
	}
	return answer(w, http.StatusOK, out)
}

type monitorList struct {
	Monitors []*watching `json:"monitors"`
	Next     string      `json:"next_cursor,omitzero"`
}

func (s *Server) listMonitors(w http.ResponseWriter, r *http.Request) error {
	held, err := s.Store.Monitors(r.Context(), r.URL.Query().Get("cursor"), maxMonitors+1)
	if err != nil {
		return err
	}
	var out monitorList
	if len(held) > maxMonitors {
		held = held[:maxMonitors]
		out.Next = held[maxMonitors-1].Name
	}
	for _, m := range held {
		one, err := s.watchingOf(r, m)
		if err != nil {
			return err
		}
		out.Monitors = append(out.Monitors, one)
	}
	return answer(w, http.StatusOK, out)
}

func (s *Server) deleteMonitor(w http.ResponseWriter, r *http.Request) error {
	if err := s.Monitors.Delete(r.Context(), r.PathValue("name")); err != nil {
		return noMonitor(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) checkMonitor(w http.ResponseWriter, r *http.Request) error {
	if err := s.Monitors.Check(r.Context(), r.PathValue("name")); err != nil {
		return noMonitor(err)
	}
	return s.monitor(w, r)
}

func (s *Server) pauseMonitor(w http.ResponseWriter, r *http.Request) error {
	if err := s.Monitors.Pause(r.Context(), r.PathValue("name")); err != nil {
		return noMonitor(err)
	}
	return s.monitor(w, r)
}

func (s *Server) resumeMonitor(w http.ResponseWriter, r *http.Request) error {
	if err := s.Monitors.Resume(r.Context(), r.PathValue("name")); err != nil {
		return noMonitor(err)
	}
	return s.monitor(w, r)
}

// A watched is a page of a monitor.
type watched struct {
	URL       string         `json:"url"`
	Title     string         `json:"title,omitzero"`
	Status    store.Status   `json:"status"`
	ReadAt    time.Time      `json:"read_at,omitzero"`
	ChangedAt time.Time      `json:"changed_at,omitzero"`
	Error     *failure.Error `json:"error,omitzero"`
	SetAside  jsontext.Value `json:"set_aside,omitzero"`
	Warning   string         `json:"warning,omitzero"`
}

type monitorPages struct {
	Pages []watched `json:"pages"`
	Next  string    `json:"next_cursor,omitzero"`
}

func (s *Server) monitorPages(w http.ResponseWriter, r *http.Request) error {
	after, err := cursor(r)
	if err != nil {
		return err
	}
	m, err := s.named(r)
	if err != nil {
		return err
	}
	pages, next, err := s.Store.Watched(r.Context(), m.Name, after, maxWatched)
	if err != nil {
		return err
	}
	var out monitorPages
	for _, p := range pages {
		out.Pages = append(out.Pages, watched{p.URL, p.Title, p.Status, p.Read, p.Changed, p.Failure, jsontext.Value(p.Aside), p.Warning})
	}
	if len(pages) == maxWatched {
		out.Next = strconv.FormatInt(next, 10)
	}
	return answer(w, http.StatusOK, out)
}

// A checked is a check that ended: how many pages had each status.
type checked struct {
	StartedAt time.Time            `json:"started_at"`
	EndedAt   time.Time            `json:"ended_at"`
	Pages     map[store.Status]int `json:"pages"`
	Left      int                  `json:"left"`
	Error     *failure.Error       `json:"error,omitzero"`
}

type checkList struct {
	Checks []checked `json:"checks"`
}

func (s *Server) monitorChecks(w http.ResponseWriter, r *http.Request) error {
	m, err := s.named(r)
	if err != nil {
		return err
	}
	checks, err := s.Store.Checks(r.Context(), m.Name)
	if err != nil {
		return err
	}
	var out checkList
	for _, c := range checks {
		out.Checks = append(out.Checks, checked{c.Started, c.Ended, c.Counts, c.Left, c.Failure})
	}
	return answer(w, http.StatusOK, out)
}

// A change is what happened to a page.
type change struct {
	ID         string         `json:"id"`
	Cursor     string         `json:"cursor"`
	Monitor    string         `json:"monitor"`
	URL        string         `json:"url"`
	At         time.Time      `json:"at"`
	Kind       store.Kind     `json:"kind"`
	First      bool           `json:"first,omitzero"`
	HeldBack   bool           `json:"held_back,omitzero"`
	Title      string         `json:"title,omitzero"`
	Conditions jsontext.Value `json:"conditions,omitzero"`
	Model      jsontext.Value `json:"model,omitzero"`
	Difference jsontext.Value `json:"difference,omitzero"`
	Error      *failure.Error `json:"error,omitzero"`

	// Of one change that is asked for by itself.
	Before jsontext.Value `json:"before,omitzero"`
	After  jsontext.Value `json:"after,omitzero"`
}

func (s *Server) changeOf(c *store.Change) change {
	return change{strconv.FormatInt(c.ID, 10), s.Store.Cursor(c.ID), c.Monitor, c.URL, c.At, c.Kind, c.First, c.HeldBack, c.Title, jsontext.Value(c.Conditions), jsontext.Value(c.Model), jsontext.Value(c.Difference), c.Failure, jsontext.Value(c.Before), jsontext.Value(c.After)}
}

type changeList struct {
	Changes []change `json:"changes"`
	Next    string   `json:"next_cursor"`
}

// place is where a cursor leads to among the changes. One of another data directory, or of
// a later state of this one, would leave out changes without a word.
func (s *Server) place(ctx context.Context, cursor string) (int64, error) {
	store, number, _ := strings.Cut(cursor, "-")
	at, err := strconv.ParseInt(number, 10, 64)
	if err != nil || at < 0 {
		return 0, noCursor(cursor)
	}
	newest, err := s.Store.Newest(ctx)
	if err == nil && (store != s.Store.ID() || at > newest) {
		err = failure.New(failure.InvalidRequest, "cursor: %q leads to changes this server never had, as one of another data directory does; begin again without it", cursor)
	}
	return at, err
}

// whose is the monitor whose changes a request asks for, "" for all of them.
func (s *Server) whose(r *http.Request) (string, error) {
	q := r.URL.Query()
	if !q.Has("monitor") {
		return "", nil
	}
	name := q.Get("monitor")
	_, err := s.Store.Monitor(r.Context(), name)
	return name, noMonitor(err)
}

func (s *Server) changes(w http.ResponseWriter, r *http.Request) error {
	monitor, err := s.whose(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	var after int64
	if text := q.Get("cursor"); text != "" {
		if after, err = s.place(r.Context(), text); err != nil {
			return err
		}
	}
	if q.Has("last") {
		last, err := strconv.Atoi(q.Get("last"))
		if err != nil || last < 1 || q.Has("cursor") {
			return failure.New(failure.InvalidRequest, "last: this is a number of changes to begin with, without a cursor")
		}
		if after, err = s.Store.Before(r.Context(), monitor, last); err != nil {
			return err
		}
	}
	var wait time.Duration
	if text := q.Get("wait"); text != "" {
		if wait, err = time.ParseDuration(text); err != nil || wait < 0 || wait > maxWait {
			return failure.New(failure.InvalidRequest, "wait: this is a duration up to %s", wire.Duration(maxWait))
		}
	}
	found, err := s.await(r.Context(), monitor, after, wait)
	if err != nil {
		return err
	}
	var out changeList
	for _, c := range found {
		out.Changes = append(out.Changes, s.changeOf(c))
		after = c.ID
	}
	out.Next = s.Store.Cursor(after)
	return answer(w, http.StatusOK, out)
}

// await returns the changes after a number, once there are any or it has waited long.
func (s *Server) await(ctx context.Context, monitor string, after int64, wait time.Duration) ([]*store.Change, error) {
	clock := s.Crawler.Client.Clock()
	until := clock.Now().Add(wait)
	waiting, end := context.WithCancel(ctx)
	defer end()
	defer context.AfterFunc(s.here, end)()
	for {
		news := s.Monitors.News()
		found, err := s.Store.Changes(ctx, monitor, after, maxAnswer)
		left := until.Sub(clock.Now())
		if err != nil || len(found) > 0 || left <= 0 || waiting.Err() != nil {
			return found, err
		}
		s.Monitors.Await(waiting, news, left)
	}
}

// oneChange is the change a request names.
func (s *Server) oneChange(r *http.Request) (*store.Change, error) {
	const what = "there is no such change; one is kept for as long as its monitor's keep_days says"
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, missing{unknownChange, what}
	}
	c, err := s.Store.Change(r.Context(), id)
	return c, none(err, unknownChange, what)
}

func (s *Server) change(w http.ResponseWriter, r *http.Request) error {
	c, err := s.oneChange(r)
	if err != nil {
		return err
	}
	return answer(w, http.StatusOK, s.changeOf(c))
}

// original sends the response a change was found in. It is a stranger's, and must not
// become a page of this server's.
func (s *Server) original(w http.ResponseWriter, r *http.Request) error {
	c, err := s.oneChange(r)
	if err != nil {
		return err
	}
	if c.Original == nil {
		return missing{unknownChange, "no response was read for this change"}
	}
	h := w.Header()
	h.Set("Content-Type", c.Type)
	h.Set("Content-Disposition", "attachment")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	w.Write(c.Original) // the client is gone when it fails
	return nil
}

// screenshot sends a picture of a change.
func (s *Server) screenshot(w http.ResponseWriter, r *http.Request) error {
	c, err := s.oneChange(r)
	if err != nil {
		return err
	}
	data, kind, err := s.Monitors.Picture(r.Context(), c, r.PathValue("which"))
	if err != nil {
		return none(err, unknownChange, "there is no such picture of this change; there is one before, after and of the difference where its monitor compares what pages look like")
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	w.Write(data) // the client is gone when it fails
	return nil
}
