// Package store keeps a server's state in one SQLite database (docs/architecture.md,
// Storage). It is the only package that touches the database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite" // the driver

	"github.com/gotry-io/webb/internal/clock"
)

// ErrNotFound is returned for what the store does not hold.
var ErrNotFound = errors.New("not found")

// migrations bring a database from one version to the next, the first from an empty
// one. A released one is never changed.
var migrations = []string{`
CREATE TABLE crawls (
	id      TEXT PRIMARY KEY,
	url     TEXT NOT NULL,              -- where it starts, empty when its pages were listed
	options TEXT NOT NULL,              -- as JSON, empty once it has ended
	state   TEXT NOT NULL,              -- running, completed, failed or cancelled
	error   TEXT,                       -- why it failed, as JSON
	unread  INTEGER NOT NULL DEFAULT 0, -- the pages it had found and not read when it ended
	created INTEGER NOT NULL,           -- times are Unix milliseconds
	ended   INTEGER
) STRICT;
CREATE INDEX crawls_by_state ON crawls (state, created);

-- The destinations that are to be told when a crawl has ended, and were not yet.
CREATE TABLE listeners (
	crawl       TEXT NOT NULL REFERENCES crawls ON DELETE CASCADE,
	id          TEXT NOT NULL,
	destination TEXT NOT NULL,              -- as it was written, which may be a secret
	attempts    INTEGER NOT NULL DEFAULT 0, -- that failed
	due         INTEGER NOT NULL DEFAULT 0, -- when to try next
	error       TEXT NOT NULL DEFAULT '',   -- why the last attempt failed
	given_up    INTEGER NOT NULL DEFAULT 0, -- 1 when it is not tried again
	PRIMARY KEY (crawl, id)
) STRICT;

-- What a crawl is still to read, in the order it was found.
CREATE TABLE targets (
	id    INTEGER PRIMARY KEY,
	crawl TEXT NOT NULL REFERENCES crawls ON DELETE CASCADE,
	url   TEXT NOT NULL,
	depth INTEGER NOT NULL,
	UNIQUE (crawl, url)
) STRICT;

-- What a crawl has read, in the order it did.
CREATE TABLE results (
	id       INTEGER PRIMARY KEY,
	crawl    TEXT NOT NULL REFERENCES crawls ON DELETE CASCADE,
	kind     TEXT NOT NULL,    -- page, failed, disallowed, or silent for a page read for its links only
	url      TEXT NOT NULL,
	final    TEXT,             -- the address a page ended on
	at       INTEGER NOT NULL,
	error    TEXT,             -- as JSON
	size     INTEGER,          -- of the document, in bytes, before it was compressed
	document BLOB              -- the page in the API's shape, as JSON, compressed with zstd
) STRICT;
CREATE INDEX results_in_order ON results (crawl, id);
CREATE INDEX results_by_kind ON results (crawl, kind);

-- The pages that are being read for crawls and monitors. Those a server finds here when it
-- starts are the ones that the sudden end of the last one cut short.
CREATE TABLE reading (
	url TEXT PRIMARY KEY,
	now INTEGER NOT NULL DEFAULT 1, -- 0 since a server's end cut it short
	cut INTEGER NOT NULL DEFAULT 0  -- how often that happened in a row
) STRICT;

-- Logins, by the names their users gave them. A number is never given twice.
CREATE TABLE sessions (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	name    TEXT NOT NULL UNIQUE,
	state   TEXT NOT NULL,             -- as JSON, a credential
	created INTEGER NOT NULL,
	renewed INTEGER NOT NULL DEFAULT 0 -- when a site changed it last
) STRICT;

CREATE TABLE monitors (
	name       TEXT PRIMARY KEY,
	definition TEXT NOT NULL,              -- as it was written, as JSON
	paused     INTEGER NOT NULL DEFAULT 0,
	created    INTEGER NOT NULL,
	due        INTEGER NOT NULL,           -- when it is to be checked next
	settled    INTEGER NOT NULL DEFAULT 0, -- 1 when its last check has seen all of its pages
	failures   INTEGER NOT NULL DEFAULT 0, -- checks in a row in which its site could not be read
	tries      INTEGER NOT NULL DEFAULT 0, -- how often its site was read again since, before its time
	all_due    INTEGER NOT NULL DEFAULT 0, -- when all it reads is due, where only what failed is due before; 0 otherwise
	found      INTEGER NOT NULL DEFAULT 0  -- the last change its checks have found that ended
) STRICT;
CREATE INDEX monitors_by_due ON monitors (paused, due);

-- What pages looked like, each picture once for all that name it.
CREATE TABLE pictures (
	digest TEXT PRIMARY KEY, -- of the PNG
	png    BLOB NOT NULL,
	lines  TEXT NOT NULL     -- what it says where, as comparing keeps it, as JSON
) STRICT;

-- What a monitor holds of its pages.
CREATE TABLE pages (
	id       INTEGER PRIMARY KEY,
	monitor  TEXT NOT NULL REFERENCES monitors ON DELETE CASCADE,
	key      TEXT NOT NULL,              -- what all addresses of the page have in common
	url      TEXT NOT NULL,
	first    INTEGER NOT NULL,           -- 1 when it was there from the beginning
	state    TEXT NOT NULL,              -- same, changed, new, removed or failed
	title    TEXT NOT NULL,
	asked    TEXT NOT NULL,              -- a digest of how the site was asked for it
	made     TEXT NOT NULL,              -- a digest of what makes what is held of the response
	known    INTEGER NOT NULL DEFAULT 0, -- the change whose response is what is held, 0 for none
	whole    INTEGER NOT NULL,           -- 1 when what is held is all of the page but its frame
	as_sent  INTEGER NOT NULL,           -- 1 when Chromium last showed what the server sent already
	held     BLOB,                       -- what it said, as comparing keeps it, compressed; null until it was read
	doubt    BLOB,                       -- what it said when it was found to differ, until it is read again
	picture  TEXT REFERENCES pictures,   -- the one that held names
	doubted  TEXT REFERENCES pictures,   -- and doubt
	aside    TEXT,                       -- what differed the last time and was not told, as JSON
	warnings TEXT NOT NULL,              -- what a reader of the page should know, as JSON
	judged   BLOB,                       -- what the monitor's conditions know of it, as JSON, compressed
	failures INTEGER NOT NULL DEFAULT 0, -- in a row, at times of the schedule
	tries    INTEGER NOT NULL DEFAULT 0, -- how often it was read again since, before its time
	error    TEXT,                       -- why it could not be read the last time, as JSON
	read     INTEGER,
	changed  INTEGER,
	due      INTEGER NOT NULL DEFAULT 0, -- not to be read before, after failures
	UNIQUE (monitor, key)
) STRICT;
CREATE INDEX pages_by_picture ON pages (picture) WHERE picture IS NOT NULL;
CREATE INDEX pages_by_doubted ON pages (doubted) WHERE doubted IS NOT NULL;

-- What this data directory is called, so that a change's number is not taken for one of
-- another's.
CREATE TABLE identity (id TEXT NOT NULL) STRICT;
INSERT INTO identity VALUES (lower(hex(randomblob(4))));

-- What monitors found, in the order they did. A number is never given twice.
CREATE TABLE changes (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	monitor    TEXT NOT NULL REFERENCES monitors ON DELETE CASCADE,
	url        TEXT NOT NULL,
	at         INTEGER NOT NULL,
	kind       TEXT NOT NULL,    -- initial, new, changed, removed, failed, recovered or unclear
	held_back  INTEGER NOT NULL, -- 1 when it is not to be told, by the monitor's conditions or its user's language model
	title      TEXT NOT NULL,
	size       INTEGER NOT NULL, -- of what it holds, with the picture it shows, in bytes as they are stored
	expired    INTEGER NOT NULL DEFAULT 0, -- 1 once all below but the error is gone for newer changes
	conditions TEXT,             -- what became of each, as JSON
	model      TEXT,             -- what a language model said of it, as JSON
	difference TEXT,             -- as JSON
	screenshot TEXT,             -- where on the picture that it shows what changed stands, or why there is none, as JSON
	error      TEXT,             -- as JSON
	before     BLOB,             -- the contents, as JSON, and the response as it was served, compressed
	after      BLOB,
	original   BLOB,
	type       TEXT,             -- the response's
	final      TEXT,             -- the address it came from
	was        TEXT REFERENCES pictures, -- the pictures that before and after name
	shows      TEXT REFERENCES pictures
) STRICT;
CREATE INDEX changes_by_was ON changes (was) WHERE was IS NOT NULL;
CREATE INDEX changes_by_shows ON changes (shows) WHERE shows IS NOT NULL;
CREATE INDEX changes_by_monitor ON changes (monitor, id, size);
CREATE INDEX changes_by_url ON changes (url, id);
CREATE INDEX changes_to_tell ON changes (monitor, id) WHERE kind <> 'initial' AND held_back = 0;

-- Where a monitor's changes are sent, and how far each destination was told.
CREATE TABLE destinations (
	monitor  TEXT NOT NULL REFERENCES monitors ON DELETE CASCADE,
	id       TEXT NOT NULL,
	change   INTEGER NOT NULL,           -- the last one it was told of
	attempts INTEGER NOT NULL DEFAULT 0, -- that failed since
	due      INTEGER NOT NULL DEFAULT 0, -- when to try again
	error    TEXT NOT NULL DEFAULT '',   -- why the last attempt failed
	PRIMARY KEY (monitor, id)
) STRICT;

CREATE TABLE checks (
	id      INTEGER PRIMARY KEY,
	monitor TEXT NOT NULL REFERENCES monitors ON DELETE CASCADE,
	started INTEGER NOT NULL,
	ended   INTEGER NOT NULL,
	counts  TEXT NOT NULL,    -- pages by state, as JSON
	unread  INTEGER NOT NULL, -- the pages its limit left out
	error   TEXT              -- why its site could not be read, as JSON
) STRICT;
CREATE INDEX checks_by_monitor ON checks (monitor, id);

-- What the user's language model has read and written on a day.
CREATE TABLE tokens (
	day  TEXT PRIMARY KEY, -- in UTC, as in 2026-12-01
	used INTEGER NOT NULL
) STRICT;
`, `
ALTER TABLE pages ADD COLUMN sent TEXT NOT NULL DEFAULT '';      -- a digest of what the server sent, of a page that is as_sent
ALTER TABLE pages ADD COLUMN looked INTEGER NOT NULL DEFAULT 0;  -- when Chromium last showed it, 0 for never
ALTER TABLE pages ADD COLUMN unseen INTEGER NOT NULL DEFAULT 0;  -- how often it was read without Chromium since
`, `
ALTER TABLE monitors ADD COLUMN written INTEGER NOT NULL DEFAULT 0; -- 1 from when it was written until its next check has ended
UPDATE monitors SET written = 1 WHERE settled = 0;
`}

