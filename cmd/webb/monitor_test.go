package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/apitest"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/clock"
)

// watching runs a server, a page for it, and commands about its monitors.
func watching(t *testing.T, text string) (*apitest.Site, func(args ...string) (out, errs string, status int)) {
	environ := []string{"WEBB_SERVER=" + apitest.Server(t, apitest.Token), "WEBB_TOKEN=" + apitest.Token}
	return apitest.NewSite(t, text), func(args ...string) (string, string, int) {
		t.Helper()
		var o, e bytes.Buffer
		status := run(t.Context(), args, &o, &e, environ)
		return o.String(), e.String(), status
	}
}

// moments stand in place of all times.
func moments(text string) string {
	return regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(text, "<then>")
}

// unsent is what adding a monitor that tells nobody says.
func unsent(name string) string {
	return "Without --notify nobody is told when it changes. \"webb changes " + name + "\" shows it.\n"
}

func TestMonitors(t *testing.T) {
	p, webb := watching(t, "$20 <b>a month</b>")
	is := func(what, wantOut, wantErrs string, wantStatus int, args ...string) {
		t.Helper()
		out, errs, status := webb(args...)
		out, errs = strings.ReplaceAll(moments(out), p.URL, "http://site"), strings.ReplaceAll(errs, p.URL, "http://site")
		if out != wantOut || errs != wantErrs || status != wantStatus {
			t.Errorf("%s: %d\n%s\n%s\nwant %d\n%s\n%s", what, status, out, errs, wantStatus, wantOut, wantErrs)
		}
	}
	is("none", "", "There are no monitors. \"webb monitor add\" makes one.\n", done, "monitor", "list")
	is("no changes", "", "There are no changes. \"webb monitor list\" says how the monitors stand.\n", done, "changes")
	is("no changes for a program", "", "", done, "changes", "--json")
	add := []string{"monitor", "add", "plans", p.URL + "/pro", "--schedule", "every 720h", "--fields", "price=p", "--formats", "markdown", "--headers", "X-Key: hush", "--notify-when", "price falls by 5%", "--notify-when", "page has 'gone, sold'"}
	is("a dry run", `created    plans (dry run)
  http://site/pro  Plans
  price: $20 a month
  not so now: price falls by 5%: $20 a month (read as 20)
  not so now: page has 'gone, sold'
`, "", done, append(add, "--dry-run")...)
	is("still none", "", "There are no monitors. \"webb monitor add\" makes one.\n", done, "monitor", "list")
	is("adding", `created    plans
  http://site/pro  Plans
  price: $20 a month
  not so now: price falls by 5%: $20 a month (read as 20)
  not so now: page has 'gone, sold'
plans: 1 page: 1 new
`, unsent("plans"), done, add...)
	is("the same again", "unchanged  plans\n", "", done, add...)
	is("another of its name", "", "webb: plans: there is a monitor of this name, and writing this one replaces it whole. --replace says that this is meant. What changes: "+
		`notify_when (no longer price falls by 5%, page has 'gone, sold'), page.fields (no longer {"price":{"selector":"p"}}), page.formats (no longer markdown), page.headers (no longer {"X-Key":"…"}), schedule (every 720h, now daily at 9:00), urls (http://site/pro, now http://site/)`+"\n", failed,
		"monitor", "add", "plans", p.URL+"/", "--schedule", "daily at 9:00")
	is("a list", `NAME   STATE   PAGES  CHECKED           NEXT
plans  active  1      <then>  <then>
`, "", done, "monitor", "list")

	p.Write("$18 <b>a month</b>\x1b[2J")
	is("a check", `<then>  plans  changed  Plans
  http://site/pro
  met: price falls by 5%: $20 a month → $18 a month[2J (read as 18)
  not met: page has 'gone, sold'
  price: $20 a month → $18 a month[2J

  Plans
  - $20 **a month**
  + $18 **a month**[2J

plans: 1 page: 1 changed
`, "", done, "monitor", "check", "plans")
	p.Write("$19")
	webb("monitor", "check", "plans")
	is("the changes", `<then>  plans  begins with 1 page
<then>  plans  changed  Plans
  http://site/pro
  met: price falls by 5%: $20 a month → $18 a month[2J (read as 18)
  not met: page has 'gone, sold'
  price: $20 a month → $18 a month[2J

  Plans
  - $20 **a month**
  + $18 **a month**[2J

<then>  plans  changed, held back  Plans
  http://site/pro
  not met: price falls by 5%: $18 a month[2J → $19 (read as 19)
  not met: page has 'gone, sold'
  price: $18 a month[2J → $19

  Plans
  - $18 **a month**[2J
  + $19

`, "", done, "changes")

	is("as in a file", `# … stands for what webb does not show. A file with it cannot be applied:
# write the values in its place first.
monitors:
  # active, 1 page, checked <then>, next <then>
  # to be filled in: page.headers.X-Key
  plans:
    urls:
    - http://site/pro
    page:
      formats:
      - markdown
      headers:
        X-Key: …
      fields:
        price:
          selector: p
    schedule: every 720h
    notify_when:
    - price falls by 5%
    - page has 'gone, sold'
`, "", done, "monitor", "show", "plans")
	is("its pages", `changed  <then>  http://site/pro  Plans
         changed <then>
`, "", done, "monitor", "show", "--pages", "plans")
	out, _, _ := webb("monitor", "show", "--checks", "plans")
	if lines := strings.Split(strings.TrimSpace(moments(out)), "\n"); len(lines) < 3 || !strings.HasPrefix(lines[0], "<then>  1 page: 1 changed, took ") {
		t.Errorf("its checks: %s", out)
	}
	for _, args := range [][]string{{"monitor", "list"}, {"monitor", "show", "plans"}, {"monitor", "show", "--pages", "plans"}, {"monitor", "show", "--checks", "plans"}, {"changes", "plans", "--last", "2"}} {
		out, _, status := webb(append(args, "--json")...)
		for line := range strings.Lines(out) {
			var one map[string]any
			if err := json.Unmarshal([]byte(line), &one); err != nil {
				t.Errorf("%v: %v: %s", args, err, line)
			}
		}
		if status != done || out == "" {
			t.Errorf("%v: %d %s", args, status, out)
		}
	}

	is("pausing", "paused   plans\n", "webb: terms: unknown_monitor: there is no such monitor\n\"webb monitor list\" gives those there are.\n", failed, "monitor", "pause", "terms", "plans")
	is("checking one that is paused", "", "webb: plans: paused: the monitor is paused; resume it to have it checked\n", failed, "monitor", "check", "plans")
	is("resuming", "resumed  plans: next check <then>\n", "", done, "monitor", "resume", "plans")
	is("replacing", "changed    plans: schedule (every 720h, now every 700h)\n", unsent("plans"), done, append(add, "--schedule", "every 700h", "--replace")...)
	is("replacing what is read", "changed    plans: page.exclude (now h1)\nplans: 1 page: 1 same\n", unsent("plans"), done, append(add, "--schedule", "every 700h", "--exclude", "h1", "--replace")...)
	is("deleting", "deleted  plans\n", "", done, "monitor", "delete", "plans")
	is("the changes of none", "", "webb: unknown_monitor: there is no such monitor\n\"webb monitor list\" gives those there are.\n", failed, "changes", "plans")
	add = []string{"monitor", "add", "plans", p.URL + "/pro", "--schedule", "every 720h", "--notify", "team"}
	is("one that tells somebody", "created    plans\n  http://site/pro  Plans\nplans: 1 page: 1 new\n", "", done, add...)
}

