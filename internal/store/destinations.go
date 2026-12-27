package store

import (
	"context"
	"time"
)

// A Destination is where a monitor's changes are sent, and how far it was told.
type Destination struct {
	Monitor  string
	ID       string
	Change   int64     // the last one it was told of
	Attempts int       // that failed since
	Due      time.Time // when to try again
	Error    string    // why the last attempt failed, empty when it did not
}

func (s *Store) destinations(ctx context.Context, where string, args ...any) ([]*Destination, error) {
	rows, err := s.reads.QueryContext(ctx, "SELECT monitor, id, change, attempts, due, error FROM destinations AS d "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Destination
	for rows.Next() {
		var d Destination
		var due int64
		if err := rows.Scan(&d.Monitor, &d.ID, &d.Change, &d.Attempts, &due, &d.Error); err != nil {
			return nil, err
		}
		d.Due = timeOf(due)
		out = append(out, &d)
	}
	return out, rows.Err()
}

// Destinations are those of a monitor.
func (s *Store) Destinations(ctx context.Context, monitor string) ([]*Destination, error) {
	return s.destinations(ctx, "WHERE monitor = ?", monitor)
}

// Untold are the destinations that have not been told of everything, the one that is due
// first at the front, at most so many.
func (s *Store) Untold(ctx context.Context, most int) ([]*Destination, error) {
	return s.destinations(ctx, `WHERE EXISTS (SELECT 1 FROM changes AS c JOIN monitors AS m ON m.name = c.monitor
		WHERE c.monitor = d.monitor AND c.kind <> 'initial' AND c.held_back = 0 AND c.id > d.change AND c.id <= m.found) ORDER BY due, monitor, id LIMIT ?`, most)
}

// ToTell are the changes a destination has not been told of, in order: those of checks
// that have ended, up to so many bytes together but at least one.
func (s *Store) ToTell(ctx context.Context, d *Destination, most int) ([]*Change, error) {
	return s.changes(ctx, most, "monitor = ?1 AND kind <> 'initial' AND held_back = 0 AND id > ?2 AND id <= (SELECT found FROM monitors WHERE name = ?1) ORDER BY id", d.Monitor, d.Change)
}

// Told keeps how far a destination was told, and how the last attempt went.
func (s *Store) Told(ctx context.Context, d *Destination) error {
	_, err := s.write.ExecContext(ctx, "UPDATE destinations SET change = ?, attempts = ?, due = ?, error = ? WHERE monitor = ? AND id = ?",
		d.Change, d.Attempts, millis(d.Due), d.Error, d.Monitor, d.ID)
	return err
}
