package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/gotry-io/webb/internal/browser"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// itself is set for a test's own program that is to be webb.
const itself = "WEBB_TEST_ITSELF"

func TestMain(m *testing.M) {
	if os.Getenv(itself) != "" {
		main()
	}
	os.Exit(m.Run())
}

// webb runs a command without a browser.
func webb(t *testing.T, args ...string) (out, errs string, status int) {
	t.Helper()
	var o, e bytes.Buffer
	status = run(t.Context(), args, &o, &e, nil)
	return o.String(), e.String(), status
}

func origin(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<title>Home</title><main><h1>Home</h1><a href="/docs/a">A</a><a href="/docs/">Docs</a><a href="/missing">M</a><a href="/list?page=2">L</a></main>`)
		case "/lamp":
			fmt.Fprint(w, `<h1>Arc</h1><script type="application/ld+json">{"@type":"Product","name":"Arc","offers":{"price":"64.00","priceCurrency":"EUR"}}</script>`)
		case "/long":
			fmt.Fprintf(w, `<main><h1>Long</h1><a href="/%s">a</a></main>`, strings.Repeat("長", 50))
		case "/tags/go":
			fmt.Fprint(w, `<main><h1>Go</h1><a href="/docs/a">A</a><a href="/docs/a#more">A</a><a href="/list">L</a><a href="https://example.com/">E</a></main>`)
		case "/docs/a", "/docs/", "/list", "/" + strings.Repeat("長", 50):
			fmt.Fprintf(w, "<main><h1>%s</h1></main>", r.URL.RequestURI())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestScrape(t *testing.T) {
	at := origin(t)
	out, errs, status := webb(t, "scrape", at+"/docs/a", "--browser", "never")
	if out != "# /docs/a\n" || errs != "" || status != done {
		t.Errorf("%q, %q, %d", out, errs, status)
	}
	out, _, _ = webb(t, "scrape", "--formats", "links", at)
	if want := at + "/docs/a\n" + at + "/docs/\n" + at + "/missing\n" + at + "/list?page=2\n"; out != want {
		t.Errorf("links: %q, want %q", out, want)
	}
	out, _, _ = webb(t, "scrape", "--formats", "markdown,links", at+"/docs/a")
	var d map[string]any
	if err := json.Unmarshal([]byte(out), &d); err != nil || d["markdown"] != "# /docs/a" || d["status"] != 200.0 {
		t.Errorf("several formats: %q, %v", out, err)
	}
	out, errs, status = webb(t, "scrape", at+"/missing", at+"/docs/a")
	if !strings.Contains(out, "# /docs/a") || errs != "webb: "+at+"/missing: not_found: the page does not exist: status 404\n" || status != failed {
		t.Errorf("a page of two that is missing: %q, %q, %d", out, errs, status)
	}
}

// A program that reads JSON learns of each page what became of it.
func TestPagesThatCannotBeReadInJSON(t *testing.T) {
	at := origin(t)
	read := func(name, text string) (pages []scrape.Unread) {
		t.Helper()
		for line := range strings.Lines(text) {
			var p scrape.Unread
			if err := json.Unmarshal([]byte(line), &p); err != nil || p.ReadAt.IsZero() {
				t.Errorf("%s: %q, %v", name, line, err)
			}
			pages = append(pages, p)
		}
		return pages
	}
	locked := filepath.Join(t.TempDir(), "locked.html")
	if err := os.WriteFile(locked, []byte("<p>text"), 0); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "pages.jsonl")
	args := []string{"scrape", "--json", "--browser", "never", at + "/missing", at + "/docs/a", at + "/missing?again"}
	out, errs, status := webb(t, args...)
	webb(t, append(args, "--output", file)...)
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"on standard output": out, "in a file": string(written)} {
		pages := read(name, text)
		if len(pages) != 3 || pages[0].URL != at+"/missing" || pages[0].Error.Code != failure.NotFound || pages[0].Error.Status != 404 || pages[1].URL != at+"/docs/a" || pages[1].Error != nil || pages[2].Error == nil {
			t.Errorf("%s: %s", name, text)
		}
	}
	if strings.Count(errs, "not_found") != 2 || status != failed {
		t.Errorf("%q, %d", errs, status)
	}
	if out, _, status := webb(t, "scrape", "--json", at+"/missing", "--output", file); out != "" || status != failed {
		t.Errorf("%q, %d", out, status)
	}
	if again, err := os.ReadFile(file); err != nil || string(again) != string(written) {
		t.Errorf("a file is written when no page can be read: %q, %v", again, err)
	}
	if os.Getuid() != 0 { // who may read every file
		if out, errs, _ := webb(t, "scrape", "--json", locked); !strings.Contains(out, `"error":{"code":"invalid_request","message":"permission denied"}`) || errs != "webb: "+locked+": permission denied\n" {
			t.Errorf("a file that cannot be opened: %q, %q", out, errs)
		}
	}
	if out, _, _ := webb(t, "scrape", "--formats", "markdown,links", at+"/missing"); out != "" {
		t.Errorf("without --json: %q", out)
	}
}

func TestAProxyOfTheEnvironment(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>from Berlin")
	}))
	defer proxy.Close()
	for _, given := range []struct {
		environ []string
		args    []string
		out     string
		says    string
	}{
		{[]string{"WEBB_PROXY_BERLIN=" + proxy.URL}, []string{"--proxy", "berlin"}, "from Berlin\n", ""},
		{[]string{"WEBB_PROXY_BERLIN=" + proxy.URL, "WEBB_PROXY=berlin"}, nil, "from Berlin\n", ""},
		{[]string{"WEBB_PROXY_BERLIN=" + proxy.URL}, []string{"--proxy", "paris"}, "", "it has berlin"},
		{[]string{"WEBB_PROXY_BERLIN=hush.example"}, nil, "", "WEBB_PROXY_BERLIN: a proxy is given by its http, https or socks5 address"},
	} {
		var out, errs bytes.Buffer
		run(t.Context(), append([]string{"scrape", origin(t) + "/docs/a", "--browser", "never"}, given.args...), &out, &errs, given.environ)
		if out.String() != given.out || !strings.Contains(errs.String(), given.says) || strings.Contains(errs.String(), "hush") {
			t.Errorf("%v: %q, %q", given.args, out.String(), errs.String())
		}
	}
}

// Whoever ran a command may end it, or its terminal, and whoever reads what it prints may
// leave. It ends then, and the browser's files with it.
func TestACommandThatIsEndedEarly(t *testing.T) {
	at := origin(t)
	for name, end := range map[string]func(*exec.Cmd, io.Closer){
		"by the reader":     func(_ *exec.Cmd, out io.Closer) { out.Close() },
		"by Ctrl-C":         func(webb *exec.Cmd, _ io.Closer) { webb.Process.Signal(os.Interrupt) },
		"with its terminal": func(webb *exec.Cmd, _ io.Closer) { webb.Process.Signal(syscall.SIGHUP) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files, err := os.MkdirTemp("/tmp", "webb-") // a test's own is too long for the browser's
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(files)
			args := []string{"crawl", at, "--delay", "1s", "--limit", "4"}
			if browser.Find() != "" {
				args = append(args, "--browser", "always")
			}
			if os.Getenv("CI") != "" {
				args = append(args, "--no-sandbox") // its runners have no user namespace for one
			}
			webb := exec.Command(os.Args[0], args...)
			webb.Env = append(os.Environ(), itself+"=1", "TMPDIR="+files, "MAC_CHROMIUM_TMPDIR="+files)
			out, err := webb.StdoutPipe()
			var errs bytes.Buffer
			webb.Stderr = &errs
			if err != nil {
				t.Fatal(err)
			}
			if err := webb.Start(); err != nil {
				t.Fatal(err)
			}
			if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
				t.Errorf("no page was read: %v", err)
			}
			end(webb, out)
			webb.Wait()
			if status := webb.ProcessState; status.ExitCode() != failed || errs.Len() > 0 {
				t.Errorf("%v, %q; want exit status 1 and not a word", status, errs.String())
			}
			if left, err := os.ReadDir(files); len(left) > 0 || err != nil {
				t.Errorf("files are left: %v, %v", left, err)
			}
		})
	}
}

func TestScrapeToAFile(t *testing.T) {
	at, file := origin(t), filepath.Join(t.TempDir(), "page.md")
	for _, test := range []struct {
		paths  []string
		status int
		want   string
	}{
		{[]string{"/docs/a"}, done, "# /docs/a\n"},
		{[]string{"/missing"}, failed, "# /docs/a\n"}, // as it was
		{[]string{"/missing", "/docs/", "/list"}, failed, "# /docs/\n\n# /list\n"},
	} {
		args := []string{"scrape", "--output", file}
		for _, path := range test.paths {
			args = append(args, at+path)
		}
		out, errs, status := webb(t, args...)
		if got, err := os.ReadFile(file); string(got) != test.want || err != nil || out != "" || status != test.status {
			t.Errorf("%v: %q, %v, %q, %q, %d; want %q", test.paths, got, err, out, errs, status, test.want)
		}
	}
}

func TestScrapeOfValues(t *testing.T) {
	at := origin(t)
	for want, args := range map[string][]string{
		`{"title":"Home","url":"@/docs/a"}`: {"--fields", "title=h1", "--fields", "url=a@href"},
		`{"url":"@/missing"}`:               {"--fields", `url={"selector": "a:contains('M')", "attribute": "href"}`},
		"{\"a\":\"A\"}\n{\"a\":\"M\"}":      {"--entries", `{"selector": "a[href$=a], a[href$=missing]", "fields": {"a": {}}}`},
	} {
		out, errs, status := webb(t, append([]string{"scrape", at}, args...)...)
		if out != strings.ReplaceAll(want, "@", at)+"\n" || errs != "" || status != done {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
	for _, args := range [][]string{{"--json"}, {"--formats", "links"}, {"--entries", `{"selector": "h1", "fields": {"a": {}}}`}} {
		out, _, _ := webb(t, append([]string{"scrape", at, "--fields", "title=h1"}, args...)...)
		if !strings.HasPrefix(out, `{"url":`) || !strings.Contains(out, `"fields":{"title":"Home"}`) || strings.Contains(out, "markdown") {
			t.Errorf("%v: %q, want the API's JSON with the fields and no Markdown", args, out)
		}
	}
	const arc = `{"name":"Arc","price":64,"currency":"EUR"}`
	if out, errs, status := webb(t, "scrape", at+"/lamp", "--product"); out != arc+"\n" || errs != "" || status != done {
		t.Errorf("a product: %q, %q, %d", out, errs, status)
	}
	if out, _, _ := webb(t, "scrape", at+"/lamp", "--product", "--fields", "title=h1"); !strings.HasSuffix(out, `"product":`+arc+`,"fields":{"title":"Arc"}}`+"\n") {
		t.Errorf("a product beside fields: %q, want the API's JSON", out)
	}
	if out, _, _ := webb(t, "scrape", at+"/docs/a", at+"/docs/", "--fields", "title=h1"); out != "{\"title\":\"/docs/a\"}\n{\"title\":\"/docs/\"}\n" {
		t.Errorf("of two pages: %q, want a line for each", out)
	}
	if out, errs, status := webb(t, "scrape", at, "--fields", "price=.price"); out != "" || !strings.Contains(errs, "none of the fields matched") || status != failed {
		t.Errorf("a field that is not there: %q, %q, %d", out, errs, status)
	}
}

// A command reaches private networks for an address there, and an address on the internet
// leads it to none.
func TestWhereACommandIsLed(t *testing.T) {
	var here string
	var asked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // the proxy, and what is behind it
		w.Header().Set("Content-Type", "text/html")
		switch {
		case r.Host == "public.invalid" && r.URL.Path == "/away", r.URL.Path == "/on":
			http.Redirect(w, r, here+"/private", http.StatusFound)
		case r.Host == "public.invalid":
			fmt.Fprintf(w, `<h1>Public</h1><a href="%s/private">in</a>`, here)
		case r.URL.Path == "/private":
			asked.Add(1)
			fmt.Fprint(w, "<h1>Private</h1>")
		}
	}))
	t.Cleanup(s.Close)
	here = s.URL
	for _, args := range [][]string{{"scrape", "http://public.invalid/away"}, {"crawl", "http://public.invalid/away"}, {"map", "http://public.invalid/away"}} {
		_, errs, _ := webb(t, append(args, "--proxy", here)...)
		if want := "127.0.0.1 is not a public address, and an address on the internet leads webb to none"; asked.Load() > 0 || args[0] != "map" && !strings.Contains(errs, want) {
			t.Errorf("%v: asked %d times, and says %q", args, asked.Load(), errs)
		}
	}
	if out, errs, status := webb(t, "scrape", "http://public.invalid/", "--proxy", here); out != "# Public\n\n[in]("+here+"/private)\n" || status != done {
		t.Errorf("a page on the internet: %q, %q", out, errs)
	}
	if out, errs, status := webb(t, "scrape", here+"/on"); out != "# Private\n" || status != done {
		t.Errorf("a page of this machine that forwards: %q, %q", out, errs)
	}
}

func TestCrawlOfValues(t *testing.T) {
	at := origin(t)
	out, errs, status := webb(t, "crawl", at+"/docs/", "--fields", "title=h1", "--fields", "links=a")
	if !strings.Contains(out, `"fields":{"links":null,"title":"/docs/"}`) || strings.Contains(out, "markdown") || errs != "" || status != done {
		t.Errorf("%q, %q, %d", out, errs, status)
	}
	host := strings.NewReplacer("http://", "", ":", "-").Replace(at)
	dir := t.TempDir()
	webb(t, "crawl", at+"/docs/", "--output", dir, "--json")
	if got, err := os.ReadFile(filepath.Join(dir, host, "docs", "index.json")); err != nil || !strings.HasPrefix(string(got), `{"url":"`+at+`/docs/",`) {
		t.Errorf("the API's JSON in a file: %q, %v", got, err)
	}
	if printed, _, status := webb(t, "crawl", at+"/docs/", "--json"); !strings.HasPrefix(printed, `{"url":"`+at+`/docs/",`) || status != done {
		t.Errorf("the API's JSON: %q", printed)
	}
	for name, c := range map[string]struct{ option, value, want string }{
		"index.json":  {"--fields", "title=h1", "{\"title\":\"/docs/\"}\n"},
		"index.jsonl": {"--entries", `{"selector": "h1", "fields": {"title": {}}}`, "{\"title\":\"/docs/\"}\n"},
	} {
		dir := t.TempDir()
		webb(t, "crawl", at+"/docs/", "--output", dir, c.option, c.value)
		if got, err := os.ReadFile(filepath.Join(dir, host, "docs", name)); err != nil || string(got) != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// Whoever gets nothing learns why.
func TestNothingIsFound(t *testing.T) {
	at := origin(t)
	for want, args := range map[string][]string{
		"webb: 0 pages read, 0 could not be\nwebb: --include-paths and --exclude-paths leave out every page that was found\n": {"crawl", at + "/docs/", "--include-paths", "/blog/"},
		"webb: --include-paths and --exclude-paths leave out every address that was found\n":                                  {"map", at + "/docs/", "--include-paths", "/blog/"},
		"webb: no address that was found holds \"zebra\", and no title; without --search all are listed\n":                    {"map", at, "--search", "zebra"},
		"webb: --browser-path, or WEBB_BROWSER_PATH, names /none/chrome: no such file or directory\nRun \"webb help scrape\"": {"scrape", at, "--browser-path", "/none/chrome"},
	} {
		out, errs, status := webb(t, args...)
		if out != "" || !strings.HasPrefix(errs, want) {
			t.Errorf("%v: %q, %q, want %q", args, out, errs, want)
		}
		if want := map[string]int{"crawl": failed, "map": done, "scrape": mistaken}[args[0]]; status != want {
			t.Errorf("%v: ends with %d, not %d", args, status, want)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing")[1:]
	if _, errs, status := webb(t, "scrape", missing); !strings.HasSuffix(errs, "\nThere is no file "+missing+" here either.\n") || status != failed {
		t.Errorf("a file that is not there: %q, %d", errs, status)
	}
}

// The posts of a list are often not below it.
func TestANarrowStart(t *testing.T) {
	at := origin(t)
	const said = "webb: most links lead to pages that are not below /tags/go; --scope host takes them too\n"
	for _, c := range []struct {
		args []string
		errs string
	}{
		{[]string{"crawl", at + "/tags/go"}, said},
		{[]string{"map", at + "/tags/go"}, said},
		{[]string{"crawl", at + "/tags/go", "--scope", "host"}, ""},
		{[]string{"map", at + "/tags/go", "--scope", "host"}, ""},
		{[]string{"crawl", at + "/tags/go", "--exclude-paths", "/list"}, ""},
	} {
		if _, errs, status := webb(t, c.args...); errs != c.errs || status != done {
			t.Errorf("%v: %q, %d, want %q", c.args, errs, status, c.errs)
		}
	}
}

func TestAPictureInATerminal(t *testing.T) {
	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	defer terminal.Close()
	var errs bytes.Buffer
	status := run(t.Context(), []string{"scrape", "http://192.0.2.1/", "--formats", "screenshot"}, outlet{terminal, func() {}}, &errs, nil)
	if status != mistaken || !strings.HasPrefix(errs.String(), "webb: a screenshot is a picture, which a terminal does not show: --output page.png writes it to a file\n") {
		t.Errorf("%q, %d", errs.String(), status)
	}
}

func TestCrawl(t *testing.T) {
	at := origin(t)
	out, errs, status := webb(t, "crawl", at)
	if n := strings.Count(out, "\n"); n != 5 || strings.Count(out, `"error":{"code":"not_found",`) != 1 || !strings.Contains(errs, "/missing: not_found") || status != failed {
		t.Errorf("%d lines, %q, %d; want 4 pages and a failure in %s", n, errs, status, out)
	}
	dir := t.TempDir()
	names, errs, status := webb(t, "crawl", at, "--output", dir, "--exclude-paths", "missing")
	if status != done || errs != "webb: 4 pages read, 0 could not be\n" {
		t.Errorf("%q, %d", errs, status)
	}
	host := strings.NewReplacer("http://", "", ":", "-").Replace(at)
	if want := filepath.Join(dir, host, "index.md") + "\n"; !strings.HasPrefix(names, want) || strings.Count(names, "\n") != 4 {
		t.Errorf("it prints %q, want the names of the files, the first %q", names, want)
	}
	for name, want := range map[string]string{"index.md": "# Home", "docs/a.md": "# /docs/a\n", "docs/index.md": "# /docs/\n", "list_page=2.md": "# /list?page=2\n"} {
		got, err := os.ReadFile(filepath.Join(dir, host, name))
		if err != nil || !strings.HasPrefix(string(got), want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if out, errs, status := webb(t, "crawl", at, "--limit", "1"); strings.Count(out, "\n") != 1 || errs != "webb: 4 more pages found; --limit reads more\n" || status != done {
		t.Errorf("up to a limit: %q, %d", errs, status)
	}
	if _, errs, _ := webb(t, "crawl", at, "--exclude-paths", "missing", "--limit", "3"); errs != "webb: 1 more page found; --limit reads more\n" {
		t.Errorf("one left: %q", errs)
	}
	if _, errs, _ := webb(t, "crawl", at+"/docs/", "--output", t.TempDir()); errs != "webb: 1 page read, 0 could not be\n" {
		t.Errorf("one read: %q", errs)
	}
	if _, errs, status := webb(t, "crawl", at+"/missing"); status != failed || strings.Count(errs, "not_found") != 1 {
		t.Errorf("a site that is not there: %q, %d", errs, status)
	}
}

// A file system takes names of up to 255 bytes, and some take only whole characters.
func TestCrawlOfALongAddress(t *testing.T) {
	at, dir := origin(t), t.TempDir()
	host := strings.NewReplacer("http://", "", ":", "-").Replace(at)
	want := filepath.Join(dir, host, strings.Repeat("長", 40)+".md")
	if out, errs, status := webb(t, "crawl", at+"/long", "--scope", "host", "--output", dir); !strings.Contains(out, want+"\n") || status != done {
		t.Errorf("%q, %q, %d; want %q", out, errs, status, want)
	}
}

// A site chooses its addresses, and none of them ends the crawl that writes its pages.
func TestCrawlOfAddressesThatMakeNoFiles(t *testing.T) {
	deep := strings.Repeat("/"+strings.Repeat("d", 100), 20)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprintf(w, `<h1>Home</h1><a href="/a.md/b">b</a><a href="/a">a</a><a href="/A.MD/c">c</a><a href="%[1]s/e">e</a><a href="%[1]s/f/e">e</a>`, deep)
			return
		}
		fmt.Fprint(w, "<h1>A page</h1>")
	}))
	defer s.Close()
	dir := t.TempDir()
	names, errs, status := webb(t, "crawl", s.URL+"/", "--browser", "never", "--ignore-robots", "--output", dir)
	if status != done || strings.Count(names, "\n") != 6 || errs != "webb: 6 pages read, 0 could not be\n" {
		t.Errorf("%q, %q, %d", names, errs, status)
	}
	host := strings.NewReplacer("http://", "", ":", "-").Replace(s.URL)
	for _, name := range []string{"index.md", "a.md", "a.md-/b.md", "A.MD-/c.md"} {
		if _, err := os.Stat(filepath.Join(dir, host, name)); err != nil {
			t.Error(err)
		}
	}
}

func TestCrawlThatCannotBeWritten(t *testing.T) {
	at, file := origin(t), filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, errs, status := webb(t, "crawl", at, "--output", file); out != "" || !strings.Contains(errs, "not a directory") || strings.Contains(errs, "--limit") || status != failed {
		t.Errorf("%q, %q, %d; want why, and nothing of the pages that are left", out, errs, status)
	}
}

func TestActions(t *testing.T) {
	got, err := actions([]string{"click=a[href='/x=y']", "scroll=5", "wait=2s", "press=5", `{"fill": "#q", "with": "a=b"}`})
	var said []string
	for _, a := range got {
		said = append(said, a.String())
	}
	if want := `click "a[href='/x=y']", scroll 5, wait 2s, press 5, fill "#q"`; err != nil || strings.Join(said, ", ") != want {
		t.Errorf("%s, %v; want %s", strings.Join(said, ", "), err, want)
	}
}

// What may be secret stands in a file or on standard input, a value a line.
func TestSecretsFromAFile(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s, %s, %s", r.Header.Get("X-Key"), r.Header.Get("X-Other"), r.Header.Get("X-Last"))
		if body, _ := io.ReadAll(r.Body); len(body) > 0 {
			fmt.Fprintf(w, "%q", body)
		}
	}))
	t.Cleanup(s.Close)
	file := filepath.Join(t.TempDir(), "secrets")
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("X-Key: hush\r\n\nX-Other: a:b")
	if out, errs, _ := webb(t, "scrape", s.URL, "--headers", "@"+file, "--headers", "X-Last: c"); out != "hush, a:b, c\n" {
		t.Errorf("from a file: %q, %q", out, errs)
	}
	write("{\n  \"q\": 1\n}\r\n")
	if out, errs, _ := webb(t, "scrape", s.URL, "--formats", "raw", "--body", "@"+file); out != `, , "{\n  \"q\": 1\n}"`+"\n" {
		t.Errorf("a body from a file: %q, %q", out, errs)
	}
	write("X-Key: hush\r\n\nX-Other: a:b")
	stdin := os.Stdin
	defer func() { os.Stdin = stdin }()
	var err error
	if os.Stdin, err = os.Open(file); err != nil {
		t.Fatal(err)
	}
	defer os.Stdin.Close()
	if out, errs, _ := webb(t, "scrape", s.URL, "--headers", "@-"); out != "hush, a:b,\n" {
		t.Errorf("from standard input: %q, %q", out, errs)
	}
	for text, want := range map[string]string{
		`{"fill": "#q", "with": hush}`:               "actions.1 is not valid JSON",
		`{"fill": "#q", "with": "hush", "times": 5}`: "actions.1",
		"hush": "name=value",
	} {
		write("press=Tab\n" + text)
		if _, errs, status := webb(t, "scrape", s.URL, "--actions", "@"+file); status != mistaken || !strings.Contains(errs, want) || strings.Contains(errs, "hush") {
			t.Errorf("%s: %q, %d; want %q and nothing secret", text, errs, status, want)
		}
	}
}

func TestMap(t *testing.T) {
	at := origin(t)
	out, _, status := webb(t, "map", at, "--search", "docs")
	if want := at + "/docs/a\n" + at + "/docs/\n"; out != want || status != done {
		t.Errorf("%q, %d; want %q", out, status, want)
	}
	out, errs, status := webb(t, "map", at, "--limit", "1", "--json")
	if !strings.Contains(out, `"left":4`) || status != done || errs != "" {
		t.Errorf("as JSON: %q, %q, %d", out, errs, status)
	}
	if _, errs, _ := webb(t, "map", at, "--limit", "1"); errs != "webb: 4 more addresses found; --limit lists more\n" {
		t.Errorf("up to a limit: %q", errs)
	}
	if _, errs, _ := webb(t, "map", at, "--limit", "4"); errs != "webb: 1 more address found; --limit lists more\n" {
		t.Errorf("one left: %q", errs)
	}
}

func TestCommandsThatAreNotUnderstood(t *testing.T) {
	for _, test := range []struct {
		args []string
		says string
	}{
		{nil, "webb scrape <url or file>"},
		{[]string{"turn"}, "webb: there is no command \"turn\"\nRun \"webb help\" for all commands.\n"},
		{[]string{"scrap", "example.com"}, `there is no command "scrap"; did you mean "webb scrape"?`},
		{[]string{"fetch", "example.com"}, `did you mean "webb scrape"?`},
		{[]string{"start"}, `did you mean "webb serve"?`},
		{[]string{"watch", "example.com"}, `did you mean "webb monitor add"?`},
		{[]string{"example.com"}, `did you mean "webb scrape example.com"?`},
		{[]string{"https://example.com/a", "--output", "a.md"}, `did you mean "webb scrape https://example.com/a"?`},
		{[]string{"main.go"}, `did you mean "webb scrape main.go"?`},
		{[]string{"scrape"}, "needs <url or file>"},
		{[]string{"scrape", "--markdown", "example.com"}, "webb: there is no option --markdown\n"},
		{[]string{"scrape", "--field", "a=b", "example.com"}, "there is no option --field; did you mean --fields?"},
		{[]string{"scrape", "-fulpage", "example.com"}, "there is no option --fulpage; did you mean --full-page?"},
		{[]string{"scrape", "example.com", "-o", "a.md"}, "there is no option -o; did you mean --output?"},
		{[]string{"map", "example.com", "-x", "5"}, "webb: there is no option -x\n"},
		{[]string{"crawl", "example.com", "--depth", "2"}, "did you mean --max-depth?"},
		{[]string{"scrape", "example.com", "-H", "A: b"}, "did you mean --headers?"},
		{[]string{"map", "example.com", "-H", "A: b"}, "webb: there is no option -H\n"},
		{[]string{"serve", "--port", "80"}, "did you mean --listen?"},
		{[]string{"changes", "--token", "a"}, "webb takes the token from WEBB_TOKEN"},
		{[]string{"scrape", "example.com", "--timeout", "5"}, `--timeout does not take "5": write a number with its unit, as in 30s or 5m`},
		{[]string{"scrape", "example.com", "--pdf-pages", "all"}, `pdf_pages: "all" names no pages`},
		{[]string{"scrape", "example.com", "--mobile=perhaps"}, `--mobile does not take "perhaps": write it alone`},
		{[]string{"scrape", "example.com", "--timeout"}, "--timeout needs a value: --timeout <time>"},
		{[]string{"scrape", "example.com", "--=5"}, `"--=5" is not an option`},
		{[]string{"scrape", "ftp://example.com"}, "not an http or https address"},
		{[]string{"scrape", "example.com", "--formats", "pdf"}, `no format "pdf"`},
		{[]string{"crawl", "a.example", "b.example"}, `does not take "b.example"`},
		{[]string{"crawl", "example.com", "--include-paths", "("}, "include_paths"},
		{[]string{"scrape", "example.com", "--full-page"}, "content: all"},
		{[]string{"scrape", "example.com", "--viewport", "wide"}, `--viewport does not take "wide": a size is written as 1280x800`},
		{[]string{"scrape", "example.com", "--headers", "Cookie"}, "Name: value"},
		{[]string{"scrape", "example.com", "--headers", "@none.txt"}, `--headers does not take "@none.txt": no such file`},
		{[]string{"scrape", "example.com", "--fields", ".price"}, "name=selector"},
		{[]string{"scrape", "example.com", "--fields", "a=b", "--fields", "a=i"}, `two rules for "a"`},
		{[]string{"scrape", "example.com", "--fields", "a={selector: b}"}, `"a" is not valid JSON`},
		{[]string{"scrape", "example.com", "--fields", `a={"select": "b"}`}, `no option "fields.a.select"`},
		{[]string{"scrape", "example.com", "--fields", "a=b["}, "fields.a"},
		{[]string{"scrape", "example.com", "--entries", ".post"}, "--entries takes JSON"},
		{[]string{"scrape", "example.com", "--entries", ""}, "--entries takes JSON"},
		{[]string{"crawl", "example.com", "--entries", `{"selector": ".post"}`}, "name the fields"},
		{[]string{"scrape", "example.com", "--actions", ".more"}, "name=value"},
		{[]string{"scrape", "example.com", "--actions", "press=Enter", "--actions", "clik=.more"}, `no option "actions.1.clik"`},
		{[]string{"scrape", "example.com", "--actions", "{click: .more}"}, "--actions: actions.0 is not valid JSON"},
		{[]string{"scrape", "example.com", "--actions", "scroll=down"}, "actions.0.scroll: this option takes a whole number"},
		{[]string{"scrape", "example.com", "--actions", "fill=#q"}, "actions.0.with"},
		{[]string{"crawl", "example.com", "--actions", `{"fill": "#q", "with": "a"}`}, "actions.0.fill"},
		{[]string{"scrape", "example.com", "--body", "@none.json"}, `--body does not take "@none.json": no such file`},
		{[]string{"scrape", "example.com", "--method", "PUT"}, `method: "PUT" is not GET or POST`},
		{[]string{"crawl", "example.com", "--body", "q=lamp"}, "body: a site is read by its links"},
		{[]string{"scrape", "example.com", "--session", "none.json"}, "there is no file none.json"},
		{[]string{"scrape", "example.com", "--session", "none.json", "--insecure"}, "insecure"},
		{[]string{"session"}, "needs one of these commands"},
		{[]string{"session", "login", "example.com"}, "needs --output"},
		{[]string{"session", "import", "cookies.txt", "--output", "work.json"}, "needs <file> <url>"},
		{[]string{"session", "import", "main.go", "example.com", "--output", "work.json"}, "line 1"},
		{[]string{"map", "example.com", "--limit", "0"}, "limit"},
		{[]string{"scrape", "example.com", "--proxy", "ftp://proxy"}, "--proxy"},
		{[]string{"scrape", "example.com", "--proxy", "berlin"}, "it has none"},
		{[]string{"serve", "--listen", "0.0.0.0:9322"}, "set a token in WEBB_TOKEN"},
		{[]string{"serve", "--listen", ":9322"}, "set a token in WEBB_TOKEN"},
		{[]string{"serve", "--listen", "9322"}, "an address with a port"},
	} {
		if out, errs, status := webb(t, test.args...); status != mistaken || out != "" || !strings.Contains(errs, test.says) {
			t.Errorf("%v: %q, %q, %d; want an error that says %q", test.args, out, errs, status, test.says)
		}
	}
	var out, errs bytes.Buffer
	if status := run(t.Context(), []string{"serve"}, &out, &errs, []string{"WEBB_TOKEN=a guessable one"}); status != mistaken || !strings.Contains(errs.String(), "at least 16 characters") || strings.Contains(errs.String(), "guessable") {
		t.Errorf("a short token: %q, %d", errs.String(), status)
	}
	errs.Reset()
	if status := run(t.Context(), []string{"serve"}, &out, &errs, []string{"WEBB_FEED_TOKEN=a guessable one"}); status != mistaken || !strings.Contains(errs.String(), "WEBB_FEED_TOKEN needs at least 16 characters") {
		t.Errorf("a short token for the feed: %q, %d", errs.String(), status)
	}
	for _, args := range [][]string{{"help"}, {"help", "crawl"}, {"scrape", "--help"}, {"version"}, {"--version"}} {
		if out, errs, status := webb(t, args...); status != done || out == "" || errs != "" {
			t.Errorf("%v: %q, %q, %d", args, out, errs, status)
		}
	}
}

// What a command's help shows stands in it: each example is of commands and options there
// are, and no option is left out or comes twice.
func TestHelp(t *testing.T) {
	for name, given := range examples {
		if !slices.ContainsFunc(commands, func(c command) bool { return c.name == name }) {
			t.Errorf("there are examples of %q, which is no command", name)
		}
		for _, line := range given {
			words := strings.Fields(line)
			at := slices.Index(words, "webb") + 1
			if words[0] == "claude" {
				at = len(words) - 1
			}
			i := slices.IndexFunc(commands, func(c command) bool {
				return strings.HasPrefix(strings.Join(words[at:], " ")+" ", c.name+" ")
			})
			if i < 0 {
				t.Errorf("%s: there is no such command", line)
				continue
			}
			help, _, _ := webb(t, append([]string{"help"}, strings.Fields(commands[i].name)...)...)
			for _, word := range words[at:] {
				if strings.HasPrefix(word, "--") && !strings.Contains(help, "\n  "+word+" ") {
					t.Errorf("%s: there is no option %s", line, word)
				}
			}
		}
	}
	out, _, _ := webb(t, "help", "monitor", "add")
	last := -1
	for _, line := range []string{"For example:\n  webb monitor add pricing ", "\nOptions:\n  --dry-run ", "\n  --schedule <times> ", "\n" + ofSite + ":\n", "\n" + ofPage + ":\n", "\n" + ofBrowser + ":\n", "\n" + ofRequest + ":\n"} {
		at := strings.Index(out, line)
		if at <= last || strings.Count(out, line) != 1 {
			t.Errorf("%q stands %d times, at %d", line, strings.Count(out, line), at)
		}
		last = at
	}
	if strings.Contains(out, ofModel) {
		t.Error("it has a section without options")
	}
}

// A variable that is set and not read says nothing by itself, and a token that is mistyped
// is missed only by who asks later.
func TestAMistypedVariable(t *testing.T) {
	for given, want := range map[string]string{
		"WEBB_TOKN=x":              "WEBB_TOKN; did you mean WEBB_TOKEN?",
		"WEBB_MODEL_URI=x":         "WEBB_MODEL_URI; did you mean WEBB_MODEL_URL?",
		"WEBB_NOTFY_PHONE=x":       "WEBB_NOTFY_PHONE; did you mean WEBB_NOTIFY_PHONE?",
		"WEBB_NOTIFY=x":            "WEBB_NOTIFY; did you mean WEBB_NOTIFY_<NAME>?",
		"WEBB_NOTIFY_TOKN=x":       "",
		"WEBB_PROXY_BERLIN=x":      "",
		"WEBB_TOKEN=x":             "",
		"WEB_TOKEN=x":              "",
		"WEBB_PORT=tcp://10.0.0.1": "", // which Kubernetes sets for a service named webb
		"WEBB_SERVICE_HOST=x":      "",
	} {
		var out, errs bytes.Buffer
		if status := run(t.Context(), []string{"version"}, &out, &errs, []string{"HOME=/", given}); status != done {
			t.Errorf("%s: %d", given, status)
		}
		if want != "" {
			want = "webb: the environment has " + want + "\n"
		}
		if errs.String() != want {
			t.Errorf("%s: %q, not %q", given, &errs, want)
		}
	}
	text, err := os.ReadFile("../../docs/design/cli.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range regexp.MustCompile(`WEBB_[A-Z_]*[A-Z]_?`).FindAllString(string(text), -1) {
		if name != "WEBB_TOKN" && !isVariable(name) {
			t.Errorf("the documents name %s, which webb does not know", name)
		}
	}
}

// With several names, a page is read through the next when it is refused by one.
func TestSeveralProxies(t *testing.T) {
	by := func(status int, page string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(status)
			fmt.Fprint(w, page)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	environ := []string{"WEBB_PROXY_SHUT=" + by(http.StatusForbidden, ""), "WEBB_PROXY_BERLIN=" + by(http.StatusOK, "<p>from Berlin")}
	does := func(args ...string) (string, string, int) {
		var out, errs bytes.Buffer
		status := run(t.Context(), append(args, "--browser", "never"), &out, &errs, environ)
		return out.String(), errs.String(), status
	}
	for _, command := range []string{"scrape", "crawl"} {
		if out, errs, status := does(command, "http://public.invalid/", "--proxy", "shut, berlin"); !strings.Contains(out, "from Berlin") || status != done {
			t.Errorf("%s: %q, %q, %d", command, out, errs, status)
		}
	}
	for _, test := range []struct{ proxy, want string }{
		{"shut,paris", "it has berlin, shut"},
		{"shut,http://hush.example", "and no address"},
	} {
		if _, errs, status := does("scrape", "http://public.invalid/", "--proxy", test.proxy); !strings.Contains(errs, test.want) || strings.Contains(errs, "hush") || status == done {
			t.Errorf("%s: %q, %d", test.proxy, errs, status)
		}
	}
	if _, errs, status := webb(t, "map", "http://public.invalid/", "--proxy", "shut,berlin"); !strings.Contains(errs, "--proxy") || status == done {
		t.Errorf("a command that takes one: %q, %d", errs, status)
	}
}
