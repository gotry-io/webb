package store

import (
	"context"
	"database/sql"
	"time"
)

// A Listener is a destination that is to be told that a crawl has ended.
type Listener struct {
	Crawl    string
	ID       string
	To       string    // as it was written: a name, or an address, which is a secret
	Attempts int       // that failed
	Due      time.Time // when to try next
	Error    string    // why the last attempt failed, empty when there was none
	GivenUp  bool      // it is not tried again
}

func (s *Store) listeners(ctx context.Context, where string, args ...any) ([]*Listener, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT crawl, id, destination, attempts, due, error, given_up FROM listeners "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Listener
	for rows.Next() {
		var l Listener
		var due int64
		if err := rows.Scan(&l.Crawl, &l.ID, &l.To, &l.Attempts, &due, &l.Error, &l.GivenUp); err != nil {
			return nil, err
		}
		l.Due = timeOf(due)
		out = append(out, &l)
	}
	return out, rows.Err()
}

func listen(tx *sql.Tx, crawl string, all []*Listener) error {
	for _, l := range all {
		if _, err := tx.Exec("INSERT INTO listeners (crawl, id, destination) VALUES (?, ?, ?)", crawl, l.ID, l.To); err != nil {
			return err
		}
	}
	return nil
}

// Listeners are those of a crawl that were not told yet, in the order they were named.
func (s *Store) Listeners(ctx context.Context, crawl string) ([]*Listener, error) {
	return s.listeners(ctx, "WHERE crawl = ? ORDER BY rowid", crawl)
}

// Waiting are the listeners of crawls that have ended, the one that is due first at the
// front, at most so many.
func (s *Store) Waiting(ctx context.Context, most int) ([]*Listener, error) {
	return s.listeners(ctx, "WHERE given_up = 0 AND (SELECT state FROM crawls WHERE id = listeners.crawl) <> ? ORDER BY due, rowid LIMIT ?", Running, most)
}

// Heard forgets a listener that was told, with its address.
func (s *Store) Heard(ctx context.Context, l *Listener) error {
	_, err := s.write.ExecContext(ctx, "DELETE FROM listeners WHERE crawl = ? AND id = ?", l.Crawl, l.ID)
	return err
}

// Missed keeps how the last attempt to tell a listener went, and what is to be done.
func (s *Store) Missed(ctx context.Context, l *Listener) error {
	_, err := s.write.ExecContext(ctx, "UPDATE listeners SET attempts = ?, due = ?, error = ?, given_up = ? WHERE crawl = ? AND id = ?",
		l.Attempts, millis(l.Due), l.Error, l.GivenUp, l.Crawl, l.ID)
	return err
}
