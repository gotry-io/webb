package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/site"
)

// A State says where a crawl stands, in the API's words.
type State string

// The states of a crawl.
const (
	Running   State = "running"
	Completed State = "completed"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// The kinds of results.
const (
	page       = "page"
	failed     = "failed"
	disallowed = "disallowed"
	silent     = "silent"
)

// A Crawl reads a site, or a list of pages.
type Crawl struct {
	ID      string
	URL     string          // where it starts, empty when its pages were listed
	Options json.RawMessage // empty once it has ended
	State   State
	Failure *failure.Error // why it failed
	Created time.Time
	Ended   time.Time // zero while it runs

	// How far it is.
	Read       int // pages
	Failed     int // pages that could not be read
	Disallowed int // pages a robots.txt asks not to read
	Left       int // pages found and not read
}

// keep is a failure as it is stored.
func keep(err error) (sql.NullString, error) {
	if err == nil {
		return sql.NullString{}, nil
	}
	f := failure.Of(err)
	if f == nil {
		f = failure.New(failure.Internal, "%w", err)
	}
	text, err := json.Marshal(f)
	return sql.NullString{String: string(text), Valid: true}, err
}

func kept(text sql.NullString) (*failure.Error, error) {
	if !text.Valid {
		return nil, nil
	}
	f := &failure.Error{}
	return f, json.Unmarshal([]byte(text.String), f)
}

// AddCrawl adds a crawl with the pages it is to read, and who is to be told when it has
// ended. Its creation time is set.
func (s *Store) AddCrawl(ctx context.Context, c *Crawl, pages []site.Target, to ...*Listener) error {
	c.State, c.Created, c.Left = Running, s.clock.Now().UTC().Truncate(time.Millisecond), len(pages)
	return s.change(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO crawls (id, url, options, state, created) VALUES (?, ?, ?, ?, ?)",
			c.ID, c.URL, string(c.Options), c.State, c.Created.UnixMilli())
		if err != nil {
			return err
		}
		if err := listen(tx, c.ID, to); err != nil {
			return err
		}
		return found(tx, c.ID, pages)
	})
}

const crawlColumns = `SELECT rowid, id, url, options, state, error, created, ended,
	(SELECT count(*) FROM results WHERE crawl = crawls.id AND kind = 'page'),
	(SELECT count(*) FROM results WHERE crawl = crawls.id AND kind = 'failed'),
	(SELECT count(*) FROM results WHERE crawl = crawls.id AND kind = 'disallowed'),
	unread + (SELECT count(*) FROM targets WHERE crawl = crawls.id)
FROM crawls `

func scanCrawl(row interface{ Scan(...any) error }) (c *Crawl, at int64, err error) {
	c = &Crawl{}
	var (
		options string
		why     sql.NullString
		created int64
		ended   sql.NullInt64
	)
	err = row.Scan(&at, &c.ID, &c.URL, &options, &c.State, &why, &created, &ended, &c.Read, &c.Failed, &c.Disallowed, &c.Left)
	if err != nil {
		return nil, 0, err
	}
	c.Options, c.Created = json.RawMessage(options), time.UnixMilli(created).UTC()
	if ended.Valid {
		c.Ended = time.UnixMilli(ended.Int64).UTC()
	}
	c.Failure, err = kept(why)
	return c, at, err
}

