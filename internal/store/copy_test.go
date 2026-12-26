package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A copy is made while the original is open and written to, and is a data directory with all
// that was in it.
func TestCopy(t *testing.T) {
	dir, into := t.TempDir(), t.TempDir()
	s, at := open(t, dir)
	add(t, s, "before", "https://example.com/")
	file := filepath.Join(into, "webb.db")
	if err := os.WriteFile(file, []byte("an older one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Copy(t.Context(), dir, file); err != nil {
		t.Fatal(err)
	}
	add(t, s, "after", "https://example.com/")
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the copy: %v, %v; want it for its user only", info, err)
	}
	if left, _ := filepath.Glob(filepath.Join(into, ".*")); len(left) > 0 {
		t.Errorf("left beside the copy: %v", left)
	}
	c, err := Open(into, at)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(t.Context(), "before"); err != nil {
		t.Errorf("what was there before the copy: %v", err)
	}
	if _, err := c.Crawl(t.Context(), "after"); !errors.Is(err, ErrNotFound) {
		t.Errorf("what came after the copy: %v", err)
	}
	if c.ID() == s.ID() || c.ID() == "" {
		t.Errorf("the copy is called %q, and the original %q", c.ID(), s.ID())
	}
}

func TestCopyOfNothing(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "copy")
	if err := Copy(t.Context(), dir, file); err == nil || !strings.Contains(err.Error(), "is no data directory of webb") {
		t.Errorf("%v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
}
