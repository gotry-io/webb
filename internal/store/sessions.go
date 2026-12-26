package store

import (
	"context"
	"database/sql"
	"errors"
	"iter"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/session"
)

// MaxSessions are held at a time.
const MaxSessions = 1000

// A Session is a login that is held under a name. What is in it leaves the store for the
// reading of a page only.
type Session struct {
	Name    string
	State   *session.State
	Created time.Time // when its user gave it
	Renewed time.Time // when a site changed it last, zero when none did

	id int64 // of this login, which another under the same name does not have
}

const sessionColumns = "SELECT id, name, state, created, renewed FROM sessions "

func (s *Store) scanSession(row interface{ Scan(...any) error }) (*Session, error) {
	var out Session
	var text string
	var created, renewed int64
	if err := row.Scan(&out.id, &out.Name, &text, &created, &renewed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return nil, err
	}
	out.Created = time.UnixMilli(created).UTC()
	if renewed != 0 {
		out.Renewed = time.UnixMilli(renewed).UTC()
	}
	var err error
	out.State, err = session.Held([]byte(text))
	return &out, err
}

// PutSession holds a login under a name, in place of what was there. created says whether
// nothing was.
func (s *Store) PutSession(ctx context.Context, name string, state *session.State) (created bool, err error) {
	text, err := state.Write()
	if err != nil {
		return false, err
	}
	err = s.change(ctx, func(tx *sql.Tx) error {
		gone, err := tx.Exec("DELETE FROM sessions WHERE name = ?", name)
		if err != nil {
			return err
		}
		n, err := gone.RowsAffected()
		if err != nil {
			return err
		}
		created = n == 0
		var held int
		if err := tx.QueryRow("SELECT count(*) FROM sessions").Scan(&held); err != nil {
			return err
		}
		if held >= MaxSessions {
			return failure.New(failure.InvalidRequest, "the server holds %d sessions, which is as many as it takes", held)
		}
		_, err = tx.Exec("INSERT INTO sessions (name, state, created) VALUES (?, ?, ?)", name, string(text), s.clock.Now().UnixMilli())
		return err
	})
	return created, err
}

// Session is what is held under a name.
func (s *Store) Session(ctx context.Context, name string) (*Session, error) {
	return s.scanSession(s.reads.QueryRowContext(ctx, sessionColumns+"WHERE name = ?", name))
}

// Sessions gives them all, by name. One may be large, so they are not held together.
func (s *Store) Sessions(ctx context.Context) iter.Seq2[*Session, error] {
	return func(yield func(*Session, error) bool) {
		rows, err := s.reads.QueryContext(ctx, sessionColumns+"ORDER BY name")
		if err != nil {
			yield(nil, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			if one, err := s.scanSession(rows); !yield(one, err) || err != nil {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(nil, err)
		}
	}
}

// DeleteSession deletes what is held under a name.
func (s *Store) DeleteSession(ctx context.Context, name string) error {
	gone, err := s.write.ExecContext(ctx, "DELETE FROM sessions WHERE name = ?", name)
	if err != nil {
		return err
	}
	if n, err := gone.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// OpenSession begins the reading of a page with a session.
func (s *Store) OpenSession(ctx context.Context, name string) (*session.Visit, error) {
	held, err := s.Session(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return nil, failure.New(failure.Session, "the server holds no session %q", name)
	}
	if err != nil {
		return nil, err
	}
	return held.State.Visit(name, held.id, s.clock), nil
}

// KeepSession keeps what a site changed of a session while a page was read. When it was
// deleted since, or another login took its place, there is nothing to change.
func (s *Store) KeepSession(ctx context.Context, v *session.Visit) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		held, err := s.scanSession(tx.QueryRow(sessionColumns+"WHERE id = ?", v.Made))
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := held.State.Change(v.Changes(), s.clock.Now()); err != nil {
			return err
		}
		text, err := held.State.Write()
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE sessions SET state = ?, renewed = ? WHERE id = ?", string(text), s.clock.Now().UnixMilli(), held.id)
		return err
	})
}
