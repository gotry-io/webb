package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// A Monitor reads pages on a schedule.
type Monitor struct {
	Name       string
	Definition json.RawMessage // as it was written
	Paused     bool
	Created    time.Time
	Due        time.Time // when it is to be checked next
	Settled    bool      // a check has gone through all of its pages
	Failures   int       // checks in a row in which its site could not be read
	Told       int64     // the last change that people were told of

	// How it stands.
	Pages   int
	Failing int
	Checked time.Time // when its last check ended, zero before the first
}

// A Status is what the last check said of a page.
type Status string

// The statuses of a page.
const (
	Same     Status = "same"
	Changed  Status = "changed"
	New      Status = "new"
	Removed  Status = "removed"
	CouldNot Status = "error"
)

// A Kind says what happened to a page.
type Kind string

// The kinds of changes.
const (
	PageNew       Kind = "new"
	PageChanged   Kind = "changed"
	PageRemoved   Kind = "removed"
	PageFailed    Kind = "failed"
	PageRecovered Kind = "recovered"
)

// A Watched is what a monitor holds of a page.
type Watched struct {
	URL      string
	Status   Status
	Title    string
	Options  string          // a digest of those it was read with
	Held     json.RawMessage // what it said, as comparing keeps it; nil until it was read
	Failures int             // in a row
	Missing  int             // checks in a row that did not find it
	Failure  *failure.Error  // why it could not be read the last time
	Read     time.Time       // zero until it was
	Changed  time.Time       // zero until it did
	Due      time.Time       // not to be read before, after failures
}

// A Change is what a monitor found to have happened to a page.
type Change struct {
	ID         int64
	Monitor    string
	URL        string
	At         time.Time
	Kind       Kind
	First      bool // it is of the monitor's first check
	Title      string
	Difference json.RawMessage
	Failure    *failure.Error

	// What Changes leaves out and Change gives.
	Before, After json.RawMessage
	Original      []byte
	Type          string
}

