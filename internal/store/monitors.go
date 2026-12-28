package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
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
	All        time.Time // when all it reads is due, where only what failed is due at Due; zero otherwise
	Settled    bool      // its last check has seen all of its pages
	Written    bool      // it is due since it was written, and not by its schedule
	Failures   int       // checks in a row in which its site could not be read
	Tries      int       // how often its site was read again since, before its time
	Found      int64     // the last change its checks have found that ended

	// How it stands.
	Pages   int            // it watches, without those removed
	Failing int            // of these, could not be read the last time
	Checked time.Time      // when its last check ended, zero before the first
	Failure *failure.Error // why its site could not be read in that
}

// A PageState is what the last check said of a page.
type PageState string

// The states of a page.
const (
	Same     PageState = "same"
	Changed  PageState = "changed"
	New      PageState = "new"
	Removed  PageState = "removed"
	CouldNot PageState = "failed"
)

// A Kind says what happened to a page.
type Kind string

// The kinds of changes.
const (
	PageInitial   Kind = "initial" // the monitor begins with it, or begins anew, and this is what it says
	PageNew       Kind = "new"
	PageChanged   Kind = "changed"
	PageRemoved   Kind = "removed"
	PageFailed    Kind = "failed"
	PageRecovered Kind = "recovered"
	PageUnclear   Kind = "unclear" // a condition of its monitor cannot be judged on it
)

// A Watched is what a monitor holds of a page.
type Watched struct {
	Key      string // what all addresses of the page have in common
	URL      string
	First    bool // it was there from the beginning
	State    PageState
	Title    string
	Asked    string           // a digest of how the site was asked for it
	Made     string           // a digest of what makes what is held of the response
	Known    int64            // the change whose response is what is held, 0 for none; Watch sets it
	Whole    bool             // what is held is all of the page but its frame
	AsSent   bool             // Chromium last showed what the server sent already
	Sent     string           // a digest of that, when it did
	Looked   time.Time        // when that was, zero for never
	Unseen   int              // how often the page was read without Chromium since
	Held     json.RawMessage  // what it said, as comparing keeps it; nil until it was read
	Doubt    json.RawMessage  // what it said when it was found to differ, until it is read again
	Aside    json.RawMessage  // what differed the last time and was not told
	Warnings failure.Warnings // nil for none
	Judged   json.RawMessage  // what the monitor's conditions know of it
	Failures int              // in a row, at times of the schedule
	Tries    int              // how often it was read again since, before its time
	Failure  *failure.Error   // why it could not be read the last time
	Read     time.Time        // zero until it was
	Changed  time.Time        // zero until it did
	Due      time.Time        // not to be read before, after failures, and then before the others

	// The digests of the pictures that Held and Doubt name, "" for none.
	Picture, Doubted string
	// Pictures are, for Watch, those of these and of the changes that may not be stored yet.
	Pictures map[string]Picture
}

// A Picture is what a page looked like.
type Picture struct {
	PNG   []byte
	Lines json.RawMessage // what it says where
}

// A Change is what a monitor found to have happened to a page.
type Change struct {
	ID         int64
	Monitor    string
	URL        string
	Final      string // where the response came from after redirects, "" when there was none
	Type       string // the response's, "" when there was none
	At         time.Time
	Kind       Kind
	HeldBack   bool // it is not told: it meets no condition, or does not matter to its user
	Title      string
	Conditions json.RawMessage // what became of each
	Model      json.RawMessage // what a language model said of it
	Difference json.RawMessage
	Screenshot json.RawMessage // where on the picture named by Shows what changed stands, or why there is none; nil when that was not asked for
	Expired    bool            // what it held is gone, all but that it happened
	Failure    *failure.Error
	Was, Shows string // the digests of the pictures that Before and After name, and in Shows also of one that Screenshot is about, "" for none

	// What Changes leaves out and Change gives.
	Before, After json.RawMessage
	Original      []byte
}

