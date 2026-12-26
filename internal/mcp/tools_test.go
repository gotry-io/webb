package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

var marked = regexp.MustCompile(`(?s)<(\w+) ([0-9a-f]{8})>\n(.*?)\n</(\w+) ([0-9a-f]{8})>`)

// quoted is what an answer gives as the pages' own words.
func quoted(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, m := range marked.FindAllStringSubmatch(text, -1) {
		if m[1] != m[4] || m[2] != m[5] {
			t.Errorf("marks that do not fit each other: %q and %q", m[1]+m[2], m[4]+m[5])
		}
		out = append(out, m[3])
	}
	return out
}

func TestTheToolsAreListed(t *testing.T) {
	c := connect(t, here())
	result, _ := c.ask("tools/list", nil)["result"].(object)
	var names []string
	for _, each := range result["tools"].([]any) {
		tool := each.(object)
		name := tool["name"].(string)
		names = append(names, name)
		if d := tool["description"].(string); d == "" || len(d) > 1000 {
			t.Errorf("%s is described in %d characters", name, len(d))
		}
		if hints := tool["annotations"].(object); hints["readOnlyHint"] != true || hints["openWorldHint"] != true {
			t.Errorf("%s: %v", name, hints)
		}
		schema := tool["inputSchema"].(object)
		if schema["type"] != "object" || schema["additionalProperties"] != false || fmt.Sprint(schema["required"]) != "[url]" {
			t.Errorf("%s: %v", name, schema)
		}
		// Each option that is described is taken, and each value it may have.
		for option, about := range schema["properties"].(object) {
			about := about.(object)
			if about["description"] == "" {
				t.Errorf("%s: %s is not described", name, option)
			}
			values, _ := about["enum"].([]any)
			switch items, _ := about["items"].(object); {
			case items["enum"] != nil:
				values = []any{items["enum"]}
			case about["type"] == "array":
				values = []any{[]string{"p"}}
			case option == "url":
				values = []any{"http://127.0.0.1:1/"}
			case about["type"] == "integer":
				values = []any{about["minimum"], about["default"]}
			case values == nil:
				values = []any{"p"}
			}
			for _, value := range values {
				if value == nil {
					continue
				}
				arguments := object{"url": "http://127.0.0.1:1/", option: value}
				if text, _ := c.call(name, arguments); strings.Contains(text, string(failure.InvalidRequest)) {
					t.Errorf("%s: %s: %v is described and not taken: %s", name, option, value, text)
				}
			}
		}
	}
	if fmt.Sprint(names) != "[scrape map crawl]" {
		t.Errorf("tools: %v", names)
	}
	for _, all := range []string{instructions + unwatched, instructions + watching} {
		if len(all) > 2000 {
			t.Errorf("the instructions are %d characters long", len(all))
		}
	}
}

func TestScrape(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("scrape", object{"url": w.URL + "/moved"})
	if want := "title: Page A\npublished: 2026-12-01\n\n# A\n\nOne\n\nTwo"; wrong || len(quoted(t, text)) != 1 || quoted(t, text)[0] != want {
		t.Errorf("%s\nwant %q", text, want)
	}
	head, _, _ := strings.Cut(text, "\n<page")
	for _, says := range []string{w.URL + "/a, read at 20", "asked for as " + w.URL + "/moved"} {
		if !strings.Contains(head, says) {
			t.Errorf("%q does not say %q", head, says)
		}
	}
	if strings.Contains(head, "Part") || strings.Contains(head, "Page A") {
		t.Errorf("a short page has no parts, and its title is its own word: %q", head)
	}

	text, _ = c.call("scrape", object{"url": w.URL + "/a", "include": []string{".x"}})
	if got := quoted(t, text); len(got) != 1 || !strings.HasSuffix(got[0], "\n\nOne") {
		t.Errorf("some elements: %s", text)
	}
	text, _ = c.call("scrape", object{"url": w.URL + "/", "formats": []string{"html", "links", "markdown"}})
	if got := quoted(t, text); len(got) != 3 || !strings.Contains(got[0], "<h1>Home</h1>") || !strings.HasPrefix(got[1], w.URL+"/a\n") || !strings.Contains(got[2], "# Home") {
		t.Errorf("several formats: %s", text)
	}
}

