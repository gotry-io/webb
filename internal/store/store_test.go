package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

var start = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func open(t *testing.T, dir string) (*Store, *clock.Fake) {
	t.Helper()
	now := clock.NewFake(start)
	s, err := Open(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, now
}

func add(t *testing.T, s *Store, id string, targets ...string) *Job {
	t.Helper()
	j := &Job{ID: id, Kind: Crawl, URL: "https://example.com/", Request: json.RawMessage(`{"limit":3,"scrapeOptions":{"headers":{"Cookie":"secret"},"mobile":true}}`), Most: 3}
	var list []site.Target
	for _, u := range targets {
		list = append(list, site.Target{URL: u})
	}
	if err := s.AddJob(t.Context(), j, list); err != nil {
		t.Fatal(err)
	}
	return j
}

func result(url, final, markdown string) site.Result {
	return site.Result{Target: site.Target{URL: url}, Page: &scrape.Page{Document: scrape.Document{Markdown: markdown, Metadata: scrape.Metadata{URL: final}}}}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAJobGoesOnInAnotherProcess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a b#c?%20", "data")
	s, _ := open(t, dir)
	j := add(t, s, "1", "https://example.com/")
	log := s.Log("1")
	check(t, log.Found([]site.Target{{URL: "https://example.com/"}, {URL: "https://example.com/a", Depth: 1}, {URL: "https://example.com/b", Depth: 1}, {URL: "https://example.com/c", Depth: 2}}))
	check(t, log.Read(result("https://example.com/", "https://www.example.com/", "Home <b>")))
	check(t, log.Read(site.Result{Target: site.Target{URL: "https://example.com/a"}, Err: failure.New(failure.NotFound, "the page does not exist").WithStatus(404)}))
	check(t, log.Read(site.Result{Target: site.Target{URL: "https://example.com/private"}, Err: failure.New(failure.Robots, "no")}))
	quiet := result("https://example.com/b", "https://example.com/b", "")
	quiet.Silent = true
	check(t, log.Read(quiet))
	if _, err := Open(dir, clock.System{}); err == nil || !strings.Contains(err.Error(), "another webb is using it") {
		t.Errorf("a second server on the directory: %v", err)
	}
	check(t, s.Close())

	s, _ = open(t, dir)
	jobs, err := s.Unfinished(t.Context(), 10)
	if err != nil || len(jobs) != 1 || jobs[0].ID != "1" || string(jobs[0].Request) != string(j.Request) || !jobs[0].Created.Equal(start) {
		t.Fatalf("the unfinished jobs: %+v, %v", jobs, err)
	}
	p, err := s.Progress(t.Context(), jobs[0])
	check(t, err)
	if len(p.Waiting) != 1 || p.Waiting[0] != (site.Target{URL: "https://example.com/c", Depth: 2}) || p.Pages != 2 || p.Start != "https://www.example.com/" {
		t.Errorf("progress: %+v", p)
	}
	if want := []string{"https://example.com/", "https://www.example.com/", "https://example.com/a", "https://example.com/private", "https://example.com/b"}; !slices.Equal(p.Read, want) {
		t.Errorf("read: %v, want %v", p.Read, want)
	}
	got, err := s.Job(t.Context(), Crawl, "1")
	if err != nil || got.Pages != 1 || got.Failed != 1 || got.Waiting != 1 || got.Total() != 3 {
		t.Errorf("the job: %+v, %v", got, err)
	}
	unread, blocked, err := s.Unread(t.Context(), "1")
	if err != nil || len(unread) != 1 || unread[0].Why.Code != failure.NotFound || unread[0].Why.Status != 404 || !unread[0].At.Equal(start) || !slices.Equal(blocked, []string{"https://example.com/private"}) {
		t.Errorf("unread: %+v, %v, %v", unread, blocked, err)
	}
	documents, more, err := s.Documents(t.Context(), "1", 0, 1<<20)
	if err != nil || more || len(documents) != 1 || !strings.Contains(string(documents[0]), `"markdown":"Home <b>"`) {
		t.Errorf("documents: %s, %v, %v", documents, more, err)
	}
}

func TestDocumentsComeInPieces(t *testing.T) {
	s, _ := open(t, t.TempDir())
	add(t, s, "1")
	for i := range 5 {
		u := fmt.Sprintf("https://example.com/%d", i)
		check(t, s.Log("1").Read(result(u, u, strings.Repeat("x", 1000))))
	}
	skip := 0
	var sizes []int
	for more := true; more; {
		var documents []json.RawMessage
		var err error
		if documents, more, err = s.Documents(t.Context(), "1", skip, 2500); err != nil {
			t.Fatal(err)
		}
		skip += len(documents)
		sizes = append(sizes, len(documents))
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) {
		t.Errorf("pieces of %v", sizes)
	}
	if one, more, err := s.Documents(t.Context(), "1", 0, 1); len(one) != 1 || !more || err != nil {
		t.Errorf("a document larger than a piece: %d, %v, %v", len(one), more, err)
	}
}

func TestAJobEndsOnce(t *testing.T) {
	s, now := open(t, t.TempDir())
	add(t, s, "1", "https://example.com/")
	now.Advance(time.Minute)
	ended, err := s.Finish(t.Context(), "1", Failed, failure.New(failure.Refused, "no").WithStatus(403))
	if err != nil || !ended {
		t.Fatalf("%v, %v", ended, err)
	}
	if ended, err := s.Finish(t.Context(), "1", Cancelled, nil); err != nil || ended {
		t.Errorf("ended again: %v, %v", ended, err)
	}
	j, err := s.Job(t.Context(), Crawl, "1")
	check(t, err)
	if j.State != Failed || j.Failure.Code != failure.Refused || j.Failure.Status != 403 || j.Finished.Sub(j.Created) != time.Minute || j.Waiting != 0 || j.Total() != 0 {
		t.Errorf("%+v", j)
	}
	if string(j.Request) != `{"limit":3,"scrapeOptions":{"mobile":true}}` {
		t.Errorf("the request holds its headers: %s", j.Request)
	}
	if jobs, err := s.Unfinished(t.Context(), 10); err != nil || len(jobs) != 0 {
		t.Errorf("unfinished: %v, %v", jobs, err)
	}
	if _, err := s.Job(t.Context(), Batch, "1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a crawl as a batch: %v", err)
	}
}