// A Store is an open data directory. It is safe for concurrent use.
type Store struct {
	clock clock.Clock
	reads *sql.DB
	write *sql.DB // the one connection that writes
	lock  *os.File
	enc   *zstd.Encoder
	dec   *zstd.Decoder
	id    string
}

// ErrInUse is the error of opening a data directory that another process has open.
var ErrInUse = errors.New("another webb is using it")

// Open opens a data directory, which is made when it is not there. One process has it
// open at a time.
func Open(dir string, c clock.Clock) (*Store, error) {
	s := &Store{clock: c}
	if err := s.open(dir); err != nil {
		s.Close()
		return nil, fmt.Errorf("opening the data directory %s: %w", dir, err)
	}
	return s, nil
}

func (s *Store) open(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var err error
	if s.lock, err = lock(filepath.Join(dir, "webb.lock")); err != nil {
		return err
	}
	path := filepath.Join(dir, "webb.db")
	// SQLite gives the files beside it the permissions of this one.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	file.Close()
	// The kind of vacuum is chosen before anything is written. What is deleted from a page
	// of the file that stays in use is overwritten. What is written is there after a power
	// cut, too: a change that was told of is never found again under another number.
	const pragmas = "?_pragma=auto_vacuum(incremental)&_pragma=secure_delete(fast)&_pragma=journal_mode(wal)&_pragma=synchronous(full)&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)"
	if s.write, err = sql.Open("sqlite", "file:"+escaped(path)+pragmas+"&_txlock=immediate"); err != nil {
		return err
	}
	s.write.SetMaxOpenConns(1)
	if err := s.migrate(); err != nil {
		return err
	}
	if err := s.change(context.Background(), cutShort); err != nil {
		return err
	}
	if s.reads, err = sql.Open("sqlite", "file:"+escaped(path)+pragmas+"&_pragma=query_only(1)"); err != nil {
		return err
	}
	s.reads.SetMaxOpenConns(max(4, runtime.NumCPU()))
	if err := s.reads.QueryRow("SELECT id FROM identity").Scan(&s.id); err != nil {
		return err
	}
	if s.enc, err = zstd.NewWriter(nil); err != nil {
		return err
	}
	s.dec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(1<<30))
	return err
}