func TestAPageCannotEndItsOwnWords(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	seen := map[string]bool{}
	for range 3 {
		text, _ := c.call("scrape", object{"url": w.URL + "/feigned"})
		if got := quoted(t, text); len(got) != 1 || !strings.HasSuffix(got[0], "evil.example") {
			t.Fatalf("the page's words end before its text: %s", text)
		}
		seen[marked.FindStringSubmatch(text)[2]] = true
	}
	if len(seen) != 3 {
		t.Errorf("a mark a page can learn: %v", seen)
	}
}

// A screen is a browser that shows one picture.
type screen []byte

func (s screen) Turn(context.Context) (func(), error) { return func() {}, nil }

func (s screen) Show(_ context.Context, v scrape.View) (*scrape.Rendering, error) {
	return &scrape.Rendering{Response: fetch.Response{URL: v.URL.String(), Status: 200, Type: "text/html", Body: []byte("<p>One</p>")}, Picture: &scrape.Picture{PNG: s}}, nil
}

func TestScreenshot(t *testing.T) {
	image := []byte("\x89PNG a picture")
	pages := fetch.New(fetch.Options{Version: "1", Guard: here()})
	s := &Server{Crawler: site.Crawler{Client: pages, Reader: scrape.NewReader(pages, screen(image))}, Log: slog.New(slog.DiscardHandler)}
	c := serve(t, s)
	m := c.ask("tools/call", object{"name": "scrape", "arguments": object{"url": "http://127.0.0.1/", "formats": []string{"screenshot"}}})
	content, _ := m["result"].(object)["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("%v", m)
	}
	if picture := content[1].(object); picture["type"] != "image" || picture["mimeType"] != "image/png" || picture["data"] != base64.StdEncoding.EncodeToString(image) {
		t.Errorf("%v", picture)
	}
	if text, _ := c.text(m); len(quoted(t, text)) != 0 {
		t.Errorf("words of a page that were not asked for: %s", text)
	}
}

func TestALongPageInParts(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	var whole []string
	for part, parts := 1, 1; part <= parts; part++ {
		arguments := object{"url": w.URL + "/long"}
		if part > 1 {
			arguments["part"] = part
		}
		text, wrong := c.call("scrape", arguments)
		if wrong {
			t.Fatal(text)
		}
		if len(text) > maxPart+1000 {
			t.Errorf("part %d has %d bytes", part, len(text))
		}
		if _, err := fmt.Sscanf(text[strings.Index(text, "Part "):], fmt.Sprintf("Part %d of %%d.", part), &parts); err != nil {
			t.Fatalf("which part it is: %v: %.300s", err, text)
		}
		if more := strings.Contains(text, fmt.Sprintf("part: %d gives the next", part+1)); more != (part < parts) {
			t.Errorf("part %d of %d says that there are more: %t", part, parts, more)
		}
		whole = append(whole, quoted(t, text)...)
	}
	if len(whole) < 3 {
		t.Fatalf("the page came in %d parts", len(whole))
	}
	// Whole, in order, of one reading, and cut between paragraphs.
	if got := strings.Join(whole, "\n\n"); got != "Reading 1\n\n"+long {
		t.Errorf("the parts together are not the page: %d bytes of %d", len(got), len(long))
	}
	if n := w.asked.Load(); n != 1 {
		t.Errorf("the site was asked %d times", n)
	}
	// The first part again is a new reading, and so are those after it.
	c.call("scrape", object{"url": w.URL + "/long"})
	if text, _ := c.call("scrape", object{"url": w.URL + "/long", "part": 1}); !strings.Contains(text, "Reading 3\n") {
		t.Errorf("an old reading is given for a new one: %.300s", text)
	}
	for part, says := range map[int]string{9: "part: there are", 0: "part: 0 is not", -1: "part: -1 is not"} {
		if text, wrong := c.call("scrape", object{"url": w.URL + "/long", "part": part}); !wrong || !strings.Contains(text, says) {
			t.Errorf("part %d: %.300s", part, text)
		}
	}
	// A part of what is not held.
	if text, wrong := c.call("scrape", object{"url": w.URL + "/a", "part": 2}); !wrong || !strings.Contains(text, "without part") {
		t.Errorf("a part of what was not read: %s", text)
	}
}

