package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/store"
)

func TestBackup(t *testing.T) {
	data, file := t.TempDir(), filepath.Join(t.TempDir(), "copy.db")
	running, err := store.Open(data, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	const sqlite = "SQLite format 3\x00"
	if out, errs, status := webb(t, "backup", "--data", data, file); out != "" || errs != "" || status != done {
		t.Errorf("%q, %q, %d", out, errs, status)
	}
	if held, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(held), sqlite) {
		t.Errorf("the file holds %.20q, %v", held, err)
	}
	if out, errs, status := webb(t, "backup", "--data", data, "-"); !strings.HasPrefix(out, sqlite) || errs != "" || status != done {
		t.Errorf("to standard output: %.20q, %q, %d", out, errs, status)
	}
	if left, _ := filepath.Glob(filepath.Join(data, ".*")); len(left) > 0 {
		t.Errorf("left in the data directory: %v", left)
	}
	if _, errs, status := webb(t, "backup", "--data", t.TempDir(), file); !strings.Contains(errs, "is no data directory of webb: it has no webb.db\n") || status != failed {
		t.Errorf("of nothing: %q, %d", errs, status)
	}
}