// A Check is one reading of a monitor's pages.
type Check struct {
	Started, Ended time.Time
	Counts         map[Status]int
	Failure        *failure.Error // why its site could not be read
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func timeOf(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func (s *Store) pack(data []byte) []byte {
	if data == nil {
		return nil
	}
	return s.enc.EncodeAll(data, nil)
}

func (s *Store) unpack(packed []byte) ([]byte, error) {
	if packed == nil {
		return nil, nil
	}
	return s.dec.DecodeAll(packed, nil)
}

// PutMonitor writes a monitor's definition and when it is due. One that is there keeps
// what it holds, and whether it is paused; anew has it take the pages it does not hold as
// it did in its first check. It reports whether the monitor is new.
func (s *Store) PutMonitor(ctx context.Context, name string, definition json.RawMessage, due time.Time, anew bool) (created bool, err error) {
	err = s.change(ctx, func(tx *sql.Tx) error {
		var there int
		if err := tx.QueryRow("SELECT count(*) FROM monitors WHERE name = ?", name).Scan(&there); err != nil {
			return err
		}
		created = there == 0
		_, err := tx.Exec(`INSERT INTO monitors (name, definition, created, due) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET definition = excluded.definition, due = excluded.due, settled = settled AND NOT ?`, name, string(definition), s.clock.Now().UnixMilli(), millis(due), anew)
		return err
	})
	return created, err
}

const monitorColumns = `SELECT name, definition, paused, created, due, settled, failures, told,
	(SELECT count(*) FROM pages WHERE monitor = name AND held IS NOT NULL AND status <> 'removed'),
	(SELECT count(*) FROM pages WHERE monitor = name AND status = 'error'),
	coalesce((SELECT max(ended) FROM checks WHERE monitor = name), 0)
FROM monitors `

func scanMonitor(row interface{ Scan(...any) error }) (*Monitor, error) {
	var m Monitor
	var definition string
	var created, due, checked int64
	if err := row.Scan(&m.Name, &definition, &m.Paused, &created, &due, &m.Settled, &m.Failures, &m.Told, &m.Pages, &m.Failing, &checked); err != nil {
		return nil, err
	}
	m.Definition, m.Created, m.Due, m.Checked = json.RawMessage(definition), timeOf(created), timeOf(due), timeOf(checked)
	return &m, nil
}

// Monitor is the monitor of a name.
func (s *Store) Monitor(ctx context.Context, name string) (*Monitor, error) {
	m, err := scanMonitor(s.reads.QueryRowContext(ctx, monitorColumns+"WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (s *Store) monitors(ctx context.Context, where string, args ...any) ([]*Monitor, error) {
	rows, err := s.reads.QueryContext(ctx, monitorColumns+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Monitor
	for rows.Next() {
		m, err := scanMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Monitors are the monitors by name, at most so many after one.
func (s *Store) Monitors(ctx context.Context, after string, most int) ([]*Monitor, error) {
	return s.monitors(ctx, "WHERE name > ? ORDER BY name LIMIT ?", after, most)
}

// CountMonitors is how many monitors there are.
func (s *Store) CountMonitors(ctx context.Context) (n int, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT count(*) FROM monitors").Scan(&n)
	return n, err
}

// Scheduled are the monitors that are not paused, the one that is due first at the
// front, at most so many.
func (s *Store) Scheduled(ctx context.Context, most int) ([]*Monitor, error) {
	return s.monitors(ctx, "WHERE paused = 0 ORDER BY due LIMIT ?", most)
}

// Schedule says when a monitor is due, and whether it is paused.
func (s *Store) Schedule(ctx context.Context, name string, due time.Time, paused bool) error {
	return s.one(ctx, "UPDATE monitors SET due = ?, paused = ? WHERE name = ?", millis(due), paused, name)
}

// DeleteMonitor deletes a monitor and all it holds.
func (s *Store) DeleteMonitor(ctx context.Context, name string) error {
	if err := s.one(ctx, "DELETE FROM monitors WHERE name = ?", name); err != nil {
		return err
	}
	_, err := s.write.ExecContext(ctx, "PRAGMA incremental_vacuum")
	return err
}

// one makes a change to one row, which is there or ErrNotFound.
func (s *Store) one(ctx context.Context, query string, args ...any) error {
	done, err := s.write.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

// Watched are the pages a monitor holds, by their place in its list: at most so many
// after one. held says whether what they said comes along.
func (s *Store) Watched(ctx context.Context, monitor string, after int64, most int, held bool) (pages []*Watched, next int64, err error) {
	what := "NULL"
	if held {
		what = "held"
	}
	rows, err := s.reads.QueryContext(ctx, "SELECT id, "+watchedColumns+", "+what+" FROM pages WHERE monitor = ? AND id > ? ORDER BY id LIMIT ?", monitor, after, most)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	next = after
	for rows.Next() {
		p, err := s.scanWatched(rows, &next)
		if err != nil {
			return nil, 0, err
		}
		pages = append(pages, p)
	}
	return pages, next, rows.Err()
}

// WatchedPage is what a monitor holds of one page, or ErrNotFound.
func (s *Store) WatchedPage(ctx context.Context, monitor, url string) (*Watched, error) {
	var id int64
	p, err := s.scanWatched(s.reads.QueryRowContext(ctx, "SELECT id, "+watchedColumns+", held FROM pages WHERE monitor = ? AND url = ?", monitor, url), &id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

const watchedColumns = "url, status, title, options, failures, missing, error, coalesce(read, 0), coalesce(changed, 0), due"

func (s *Store) scanWatched(row interface{ Scan(...any) error }, id *int64) (*Watched, error) {
	var (
		p                  Watched
		why                sql.NullString
		read, changed, due int64
		packed             []byte
	)
	if err := row.Scan(id, &p.URL, &p.Status, &p.Title, &p.Options, &p.Failures, &p.Missing, &why, &read, &changed, &due, &packed); err != nil {
		return nil, err
	}
	p.Read, p.Changed, p.Due = timeOf(read), timeOf(changed), timeOf(due)
	var err error
	if p.Failure, err = kept(why); err != nil {
		return nil, err
	}
	p.Held, err = s.unpack(packed)
	return &p, err
}

// Watch keeps what a monitor now holds of a page, and with it the changes that were
// found, whose numbers it sets.
func (s *Store) Watch(ctx context.Context, monitor string, p *Watched, changes ...*Change) error {
	why, err := keepFailure(p.Failure)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO pages (monitor, url, status, title, options, held, failures, missing, error, read, changed, due)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, 0), nullif(?, 0), ?)
			ON CONFLICT (monitor, url) DO UPDATE SET status = excluded.status, title = excluded.title, options = excluded.options, held = excluded.held,
				failures = excluded.failures, missing = excluded.missing, error = excluded.error, read = excluded.read, changed = excluded.changed, due = excluded.due`,
			monitor, p.URL, p.Status, p.Title, p.Options, s.pack(p.Held), p.Failures, p.Missing, why, millis(p.Read), millis(p.Changed), millis(p.Due))
		if err != nil {
			return err
		}
		for _, c := range changes {
			if err := s.add(tx, monitor, c); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) add(tx *sql.Tx, monitor string, c *Change) error {
	var difference sql.NullString
	if c.Difference != nil {
		difference = sql.NullString{String: string(c.Difference), Valid: true}
	}
	why, err := keepFailure(c.Failure)
	if err != nil {
		return err
	}
	done, err := tx.Exec(`INSERT INTO changes (monitor, url, at, kind, first, title, difference, error, before, after, original, type) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		monitor, c.URL, c.At.UnixMilli(), c.Kind, c.First, c.Title, difference, why, s.pack(c.Before), s.pack(c.After), s.pack(c.Original), c.Type)
	if err != nil {
		return err
	}
	c.Monitor = monitor
	c.ID, err = done.LastInsertId()
	return err
}

// keepFailure is keep for a failure that may be nil.
func keepFailure(f *failure.Error) (sql.NullString, error) {
	if f == nil {
		return sql.NullString{}, nil
	}
	return keep(f)
}

// Forget drops the pages a monitor holds that are not among those it is to read.
func (s *Store) Forget(ctx context.Context, monitor string, but []string) error {
	list, err := json.Marshal(but)
	if err != nil {
		return err
	}
	_, err = s.write.ExecContext(ctx, "DELETE FROM pages WHERE monitor = ? AND url NOT IN (SELECT value FROM json_each(?))", monitor, string(list))
	return err
}

// EndCheck keeps what a check came to, when the monitor is due again, and how many of
// its checks failed in a row: none when this one went through all of its pages. The
// newest hundred checks of a monitor are kept.
func (s *Store) EndCheck(ctx context.Context, monitor string, c *Check, due time.Time, failures int) error {
	counts, err := json.Marshal(c.Counts)
	if err != nil {
		return err
	}
	why, err := keepFailure(c.Failure)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *sql.Tx) error {
		done, err := tx.Exec("UPDATE monitors SET due = ?1, failures = ?2, settled = settled OR ?2 = 0 WHERE name = ?3", millis(due), failures, monitor)
		if err != nil {
			return err
		}
		if n, err := done.RowsAffected(); err != nil || n == 0 {
			return err // it was deleted while it was checked
		}
		if _, err := tx.Exec("INSERT INTO checks (monitor, started, ended, counts, error) VALUES (?, ?, ?, ?, ?)",
			monitor, c.Started.UnixMilli(), c.Ended.UnixMilli(), string(counts), why); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM checks WHERE monitor = ?1 AND id <= (SELECT id FROM checks WHERE monitor = ?1 ORDER BY id DESC LIMIT 1 OFFSET 100)", monitor)
		return err
	})
}

// Checks are a monitor's checks, the newest first.
func (s *Store) Checks(ctx context.Context, monitor string) ([]Check, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT started, ended, counts, error FROM checks WHERE monitor = ? ORDER BY id DESC", monitor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Check
	for rows.Next() {
		var c Check
		var started, ended int64
		var counts string
		var why sql.NullString
		if err := rows.Scan(&started, &ended, &counts, &why); err != nil {
			return nil, err
		}
		c.Started, c.Ended = timeOf(started), timeOf(ended)
		if err := json.Unmarshal([]byte(counts), &c.Counts); err != nil {
			return nil, err
		}
		if c.Failure, err = kept(why); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const changeColumns = "id, monitor, url, at, kind, first, title, difference, error"

func scanChange(row interface{ Scan(...any) error }, more ...any) (*Change, error) {
	var c Change
	var at int64
	var difference, why sql.NullString
	if err := row.Scan(append([]any{&c.ID, &c.Monitor, &c.URL, &at, &c.Kind, &c.First, &c.Title, &difference, &why}, more...)...); err != nil {
		return nil, err
	}
	c.At = timeOf(at)
	if difference.Valid {
		c.Difference = json.RawMessage(difference.String)
	}
	var err error
	c.Failure, err = kept(why)
	return &c, err
}

// Changes are the changes after a number, in order, of one monitor or, when it is empty,
// of all: up to so many bytes together but at least one.
func (s *Store) Changes(ctx context.Context, monitor string, after int64, most int) ([]*Change, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT "+changeColumns+" FROM changes WHERE id > ? AND (?2 = '' OR monitor = ?2) ORDER BY id", after, monitor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Change
	total := 0
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			return nil, err
		}
		if total += len(c.Difference) + len(c.URL) + len(c.Title) + 200; total > most && len(out) > 0 {
			break
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Before is the number after which the newest so many changes follow.
func (s *Store) Before(ctx context.Context, monitor string, newest int) (after int64, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT coalesce(min(id), 1) - 1 FROM (SELECT id FROM changes WHERE ?1 = '' OR monitor = ?1 ORDER BY id DESC LIMIT ?2)", monitor, newest).Scan(&after)
	return after, err
}

// Change is one change whole, or ErrNotFound.
func (s *Store) Change(ctx context.Context, id int64) (*Change, error) {
	var before, after, original []byte
	var kind sql.NullString
	c, err := scanChange(s.reads.QueryRowContext(ctx, "SELECT "+changeColumns+", before, after, original, type FROM changes WHERE id = ?", id), &before, &after, &original, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Type = kind.String
	if c.Before, err = s.unpack(before); err != nil {
		return nil, err
	}
	if c.After, err = s.unpack(after); err != nil {
		return nil, err
	}
	c.Original, err = s.unpack(original)
	return c, err
}

// ExpireChanges deletes a monitor's changes from before a time, and gives their space
// back.
func (s *Store) ExpireChanges(ctx context.Context, monitor string, before time.Time) error {
	done, err := s.write.ExecContext(ctx, "DELETE FROM changes WHERE monitor = ? AND at < ?", monitor, before.UnixMilli())
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = s.write.ExecContext(ctx, "PRAGMA incremental_vacuum")
	return err
}