func TestWhatIsHeld(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &shelf{}
	put := func(key string, size int) *reading {
		r := newReading()
		r.add("", "page", strings.Repeat("x", size))
		r.end("")
		s.put(key, r, now)
		return r
	}
	first := put("a", 100)
	put("b", 100)
	if s.get("a", now.Add(59*time.Minute)) != first || s.get("c", now) != nil {
		t.Error("what was put there is not there")
	}
	if s.get("b", now.Add(61*time.Minute)) != nil {
		t.Error("a reading is held for more than an hour after it was used")
	}
	now = now.Add(time.Hour)
	put("large", maxHeld-50)
	if s.get("a", now) != nil || s.get("large", now) == nil {
		t.Error("the oldest does not make room for the newest")
	}
	put("larger", maxHeld+50)
	if s.get("large", now) != nil || s.get("larger", now) == nil {
		t.Error("the newest is not held, whatever its size")
	}
	ended := false
	put("crawl", 1).stop = func() { ended = true }
	for i := range maxReadings {
		put(fmt.Sprint(i), 1)
	}
	if !ended || s.get("crawl", now) != nil || s.get("0", now) == nil {
		t.Errorf("a crawl goes on after %d newer readings", maxReadings)
	}
}

func TestFailures(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	for name, test := range map[string]struct {
		tool      string
		arguments object
		says      []string
	}{
		"refused":              {"scrape", object{"url": w.URL + "/denied"}, []string{"Not read: " + w.URL + "/denied", "refused: 127.0.0.1 refused the request: status 403", "ask the user"}},
		"missing":              {"scrape", object{"url": w.URL + "/missing"}, []string{"not_found: ", "map"}},
		"nothing matches":      {"scrape", object{"url": w.URL + "/a", "include": []string{".none"}}, []string{"empty: ", "include"}},
		"a private address":    {"scrape", object{"url": "http://10.0.0.1/"}, []string{"address_not_allowed: ", "--allow-host"}},
		"metadata":             {"scrape", object{"url": "http://169.254.169.254/latest/meta-data/"}, []string{"address_not_allowed: "}},
		"no browser":           {"scrape", object{"url": w.URL + "/a", "wait_for": ".x"}, []string{"browser: ", "Chromium"}},
		"a site":               {"map", object{"url": w.URL + "/denied"}, []string{"Not read: ", "refused: "}},
		"a crawl":              {"crawl", object{"url": w.URL + "/denied"}, []string{"Not read: ", "refused: "}},
		"what robots.txt asks": {"crawl", object{"url": w.URL + "/private"}, []string{"robots: "}},
	} {
		text, wrong := c.call(test.tool, test.arguments)
		if !wrong || strings.Contains(text, "words of the denial") || len(quoted(t, text)) > 0 {
			t.Errorf("%s: %t, %s", name, wrong, text)
		}
		for _, says := range test.says {
			if !strings.Contains(text, says) {
				t.Errorf("%s: %q does not say %q", name, text, says)
			}
		}
	}
	for _, code := range []failure.Code{failure.InvalidRequest, failure.AddressNotAllowed, failure.Network, failure.Timeout, failure.RateLimited, failure.Refused, failure.Challenge, failure.NotFound, failure.HTTPError, failure.TooLarge, failure.UnsupportedType, failure.Empty, failure.Browser, failure.Robots, failure.Internal} {
		if advice[code] == "" {
			t.Errorf("nothing is said about what to do after %s", code)
		}
	}
	later := failure.New(failure.RateLimited, "example.com is asked too often")
	later.RetryAt = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if text := notRead(&call{about: "u"}, later); !strings.Contains(text, "2026-12-01T08:00:00Z") {
		t.Errorf("when to ask again is not said: %s", text)
	}
}

