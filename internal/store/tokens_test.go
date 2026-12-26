package store

import (
	"testing"

	"github.com/gotry-io/webb/internal/clock"
)

func TestTokensAreCountedByTheDay(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	use := func(day string, tokens, want int) {
		t.Helper()
		if used, err := s.Use(t.Context(), day, tokens); err != nil || used != want {
			t.Errorf("%d, %v and not %d", used, err, want)
		}
	}
	use("2026-12-01", 100, 100)
	use("2026-12-01", 50, 150)
	s.Close()
	if s, err = Open(dir, clock.System{}); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for day, want := range map[string]int{"2026-12-01": 150, "2026-12-02": 0} {
		if used, err := s.Used(t.Context(), day); err != nil || used != want {
			t.Errorf("after a restart %d were used on %s, %v, and not %d", used, day, err, want)
		}
	}
	use("2026-12-02", 7, 7)
	if used, err := s.Used(t.Context(), "2026-12-01"); err != nil || used != 0 {
		t.Errorf("the day before is kept with %d, %v", used, err)
	}
}
