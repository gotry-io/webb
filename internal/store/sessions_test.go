package store

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/session"
)

func state(t *testing.T, value string) *session.State {
	t.Helper()
	s, err := session.Read([]byte(`{"hosts": ["app.example.com"], "cookies": [{"name": "sid", "value": "`+value+`", "domain": "app.example.com", "path": "/", "expires": -1}]}`), start)
	check(t, err)
	return s
}

var app = &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}

func TestSessionsAreHeldByName(t *testing.T) {
	dir := t.TempDir()
	s, now := open(t, dir)
	if _, err := s.OpenSession(t.Context(), "work"); !failure.Is(err, failure.Session) || !strings.Contains(err.Error(), `no session "work"`) {
		t.Errorf("one that is not there: %v", err)
	}
	created, err := s.PutSession(t.Context(), "work", state(t, "one"))
	if err != nil || !created {
		t.Errorf("a new one: %t, %v", created, err)
	}
	if created, err = s.PutSession(t.Context(), "home", state(t, "x")); err != nil || !created {
		t.Errorf("another: %t, %v", created, err)
	}
	before, err := s.OpenSession(t.Context(), "work")
	check(t, err)
	now.Advance(time.Minute)

	// Pages that are read at the same time each keep what they were given.
	var pages sync.WaitGroup
	for _, set := range []string{"a=1", "b=1", "sid=two"} {
		pages.Go(func() {
			v, err := s.OpenSession(t.Context(), "work")
			if err != nil {
				t.Error(err)
				return
			}
			v.Answered(app, http.Header{"Set-Cookie": {set}})
			if err := s.KeepSession(t.Context(), v); err != nil {
				t.Error(err)
			}
		})
	}
	pages.Wait()
	check(t, s.Close())
	s, _ = open(t, dir)
	v, err := s.OpenSession(t.Context(), "work")
	check(t, err)
	if got := v.Cookie(app); got != "a=1; b=1; sid=two" {
		t.Errorf("sends %q", got)
	}
	held, err := s.Session(t.Context(), "work")
	if err != nil || !held.Created.Equal(start) || !held.Renewed.Equal(start.Add(time.Minute)) {
		t.Errorf("%+v, %v", held, err)
	}

	// What a page changed of an earlier login does not touch the one in its place.
	if created, err = s.PutSession(t.Context(), "work", state(t, "three")); err != nil || created {
		t.Errorf("a new login: %t, %v", created, err)
	}
	for _, old := range []*session.Visit{before, v} {
		old.Answered(app, http.Header{"Set-Cookie": {"sid=late"}})
		check(t, s.KeepSession(t.Context(), old))
	}
	var all []*Session
	for one, err := range s.Sessions(t.Context()) {
		check(t, err)
		all = append(all, one)
	}
	if len(all) != 2 || all[0].Name != "home" || all[1].State.Cookies[0].Value != "three" || !all[1].Renewed.IsZero() {
		t.Errorf("%+v", all)
	}
	check(t, s.DeleteSession(t.Context(), "work"))
	if err := s.DeleteSession(t.Context(), "work"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if _, err := s.Session(t.Context(), "work"); !errors.Is(err, ErrNotFound) {
		t.Errorf("one that was deleted: %v", err)
	}
}

func TestTheFilesForgetASession(t *testing.T) {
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
	for name, size := range map[string]int{"short": 1, "long": 3000} {
		put := func(word string) {
			_, err := s.PutSession(t.Context(), name, state(t, strings.Repeat(word, size)))
			check(t, err)
		}
		put("hunter1")
		check(t, s.Expire(t.Context(), start))
		if holding("hunter1") == nil {
			t.Fatalf("%s: no file holds what was stored", name)
		}
		put("hunter2")
		check(t, s.Expire(t.Context(), start))
		if names := holding("hunter1"); names != nil {
			t.Errorf("%s: a login that was replaced is still in %v", name, names)
		}
		v, err := s.OpenSession(t.Context(), name)
		check(t, err)
		v.Answered(app, http.Header{"Set-Cookie": {"sid=" + strings.Repeat("hunter3", size)}})
		check(t, s.KeepSession(t.Context(), v))
		check(t, s.Expire(t.Context(), start))
		if names := holding("hunter2"); names != nil {
			t.Errorf("%s: a cookie that was renewed is still in %v", name, names)
		}
		check(t, s.DeleteSession(t.Context(), name))
		check(t, s.Expire(t.Context(), start))
		if names := holding("hunter3"); names != nil {
			t.Errorf("%s: a login that was deleted is still in %v", name, names)
		}
	}
}

func TestSessionsHaveABound(t *testing.T) {
	s, _ := open(t, t.TempDir())
	_, err := s.write.Exec("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO sessions (name, state, created) SELECT 'n' || i, '{}', 0 FROM n", MaxSessions)
	check(t, err)
	if _, err := s.PutSession(t.Context(), "one more", state(t, "a")); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("one more than there may be: %v", err)
	}
	if created, err := s.PutSession(t.Context(), "n1", state(t, "a")); err != nil || created {
		t.Errorf("in place of one: %t, %v", created, err)
	}
}
