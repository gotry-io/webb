package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/site"
)

// A Kind says what a job does.
type Kind string

// The kinds of jobs.
const (
	Crawl Kind = "crawl"
	Batch Kind = "batch"
)

// A State says where a job stands, in the API's words.
type State string

// The states of a job.
const (
	Scraping  State = "scraping"
	Completed State = "completed"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// The kinds of results.
const (
	page   = "page"
	failed = "failed"
	robots = "robots"
	silent = "silent"
)

// A Job is a crawl or a batch.
type Job struct {
	ID       string
	Kind     Kind
	URL      string          // where a crawl starts
	Request  json.RawMessage // the options asked for
	Most     int             // pages it reads at most
	State    State
	Failure  *failure.Error // why it failed
	Created  time.Time
	Finished time.Time // zero while it is not

	// How far it is.
	Pages   int // read
	Failed  int // that could not be read
	Waiting int // found and to be read
}

// Total is how many pages the job is known to read, or has tried to.
func (j *Job) Total() int {
	if j.State != Scraping {
		return j.Pages + j.Failed
	}
	return min(j.Most, j.Pages+j.Failed+j.Waiting)
}

// kept is a failure as it is stored.
type kept struct {
	Code    failure.Code `json:"code"`
	Message string       `json:"message"`
	Status  int          `json:"status,omitempty"`
}

func keep(err error) (sql.NullString, error) {
	if err == nil {
		return sql.NullString{}, nil
	}
	f := failure.Of(err)
	if f == nil {
		f = failure.New(failure.Internal, "%w", err)
	}
	text, err := json.Marshal(kept{Code: f.Code, Message: f.Message, Status: f.Status})
	return sql.NullString{String: string(text), Valid: true}, err
}

func kepts(text sql.NullString) (*failure.Error, error) {
	if !text.Valid {
		return nil, nil
	}
	var k kept
	if err := json.Unmarshal([]byte(text.String), &k); err != nil {
		return nil, err
	}
	return &failure.Error{Code: k.Code, Message: k.Message, Status: k.Status}, nil
}

// AddJob adds a job with the pages it is to read. Its creation time is set.
func (s *Store) AddJob(ctx context.Context, j *Job, targets []site.Target) error {
	j.State, j.Created = Scraping, s.clock.Now().Truncate(time.Millisecond)
	return s.change(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO jobs (id, kind, url, request, most, state, created) VALUES (?, ?, ?, ?, ?, ?, ?)",
			j.ID, j.Kind, j.URL, string(j.Request), j.Most, j.State, j.Created.UnixMilli())
		if err != nil {
			return err
		}
		return found(tx, j.ID, targets)
	})
}

const jobColumns = "SELECT id, kind, url, request, most, state, failure, created, finished FROM jobs "

func scanJob(row interface{ Scan(...any) error }) (*Job, error) {
	var (
		j        Job
		request  string
		why      sql.NullString
		created  int64
		finished sql.NullInt64
	)
	if err := row.Scan(&j.ID, &j.Kind, &j.URL, &request, &j.Most, &j.State, &why, &created, &finished); err != nil {
		return nil, err
	}
	j.Request, j.Created = json.RawMessage(request), time.UnixMilli(created).UTC()
	if finished.Valid {
		j.Finished = time.UnixMilli(finished.Int64).UTC()
	}
	var err error
	j.Failure, err = kepts(why)
	return &j, err
}

