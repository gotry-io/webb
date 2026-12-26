package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMonitorsInFiles(t *testing.T) {
	p, webb := watching(t, "$20")
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(text, "SITE", p.URL)), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	webb("monitor", "add", "old", p.URL+"/old", "--schedule", "daily at 9:00")
	webb("monitor", "add", "b", p.URL+"/b", "--schedule", "daily at 9:00", "--headers", "X-Key: hush")
	webb("monitor", "add", "c", p.URL+"/c", "--schedule", "daily at 9:00", "--headers", "X-Key: hush")
	webb("monitor", "add", "d", p.URL+"/d", "--schedule", "daily at 9:00")
	webb("monitor", "pause", "d")
	a := write("a.yaml", `
monitors:
  a: &usual
    urls: [SITE/a]
    schedule: every 720h
    page: {fields: {price: p}}
    notify_when: [price below 30]
  b:
    <<: *usual
    urls: [SITE/b]
`)
	c := write("c.yaml", `
monitors:
  c: {urls: [SITE/c], schedule: daily at 9:00, page: {headers: {X-Key: tush}}}
  d: {schedule: daily at 9:00, urls: [SITE/d]}
`)
	site := func(text string) string { return strings.ReplaceAll(text, p.URL, "http://site") }
	const b = `notify_when (now price below 30), page.fields (now {"price":"p"}), page.headers (no longer {"X-Key":"…"}), schedule (daily at 9:00, now every 720h)` + "\n"
	out, errs, status := webb("monitor", "apply", a, c, "--dry-run", "--delete-others")
	if want := "created    a (dry run)\n  http://site/a  Plans\n  price: $20\n  so already: price below 30: $20 (read as 20)\nchanged    b (dry run): " + b + "  http://site/b  Plans\n  price: $20\n  so already: price below 30: $20 (read as 20)\nchanged    c (dry run): a value that is not shown\nunchanged  d\ndeleted    old (dry run)\n"; site(out) != want || errs != "" || status != done {
		t.Errorf("%d %s\n%s\nwant\n%s", status, errs, site(out), want)
	}
	if out, _, _ := webb("monitor", "list"); strings.Contains(out, "a  ") || !strings.Contains(out, "old") {
		t.Errorf("a dry run wrote: %s", out)
	}
	out, errs, status = webb("monitor", "apply", a, c)
	if want := "created    a\nchanged    b: " + b + "changed    c: a value that is not shown\nunchanged  d\n"; out != want || errs != "In none of the files, and left as they are: old\n" || status != done {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
	if out, errs, status := webb("monitor", "apply", c, a, "--delete-others"); out != "unchanged  c\nunchanged  d\nunchanged  a\nunchanged  b\ndeleted    old\n" || errs != "" || status != done {
		t.Errorf("%d %s\n%s", status, errs, out)
	}
	if out, _, _ := webb("monitor", "list"); !regexp.MustCompile(`(?m)^d +paused`).MatchString(out) || strings.Contains(out, "old") {
		t.Errorf("%s", out)
	}

	// What was shown can be written again.
	shown, _, _ := webb("monitor", "show", "a", "b", "d")
	if out, errs, status := webb("monitor", "apply", write("shown.yaml", shown)); out != "unchanged  a\nunchanged  b\nunchanged  d\n" || status != done {
		t.Errorf("%d %s\n%s\n%s", status, errs, out, shown)
	}
	shown, _, _ = webb("monitor", "show", "c")
	if _, errs, status := webb("monitor", "apply", write("shown.yaml", shown)); !strings.Contains(errs, "shown.yaml:12: c: page.headers.X-Key: … stands for a value") || status != mistaken {
		t.Errorf("%d %s\n%s", status, errs, shown)
	}
}

func TestMistakesInFiles(t *testing.T) {
	_, webb := watching(t, "text")
	dir := t.TempDir()
	good, bad, other := filepath.Join(dir, "good.yaml"), filepath.Join(dir, "bad.yaml"), filepath.Join(dir, "other.yaml")
	for path, text := range map[string]string{
		good:  "monitors:\n  a: {urls: [https://example.com/], schedule: daily at 9:00}\n",
		bad:   "monitors:\n  b:\n    urls: [https://example.com/]\n    schedule: often\n  c:\n    urls: [http://192.168.0.1/]\n    schedule: daily at 9:00\n  d:\n    urls: [https://example.com/]\n    schedule: daily at 9:00\n    page:\n      inculde: .price\n",
		other: "monitors:\n  a: {urls: [https://example.com/], schedule:}\n  a: {}\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		files []string
		want  []string
	}{
		{[]string{good, bad}, []string{
			bad + `:4: b: "often" is not a schedule`, bad + ":6: c: ", bad + `:12: d: webb has no option "page.inculde"`,
		}},
		{[]string{good, other}, []string{other + `:3: "a" is there twice`, other + ":2: a: schedule: this option has no value"}},
		{[]string{good, good}, []string{good + ":2: a: this monitor is in " + good + ":2 too"}},
		{[]string{good, filepath.Join(dir, "none.yaml")}, []string{filepath.Join(dir, "none.yaml") + ": no such file or directory"}},
	} {
		out, errs, status := webb(append([]string{"monitor", "apply"}, test.files...)...)
		lines := strings.Split(strings.TrimSpace(errs), "\n")
		if out != "" || status != mistaken || len(lines) != len(test.want)+1 || lines[len(test.want)] != "Nothing was written." {
			t.Errorf("%d %q\n%s", status, out, errs)
			continue
		}
		for i, want := range test.want {
			if !strings.HasPrefix(lines[i], "webb: "+want) {
				t.Errorf("%s\nwant\n%s", lines[i], want)
			}
		}
	}
	if out, _, _ := webb("monitor", "list", "--json"); out != "" {
		t.Errorf("something was written: %s", out)
	}
}