func TestChangesThatAreJudged(t *testing.T) {
	p, webb := watching(t, "one")
	if _, errs, status := webb("monitor", "add", "plans", p.URL, "--schedule", "every 720h", "--notify-about", "$", "--notify-summary"); status != done {
		t.Fatal(errs)
	}
	webb("monitor", "check", "plans")
	p.Write("two")
	out, _, _ := webb("monitor", "check", "plans")
	if want := "changed, held back  Plans\n  " + p.URL + "\n  Summary by a-model: Plans changed.\n  It does not matter, says a-model: It was to be about $.\n"; !strings.Contains(out, want) {
		t.Errorf("%s\ndoes not hold\n%s", out, want)
	}
	if out, _, _ := webb("monitor", "show", "plans"); !strings.Contains(out, "notify_about: $\n    notify_summary: true\n") {
		t.Errorf("as in a file: %s", out)
	}
}

func TestChangesOfWhatAPageLooksLike(t *testing.T) {
	p, webb := watching(t, "one")
	add := []string{"monitor", "add", "plans", p.URL, "--schedule", "every 720h", "--formats", "screenshot", "--full-page"}
	for _, dry := range []bool{true, false} {
		args, mark, said := add, "", unsent("plans")
		if dry {
			args, mark, said = append(add, "--dry-run"), " (dry run)", ""
		}
		if out, errs, status := webb(args...); status != done || errs != said || !strings.HasPrefix(out, "created    plans"+mark+"\n  "+p.URL+"  Plans\n  a screenshot of 200 × 80 pixels\n") {
			t.Fatalf("%v: %d %s%s", args, status, out, errs)
		}
	}
	webb("monitor", "check", "plans")
	p.Write("two")
	webb("monitor", "check", "plans")
	p.Write("two <p>three")
	webb("monitor", "check", "plans")
	var last client.Change
	raw, _, _ := webb("changes", "plans", "--last", "1", "--json")
	if err := json.Unmarshal([]byte(raw), &last); err != nil {
		t.Fatal(err)
	}
	third := "plans-" + last.ID + ".png"
	second := strings.TrimSuffix(third, "3.png") + "2.png"
	directory := filepath.Join(t.TempDir(), "pictures")
	out, errs, status := webb("changes", "plans", "--screenshots", directory)
	want := "<then>  plans  begins with 1 page\n" +
		"<then>  plans  changed  Plans\n  " + p.URL + "\n  The page looks different in one place:\n  ~ 100 × 20, 20 pixels down, 20 across\n  " + directory + "/" + second + "\n\n" +
		"<then>  plans  changed  Plans\n  " + p.URL + "\n  The page looks different in one place:\n  + "
	if out = moments(out); !strings.HasPrefix(out, want) || !strings.HasSuffix(out, "\n  "+directory+"/"+third+"\n\n") || errs != "" || status != done {
		t.Errorf("%d %s\n%s\nwant\n%s", status, errs, out, want)
	}
	for _, name := range []string{second, third} {
		if data, err := os.ReadFile(filepath.Join(directory, name)); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
			t.Errorf("%s: %.20q, %v", name, data, err)
		}
	}
	if out, _, status := webb("changes", "plans", "--last", "1", "--json", "--screenshots", directory); status != done || strings.Count(out, "\n") != 1 || strings.Contains(out, directory) {
		t.Errorf("%d %s", status, out)
	}

	// A picture the server does not have, and what it set aside.
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pages"):
			io.WriteString(w, `{"pages": [{"url": "https://example.com/", "state": "same", "set_aside": [{"reason": "unstable", "areas": [{"x": 0, "y": 40, "width": 300, "height": 200}], "cut_count": 2}]}]}`)
		case r.URL.Path != "/v1/changes":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error": {"code": "not_found", "message": "no such picture"}}`)
		case r.URL.Query().Has("cursor"):
			io.WriteString(w, `{"changes": [], "next_cursor": "x-6"}`)
		default:
			io.WriteString(w, `{"changes": [{"id": "6", "monitor": "m", "kind": "changed", "difference": {"areas": [{"before": {"height": 20}, "after": {"height": 20}}]}}], "next_cursor": "x-6"}`)
		}
	}))
	defer s.Close()
	out, errs, status = webb("changes", "--server", s.URL, "--screenshots", directory)
	if !strings.Contains(out, "looks different") || errs != "webb: the picture of change 6: not_found: no such picture\n" || status != failed {
		t.Errorf("no picture: %d %s\n%s", status, errs, out)
	}
	out, _, _ = webb("monitor", "show", "--server", s.URL, "--pages", "m")
	if want := "differs and is not told (unstable):\n           ~ 300 × 200, 40 pixels down\n           … and 2 more\n"; !strings.HasSuffix(out, want) {
		t.Errorf("what is set aside: %s\nwant %s", out, want)
	}
}