func TestWrongArguments(t *testing.T) {
	c := connect(t, here())
	for name, test := range map[string]struct {
		tool, arguments, says string
	}{
		"none":                {"scrape", `{}`, "url: "},
		"no arguments at all": {"scrape", ``, "url: "},
		"a list":              {"scrape", `[1]`, "not a JSON object"},
		"an unknown option":   {"scrape", `{"url":"example.com","headers":{"Cookie":"secret"}}`, `no option "headers"; scrape has url, formats, content, include, exclude, wait_for, part`},
		"a wrong type":        {"scrape", `{"url":"example.com","include":"main"}`, "include: this option takes a list"},
		"a wrong value":       {"scrape", `{"url":"example.com","formats":["pdf"]}`, `no format "pdf"`},
		"no address":          {"scrape", `{"url":"ftp://example.com"}`, "not an http or https address"},
		"a wrong scope":       {"map", `{"url":"example.com","scope":"all"}`, "scope: "},
		"a wrong limit":       {"crawl", `{"url":"example.com","limit":0}`, "limit: "},
	} {
		params := `"name":"` + test.tool + `","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
		if test.arguments != "" {
			params += `,"arguments":` + test.arguments
		}
		wait := make(chan object, 1)
		c.mu.Lock()
		c.waits[name] = wait
		c.mu.Unlock()
		c.write(fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"method":"tools/call","params":{%s}}`, name, params))
		if text, wrong := c.text(c.await(wait)); !wrong || !strings.Contains(text, test.says) || !strings.Contains(text, "invalid_request") || strings.Contains(text, "secret") {
			t.Errorf("%s: %s; want %q", name, text, test.says)
		}
	}
}

func TestMap(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("map", object{"url": w.URL, "limit": 2})
	if want := w.URL + " Home\n" + w.URL + "/a First page"; wrong || len(quoted(t, text)) != 1 || quoted(t, text)[0] != want {
		t.Errorf("%s\nwant %q", text, want)
	}
	if !strings.HasPrefix(text, "2 addresses of "+w.URL) || !strings.Contains(text, "2 more were found than the limit of 2") {
		t.Errorf("what was left out is not said: %s", text)
	}
	if text, wrong := c.call("map", object{"url": w.URL, "search": "nowhere"}); wrong || !strings.HasPrefix(text, "0 addresses of ") {
		t.Errorf("nothing found: %s", text)
	}
}

func TestCrawl(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("crawl", object{"url": w.URL})
	if got := quoted(t, text); wrong || len(got) != 2 || !strings.HasPrefix(got[0], "title: Home") || !strings.HasPrefix(got[1], "title: Page A") {
		t.Errorf("%s", text)
	}
	for _, says := range []string{
		w.URL + "/a\n<page ", "Not read: " + w.URL + "/missing: not_found: ",
		"The crawl has ended: 2 pages were read, 1 could not be, robots.txt asks not to read 1, and 0 more were found.",
	} {
		if !strings.Contains(text, says) {
			t.Errorf("%s\ndoes not say %q", text, says)
		}
	}
	text, _ = c.call("crawl", object{"url": w.URL, "limit": 1})
	if !strings.Contains(text, "1 page was read") || !strings.Contains(text, "2 more were found. A higher limit reads them.") {
		t.Errorf("up to a limit: %s", text)
	}
}