// Crawl is a crawl and how far it is.
func (s *Store) Crawl(ctx context.Context, id string) (*Crawl, error) {
	c, _, err := scanCrawl(s.reads.QueryRowContext(ctx, crawlColumns+"WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// Crawls are the newest crawls, at most so many: those before a place in the list,
// or the first ones when it is 0. next is the place to go on from, 0 at the end.
func (s *Store) Crawls(ctx context.Context, before int64, most int) (crawls []*Crawl, next int64, err error) {
	rows, err := s.reads.QueryContext(ctx, crawlColumns+"WHERE rowid < ?1 OR ?1 = 0 ORDER BY rowid DESC LIMIT ?2", before, most+1)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		c, at, err := scanCrawl(rows)
		if err != nil {
			return nil, 0, err
		}
		if len(crawls) == most {
			return crawls, next, nil
		}
		crawls, next = append(crawls, c), at
	}
	return crawls, 0, rows.Err()
}

// Running are the oldest crawls that have not ended, at most so many.
func (s *Store) Running(ctx context.Context, most int) ([]*Crawl, error) {
	rows, err := s.reads.QueryContext(ctx, crawlColumns+"WHERE state = ? ORDER BY created, rowid LIMIT ?", Running, most)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Crawl
	for rows.Next() {
		c, _, err := scanCrawl(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountRunning is how many crawls have not ended.
func (s *Store) CountRunning(ctx context.Context) (n int, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT count(*) FROM crawls WHERE state = ?", Running).Scan(&n)
	return n, err
}

// Finish ends a crawl, and forgets its options, whose headers may be secret. It reports
// whether the crawl had not ended before.
func (s *Store) Finish(ctx context.Context, id string, state State, why error) (bool, error) {
	text, err := keep(why)
	if err != nil {
		return false, err
	}
	var ended bool
	err = s.change(ctx, func(tx *sql.Tx) error {
		done, err := tx.Exec(`UPDATE crawls SET state = ?1, error = ?2, ended = ?3, options = '',
			unread = (SELECT count(*) FROM targets WHERE crawl = ?4) WHERE id = ?4 AND state = ?5`,
			state, text, s.clock.Now().UnixMilli(), id, Running)
		if err != nil {
			return err
		}
		n, err := done.RowsAffected()
		ended = n > 0
		if err != nil || !ended {
			return err
		}
		_, err = tx.Exec("DELETE FROM targets WHERE crawl = ?", id)
		return err
	})
	return ended, err
}

// Expire deletes the crawls that ended before a time. What was deleted until then, the
// options of ended crawls too, is gone from the files afterwards, and its space given back.
func (s *Store) Expire(ctx context.Context, before time.Time) error {
	if _, err := s.write.ExecContext(ctx, "DELETE FROM crawls WHERE ended < ?", before.UnixMilli()); err != nil {
		return err
	}
	if _, err := s.write.ExecContext(ctx, "PRAGMA incremental_vacuum"); err != nil {
		return err
	}
	_, err := s.write.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// Progress is where a crawl stands, for it to go on.
func (s *Store) Progress(ctx context.Context, c *Crawl) (*site.Progress, error) {
	p := &site.Progress{}
	rows, err := s.reads.QueryContext(ctx, "SELECT url, depth FROM targets WHERE crawl = ? ORDER BY id", c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t site.Target
		if err := rows.Scan(&t.URL, &t.Depth); err != nil {
			return nil, err
		}
		p.Waiting = append(p.Waiting, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	read, err := s.reads.QueryContext(ctx, "SELECT kind, url, final FROM results WHERE crawl = ? ORDER BY id", c.ID)
	if err != nil {
		return nil, err
	}
	defer read.Close()
	for read.Next() {
		var kind, url string
		var final sql.NullString
		if err := read.Scan(&kind, &url, &final); err != nil {
			return nil, err
		}
		p.Read = append(p.Read, url)
		if final.Valid && final.String != url {
			p.Read = append(p.Read, final.String)
		}
		if kind == page || kind == failed {
			p.Pages++
		}
		if url == c.URL {
			p.Start = final.String
		}
	}
	return p, read.Err()
}

// A Log keeps a crawl's progress. It is a site.Log.
type Log struct {
	store *Store
	crawl string
}

// Log is a crawl's.
func (s *Store) Log(crawl string) *Log { return &Log{store: s, crawl: crawl} }

func found(tx *sql.Tx, crawl string, targets []site.Target) error {
	add, err := tx.Prepare("INSERT INTO targets (crawl, url, depth) VALUES (?, ?, ?) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	defer add.Close()
	for _, t := range targets {
		if _, err := add.Exec(crawl, t.URL, t.Depth); err != nil {
			return err
		}
	}
	return nil
}

// Found adds pages to be read that no page led to.
func (l *Log) Found(targets []site.Target) error {
	return l.add(func(tx *sql.Tx) error { return found(tx, l.crawl, targets) })
}

// add adds something to the crawl unless it has ended: when it is cancelled, a page may still
// be on its way.
func (l *Log) add(do func(*sql.Tx) error) error {
	return l.store.change(context.Background(), func(tx *sql.Tx) error {
		var runs bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM crawls WHERE id = ? AND state = ?)", l.crawl, Running).Scan(&runs); err != nil || !runs {
			return err
		}
		return do(tx)
	})
}

// Read keeps what came of reading a page, and the pages it led to.
func (l *Log) Read(r site.Result) error {
	var (
		kind     = page
		final    sql.NullString
		size     sql.NullInt64
		document []byte
	)
	switch {
	case failure.Is(r.Err, failure.Robots):
		kind = disallowed
	case r.Err != nil:
		kind = failed
	case r.Silent:
		kind = silent
	}
	why, err := keep(r.Err)
	if err != nil {
		return err
	}
	if r.Page != nil {
		final = sql.NullString{String: r.Page.FinalURL, Valid: true}
	}
	if kind == page {
		var text bytes.Buffer
		e := json.NewEncoder(&text)
		e.SetEscapeHTML(false)
		if err := e.Encode(r.Page.Document); err != nil {
			return err
		}
		size = sql.NullInt64{Int64: int64(text.Len()), Valid: true}
		document = l.store.enc.EncodeAll(text.Bytes(), nil)
	}
	return l.add(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM targets WHERE crawl = ? AND url = ?", l.crawl, r.URL); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO results (crawl, kind, url, final, at, error, size, document) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			l.crawl, kind, r.URL, final, l.store.clock.Now().UnixMilli(), why, size, document); err != nil {
			return err
		}
		return found(tx, l.crawl, r.Found)
	})
}

// A Page is what came of one page of a crawl: its document, or why there is none.
type Page struct {
	URL      string
	At       time.Time
	Document json.RawMessage
	Failure  *failure.Error
}

// Pages are a crawl's pages in the order they were read, those after a place in that
// order, up to so many bytes together but at least one. next is the place of the last
// one, and more reports whether others follow it.
func (s *Store) Pages(ctx context.Context, crawl string, after int64, most int) (pages []Page, next int64, more bool, err error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT id, url, at, error, size, document FROM results WHERE crawl = ? AND id > ? AND kind <> ? ORDER BY id", crawl, after, silent)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	total := 0
	next = after
	for rows.Next() {
		var (
			p      Page
			id, at int64
			why    sql.NullString
			size   sql.NullInt64
			packed sql.RawBytes
		)
		if err := rows.Scan(&id, &p.URL, &at, &why, &size, &packed); err != nil {
			return nil, 0, false, err
		}
		if total += int(size.Int64) + len(p.URL) + len(why.String); total > most && len(pages) > 0 {
			return pages, next, true, nil
		}
		if p.Failure, err = kept(why); err != nil {
			return nil, 0, false, err
		}
		if p.Failure == nil {
			if p.Document, err = s.dec.DecodeAll(packed, make([]byte, 0, size.Int64)); err != nil {
				return nil, 0, false, err
			}
		}
		p.At = time.UnixMilli(at).UTC()
		pages, next = append(pages, p), id
	}
	return pages, next, false, rows.Err()
}
