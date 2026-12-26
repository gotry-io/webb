package store

import (
	"testing"
	"time"
)

func TestListeners(t *testing.T) {
	s, now := open(t, t.TempDir())
	add := func(id string, to ...string) {
		t.Helper()
		var all []*Listener
		for _, l := range to {
			all = append(all, &Listener{ID: l, To: "ntfy://" + l})
		}
		check(t, s.AddCrawl(t.Context(), &Crawl{ID: id, Options: []byte(`{}`)}, nil, all...))
	}
	// waiting are those that are to be told, in the order they are due.
	waiting := func(want string) []*Listener {
		t.Helper()
		all, err := s.Waiting(t.Context(), 3)
		check(t, err)
		got := ""
		for _, l := range all {
			got += l.Crawl + l.ID + " "
		}
		if got != want {
			t.Errorf("%q wait, want %q", got, want)
		}
		return all
	}
	end := func(id string) {
		t.Helper()
		if done, err := s.Finish(t.Context(), id, Completed, nil); err != nil || !done {
			t.Fatal(done, err)
		}
	}
	add("a", "2", "1")
	add("b", "1")
	add("c")
	waiting("")
	end("b")
	waiting("b1 ")
	end("a")
	end("c")
	all := waiting("a2 a1 b1 ")
	if l := all[0]; l.To != "ntfy://2" || !l.Due.IsZero() || l.Attempts != 0 || l.Error != "" {
		t.Errorf("%+v", l)
	}

	all[0].Attempts, all[0].Due, all[0].Error = 1, now.Now().Add(time.Hour), "it is down"
	check(t, s.Missed(t.Context(), all[0]))
	check(t, s.Heard(t.Context(), all[1]))
	all = waiting("b1 a2 ")
	if l := all[1]; l.Attempts != 1 || !l.Due.Equal(now.Now().Add(time.Hour)) || l.Error != "it is down" {
		t.Errorf("%+v", l)
	}
	all[1].GivenUp = true
	check(t, s.Missed(t.Context(), all[1]))
	waiting("b1 ")
	of, err := s.Listeners(t.Context(), "a")
	if err != nil || len(of) != 1 || of[0].ID != "2" || !of[0].GivenUp {
		t.Errorf("those of a crawl: %+v, %v", of, err)
	}
	now.Advance(time.Hour)
	check(t, s.Expire(t.Context(), now.Now()))
	waiting("")
	if of, err := s.Listeners(t.Context(), "a"); err != nil || len(of) != 0 {
		t.Errorf("of a crawl that was deleted: %+v, %v", of, err)
	}
}
