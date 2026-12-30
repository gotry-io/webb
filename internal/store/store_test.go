package store

import (
	"bytes"
	"context"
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

func add(t *testing.T, s *Store, id string, targets ...string) *Crawl {
	t.Helper()
	c := &Crawl{ID: id, URL: "https://example.com/", Options: json.RawMessage(`{"page":{"headers":{"Cookie":"secret"}}}`)}
	var list []site.Target
	for _, u := range targets {
		list = append(list, site.Target{URL: u})
	}
	if err := s.AddCrawl(t.Context(), c, list); err != nil {
		t.Fatal(err)
	}
	return c
}

// What a crawl's options hold may be secret, a few letters or many pages of them.
func TestTheFilesForgetACrawlsOptions(t *testing.T) {
	dir := t.TempDir()
	s, _ := open(t, dir)
	holding := func(secret string) (names []string) {
		files, err := filepath.Glob(filepath.Join(dir, "*"))
		check(t, err)
		for _, name := range files {
			text, err := os.ReadFile(name)
			check(t, err)
			if bytes.Contains(text, []byte(secret)) {
				names = append(names, filepath.Base(name))
			}
		}
		return names
	}
	for id, secret := range map[string]string{"short": "hunter2", "long": strings.Repeat("hunter3", 3000)} {
		c := &Crawl{ID: id, URL: "https://example.com/", Options: json.RawMessage(`{"page":{"headers":{"Cookie":"` + secret + `"}}}`)}
		check(t, s.AddCrawl(t.Context(), c, nil))
		add(t, s, "other than "+id)
		if holding(secret[:7]) == nil {
			t.Fatalf("%s: no file holds what was stored", id)
		}
		check(t, s.Expire(t.Context(), start)) // which moves it from one file to the other
		_, err := s.Finish(t.Context(), id, Completed, nil)
		check(t, err)
		check(t, s.Expire(t.Context(), start))
		if names := holding(secret[:7]); names != nil {
			t.Errorf("%s: still in %v", id, names)
		}
	}
}

func result(url, final, markdown string) site.Result {
	return site.Result{Target: site.Target{URL: url}, Page: &scrape.Page{Document: scrape.Document{URL: url, FinalURL: final, Markdown: &markdown}}}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestACrawlGoesOnInAnotherProcess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a b#c?%20", "data")
	s, _ := open(t, dir)
	c := add(t, s, "1", "https://example.com/")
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
	running, err := s.Running(t.Context(), 10)
	if err != nil || len(running) != 1 || running[0].ID != "1" || string(running[0].Options) != string(c.Options) || !running[0].Created.Equal(start) {
		t.Fatalf("the crawls that run: %+v, %v", running, err)
	}
	p, err := s.Progress(t.Context(), running[0])
	check(t, err)
	if len(p.Waiting) != 1 || p.Waiting[0] != (site.Target{URL: "https://example.com/c", Depth: 2}) || p.Pages != 2 || p.Start != "https://www.example.com/" {
		t.Errorf("progress: %+v", p)
	}
	if want := []string{"https://example.com/", "https://www.example.com/", "https://example.com/a", "https://example.com/private", "https://example.com/b"}; !slices.Equal(p.Read, want) {
		t.Errorf("read: %v, want %v", p.Read, want)
	}
	got, err := s.Crawl(t.Context(), "1")
	if err != nil || got.Read != 1 || got.Failed != 1 || got.Disallowed != 1 || got.Left != 1 {
		t.Errorf("the crawl: %+v, %v", got, err)
	}
	pages, _, more, err := s.Pages(t.Context(), "1", 0, 1<<20)
	if err != nil || more || len(pages) != 3 {
		t.Fatalf("pages: %+v, %v, %v", pages, more, err)
	}
	if p := pages[0]; p.URL != "https://example.com/" || p.Failure != nil || !strings.Contains(string(p.Document), `"markdown":"Home <b>"`) {
		t.Errorf("a page: %+v, %s", p, p.Document)
	}
	if p := pages[1]; p.Document != nil || p.Failure.Code != failure.NotFound || p.Failure.Status != 404 || !p.At.Equal(start) {
		t.Errorf("a page that is missing: %+v", p)
	}
	if p := pages[2]; p.URL != "https://example.com/private" || p.Failure.Code != failure.Robots {
		t.Errorf("a page robots.txt closes: %+v", p)
	}
}

func TestPagesComeInParts(t *testing.T) {
	s, _ := open(t, t.TempDir())
	add(t, s, "0")
	add(t, s, "1")
	for i := range 5 {
		u := fmt.Sprintf("https://example.com/%d", i)
		check(t, s.Log("1").Read(result(u, u, strings.Repeat("x", 1000))))
		check(t, s.Log("0").Read(result(u, u, "of another crawl")))
	}
	var sizes []int
	var last string
	for after, more := int64(0), true; more; {
		var pages []Page
		var err error
		if pages, after, more, err = s.Pages(t.Context(), "1", after, 2600); err != nil {
			t.Fatal(err)
		}
		sizes, last = append(sizes, len(pages)), pages[len(pages)-1].URL
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) || last != "https://example.com/4" {
		t.Errorf("parts of %v up to %s", sizes, last)
	}
	if one, _, more, err := s.Pages(t.Context(), "1", 0, 1); len(one) != 1 || !more || err != nil {
		t.Errorf("a page larger than a part: %d, %v, %v", len(one), more, err)
	}
	if none, next, more, err := s.Pages(t.Context(), "1", 1000, 1); len(none) != 0 || next != 1000 || more || err != nil {
		t.Errorf("after the last page: %d, %d, %v, %v", len(none), next, more, err)
	}
}

func TestTheNewestCrawlsComeFirst(t *testing.T) {
	s, _ := open(t, t.TempDir())
	for _, id := range []string{"c", "a", "b"} {
		add(t, s, id)
	}
	first, next, err := s.Crawls(t.Context(), 0, 2)
	if err != nil || len(first) != 2 || first[0].ID != "b" || first[1].ID != "a" || next == 0 {
		t.Fatalf("%+v, %d, %v", first, next, err)
	}
	last, next, err := s.Crawls(t.Context(), next, 2)
	if err != nil || len(last) != 1 || last[0].ID != "c" || next != 0 {
		t.Errorf("%+v, %d, %v", last, next, err)
	}
}

func TestACrawlEndsOnce(t *testing.T) {
	s, now := open(t, t.TempDir())
	add(t, s, "1", "https://example.com/", "https://example.com/a")
	now.Advance(time.Minute)
	ended, err := s.Finish(t.Context(), "1", Failed, failure.New(failure.Refused, "no").WithStatus(403))
	if err != nil || !ended {
		t.Fatalf("%v, %v", ended, err)
	}
	if ended, err := s.Finish(t.Context(), "1", Cancelled, nil); err != nil || ended {
		t.Errorf("ended again: %v, %v", ended, err)
	}
	c, err := s.Crawl(t.Context(), "1")
	check(t, err)
	if c.State != Failed || c.Failure.Code != failure.Refused || c.Failure.Status != 403 || c.Ended.Sub(c.Created) != time.Minute || c.Left != 2 {
		t.Errorf("%+v", c)
	}
	if len(c.Options) != 0 {
		t.Errorf("a crawl that ended holds its options: %s", c.Options)
	}
	if n, err := s.CountRunning(t.Context()); err != nil || n != 0 {
		t.Errorf("%d run, %v", n, err)
	}
}

// A page that was being read when its crawl was cancelled comes too late.
func TestNothingIsAddedToACrawlThatEnded(t *testing.T) {
	s, _ := open(t, t.TempDir())
	add(t, s, "1", "https://example.com/", "https://example.com/a")
	if _, err := s.Finish(t.Context(), "1", Cancelled, nil); err != nil {
		t.Fatal(err)
	}
	late := result("https://example.com/a", "https://example.com/a", "late")
	late.Found = []site.Target{{URL: "https://example.com/b"}}
	check(t, s.Log("1").Read(late))
	check(t, s.Log("1").Found([]site.Target{{URL: "https://example.com/c"}}))
	for _, table := range []string{"results", "targets"} {
		var n int
		check(t, s.reads.QueryRow("SELECT count(*) FROM "+table+" WHERE crawl = '1'").Scan(&n))
		if n != 0 {
			t.Errorf("%d %s were added after the end", n, table)
		}
	}
}

func TestCrawlsExpire(t *testing.T) {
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
	if _, err := s.Crawl(t.Context(), "old"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old crawl: %v", err)
	}
	if c, err := s.Crawl(t.Context(), "running"); err != nil || c.Left != 1 {
		t.Errorf("the running crawl: %+v, %v", c, err)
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

// What was going on when a server ends is given up beside those who end it.
func TestNothingIsWrittenOnceItIsClosed(t *testing.T) {
	for range 100 {
		dir := t.TempDir()
		s, _ := open(t, dir)
		ctx, stop := context.WithCancel(t.Context())
		for range 4 {
			rows, err := s.reads.QueryContext(ctx, "SELECT name FROM sqlite_schema")
			if err != nil || !rows.Next() {
				t.Fatal(err)
			}
		}
		tx, err := s.write.BeginTx(ctx, nil)
		check(t, err)
		_, err = tx.Exec("INSERT INTO identity (id) SELECT 'other' WHERE false")
		check(t, err)
		stop()
		check(t, s.Close())
		if beside, _ := filepath.Glob(filepath.Join(dir, "webb.db-*")); beside != nil {
			t.Fatalf("closed, and there are %v", beside)
		}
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
