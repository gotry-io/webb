package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSessions(t *testing.T) {
	// Each page is for who has the cookie, which each answer replaces.
	next := 1
	members := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" || r.URL.Path == "/sitemap.xml" {
			http.NotFound(w, r)
			return
		}
		if held, err := r.Cookie("sid"); r.URL.Path != "/login" && (err != nil || held.Value != fmt.Sprintf("hush%d", next)) {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		if r.URL.Path == "/logout" {
			t.Error("the crawl logged itself out")
		}
		next++
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: fmt.Sprintf("hush%d", next), Path: "/", HttpOnly: true})
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<main><h1>%s</h1><a href="/logout">Log out</a> <a href="/reports">Reports</a></main>`, r.URL.Path)
	}))
	t.Cleanup(members.Close)
	dir := t.TempDir()
	cookies, work := filepath.Join(dir, "cookies.txt"), filepath.Join(dir, "work.json")
	text := "# Netscape HTTP Cookie File\n#HttpOnly_127.0.0.1\tFALSE\t/\tFALSE\t4102444800\tsid\thush1\nbank.example\tFALSE\t/\tTRUE\t0\tsid\tcash\n"
	if err := os.WriteFile(cookies, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	held := func() string {
		text, err := os.ReadFile(work)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}

	if out, errs, status := webb(t, "session", "import", cookies, "bank.other.example", "--output", work); status != mistaken || out != "" || !strings.Contains(errs, "holds nothing for https://bank.other.example") {
		t.Errorf("a host without cookies: %q, %q, %d", out, errs, status)
	}
	out, errs, status := webb(t, "session", "import", cookies, members.URL+"/reports", "--output", work)
	if status != done || out != "" || !strings.Contains(errs, work+" holds a session for "+members.URL+": cookies: 1, local storage: 0, which ends on 2100-01-0") || strings.Contains(errs, "hush") {
		t.Errorf("import: %q, %q, %d", out, errs, status)
	}
	if info, err := os.Stat(work); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", info.Mode(), err)
	}
	if strings.Contains(held(), "cash") {
		t.Error("the login of another host was imported")
	}

	out, errs, status = webb(t, "scrape", members.URL+"/reports", members.URL+"/bill", "--session", work)
	if !strings.Contains(out, "# /reports") || !strings.Contains(out, "# /bill") || errs != "" || status != done {
		t.Errorf("scrape: %q, %q, %d", out, errs, status)
	}
	if !strings.Contains(held(), "hush3") {
		t.Error("what the site renewed is not in the file")
	}
	out, errs, status = webb(t, "crawl", members.URL, "--session", work, "--concurrency", "1")
	if strings.Count(out, `"session":"`+work+`"`) != 2 || errs != "" || status != done {
		t.Errorf("crawl: %q, %q, %d", out, errs, status)
	}
	next = 100
	out, errs, status = webb(t, "scrape", members.URL+"/reports", "--session", work, "--browser", "never")
	if out != "" || !strings.Contains(errs, "session: 127.0.0.1 led to its login, /login, so the session has run out; log in again") || status != failed {
		t.Errorf("one that has run out: %q, %q, %d", out, errs, status)
	}
	if _, errs, status := webb(t, "scrape", "example.com", "--session", work); status != mistaken || !strings.Contains(errs, "not for https://example.com") {
		t.Errorf("a page of another host: %q, %d", errs, status)
	}
}

func TestSessionsOfAServer(t *testing.T) {
	_, webb := watching(t, "text")
	work := filepath.Join(t.TempDir(), "work.json")
	if err := os.WriteFile(work, []byte(`{"hosts": ["app.example.com"], "cookies": [{"name": "sid", "value": "hush", "domain": "app.example.com", "path": "/", "expires": 4102444800, "httpOnly": true, "secure": true}], "origins": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args      string
		out, errs string
		status    int
	}{
		{"list", "", "There are no sessions. \"webb session set\" gives the server one.\n", done},
		{"set work " + work, "held     work: for https://app.example.com\n", "", done},
		{"set work " + work, "held     work: for https://app.example.com\n", "", done},
		{"list", "NAME  MADE    RENEWED  ENDS    HOSTS\nwork  <then>  -        <then>  https://app.example.com\n", "", done},
		{"set work " + work + ".none", "", "webb: session: there is no file " + work + ".none; webb session login makes one\n", failed},
		{"set w/k " + work, "", "", mistaken},
		{"delete work", "deleted  work\n", "", done},
		{"delete work", "", "webb: work: unknown_session: there is no such session\n\"webb session list\" gives those there are.\n", failed},
	} {
		out, errs, status := webb(append([]string{"session"}, strings.Fields(c.args)...)...)
		if c.status == mistaken {
			errs = ""
		}
		if table := regexp.MustCompile(` +(MADE|RENEWED|ENDS|HOSTS|<then>|-|https)`); table.ReplaceAllString(moments(out), " $1") != table.ReplaceAllString(c.out, " $1") || errs != c.errs || status != c.status {
			t.Errorf("session %s: %d\n%s\n%s\nwant %d\n%s\n%s", c.args, status, moments(out), errs, c.status, c.out, c.errs)
		}
	}
	webb("session", "set", "work", work)
	if out, _, _ := webb("session", "list", "--json"); !strings.HasPrefix(out, `{"name":"work","hosts":["https://app.example.com"],"cookie_count":1,`) || strings.Contains(out, "hush") {
		t.Errorf("as JSON: %s", out)
	}
}
