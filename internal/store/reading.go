package store

import (
	"context"
	"database/sql"
)

// cutShort takes what was being read when the last server ended for cut short by its end.
// What the one before it left and nobody has read since is forgotten.
func cutShort(tx *sql.Tx) error {
	if _, err := tx.Exec("DELETE FROM reading WHERE now = 0"); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE reading SET now = 0, cut = cut + 1")
	return err
}

// Begin notes that a page is being read, and returns how many readings of it in a row a
// server's sudden end has cut short.
func (s *Store) Begin(url string) (cut int, err error) {
	err = s.write.QueryRowContext(context.Background(),
		"INSERT INTO reading (url) VALUES (?) ON CONFLICT DO UPDATE SET now = 1 RETURNING cut", url).Scan(&cut)
	return cut, err
}

// End notes that a page was read, whatever came of it.
func (s *Store) End(url string) error {
	_, err := s.write.ExecContext(context.Background(), "DELETE FROM reading WHERE url = ?", url)
	return err
}