func TestPicturesBesideAText(t *testing.T) {
	p, webb := watching(t, "one <p>two")
	if out, errs, status := webb("monitor", "add", "plans", p.URL, "--schedule", "every 720h", "--notify-screenshot"); status != done {
		t.Fatalf("%d %s%s", status, out, errs)
	}
	if out, _, _ := webb("monitor", "show", "plans"); !strings.Contains(out, "notify_screenshot: true\n") {
		t.Errorf("as in a file: %s", out)
	}
	p.Write("one <p>three")
	webb("monitor", "check", "plans")
	directory := filepath.Join(t.TempDir(), "pictures")
	out, errs, status := webb("changes", "plans", "--last", "1", "--screenshots", directory)
	_, name, _ := strings.Cut(strings.TrimSpace(out), "\n  "+directory+"/")
	if data, err := os.ReadFile(filepath.Join(directory, name)); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) || errs != "" || status != done {
		t.Errorf("%d %s\n%s: %.20q, %v", status, errs, out, data, err)
	}

	// One there is none of, which is no failure of the command.
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/changes" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		if r.URL.Query().Has("cursor") {
			io.WriteString(w, `{"changes": [], "next_cursor": "x-6"}`)
			return
		}
		io.WriteString(w, `{"changes": [{"id": "6", "monitor": "m", "kind": "changed", "difference": {"parts": [{"lines": [{"op": "added", "text": "two"}]}]}, "screenshot": {"error": {"code": "refused", "message": "it was refused"}}}], "next_cursor": "x-6"}`)
	}))
	defer s.Close()
	if out, errs, status := webb("changes", "--server", s.URL, "--screenshots", directory); !strings.HasSuffix(out, "\n  No picture: it was refused\n\n") || errs != "" || status != done {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
	if out, _, _ := webb("changes", "--server", s.URL); strings.Contains(out, "picture") {
		t.Errorf("without asking for them: %s", out)
	}
}

