package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Copy writes what a data directory holds to a file, which becomes one again as the webb.db
// of a directory. A server may have the directory open meanwhile. The file is there once it
// is whole, in place of one of that name, for its user only: it holds what logs in to sites.
//
// The copy is a data directory of its own, with an ID of its own: a cursor of the original
// could lead past changes that are found once the copy is used.
func Copy(ctx context.Context, dir, file string) (err error) {
	path := filepath.Join(dir, "webb.db")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is no data directory of webb: it has no webb.db", dir)
	}
	// Where the name is a link, the file it leads to is replaced, and not the link.
	if to, err := filepath.EvalSymlinks(file); err == nil {
		file = to
	}
	part, err := os.CreateTemp(filepath.Dir(file), ".webb-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	defer part.Close()
	from, err := sql.Open("sqlite", "file:"+escaped(path)+"?mode=rw&_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer from.Close()
	if _, err := from.ExecContext(ctx, "VACUUM INTO ?", part.Name()); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	to, err := sql.Open("sqlite", "file:"+escaped(part.Name())+"?mode=rw")
	if err != nil {
		return err
	}
	_, err = to.ExecContext(ctx, "UPDATE identity SET id = lower(hex(randomblob(4)))")
	if err := errors.Join(err, to.Close(), part.Sync(), part.Close()); err != nil {
		return err
	}
	return os.Rename(part.Name(), file)
}
