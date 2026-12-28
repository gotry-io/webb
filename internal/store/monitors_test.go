package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

func put(t *testing.T, s *Store, name string, due time.Time) {
	t.Helper()
	if _, err := s.PutMonitor(t.Context(), name, json.RawMessage(`{"urls":["https://example.com/"]}`), due, false, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAMonitorIsWrittenAgain(t *testing.T) {
	s, _ := open(t, t.TempDir())
	put(t, s, "a", start.Add(time.Hour))
	put(t, s, "b", start)
	check(t, s.Watch(t.Context(), "a", &Watched{Key: "https://example.com/", URL: "https://example.com/", State: New, Held: json.RawMessage(`"x"`)}))
	check(t, s.Pause(t.Context(), "a", true))
	created, err := s.PutMonitor(t.Context(), "a", json.RawMessage(`{}`), start.Add(2*time.Hour), true, nil)
	if err != nil || created {
		t.Fatalf("%v, %v", created, err)
	}
	m, err := s.Monitor(t.Context(), "a")
	if err != nil || string(m.Definition) != "{}" || !m.Paused || !m.Due.Equal(start.Add(2*time.Hour)) || !m.Created.Equal(start) || m.Pages != 1 || !m.Checked.IsZero() {
		t.Errorf("%+v, %v", m, err)
	}
	if due, err := s.Scheduled(t.Context(), 10); err != nil || len(due) != 1 || due[0].Name != "b" {
		t.Errorf("those not paused: %+v, %v", due, err)
	}
	if all, err := s.Monitors(t.Context(), "a", 10); err != nil || len(all) != 1 || all[0].Name != "b" {
		t.Errorf("those after a: %+v, %v", all, err)
	}
	check(t, s.DeleteMonitor(t.Context(), "a"))
	if err := s.DeleteMonitor(t.Context(), "a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
	if _, err := s.WatchedPage(t.Context(), "a", "https://example.com/"); !errors.Is(err, ErrNotFound) {
		t.Errorf("its page stays: %v", err)
	}
}

// Those that were written many at a time stand apart from those on their schedule, so that
// one of these is found behind them.
func TestWhatIsDueIsOfBothKinds(t *testing.T) {
	s, _ := open(t, t.TempDir())
	for _, name := range []string{"a", "b", "c"} {
		put(t, s, name, start)
	}
	put(t, s, "news", start)
	m, err := s.Monitor(t.Context(), "news")
	check(t, err)
	m.Due = start.Add(time.Hour)
	check(t, s.EndCheck(t.Context(), m, &Check{Started: start, Ended: start}))
	due, err := s.Scheduled(t.Context(), 2)
	check(t, err)
	var got []string
	for _, m := range due {
		got = append(got, fmt.Sprintf("%s %v", m.Name, m.Written))
	}
	if want := "a true, b true, news false"; strings.Join(got, ", ") != want {
		t.Errorf("due: %s, want %s", strings.Join(got, ", "), want)
	}
	put(t, s, "news", start)
	if m, err := s.Monitor(t.Context(), "news"); err != nil || !m.Written {
		t.Errorf("written again: %+v, %v", m, err)
	}
}

func TestWhatAMonitorHoldsOfAPage(t *testing.T) {
	s, _ := open(t, t.TempDir())
	put(t, s, "a", start)
	want := Watched{Key: "example.com", URL: "https://example.com/", First: true, State: CouldNot, Title: "T", Asked: "a", Made: "b", Known: 7, Held: json.RawMessage(`{"text":"x"}`), Doubt: json.RawMessage(`{"text":"y"}`), Aside: json.RawMessage(`[]`), Warnings: failure.Warnings{{Code: failure.WarnBrowser, Message: "w"}}, Judged: json.RawMessage(`{}`), Failures: 2,
		Failure: failure.New(failure.Refused, "no").WithStatus(403), Read: start, Changed: start.Add(time.Second), Due: start.Add(time.Hour)}
	check(t, s.Watch(t.Context(), "a", &want))
	got, err := s.WatchedPage(t.Context(), "a", want.Key)
	check(t, err)
	if got.URL != want.URL || !got.First || string(got.Doubt) != string(want.Doubt) || string(got.Aside) != "[]" || !slices.Equal(got.Warnings, want.Warnings) || string(got.Judged) != "{}" || got.State != want.State || got.Title != "T" || got.Asked != "a" || got.Made != "b" || got.Known != 7 || string(got.Held) != string(want.Held) || got.Failures != 2 ||
		got.Failure.Status != 403 || !got.Read.Equal(want.Read) || !got.Changed.Equal(want.Changed) || !got.Due.Equal(want.Due) {
		t.Errorf("%+v, want %+v", got, want)
	}
	for i := range 3 {
		check(t, s.Watch(t.Context(), "a", &Watched{Key: fmt.Sprint(i), URL: fmt.Sprint(i), State: New}))
	}
	first, next, err := s.Watched(t.Context(), "a", 0, 3)
	if err != nil || len(first) != 3 || first[0].Held != nil {
		t.Fatalf("%+v, %v", first, err)
	}
	if last, _, err := s.Watched(t.Context(), "a", next, 3); err != nil || len(last) != 1 || last[0].URL != "2" {
		t.Errorf("%+v, %v", last, err)
	}
	check(t, s.Forget(t.Context(), "a", []string{"0", "2"}))
	if left, _, err := s.Watched(t.Context(), "a", 0, 9); err != nil || len(left) != 2 {
		t.Errorf("%d pages are left, %v", len(left), err)
	}
}

func TestChanges(t *testing.T) {
	s, now := open(t, t.TempDir())
	put(t, s, "a", start)
	put(t, s, "b", start)
	add := func(monitor string, c Change) int64 {
		t.Helper()
		c.At, c.URL = now.Now(), "https://example.com/"
		check(t, s.Watch(t.Context(), monitor, &Watched{Key: "example.com", URL: "https://example.com/", State: Changed}, &c))
		return c.ID
	}
	first := add("a", Change{Kind: PageInitial, Title: "T", After: json.RawMessage(`"x"`), Original: []byte("<p>x"), Type: "text/html"})
	now.Advance(time.Hour)
	other := add("b", Change{Kind: PageFailed, Failure: failure.New(failure.Refused, "no")})
	last := add("a", Change{Kind: PageChanged, HeldBack: true, Conditions: json.RawMessage(`[]`), Model: json.RawMessage(`{"matters":false}`), Difference: json.RawMessage(`{"lines":1}`), Screenshot: json.RawMessage(`{"places":[]}`), Before: json.RawMessage(`"x"`), After: json.RawMessage(`"y"`)})
	if first >= other || other >= last {
		t.Errorf("numbers %d, %d, %d do not grow", first, other, last)
	}
	if number, ours := s.Number(s.Name(last)); !ours || number != last {
		t.Errorf("%s is %d, %t", s.Name(last), number, ours)
	}
	for _, name := range []string{"", "3", "00000000-3", s.ID() + "-", s.ID() + "-03", s.ID() + "--3", s.ID() + "-3-3"} {
		if number, ours := s.Number(name); ours {
			t.Errorf("%q is %d", name, number)
		}
	}
	all, err := s.Changes(t.Context(), "", nil, 0, 1<<20)
	if err != nil || len(all) != 3 || all[0].Kind != PageInitial || all[0].After != nil || all[1].Failure.Code != failure.Refused || string(all[2].Difference) != `{"lines":1}` || !all[2].HeldBack || string(all[2].Conditions) != "[]" || string(all[2].Model) != `{"matters":false}` || string(all[2].Screenshot) != `{"places":[]}` || all[1].Screenshot != nil || all[1].HeldBack || all[1].Conditions != nil || all[1].Model != nil {
		t.Errorf("%+v, %v", all, err)
	}
	if some, err := s.Changes(t.Context(), "a", nil, first, 1<<20); err != nil || len(some) != 1 || some[0].ID != last {
		t.Errorf("those of a after the first: %+v, %v", some, err)
	}
	if one, err := s.Changes(t.Context(), "", nil, 0, 1); err != nil || len(one) != 1 {
		t.Errorf("more than fits: %d, %v", len(one), err)
	}
	if told, more, err := s.Latest(t.Context(), "", 9, 1<<20); err != nil || more || len(told) != 1 || told[0].ID != other {
		t.Errorf("what people are told of: %+v, %t, %v", told, more, err)
	}
	if after, err := s.Before(t.Context(), "", nil, 2); err != nil || after != other-1 {
		t.Errorf("before the newest two: %d, %v", after, err)
	}
	if after, err := s.Before(t.Context(), "none", nil, 2); err != nil || after != 0 {
		t.Errorf("before the newest of none: %d, %v", after, err)
	}
	whole, err := s.Change(t.Context(), first)
	if err != nil || string(whole.After) != `"x"` || string(whole.Original) != "<p>x" || whole.Type != "text/html" || whole.Before != nil {
		t.Errorf("%+v, %v", whole, err)
	}
	check(t, s.ExpireChanges(t.Context(), "a", start.Add(time.Minute), start, 1<<20))
	if _, err := s.Change(t.Context(), first); !errors.Is(err, ErrNotFound) {
		t.Errorf("an old change stays: %v", err)
	}
	if again := add("a", Change{Kind: PageChanged}); again <= last {
		t.Errorf("a number is given again: %d", again)
	}
}

func TestTheLatestChanges(t *testing.T) {
	s, now := open(t, t.TempDir())
	put(t, s, "a", start)
	put(t, s, "b", start)
	for i := range 6 {
		c := Change{Kind: PageChanged, URL: "https://example.com/", At: now.Now(), Title: strings.Repeat("x", 100), HeldBack: i == 4}
		check(t, s.Watch(t.Context(), []string{"a", "b"}[i%2], &Watched{Key: "example.com", URL: "https://example.com/", State: Changed}, &c))
	}
	for _, test := range []struct {
		monitor      string
		number, most int
		want         []int64
		more         bool
	}{
		{"", 9, 1 << 20, []int64{6, 4, 3, 2, 1}, false},
		{"", 5, 1 << 20, []int64{6, 4, 3, 2, 1}, false},
		{"", 4, 1 << 20, []int64{6, 4, 3, 2}, true},
		{"", 9, 700, []int64{6, 4}, true},
		{"", 9, 1, []int64{6}, true},
		{"a", 9, 1 << 20, []int64{3, 1}, false},
		{"a", 1, 1 << 20, []int64{3}, true},
		{"c", 9, 1 << 20, nil, false},
	} {
		found, more, err := s.Latest(t.Context(), test.monitor, test.number, test.most)
		var ids []int64
		for _, c := range found {
			ids = append(ids, c.ID)
		}
		if err != nil || !slices.Equal(ids, test.want) || more != test.more {
			t.Errorf("of %q, at most %d and %d bytes: %v, %t, %v", test.monitor, test.number, test.most, ids, more, err)
		}
	}
}

func TestPictures(t *testing.T) {
	s, now := open(t, t.TempDir())
	put(t, s, "a", start)
	put(t, s, "b", start)
	watch := func(monitor string, p Watched, changes ...*Change) {
		t.Helper()
		p.Key, p.URL, p.State = "example.com", "https://example.com/", Same
		for _, digest := range []string{p.Picture, p.Doubted} {
			if digest != "" && p.Pictures == nil {
				p.Pictures = map[string]Picture{}
			}
			if digest != "" {
				p.Pictures[digest] = Picture{PNG: []byte("PNG " + digest), Lines: json.RawMessage(`["` + digest + `"]`)}
			}
		}
		check(t, s.Watch(t.Context(), monitor, &p, changes...))
	}
	left := func() (out string) {
		t.Helper()
		check(t, s.ExpireChanges(t.Context(), "a", now.Now(), now.Now(), 1<<20))
		for _, digest := range []string{"one", "two", "three"} {
			p, err := s.Picture(t.Context(), digest)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			check(t, err)
			if string(p.PNG) != "PNG "+digest || string(p.Lines) != `["`+digest+`"]` {
				t.Errorf("%s: %+v", digest, p)
			}
			out += digest + " "
		}
		return out
	}
	watch("a", Watched{Picture: "one", Doubted: "two"})
	watch("b", Watched{Picture: "one"})
	if p, err := s.WatchedPage(t.Context(), "a", "example.com"); err != nil || p.Picture != "one" || p.Doubted != "two" {
		t.Errorf("%+v, %v", p, err)
	}
	if got := left(); got != "one two " {
		t.Errorf("those of a page and its doubt: %s", got)
	}
	c := &Change{At: now.Now(), Kind: PageChanged, URL: "https://example.com/", Was: "one", Shows: "two"}
	watch("a", Watched{Picture: "three"}, c)
	if got, err := s.Change(t.Context(), c.ID); err != nil || got.Was != "one" || got.Shows != "two" {
		t.Errorf("%+v, %v", got, err)
	}
	if got := left(); got != "one two three " {
		t.Errorf("those of a change: %s", got)
	}
	now.Advance(time.Hour)
	if got := left(); got != "one three " {
		t.Errorf("once the change expired: %s", got)
	}
	check(t, s.DeleteMonitor(t.Context(), "a"))
	if got := left(); got != "one " {
		t.Errorf("once the monitor was deleted: %s", got)
	}
	if err := s.Watch(t.Context(), "b", &Watched{Key: "x", URL: "x", State: Same, Picture: "none"}); err == nil {
		t.Error("a page names a picture that is not there")
	}
}

// The oldest changes of a monitor lose what they hold when there is too much of it, and stay
// in the list. What the monitor holds of its pages is not among it.
func TestAHistoryIsBounded(t *testing.T) {
	s, now := open(t, t.TempDir())
	put(t, s, "a", start)
	put(t, s, "b", start)
	noise := rand.New(rand.NewPCG(1, 1)) // which nothing makes smaller
	some := func(size int) string {
		out := make([]byte, size/2)
		for i := range out {
			out[i] = byte(noise.Uint32())
		}
		return hex.EncodeToString(out)
	}
	var ids []int64
	change := func(monitor, page string, pictures ...string) {
		t.Helper()
		c := &Change{URL: page, At: now.Now(), Kind: PageChanged, HeldBack: true, Title: strings.Repeat("T", 1000), Conditions: json.RawMessage(`[]`), Model: json.RawMessage(`{}`),
			Difference: json.RawMessage(`"` + some(2000) + `"`), Screenshot: json.RawMessage(`{}`), Before: json.RawMessage(`"x"`), After: json.RawMessage(`"y"`), Original: []byte(some(20_000)), Type: "text/html", Final: page}
		p := &Watched{Key: page, URL: page, State: Changed, Pictures: map[string]Picture{}}
		if len(pictures) > 0 {
			c.Was, c.Shows, p.Picture = pictures[0], pictures[1], pictures[1]
			for _, digest := range pictures {
				p.Pictures[digest] = Picture{PNG: []byte(some(40_000)), Lines: json.RawMessage(`[]`)}
			}
		}
		check(t, s.Watch(t.Context(), monitor, p, c))
		ids = append(ids, c.ID)
	}
	const most = 130_000
	change("a", "still") // held for a page that does not change again
	change("b", "other")
	for i := range 6 {
		change("a", "busy", fmt.Sprint("picture ", i), fmt.Sprint("picture ", i+1))
	}
	check(t, s.ExpireChanges(t.Context(), "a", start, start, most))
	for i, id := range ids {
		c, err := s.Change(t.Context(), id)
		check(t, err)
		gone := i >= 2 && i < 5 // two of the changes that are not held any more fit
		if c.Expired != gone || (c.Original == nil) != gone || (c.Difference == nil) != gone || (c.After == nil) != gone || (c.Shows == "") != (gone || i < 2) || (c.Model == nil) != gone || (c.Screenshot == nil) != gone || (len(c.Title) == 300) != gone {
			t.Errorf("change %d: %+v", i, c)
		}
		if c.Kind != PageChanged || c.URL == "" || !c.HeldBack || !c.At.Equal(now.Now()) {
			t.Errorf("change %d is not what it was: %+v", i, c)
		}
	}
	if list, err := s.Changes(t.Context(), "a", nil, 0, 1<<20); err != nil || len(list) != 7 || !list[1].Expired || list[4].Expired {
		t.Errorf("%d changes are listed, %v", len(list), err)
	}
	for i := range 7 {
		if _, err := s.Picture(t.Context(), fmt.Sprint("picture ", i)); (err == nil) != (i >= 3) {
			t.Errorf("picture %d: %v", i, err)
		}
	}
}

func TestChecks(t *testing.T) {
	s, _ := open(t, t.TempDir())
	put(t, s, "a", start)
	for i := range 103 {
		at := start.Add(time.Duration(i) * time.Minute)
		m := &Monitor{Name: "a", Due: at.Add(time.Hour), Settled: true, Failures: i}
		check(t, s.EndCheck(t.Context(), m, &Check{Started: at, Ended: at.Add(time.Second), Counts: map[PageState]int{Same: i}, Left: i}))
	}
	checks, err := s.Checks(t.Context(), "a")
	if err != nil || len(checks) != 100 || checks[0].Counts[Same] != 102 || checks[0].Left != 102 {
		t.Errorf("%d checks, %v", len(checks), err)
	}
	m, err := s.Monitor(t.Context(), "a")
	if err != nil || m.Failures != 102 || !m.Settled || !m.Checked.Equal(start.Add(102*time.Minute+time.Second)) || !m.Due.Equal(start.Add(162*time.Minute)) {
		t.Errorf("%+v, %v", m, err)
	}
	site := &Change{URL: "https://example.com/", At: start, Kind: PageFailed, Failure: failure.New(failure.Refused, "no")}
	check(t, s.EndCheck(t.Context(), m, &Check{Started: start, Ended: start, Failure: site.Failure}, site))
	if told, err := s.Changes(t.Context(), "a", nil, 0, 1<<20); err != nil || len(told) != 1 || told[0].Kind != PageFailed {
		t.Errorf("what was found of the site: %+v, %v", told, err)
	}
	check(t, s.EndCheck(t.Context(), &Monitor{Name: "gone"}, &Check{Started: start, Ended: start}))
}