// escaped is a path as a file: address holds it.
func escaped(path string) string {
	out := make([]byte, 0, len(path))
	for i := range len(path) {
		switch b := path[i]; b {
		case '%', '?', '#':
			out = fmt.Appendf(out, "%%%02X", b)
		default:
			out = append(out, b)
		}
	}
	return string(out)
}

func (s *Store) migrate() error {
	ctx := context.Background()
	var version int
	if err := s.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return errors.New("it was written by a newer webb")
	}
	for ; version < len(migrations); version++ {
		err := s.change(ctx, func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[version]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+1))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ID tells the data directory from every other. The numbers of changes are its own.
func (s *Store) ID() string { return s.id }

// Name is what a change is called outside, by its number: no other data directory calls one
// of its own so. It is also where the changes after it begin.
func (s *Store) Name(change int64) string { return s.id + "-" + strconv.FormatInt(change, 10) }

// Number is the number in a name that Name gave, and whether this data directory gave it.
func (s *Store) Number(name string) (int64, bool) {
	_, digits, _ := strings.Cut(name, "-")
	number, err := strconv.ParseInt(digits, 10, 64)
	return number, err == nil && number >= 0 && s.Name(number) == name
}

// Close closes the data directory.
func (s *Store) Close() error {
	var errs []error
	for _, db := range []*sql.DB{s.reads, s.write} {
		if db != nil {
			errs = append(errs, closed(db))
		}
	}
	if s.dec != nil {
		s.dec.Close()
	}
	if s.lock != nil {
		errs = append(errs, s.lock.Close())
	}
	return errors.Join(errs...)
}

// closed closes the connections to the database, and returns when they are closed. Close alone
// does not wait for those in use: a transaction whose context has ended is rolled back beside
// the one that began it, and SQLite writes to the directory until then. The one connection that
// may be open is had once every other has ended.
func closed(db *sql.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	if last, err := db.Conn(ctx); err == nil {
		last.Close()
	}
	return db.Close()
}

// change makes changes in one transaction.
func (s *Store) change(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}
