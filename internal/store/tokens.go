package store

import (
	"context"
	"database/sql"
	"errors"
)

// Used is how many tokens a language model has read and written on a day.
func (s *Store) Used(ctx context.Context, day string) (used int, err error) {
	err = s.reads.QueryRowContext(ctx, "SELECT used FROM tokens WHERE day = ?", day).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return used, err
}

// Use adds to the tokens of a day and returns how many they are now. Those of the days
// before are forgotten.
func (s *Store) Use(ctx context.Context, day string, tokens int) (used int, err error) {
	err = s.change(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM tokens WHERE day < ?", day); err != nil {
			return err
		}
		return tx.QueryRow("INSERT INTO tokens (day, used) VALUES (?, ?) ON CONFLICT (day) DO UPDATE SET used = used + excluded.used RETURNING used", day, tokens).Scan(&used)
	})
	return used, err
}