func TestAMonitorThatCannotRead(t *testing.T) {
	p, webb := watching(t, "text")
	missing := "webb: " + p.URL + "/missing: not_found: the page does not exist: status 404\n"
	const waited = "A page that was never there is told as new when it appears.\n"
	out, errs, status := webb("monitor", "add", "terms", p.URL+"/missing", p.URL+"/", "--schedule", "daily at 9:00")
	if out != "created    terms\n  "+p.URL+"/  Plans\nterms: 2 pages: 1 new, 1 could not be read\n" || errs != missing+waited+unsent("terms") || status != failed {
		t.Errorf("adding it: %d %s\n%s", status, errs, out)
	}
	out, errs, status = webb("monitor", "check", "terms")
	if out != "terms: 2 pages: 1 same, 1 could not be read\n" || errs != missing+waited || status != failed {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
	if out, _, _ := webb("monitor", "list"); !strings.HasSuffix(out, "  1 page could not be read\n") {
		t.Errorf("%s", out)
	}
	if out, _, _ := webb("monitor", "show", "--pages", "terms"); !strings.Contains("\n"+out, "\nfailed   -                 "+p.URL+"/missing\n         not_found: the page does not exist: status 404\n") {
		t.Errorf("%s", out)
	}
}

// What a reader should know of a page is said with its check, too.
func TestAMonitorWithAWarning(t *testing.T) {
	p, webb := watching(t, "text")
	warning := "webb: " + p.URL + "/: 1 of the 2 entries has the key of another\n"
	if out, errs, status := webb("monitor", "add", "twice", p.URL+"/", "--schedule", "daily at 9:00", "--entries", `{"selector": "body, main", "fields": {"a": {}}}`); out != "created    twice\n  "+p.URL+"/  Plans\n  2 entries, the first:\n    a: Plans text\n  new entries are told, and nothing else until conditions (notify_when) name it\ntwice: 1 page: 1 new\n" || errs != warning+unsent("twice") || status != done {
		t.Errorf("adding it: %d %s\n%s", status, errs, out)
	}
	if out, errs, status := webb("monitor", "check", "twice"); out != "twice: 1 page: 1 same\n" || errs != warning || status != done {
		t.Errorf("checking it: %d %s\n%s", status, errs, out)
	}
}

// A first check that takes long goes on without the command.
func TestAFirstCheckThatTakesLong(t *testing.T) {
	hold := make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hold }))
	defer site.Close()
	defer close(hold)
	s, err := client.New(client.Options{Server: apitest.Server(t, "")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Write(t.Context(), "slow", []byte(`{"urls": ["`+site.URL+`"], "schedule": "every 1h"}`)); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	c := &call{out: &out, err: &errs}
	if err := c.firstCheck(t.Context(), s, "slow", time.Time{}, "", 10*time.Millisecond); err != nil || out.Len() > 0 || errs.String() != "The check is still under way: \"webb monitor check slow\" waits for it and says what was found.\n" {
		t.Errorf("%v, %q, %q", err, out.String(), errs.String())
	}
}

func TestADryRunThatCannotRead(t *testing.T) {
	p, webb := watching(t, "text")
	out, errs, status := webb("monitor", "add", "terms", p.URL+"/missing", "--schedule", "daily at 9:00", "--dry-run")
	if out != "created    terms (dry run)\n" || !strings.HasSuffix(errs, "/missing: not_found: the page does not exist: status 404\n") || status != failed {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
}

// Where there is nothing to show, the next place to look is named.
func TestChangesOfAPageThatWasNeverRead(t *testing.T) {
	p, webb := watching(t, "text")
	if _, _, status := webb("monitor", "add", "terms", p.URL+"/missing", "--schedule", "daily at 9:00"); status != failed {
		t.Errorf("adding: %d", status)
	}
	out, errs, status := webb("changes", "terms")
	if out != "" || errs != "There are no changes. \"webb monitor show --pages terms\" says how its pages stand.\n" || status != done {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
}

// What a dry run takes from the page is what the monitor would.
func TestADryRunOfRules(t *testing.T) {
	p, webb := watching(t, "text")
	out, errs, status := webb("monitor", "add", "plans", p.URL+"/", "--schedule", "daily at 9:00", "--fields", "name=h1", "--fields", "price=.price", "--entries", `{"selector": "body, main", "fields": {"a": {}, "b": "i"}}`, "--dry-run")
	if want := "created    plans (dry run)\n  " + p.URL + "/  Plans\n  name: Plans\n  price: nothing\n  2 entries, the first:\n    a: Plans text\n    b: nothing\n  new entries are told, and nothing else until conditions (notify_when) name it\n"; out != want || errs != "webb: "+p.URL+"/: 1 of the 2 entries has the key of another\n" || status != done {
		t.Errorf("%d %s\n%s\nand not\n%s", status, errs, out, want)
	}
	if out, _, _ := webb("monitor", "list"); strings.Contains(out, "plans") {
		t.Errorf("a dry run wrote: %s", out)
	}
}

func TestADryRunOfLines(t *testing.T) {
	p, webb := watching(t, "text")
	out, errs, status := webb("monitor", "add", "plans", p.URL+"/", "--schedule", "daily at 9:00", "--exclude-lines", "text", "--exclude-lines", "/^plan$/", "--notify-when", "page has 'text'", "--dry-run")
	if want := "created    plans (dry run)\n  " + p.URL + "/  Plans\n  exclude_lines text: 1 line:\n    text\n  exclude_lines /^plan$/: 0 lines\n  compared: 1 line\n  not so now: page has 'text'\n"; out != want || errs != "" || status != done {
		t.Errorf("%d %s\n%s\nand not\n%s", status, errs, out, want)
	}
	file := filepath.Join(t.TempDir(), "monitors.yaml")
	if err := os.WriteFile(file, []byte("monitors:\n  plans:\n    urls: ["+p.URL+"/]\n    schedule: daily at 9:00\n    page: {include_lines: [/t/i]}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, status = webb("monitor", "apply", file, "--dry-run")
	if want := "created    plans (dry run)\n  " + p.URL + "/  Plans\n  include_lines /t/i: 1 line:\n    text\n  compared: 1 line\n"; out != want || errs != "" || status != done {
		t.Errorf("%d %s\n%s\nand not\n%s", status, errs, out, want)
	}
}

func TestASiteIsWatched(t *testing.T) {
	p, webb := watching(t, "text")
	if out, errs, status := webb("monitor", "add", "--site", "docs", p.URL+"/docs/", "--limit", "5", "--notify", "team", "--schedule", "daily at 9:00", "--include-paths", "^/docs/a{1,2}"); status != done {
		t.Fatalf("%s %s", out, errs)
	}
	out, _, _ := webb("monitor", "show", "docs", "--json")
	if !strings.HasSuffix(out, `"site":"`+p.URL+`/docs/","include_paths":["^/docs/a{1,2}"],"limit":5,"schedule":"daily at 9:00","notify":["team"]}`+"\n") {
		t.Errorf("%s", out)
	}
}

func TestWhatMonitorAddRefuses(t *testing.T) {
	_, webb := watching(t, "text")
	for want, args := range map[string][]string{
		"monitor add needs <name> <url>...": {"plans"},
		`monitor add needs --schedule`:      {"plans", "https://example.com/"},
		"--site takes the address of one":   {"plans", "https://example.com/", "https://example.com/a", "--site", "--schedule", "daily at 9:00"},
		`"30m" is no address; what has`:     {"plans", "https://example.com/", "--schedule", "every", "30m"},
		`"falls" is no address; what has`:   {"plans", "https://example.com/", "--schedule", "daily at 9:00", "--notify-when", "price", "falls"},
		`"sometimes" is not a schedule`:     {"plans", "https://example.com/", "--schedule", "sometimes"},
		"the name of a monitor is":          {"a/b", "https://example.com/", "--schedule", "daily at 9:00"},
		"notify_when: ":                     {"plans", "https://example.com/", "--schedule", "daily at 9:00", "--notify-when", "price falls"},
	} {
		if out, errs, status := webb(append([]string{"monitor", "add"}, args...)...); out != "" || !strings.Contains(errs, want) || status != mistaken {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	if out, _, _ := webb("monitor", "list", "--json"); out != "" {
		t.Errorf("something was written: %s", out)
	}
}

func TestChangesGoOnAfterACursor(t *testing.T) {
	p, webb := watching(t, "one")
	webb("monitor", "add", "plans", p.URL+"/", "--schedule", "every 720h")
	webb("monitor", "check", "plans")
	for _, text := range []string{"two", "three"} {
		p.Write(text)
		webb("monitor", "check", "plans")
	}
	all, _, _ := webb("changes", "--json")
	lines := strings.Split(strings.TrimSpace(all), "\n")
	if len(lines) != 3 {
		t.Fatalf("%s", all)
	}
	var second struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if out, errs, status := webb("changes", "--json", "--cursor", second.ID); out != lines[2]+"\n" || status != done {
		t.Errorf("%s %s", out, errs)
	}
	if out, _, _ := webb("changes", "--json", "--last", "2"); out != lines[1]+"\n"+lines[2]+"\n" {
		t.Errorf("%s", out)
	}
	for want, args := range map[string][]string{
		"--last and --cursor":   {"--cursor", second.ID, "--last", "2"},
		"--last takes a number": {"--last", "0"},
	} {
		if out, errs, status := webb(append([]string{"changes"}, args...)...); out != "" || !strings.Contains(errs, want) || status != mistaken {
			t.Errorf("%v: %q %q %d", args, out, errs, status)
		}
	}
	if out, errs, status := webb("changes", "--cursor", "00000000-5"); out != "" || !strings.HasPrefix(errs, "webb: unknown_cursor: ") || !strings.Contains(errs, "one of another data directory") || status != failed {
		t.Errorf("a cursor of another data directory: %q %q %d", out, errs, status)
	}
}

// hurried is a clock that never pauses.
type hurried struct {
	clock.System
	pauses []time.Duration
}

func (h *hurried) Now() time.Time { return time.Unix(0, 0) }
func (h *hurried) Sleep(ctx context.Context, d time.Duration) error {
	h.pauses = append(h.pauses, d)
	return ctx.Err()
}

func TestFollowing(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	n := 0
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		n++
		switch n {
		case 1:
			io.WriteString(w, `{"changes": [{"id": "6", "kind": "new"}], "next_cursor": "x-6"}`)
		case 2, 3:
			w.WriteHeader(http.StatusBadGateway) // from a proxy before the server
		case 4:
			io.WriteString(w, `{"changes": [], "next_cursor": "x-6"}`)
		case 5:
			io.WriteString(w, `{"changes": [{"id": "7", "kind": "new"}], "next_cursor": "x-7"}`)
		default:
			stop()
		}
	}))
	defer s.Close()
	connected, err := client.New(client.Options{Server: s.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer connected.Close()
	var out []string
	var errs bytes.Buffer
	clock := &hurried{}
	c := &call{err: &errs}
	err = c.follow(ctx, clock, connected, client.Query{Cursor: "x-5"}, func(changes []client.Change) {
		for _, k := range changes {
			out = append(out, k.ID)
		}
	})
	if err != nil || fmt.Sprint(out) != "[6 7]" || fmt.Sprint(clock.pauses) != "[0s 2s 2s 1s 0s]" {
		t.Errorf("%v, %v, %v", err, out, clock.pauses)
	}
	if want := []string{"cursor=x-5&wait=30s", "cursor=x-6&wait=30s", "cursor=x-6&wait=30s", "cursor=x-6&wait=30s", "cursor=x-6&wait=30s", "cursor=x-7&wait=30s"}; fmt.Sprint(asked) != fmt.Sprint(want) {
		t.Errorf("%v", asked)
	}
	if got := errs.String(); strings.Count(got, "asking again until it does") != 1 || !strings.HasSuffix(got, "the server answers again\n") {
		t.Errorf("%s", got)
	}

	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error": {"code": "invalid_request", "message": "cursor: another's"}}`)
	}))
	defer refuses.Close()
	if _, errs, status := webb(t, "changes", "--follow", "--server", refuses.URL); status != mistaken || !strings.Contains(errs, "another's") {
		t.Errorf("a refusal does not end it: %s", errs)
	}
}

func TestWithoutAServer(t *testing.T) {
	const at = "http://127.0.0.1:1"
	for _, args := range [][]string{{"monitor", "list"}, {"monitor", "check", "a", "b"}, {"changes", "--follow"}, {"monitor", "add", "a", "https://example.com/", "--schedule", "daily at 9:00"}} {
		out, errs, status := webb(t, append(args, "--server", at)...)
		if out != "" || strings.Count(errs, "no webb server answers at "+at) != 1 || !strings.HasSuffix(errs, "Start one with \"webb serve\", or name yours with --server or WEBB_SERVER.\n") || status != failed {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	at2 := apitest.Server(t, apitest.Token)
	if _, errs, status := webb(t, "monitor", "show", "a", "b", "--server", at2); strings.Count(errs, "unauthorized") != 1 || !strings.Contains(errs, "WEBB_TOKEN") || status != failed {
		t.Errorf("%q, %d", errs, status)
	}
	if _, errs, status := webb(t, "changes", "--server", "example.com"); !strings.Contains(errs, "the address of a server") || status != mistaken {
		t.Errorf("%q, %d", errs, status)
	}
}

func TestHelpForAGroup(t *testing.T) {
	for _, args := range [][]string{{"help", "monitor"}, {"monitor", "--help"}, {"monitor", "help"}} {
		if out, errs, status := webb(t, args...); !strings.HasPrefix(out, "  webb monitor add <name> <url>...") || strings.Contains(out, "webb scrape") || errs != "" || status != done {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	for want, args := range map[string][]string{
		"monitor needs one of these commands": {"monitor"},
		`there is no command "monitor turn"`:  {"monitor", "turn", "a"},
	} {
		if out, errs, status := webb(t, args...); out != "" || !strings.Contains(errs, want) || !strings.Contains(errs, "webb monitor delete") || status != mistaken {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	for want, args := range map[string][]string{
		`there is no command "monitor remove"; did you mean "webb monitor delete"?`: {"monitor", "remove", "a"},
		`there is no command "monitor lst"; did you mean "webb monitor list"?`:      {"monitor", "lst"},
		`there is no command "moniter"; did you mean "webb monitor"?`:               {"moniter", "list"},
	} {
		if out, errs, status := webb(t, args...); out != "" || !strings.Contains(errs, want) || strings.Count(errs, "\n") != 2 || status != mistaken {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	if out, _, status := webb(t, "help", "monitor", "add"); !strings.Contains(out, "webb monitor add [options] <name> <url>...") || !strings.Contains(out, "--schedule <times>") || status != done {
		t.Errorf("%s", out)
	}
}

func TestATerminalIsNotSteered(t *testing.T) {
	if got := oneLine("a\x1b[31m\u202eb\r\n\u0085c\u2066"); got != "a[31mb c" {
		t.Errorf("%q", got)
	}
}
