package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScrapeOfFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, body := range map[string]string{
		"page.html":   `<title>Saved</title><nav>Menu</nav><main><h1>Saved</h1><p>See <a href="/a">this</a></p></main>`,
		"sheet.csv":   "a,b\n1,2\n",
		"notes.md":    "# Notes\n\n<b>as they are</b>\n",
		"example.com": "a file with the name of a site",
		"app.html":    `<title>App</title><p>Loading</p><script src="app.js"></script>`,
		"empty.txt":   "",
		"image.png":   "\x89PNG\r\n\x1a\n",
	} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("folder", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args      []string
		out, errs string
		status    int
	}{
		{args: []string{"page.html"}, out: "# Saved\n\nSee [this](/a)\n"},
		{args: []string{"./page.html", "--fields", "title=h1"}, out: `{"title":"Saved"}` + "\n"},
		{args: []string{"sheet.csv"}, out: "| a | b |\n|---|---|\n| 1 | 2 |\n"},
		{args: []string{"notes.md"}, out: "# Notes\n\n<b>as they are</b>\n"},
		{args: []string{"example.com"}, out: "a file with the name of a site\n"},
		{args: []string{"app.html"}, out: "Loading\n", errs: "webb: app.html: a file is read without a browser, and the page seems to need its scripts to show its content\n"},
		{args: []string{"empty.txt"}, errs: "webb: empty.txt: empty: the page holds no content\n", status: failed},
		{args: []string{"image.png"}, errs: "webb: image.png: unsupported_type: webb cannot read a response of type application/octet-stream\n", status: failed},
		{args: []string{"./missing.pdf"}, errs: "webb: ./missing.pdf: no such file or directory\n", status: mistaken},
		{args: []string{"./folder"}, errs: "webb: ./folder: is a directory\n", status: mistaken},
		{args: []string{"page.html", "--headers", "A: b", "--mobile"}, errs: "webb: a file is asked of no site and shown in no browser, so these are not for one: headers, mobile\n", status: mistaken},
	} {
		out, errs, status := webb(t, append([]string{"scrape"}, c.args...)...)
		if out != c.out || errs != c.errs || status != c.status {
			t.Errorf("%q: %q, %q, %d; want %q, %q, %d", c.args, out, errs, status, c.out, c.errs, c.status)
		}
	}
	at := origin(t)
	out, errs, status := webb(t, "scrape", "--json", "page.html", at+"/docs/a")
	first, second, _ := strings.Cut(out, "\n")
	var file, page map[string]any
	if json.Unmarshal([]byte(first), &file) != nil || json.Unmarshal([]byte(second), &page) != nil || errs != "" || status != done {
		t.Fatalf("%q, %q, %d", out, errs, status)
	}
	if file["url"] != "page.html" || file["final_url"] != "" || file["status"] != 0.0 || file["title"] != "Saved" {
		t.Errorf("of a file: %v", file)
	}
	if page["url"] != at+"/docs/a" || page["status"] != 200.0 {
		t.Errorf("of a page behind it: %v", page)
	}
}

func TestScrapeOfStandardInput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(file, []byte("<h1>Piped</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	defer func() { os.Stdin = stdin }()
	var err error
	if os.Stdin, err = os.Open(file); err != nil {
		t.Fatal(err)
	}
	defer os.Stdin.Close()
	if out, errs, status := webb(t, "scrape", "-"); out != "# Piped\n" || errs != "" || status != done {
		t.Errorf("%q, %q, %d", out, errs, status)
	}
}