func TestJobsExpire(t *testing.T) {
	dir := t.TempDir()
	s, now := open(t, dir)
	add(t, s, "old", "https://example.com/")
	for i := range 200 {
		u := fmt.Sprintf("https://example.com/%d", i)
		check(t, s.Log("old").Read(result(u, u, fmt.Sprint(time.Duration(i*7919).String(), strings.Repeat(u, i)))))
	}
	_, err := s.Finish(t.Context(), "old", Completed, nil)
	check(t, err)
	now.Advance(24 * time.Hour)
	add(t, s, "running", "https://example.com/")
	pages := func() (all, free int) {
		check(t, s.write.QueryRow("SELECT (SELECT page_count FROM pragma_page_count), (SELECT freelist_count FROM pragma_freelist_count)").Scan(&all, &free))
		return all, free
	}
	before, _ := pages()
	check(t, s.Expire(t.Context(), now.Now().Add(-time.Hour)))
	if _, err := s.Job(t.Context(), Crawl, "old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old job: %v", err)
	}
	if j, err := s.Job(t.Context(), Crawl, "running"); err != nil || j.Waiting != 1 {
		t.Errorf("the running job: %+v, %v", j, err)
	}
	var left int
	check(t, s.write.QueryRow("SELECT count(*) FROM results").Scan(&left))
	if after, free := pages(); left != 0 || free != 0 || after >= before {
		t.Errorf("%d results are left; the database has %d pages, %d free, and had %d", left, after, free, before)
	}
}

func TestTheDirectoryIsItsUsersOwn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, _ := open(t, dir)
	add(t, s, "1")
	entries, err := os.ReadDir(dir)
	check(t, err)
	for _, e := range entries {
		if info, err := e.Info(); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v, %v", e.Name(), info.Mode(), err)
		}
	}
	if len(entries) < 3 {
		t.Errorf("%v", entries)
	}
}

func TestADatabaseOfANewerVersionIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	s, _ := open(t, dir)
	_, err := s.write.Exec("PRAGMA user_version = 1000")
	check(t, err)
	check(t, s.Close())
	if _, err := Open(dir, clock.System{}); err == nil || !strings.Contains(err.Error(), "newer webb") {
		t.Errorf("%v", err)
	}
}
