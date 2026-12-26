package store

import (
	"encoding/json"
	"testing"
)

func TestHowFarADestinationWasTold(t *testing.T) {
	s, now := open(t, t.TempDir())
	write := func(to ...string) {
		t.Helper()
		_, err := s.PutMonitor(t.Context(), "a", json.RawMessage(`{}`), start, false, to)
		check(t, err)
	}
	find := func(kind Kind, first bool) int64 {
		t.Helper()
		c := Change{URL: "https://example.com/", Kind: kind, First: first, At: now.Now()}
		check(t, s.Watch(t.Context(), "a", &Watched{Key: "k", URL: c.URL, Status: Same}, &c))
		return c.ID
	}
	untold := func() []*Destination {
		t.Helper()
		d, err := s.Untold(t.Context(), 10)
		check(t, err)
		return d
	}
	end := func() {
		t.Helper()
		check(t, s.EndCheck(t.Context(), &Monitor{Name: "a"}, &Check{Started: start, Ended: start}))
	}

	write("x")
	find(PageNew, true)
	end()
	if d := untold(); len(d) != 0 {
		t.Errorf("the first pages are to be told: %+v", d)
	}
	c := Change{URL: "https://example.com/", Kind: PageChanged, HeldBack: true, At: now.Now()}
	check(t, s.Watch(t.Context(), "a", &Watched{Key: "k", URL: c.URL, Status: Same}, &c))
	end()
	if d := untold(); len(d) != 0 {
		t.Errorf("what is held back is to be told: %+v", d)
	}
	first := find(PageChanged, false)
	if d := untold(); len(d) != 0 {
		t.Errorf("a change is to be told before its check has ended: %+v", d)
	}
	end()
	write("x", "y") // y is told of what comes
	second := find(PageChanged, false)
	end()
	d := untold()
	if len(d) != 2 || d[0].ID != "x" || d[1].ID != "y" {
		t.Fatalf("%+v", d)
	}
	for i, want := range [][]int64{{first, second}, {second}} {
		c, err := s.ToTell(t.Context(), d[i], 1<<20)
		if err != nil || len(c) != len(want) || c[0].ID != want[0] {
			t.Errorf("%s is told %+v, %v", d[i].ID, c, err)
		}
	}
	if c, err := s.ToTell(t.Context(), d[0], 1); err != nil || len(c) != 1 {
		t.Errorf("one by one: %+v, %v", c, err)
	}

	d[0].Attempts, d[0].Due, d[0].Error = 2, now.Now().Add(1), "no"
	d[1].Change = second
	check(t, s.Told(t.Context(), d[0]))
	check(t, s.Told(t.Context(), d[1]))
	if d := untold(); len(d) != 1 || d[0].Attempts != 2 || d[0].Error != "no" {
		t.Errorf("after an attempt that failed: %+v", d)
	}
	write("y")
	if d, err := s.Destinations(t.Context(), "a"); err != nil || len(d) != 1 || d[0].Change != second {
		t.Errorf("one was taken away: %+v, %v", d, err)
	}
	check(t, s.DeleteMonitor(t.Context(), "a"))
	if d, err := s.Destinations(t.Context(), "a"); err != nil || len(d) != 0 {
		t.Errorf("of a deleted monitor: %+v, %v", d, err)
	}
}