// Job is a job and how far it is.
func (s *Store) Job(ctx context.Context, kind Kind, id string) (*Job, error) {
	j, err := scanJob(s.reads.QueryRowContext(ctx, jobColumns+"WHERE id = ? AND kind = ?", id, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	const count = "(SELECT count(*) FROM results WHERE job = ?1 AND kind = ?%d)"
	err = s.reads.QueryRowContext(ctx, "SELECT "+fmt.Sprintf(count, 2)+", "+fmt.Sprintf(count, 3)+", (SELECT count(*) FROM targets WHERE job = ?1)", id, page, failed).
		Scan(&j.Pages, &j.Failed, &j.Waiting)
	return j, err
}

// Unfinished are the oldest jobs that have not ended, at most so many.
func (s *Store) Unfinished(ctx context.Context, most int) ([]*Job, error) {
	rows, err := s.reads.QueryContext(ctx, jobColumns+"WHERE state = ? ORDER BY created, rowid LIMIT ?", Scraping, most)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// CountUnfinished is how many jobs have not ended.
func (s *Store) CountUnfinished(ctx context.Context) (n int, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE state = ?", Scraping).Scan(&n)
	return n, err
}

// Finish ends a job, and forgets the headers it was to send, which may be secret. It
// reports whether the job had not ended before.
func (s *Store) Finish(ctx context.Context, id string, state State, why error) (bool, error) {
	text, err := keep(why)
	if err != nil {
		return false, err
	}
	var ended bool
	err = s.change(ctx, func(tx *sql.Tx) error {
		done, err := tx.Exec("UPDATE jobs SET state = ?, failure = ?, finished = ?, request = json_remove(request, '$.headers', '$.scrapeOptions.headers') WHERE id = ? AND state = ?",
			state, text, s.clock.Now().UnixMilli(), id, Scraping)
		if err != nil {
			return err
		}
		n, err := done.RowsAffected()
		ended = n > 0
		if err != nil || !ended {
			return err
		}
		_, err = tx.Exec("DELETE FROM targets WHERE job = ?", id)
		return err
	})
	return ended, err
}

// Expire deletes the jobs that ended before a time, and gives their space back.
func (s *Store) Expire(ctx context.Context, before time.Time) error {
	done, err := s.write.ExecContext(ctx, "DELETE FROM jobs WHERE finished < ?", before.UnixMilli())
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = s.write.ExecContext(ctx, "PRAGMA incremental_vacuum")
	return err
}

// Progress is where a job stands, for it to go on.
func (s *Store) Progress(ctx context.Context, j *Job) (*site.Progress, error) {
	p := &site.Progress{}
	rows, err := s.reads.QueryContext(ctx, "SELECT url, depth FROM targets WHERE job = ? ORDER BY id", j.ID)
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
	read, err := s.reads.QueryContext(ctx, "SELECT kind, url, final FROM results WHERE job = ? ORDER BY id", j.ID)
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
		if url == j.URL {
			p.Start = final.String
		}
	}
	return p, read.Err()
}

// A Log keeps a job's progress. It is a site.Log.
type Log struct {
	store *Store
	job   string
}

// Log is a job's.
func (s *Store) Log(job string) *Log { return &Log{store: s, job: job} }

func found(tx *sql.Tx, job string, targets []site.Target) error {
	add, err := tx.Prepare("INSERT INTO targets (job, url, depth) VALUES (?, ?, ?) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	defer add.Close()
	for _, t := range targets {
		if _, err := add.Exec(job, t.URL, t.Depth); err != nil {
			return err
		}
	}
	return nil
}

// Found adds pages to be read.
func (l *Log) Found(targets []site.Target) error {
	return l.store.change(context.Background(), func(tx *sql.Tx) error { return found(tx, l.job, targets) })
}

// Read keeps what came of reading a page.
func (l *Log) Read(r site.Result) error {
	var (
		kind     = page
		final    sql.NullString
		size     sql.NullInt64
		document []byte
	)
	switch {
	case failure.Is(r.Err, failure.Robots):
		kind = robots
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
		final = sql.NullString{String: r.Page.Metadata.URL, Valid: true}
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
	return l.store.change(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM targets WHERE job = ? AND url = ?", l.job, r.URL); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO results (job, kind, url, final, at, failure, size, document) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			l.job, kind, r.URL, final, l.store.clock.Now().UnixMilli(), why, size, document)
		return err
	})
}

// Documents are a job's pages as JSON, in the order they were read, after the first
// skip, up to so many bytes together but at least one. more reports whether others
// follow.
func (s *Store) Documents(ctx context.Context, job string, skip, most int) (documents []json.RawMessage, more bool, err error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT size, document FROM results WHERE job = ? AND kind = ? ORDER BY id LIMIT -1 OFFSET ?", job, page, skip)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var size int
		var packed sql.RawBytes
		if err := rows.Scan(&size, &packed); err != nil {
			return nil, false, err
		}
		if total += size; total > most && len(documents) > 0 {
			return documents, true, nil
		}
		document, err := s.dec.DecodeAll(packed, make([]byte, 0, size))
		if err != nil {
			return nil, false, err
		}
		documents = append(documents, document)
	}
	return documents, false, rows.Err()
}

// An Unread is a page of a job that could not be read.
type Unread struct {
	URL string
	At  time.Time
	Why *failure.Error
}

// Unread are the pages of a job that could not be read, and the addresses that a
// robots.txt asks not to read.
func (s *Store) Unread(ctx context.Context, job string) (unread []Unread, blocked []string, err error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT kind, url, at, failure FROM results WHERE job = ? AND kind IN (?, ?) ORDER BY id", job, failed, robots)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			kind, url string
			at        int64
			text      sql.NullString
		)
		if err := rows.Scan(&kind, &url, &at, &text); err != nil {
			return nil, nil, err
		}
		if kind == robots {
			blocked = append(blocked, url)
			continue
		}
		why, err := kepts(text)
		if err != nil {
			return nil, nil, err
		}
		unread = append(unread, Unread{URL: url, At: time.UnixMilli(at).UTC(), Why: why})
	}
	return unread, blocked, rows.Err()
}