// A Check is one reading of a monitor's pages.
type Check struct {
	Started, Ended time.Time
	Counts         map[PageState]int
	Left           int            // the pages its limit left out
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

// text is JSON as a column holds it, NULL for none.
func text(j json.RawMessage) sql.NullString {
	return sql.NullString{String: string(j), Valid: j != nil}
}

func raw(column sql.NullString) json.RawMessage {
	if !column.Valid {
		return nil
	}
	return json.RawMessage(column.String)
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
// what it holds, and whether it is paused; anew has it take its pages as it did in its
// first check. destinations are where its changes are sent: one that is new is told of
// those to come. It reports whether the monitor is new.
func (s *Store) PutMonitor(ctx context.Context, name string, definition json.RawMessage, due time.Time, anew bool, destinations []string) (created bool, err error) {
	to, err := json.Marshal(append([]string{}, destinations...))
	if err != nil {
		return false, err
	}
	err = s.change(ctx, func(tx *sql.Tx) error {
		done, err := tx.Exec("UPDATE monitors SET definition = ?, due = ?, all_due = 0, settled = settled AND NOT ?, written = 1 WHERE name = ?", string(definition), millis(due), anew, name)
		if err != nil {
			return err
		}
		there, err := done.RowsAffected()
		if err != nil {
			return err
		}
		if created = there == 0; created {
			_, err = tx.Exec("INSERT INTO monitors (name, definition, created, due, written) VALUES (?, ?, ?, ?, 1)", name, string(definition), s.clock.Now().UnixMilli(), millis(due))
		} else if anew {
			_, err = tx.Exec("UPDATE pages SET due = 0 WHERE monitor = ?", name)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM destinations WHERE monitor = ? AND id NOT IN (SELECT value FROM json_each(?))", name, string(to)); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO destinations (monitor, id, change)
			SELECT ?1, value, coalesce((SELECT max(id) FROM changes WHERE monitor = ?1), 0) FROM json_each(?2) WHERE true
			ON CONFLICT DO NOTHING`, name, string(to))
		return err
	})
	return created, err
}

const monitorColumns = `SELECT name, definition, paused, created, due, all_due, settled, written, failures, tries, found,
	(SELECT count(*) FROM pages WHERE monitor = name AND state <> 'removed'),
	(SELECT count(*) FROM pages WHERE monitor = name AND state = 'failed'),
	coalesce((SELECT ended FROM checks WHERE monitor = name ORDER BY id DESC LIMIT 1), 0),
	(SELECT error FROM checks WHERE monitor = name ORDER BY id DESC LIMIT 1)
FROM monitors `

func scanMonitor(row interface{ Scan(...any) error }) (*Monitor, error) {
	var m Monitor
	var definition string
	var created, due, all, checked int64
	var why sql.NullString
	if err := row.Scan(&m.Name, &definition, &m.Paused, &created, &due, &all, &m.Settled, &m.Written, &m.Failures, &m.Tries, &m.Found, &m.Pages, &m.Failing, &checked, &why); err != nil {
		return nil, err
	}
	m.Definition, m.Created, m.Due, m.All, m.Checked = json.RawMessage(definition), timeOf(created), timeOf(due), timeOf(all), timeOf(checked)
	var err error
	m.Failure, err = kept(why)
	return &m, err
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

// Scheduled are the monitors that are not paused, the one that is due first at the
// front: at most so many of those that were written since their last check, and as many of
// the others.
func (s *Store) Scheduled(ctx context.Context, most int) ([]*Monitor, error) {
	var out []*Monitor
	for _, written := range []bool{false, true} {
		some, err := s.monitors(ctx, "WHERE paused = 0 AND written = ? ORDER BY due LIMIT ?", written, most)
		if err != nil {
			return nil, err
		}
		out = append(out, some...)
	}
	slices.SortStableFunc(out, func(a, b *Monitor) int { return a.Due.Compare(b.Due) })
	return out, nil
}

// Pause has a monitor paused, or no more.
func (s *Store) Pause(ctx context.Context, name string, paused bool) error {
	return s.one(ctx, "UPDATE monitors SET paused = ? WHERE name = ?", paused, name)
}

// Postpone has a monitor due at another time.
func (s *Store) Postpone(ctx context.Context, name string, due time.Time) error {
	return s.one(ctx, "UPDATE monitors SET due = ? WHERE name = ?", millis(due), name)
}

// Rewind has due now what was put off by a clock that was ahead: the monitors whose last
// check has not come yet, with their pages, and the destinations that wait for longer than
// any does.
func (s *Store) Rewind(ctx context.Context) error {
	now := s.clock.Now()
	return s.change(ctx, func(tx *sql.Tx) error {
		const ahead = "due > ?1 AND (SELECT ended FROM checks WHERE monitor = name ORDER BY id DESC LIMIT 1) > ?1"
		for _, query := range []string{
			"UPDATE pages SET due = 0 WHERE due > ?1 AND monitor IN (SELECT name FROM monitors WHERE " + ahead + ")",
			"UPDATE monitors SET due = ?1, all_due = 0 WHERE " + ahead,
		} {
			if _, err := tx.Exec(query, now.UnixMilli()); err != nil {
				return err
			}
		}
		_, err := tx.Exec("UPDATE destinations SET due = ? WHERE due > ?", now.UnixMilli(), now.Add(longestPause).UnixMilli())
		return err
	})
}

// longestPause is more than any destination waits for its next attempt.
const longestPause = 25 * time.Hour

// Hurry has a monitor due now, and all of its pages.
func (s *Store) Hurry(ctx context.Context, name string) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE monitors SET due = ?, all_due = 0 WHERE name = ?", s.clock.Now().UnixMilli(), name); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE pages SET due = 0 WHERE monitor = ?", name)
		return err
	})
}

// DeleteMonitor deletes a monitor and all it holds.
func (s *Store) DeleteMonitor(ctx context.Context, name string) error {
	if err := s.one(ctx, "DELETE FROM monitors WHERE name = ?", name); err != nil {
		return err
	}
	return s.sweep(ctx, true)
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
// after one, without what they said.
func (s *Store) Watched(ctx context.Context, monitor string, after int64, most int) (pages []*Watched, next int64, err error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT id, "+watchedColumns+", NULL, NULL FROM pages WHERE monitor = ? AND id > ? ORDER BY id LIMIT ?", monitor, after, most)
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
func (s *Store) WatchedPage(ctx context.Context, monitor, key string) (*Watched, error) {
	var id int64
	p, err := s.scanWatched(s.reads.QueryRowContext(ctx, "SELECT id, "+watchedColumns+", held, doubt FROM pages WHERE monitor = ? AND key = ?", monitor, key), &id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

const watchedColumns = "key, url, first, state, title, asked, made, known, whole, as_sent, sent, looked, unseen, aside, warnings, judged, failures, tries, error, coalesce(read, 0), coalesce(changed, 0), due, coalesce(picture, ''), coalesce(doubted, '')"

func (s *Store) scanWatched(row interface{ Scan(...any) error }, id *int64) (*Watched, error) {
	var (
		p                   Watched
		aside, why          sql.NullString
		warnings            string
		read, changed, due  int64
		looked              int64
		held, doubt, judged []byte
	)
	if err := row.Scan(id, &p.Key, &p.URL, &p.First, &p.State, &p.Title, &p.Asked, &p.Made, &p.Known, &p.Whole, &p.AsSent, &p.Sent, &looked, &p.Unseen, &aside, &warnings, &judged, &p.Failures, &p.Tries, &why, &read, &changed, &due, &p.Picture, &p.Doubted, &held, &doubt); err != nil {
		return nil, err
	}
	p.Read, p.Changed, p.Due, p.Looked = timeOf(read), timeOf(changed), timeOf(due), timeOf(looked)
	p.Aside = raw(aside)
	var err error
	if p.Failure, err = kept(why); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(warnings), &p.Warnings); err != nil {
		return nil, err
	}
	if p.Held, err = s.unpack(held); err != nil {
		return nil, err
	}
	if p.Doubt, err = s.unpack(doubt); err != nil {
		return nil, err
	}
	p.Judged, err = s.unpack(judged)
	return &p, err
}

// Watch keeps what a monitor now holds of a page, and with it the changes that were
// found, whose numbers it sets.
func (s *Store) Watch(ctx context.Context, monitor string, p *Watched, changes ...*Change) error {
	why, err := keepFailure(p.Failure)
	if err != nil {
		return err
	}
	warnings, err := json.Marshal(p.Warnings)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *sql.Tx) error {
		for digest, picture := range p.Pictures {
			if _, err := tx.Exec("INSERT INTO pictures (digest, png, lines) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", digest, picture.PNG, string(picture.Lines)); err != nil {
				return err
			}
		}
		for _, c := range changes {
			if err := s.add(tx, monitor, c); err != nil {
				return err
			}
			if c.Original != nil {
				p.Known = c.ID
			}
		}
		_, err := tx.Exec(`INSERT INTO pages (monitor, key, url, first, state, title, asked, made, known, whole, as_sent, sent, looked, unseen, held, doubt, aside, warnings, judged, failures, tries, error, read, changed, due, picture, doubted)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, 0), nullif(?, 0), ?, nullif(?, ''), nullif(?, ''))
			ON CONFLICT (monitor, key) DO UPDATE SET url = excluded.url, first = excluded.first, state = excluded.state, title = excluded.title, asked = excluded.asked, made = excluded.made, known = excluded.known, whole = excluded.whole, as_sent = excluded.as_sent, sent = excluded.sent, looked = excluded.looked, unseen = excluded.unseen,
				held = excluded.held, doubt = excluded.doubt, aside = excluded.aside, warnings = excluded.warnings, judged = excluded.judged, failures = excluded.failures, tries = excluded.tries, error = excluded.error, read = excluded.read, changed = excluded.changed, due = excluded.due, picture = excluded.picture, doubted = excluded.doubted`,
			monitor, p.Key, p.URL, p.First, p.State, p.Title, p.Asked, p.Made, p.Known, p.Whole, p.AsSent, p.Sent, millis(p.Looked), p.Unseen, s.pack(p.Held), s.pack(p.Doubt), text(p.Aside), string(warnings), s.pack(p.Judged), p.Failures, p.Tries, why, millis(p.Read), millis(p.Changed), millis(p.Due), p.Picture, p.Doubted)
		return err
	})
}

func (s *Store) add(tx *sql.Tx, monitor string, c *Change) error {
	why, err := keepFailure(c.Failure)
	if err != nil {
		return err
	}
	before, after, original := s.pack(c.Before), s.pack(c.After), s.pack(c.Original)
	size := len(c.Title) + len(c.Conditions) + len(c.Model) + len(c.Difference) + len(c.Screenshot) + len(before) + len(after) + len(original)
	done, err := tx.Exec(`INSERT INTO changes (size, monitor, url, at, kind, held_back, title, conditions, model, difference, error, before, after, original, type, final, was, shows, screenshot)
		VALUES (?1 + coalesce((SELECT length(png) FROM pictures WHERE digest = ?18), 0), ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, nullif(?17, ''), nullif(?18, ''), ?19)`,
		size, monitor, c.URL, c.At.UnixMilli(), c.Kind, c.HeldBack, c.Title, text(c.Conditions), text(c.Model), text(c.Difference), why, before, after, original, c.Type, c.Final, c.Was, c.Shows, text(c.Screenshot))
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

// Forget drops the pages a monitor holds whose keys are not among those given.
func (s *Store) Forget(ctx context.Context, monitor string, but []string) error {
	list, err := json.Marshal(but)
	if err != nil {
		return err
	}
	_, err = s.write.ExecContext(ctx, "DELETE FROM pages WHERE monitor = ? AND key NOT IN (SELECT value FROM json_each(?))", monitor, string(list))
	return err
}

// EndCheck keeps what a check came to and what was found of the monitor as a whole, and
// of the monitor when it is due, whether it is settled, and how many of its checks
// failed. The newest hundred checks of a monitor are kept.
func (s *Store) EndCheck(ctx context.Context, m *Monitor, c *Check, changes ...*Change) error {
	counts, err := json.Marshal(c.Counts)
	if err != nil {
		return err
	}
	why, err := keepFailure(c.Failure)
	if err != nil {
		return err
	}
	return s.change(ctx, func(tx *sql.Tx) error {
		done, err := tx.Exec("UPDATE monitors SET due = ?, all_due = ?, settled = ?, written = 0, failures = ?, tries = ? WHERE name = ?", millis(m.Due), millis(m.All), m.Settled, m.Failures, m.Tries, m.Name)
		if err != nil {
			return err
		}
		if n, err := done.RowsAffected(); err != nil || n == 0 {
			return err // it was deleted while it was checked
		}
		for _, c := range changes {
			if err := s.add(tx, m.Name, c); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE monitors SET found = coalesce((SELECT max(id) FROM changes WHERE monitor = name), found) WHERE name = ?", m.Name); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO checks (monitor, started, ended, counts, unread, error) VALUES (?, ?, ?, ?, ?, ?)",
			m.Name, c.Started.UnixMilli(), c.Ended.UnixMilli(), string(counts), c.Left, why); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM checks WHERE monitor = ?1 AND id <= (SELECT id FROM checks WHERE monitor = ?1 ORDER BY id DESC LIMIT 1 OFFSET 100)", m.Name)
		return err
	})
}

// Checks are a monitor's checks, the newest first.
func (s *Store) Checks(ctx context.Context, monitor string) ([]Check, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT started, ended, counts, unread, error FROM checks WHERE monitor = ? ORDER BY id DESC", monitor)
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
		if err := rows.Scan(&started, &ended, &counts, &c.Left, &why); err != nil {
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

// Picture is one that a page or a change names, or ErrNotFound.
func (s *Store) Picture(ctx context.Context, digest string) (*Picture, error) {
	var p Picture
	var lines string
	err := s.reads.QueryRowContext(ctx, "SELECT png, lines FROM pictures WHERE digest = ?", digest).Scan(&p.PNG, &lines)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	p.Lines = json.RawMessage(lines)
	return &p, err
}

// sweep deletes the pictures that nothing names, and gives back the space of these and of
// what was deleted before.
func (s *Store) sweep(ctx context.Context, before bool) error {
	done, err := s.write.ExecContext(ctx, `DELETE FROM pictures WHERE NOT EXISTS (SELECT 1 FROM pages WHERE picture = digest) AND NOT EXISTS (SELECT 1 FROM pages WHERE doubted = digest)
		AND NOT EXISTS (SELECT 1 FROM changes WHERE was = digest) AND NOT EXISTS (SELECT 1 FROM changes WHERE shows = digest)`)
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 && !before {
		return err
	}
	_, err = s.write.ExecContext(ctx, "PRAGMA incremental_vacuum")
	return err
}

const changeColumns = "id, monitor, url, coalesce(final, ''), coalesce(type, ''), at, kind, held_back, title, expired, conditions, model, difference, error, coalesce(was, ''), coalesce(shows, ''), screenshot"

func scanChange(row interface{ Scan(...any) error }, more ...any) (*Change, error) {
	var c Change
	var at int64
	var conditions, model, difference, why, screenshot sql.NullString
	if err := row.Scan(append([]any{&c.ID, &c.Monitor, &c.URL, &c.Final, &c.Type, &at, &c.Kind, &c.HeldBack, &c.Title, &c.Expired, &conditions, &model, &difference, &why, &c.Was, &c.Shows, &screenshot}, more...)...); err != nil {
		return nil, err
	}
	c.At = timeOf(at)
	c.Conditions, c.Model, c.Difference, c.Screenshot = raw(conditions), raw(model), raw(difference), raw(screenshot)
	var err error
	c.Failure, err = kept(why)
	return &c, err
}

// Changes are the changes after a number, in order, of one monitor and of one page by the
// ways its address may be written, or of all where these are empty: up to so many bytes
// together but at least one.
func (s *Store) Changes(ctx context.Context, monitor string, urls []string, after int64, most int) ([]*Change, error) {
	where, args := whose(monitor, urls)
	return s.changes(ctx, most, where+"id > ? ORDER BY id", append(args, after)...)
}

// whose is the beginning of a condition for the changes of a monitor and a page.
func whose(monitor string, urls []string) (where string, args []any) {
	if monitor != "" {
		where, args = where+"monitor = ? AND ", append(args, monitor)
	}
	if len(urls) > 0 {
		where += "url IN (?" + strings.Repeat(", ?", len(urls)-1) + ") AND "
		for _, at := range urls {
			args = append(args, at)
		}
	}
	return where, args
}

// Newest is the number of the last change there was, 0 when there was none.
func (s *Store) Newest(ctx context.Context) (id int64, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT seq FROM sqlite_sequence WHERE name = 'changes'").Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, err
}

func (s *Store) changes(ctx context.Context, most int, where string, args ...any) ([]*Change, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT "+changeColumns+" FROM changes WHERE "+where, args...)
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
		if total += len(c.Difference) + len(c.Conditions) + len(c.Model) + len(c.Screenshot) + len(c.URL) + len(c.Title) + 200; total > most && len(out) > 0 {
			break
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Latest are the changes of a monitor, or of all, that people are told of: the newest at the
// front, so many of them and so many bytes together at most, but at least one. more says that
// there are older ones.
func (s *Store) Latest(ctx context.Context, monitor string, number, most int) (found []*Change, more bool, err error) {
	const told = "kind <> 'initial' AND held_back = 0 AND (?1 = '' OR monitor = ?1)"
	if found, err = s.changes(ctx, most, told+" ORDER BY id DESC LIMIT ?2", monitor, number); err != nil || len(found) == 0 {
		return nil, false, err
	}
	err = s.reads.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM changes WHERE "+told+" AND id < ?2)", monitor, found[len(found)-1].ID).Scan(&more)
	return found, more, err
}

// Before is the number after which the newest so many changes follow.
func (s *Store) Before(ctx context.Context, monitor string, urls []string, newest int) (after int64, err error) {
	where, args := whose(monitor, urls)
	err = s.reads.QueryRowContext(ctx, "SELECT coalesce(min(id), 1) - 1 FROM (SELECT id FROM changes WHERE "+where+"true ORDER BY id DESC LIMIT ?)", append(args, newest)...).Scan(&after)
	return after, err
}

// Change is one change whole, or ErrNotFound.
func (s *Store) Change(ctx context.Context, id int64) (*Change, error) {
	var before, after, original []byte
	c, err := scanChange(s.reads.QueryRowContext(ctx, "SELECT "+changeColumns+", before, after, original FROM changes WHERE id = ?", id), &before, &after, &original)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if c.Before, err = s.unpack(before); err != nil {
		return nil, err
	}
	if c.After, err = s.unpack(after); err != nil {
		return nil, err
	}
	c.Original, err = s.unpack(original)
	return c, err
}

// ExpireChanges deletes a monitor's changes from before a time, and what the oldest others
// hold where that is more than so many bytes for all of them. It deletes the pictures that
// nothing names any more, and gives the space back. Those changes stay whose responses are
// what the monitor holds of its pages, and up to another time those that a destination is
// still to be told of.
func (s *Store) ExpireChanges(ctx context.Context, monitor string, before, untold time.Time, most int) error {
	done, err := s.write.ExecContext(ctx, `DELETE FROM changes WHERE monitor = ?1 AND at < ?2
		AND id NOT IN (SELECT known FROM pages WHERE monitor = ?1)
		AND (at < ?3 OR kind = 'initial' OR held_back OR id <= (SELECT coalesce(min(change), 1 << 62) FROM destinations WHERE monitor = ?1))`,
		monitor, before.UnixMilli(), untold.UnixMilli())
	if err != nil {
		return err
	}
	n, err := done.RowsAffected()
	if err != nil {
		return err
	}
	done, err = s.write.ExecContext(ctx, `UPDATE changes SET expired = 1, size = 0, title = substr(title, 1, 300),
		conditions = NULL, model = NULL, difference = NULL, screenshot = NULL, before = NULL, after = NULL, original = NULL, was = NULL, shows = NULL
		WHERE id IN (SELECT id FROM (SELECT id, size, sum(size) OVER (ORDER BY id DESC) AS newer FROM changes
			WHERE monitor = ?1 AND id NOT IN (SELECT known FROM pages WHERE monitor = ?1)) WHERE newer > ?2 AND size > 0)`, monitor, most)
	if err != nil {
		return err
	}
	let, err := done.RowsAffected()
	if err != nil {
		return err
	}
	return s.sweep(ctx, n+let > 0)
}