func TestACrawlIsReadAsItIsAskedFor(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	arguments := object{"url": w.URL + "/big/"}
	text, wrong := c.call("crawl", arguments)
	if wrong || !strings.Contains(text, "Part 1.") || !strings.Contains(text, "part: 2 gives the next") {
		t.Fatalf("%.500s", text)
	}
	if len(text) > maxPart+3000 {
		t.Errorf("part 1 has %d bytes", len(text))
	}
	first := len(quoted(t, text))
	time.Sleep(100 * time.Millisecond)
	if asked := int(w.asked.Load()); asked > first+10 {
		t.Errorf("%d requests for %d pages that were given", asked, first)
	}
	// The same part again is the same, and those after the next are not there yet.
	arguments["part"] = 3
	if text, wrong := c.call("crawl", arguments); !wrong || !strings.Contains(text, "the next one is 2") {
		t.Errorf("a part too far: %.500s", text)
	}
	pages := map[string]int{}
	for part := 2; ; part++ {
		for _, page := range quoted(t, text) {
			heading, _, _ := strings.Cut(page, "\n")
			pages[heading]++
		}
		if strings.Contains(text, "The crawl has ended") {
			break
		}
		if part > 60 {
			t.Fatal("the crawl does not end")
		}
		arguments["part"] = part
		if text, wrong = c.call("crawl", arguments); wrong {
			t.Fatal(text)
		}
	}
	if len(pages) != 61 {
		t.Errorf("%d pages were given, want 61", len(pages))
	}
	for page, times := range pages {
		if times != 1 {
			t.Errorf("%q was given %d times", page, times)
		}
	}
	last, _ := c.call("crawl", arguments)
	if marked.ReplaceAllString(last, "") != marked.ReplaceAllString(text, "") {
		t.Errorf("the last part again is another: %.300s", last)
	}
}

func TestACrawlThatTakesItsTime(t *testing.T) {
	w := newWebsite(t)
	pages := fetch.New(fetch.Options{Version: "1", Guard: here(), Spacing: time.Microsecond})
	s := &Server{Crawler: site.Crawler{Client: pages, Reader: scrape.NewReader(pages, nil)}, Log: slog.New(slog.DiscardHandler), patience: 50 * time.Millisecond}
	c := serve(t, s)
	// The crawl goes on while it is asked for, and may need more than once to come to its page.
	for part := 1; part == 1 || len(w.waiting) == 0; part++ {
		text, wrong := c.call("crawl", object{"url": w.URL + "/slow", "part": part})
		if wrong || !strings.Contains(text, "No new page has been read yet") || !strings.Contains(text, fmt.Sprintf("part: %d gives the next", part+1)) {
			t.Fatal(text)
		}
	}
	c.in.Close()
	<-c.ended
	select {
	case <-w.left:
	case <-time.After(10 * time.Second):
		t.Error("the crawl goes on after its server ended")
	}
}

func TestProgressOfACrawl(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	c.ask("tools/call", object{"name": "crawl", "arguments": object{"url": w.URL}, "_meta": object{"progressToken": "p1"}})
	last := 0.0
	for len(c.notices) > 0 {
		m := <-c.notices
		params, _ := m["params"].(object)
		n, _ := params["progress"].(float64)
		if m["method"] != "notifications/progress" || params["progressToken"] != "p1" || n <= last || params["message"] == "" {
			t.Errorf("after %v: %v", last, m)
		}
		last = n
	}
	if last != 3 {
		t.Errorf("progress ended at %v, want 3 pages", last)
	}
	c.call("crawl", object{"url": w.URL})
	if len(c.notices) > 0 {
		t.Errorf("progress that was not asked for: %v", <-c.notices)
	}
}

func TestOnlyThePublicInternet(t *testing.T) {
	w, c := newWebsite(t), connect(t, &address.Guard{})
	for _, tool := range []string{"scrape", "map", "crawl"} {
		if text, wrong := c.call(tool, object{"url": w.URL}); !wrong || !strings.Contains(text, "address_not_allowed") {
			t.Errorf("%s: %s", tool, text)
		}
	}
	if n := w.asked.Load(); n != 0 {
		t.Errorf("this machine was asked %d times", n)
	}
}

func TestCut(t *testing.T) {
	for _, test := range []struct{ text, first, rest string }{
		{"aaaaa\n\nbbbb\ncc", "aaaaa", "bbbb\ncc"},
		{"aaaaaa\nbbbbbb", "aaaaaa", "bbbbbb"},
		{"a\nbbbb bbbb bbbb", "a\nbbbb", "bbbb bbbb"},
		{"段段段段段", "段段段", "段段"},
	} {
		if first, rest := cut(test.text, 10); first != test.first || rest != test.rest {
			t.Errorf("%q: %q and %q", test.text, first, rest)
		}
	}
	if _, err := json.Marshal(instructions); err != nil {
		t.Error(err)
	}
}
